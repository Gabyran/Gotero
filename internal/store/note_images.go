package store

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	xhtml "golang.org/x/net/html"
	"gotero/internal/sync"
)

const maxNoteImageBytes = 20 << 20

var allowedNoteImageMIMEs = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/webp": true,
	"image/gif":  true,
}

type decodedNoteImage struct {
	mime string
	data []byte
}

func noteImageExt(mimeType string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/png":
		return ".png", nil
	case "image/jpeg":
		return ".jpg", nil
	case "image/webp":
		return ".webp", nil
	case "image/gif":
		return ".gif", nil
	default:
		return "", fmt.Errorf("store: unsupported note image mime type %q", mimeType)
	}
}

func validateNoteImageKey(key string) error {
	if key == "" || len(key) > 64 {
		return fmt.Errorf("store: invalid note image key %q", key)
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return fmt.Errorf("store: invalid note image key %q", key)
	}
	return nil
}

func writeFileAtomic(dst string, data []byte) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".image-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func (s *Store) SaveNoteWithExternalImages(noteItemID int64, html string) (string, []string, error) {
	lib, noteKey, err := s.itemLibrary(noteItemID)
	if err != nil {
		return html, nil, err
	}
	rec, _, version, err := s.readItem(lib, noteKey)
	if err != nil {
		return html, nil, err
	}
	if rec == nil || rec.Type != "note" {
		return html, nil, fmt.Errorf("store: item %d is not a note", noteItemID)
	}

	var createdKeys []string
	rollback := func() {
		for _, k := range createdKeys {
			_ = s.DeleteObject(s.ctx, lib, sync.TypeItem, k)
			_ = os.RemoveAll(filepath.Join(s.dir, "storage", k))
		}
	}

	slimHTML, keys, err := extractNoteDataURIImages(html, func(mimeType string, data []byte) (string, error) {
		ext, err := noteImageExt(mimeType)
		if err != nil {
			return "", err
		}
		attKey, err := s.uniqueKey(int(lib.ID))
		if err != nil {
			return "", err
		}
		if err := validateNoteImageKey(attKey); err != nil {
			return "", err
		}
		filename := "image" + ext
		dir := filepath.Join(s.dir, "storage", attKey)
		dst := filepath.Join(dir, filename)
		if err := writeFileAtomic(dst, data); err != nil {
			return "", err
		}
		sum := md5.Sum(data)
		var mtime int64
		if st, err := os.Stat(dst); err == nil {
			mtime = st.ModTime().UnixMilli()
		}
		now := nowSQL()
		attData := map[string]any{
			"itemType":     "attachment",
			"parentItem":   noteKey,
			"title":        filename,
			"linkMode":     "embedded_image",
			"contentType":  strings.ToLower(strings.TrimSpace(mimeType)),
			"filename":     filename,
			"md5":          hex.EncodeToString(sum[:]),
			"mtime":        mtime,
			"tags":         []any{},
			"relations":    map[string]any{},
			"dateAdded":    now,
			"dateModified": now,
		}
		if err := s.PutObject(s.ctx, lib, sync.TypeItem, &sync.Object{Key: attKey, Synced: false, Data: attData}); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
		createdKeys = append(createdKeys, attKey)
		return attKey, nil
	})
	if err != nil {
		rollback()
		return html, nil, err
	}

	rec.DateModified = nowSQL()
	data := rec.Data()
	delete(data, "title")
	data["note"] = slimHTML
	if err := s.PutObject(context.Background(), lib, sync.TypeItem, &sync.Object{Key: noteKey, Version: version, Synced: false, Data: data}); err != nil {
		rollback()
		return html, nil, err
	}
	return slimHTML, keys, nil
}

func (s *Store) NoteImagePath(attachmentKey string) (string, error) {
	if err := validateNoteImageKey(attachmentKey); err != nil {
		return "", err
	}
	r, err := s.Query(`SELECT a.path FROM attachments a JOIN items i ON i.id=a.item WHERE i.key=? AND i.type='attachment' AND i.deleted=0 LIMIT 1`, attachmentKey)
	if err != nil {
		return "", err
	}
	if !r.Next() {
		return "", fmt.Errorf("store: note image %q not found", attachmentKey)
	}
	stored := r.Str("path")
	if !strings.HasPrefix(stored, "storage:") {
		return "", fmt.Errorf("store: note image %q is not stored locally", attachmentKey)
	}
	name := strings.TrimPrefix(stored, "storage:")
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:`) || filepath.Base(name) != name {
		return "", fmt.Errorf("store: invalid attachment filename %q", name)
	}
	storageRoot := filepath.Clean(filepath.Join(s.dir, "storage"))
	target := filepath.Clean(filepath.Join(storageRoot, attachmentKey, name))
	rel, err := filepath.Rel(storageRoot, target)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("store: note image path escapes storage")
	}
	if _, err := os.Stat(target); err != nil {
		return "", err
	}
	return target, nil
}

func (s *Store) PruneUnusedNoteImages(noteItemID int64, currentHTML string) (int, error) {
	lib, noteKey, err := s.itemLibrary(noteItemID)
	if err != nil {
		return 0, err
	}
	rec, _, _, err := s.readItem(lib, noteKey)
	if err != nil {
		return 0, err
	}
	if rec == nil || rec.Type != "note" {
		return 0, fmt.Errorf("store: item %d is not a note", noteItemID)
	}

	used := referencedNoteAttachmentKeys(currentHTML)
	r, err := s.Query(`SELECT i.id, i.key, a.content_type, a.path, a.link_mode
		FROM attachments a JOIN items i ON i.id=a.item
		WHERE a.parent=? AND i.type='attachment' AND i.deleted=0`, noteItemID)
	if err != nil {
		return 0, err
	}
	var pruneIDs []int64
	var pruneKeys []string
	for r.Next() {
		ct := strings.ToLower(r.Str("content_type"))
		path := r.Str("path")
		lm := strings.ToLower(strings.TrimSpace(r.Str("link_mode")))
		if lm != "embedded_image" && lm != "4" && !strings.HasPrefix(ct, "image/") && !strings.HasPrefix(path, "storage:image.") {
			continue
		}
		k := r.Str("key")
		if used[k] {
			continue
		}
		pruneIDs = append(pruneIDs, r.Int("id"))
		pruneKeys = append(pruneKeys, k)
	}
	if len(pruneIDs) == 0 {
		return 0, nil
	}
	if err := s.EraseItems(pruneIDs); err != nil {
		return 0, err
	}
	for _, k := range pruneKeys {
		if validateNoteImageKey(k) == nil {
			_ = os.RemoveAll(filepath.Join(s.dir, "storage", k))
		}
	}
	return len(pruneIDs), nil
}

func referencedNoteAttachmentKeys(html string) map[string]bool {
	used := map[string]bool{}
	z := xhtml.NewTokenizer(strings.NewReader(html))
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			if err := z.Err(); err != nil && err != io.EOF {
				return used
			}
			return used
		}
		if tt != xhtml.StartTagToken && tt != xhtml.SelfClosingTagToken {
			continue
		}
		name, hasAttr := z.TagName()
		if string(name) != "img" || !hasAttr {
			continue
		}
		for {
			k, v, more := z.TagAttr()
			if strings.EqualFold(string(k), "data-attachment-key") {
				if key := strings.TrimSpace(string(v)); key != "" {
					used[key] = true
				}
			}
			if !more {
				break
			}
		}
	}
}

func extractNoteDataURIImages(html string, save func(mimeType string, data []byte) (string, error)) (string, []string, error) {
	decoded, err := collectNoteDataImages(html)
	if err != nil {
		return html, nil, err
	}
	if len(decoded) == 0 {
		return html, nil, nil
	}
	keys := make([]string, len(decoded))
	for i, img := range decoded {
		k, err := save(img.mime, img.data)
		if err != nil {
			return html, nil, err
		}
		if k == "" {
			return html, nil, fmt.Errorf("store: empty attachment key")
		}
		keys[i] = k
	}
	out, err := rewriteNoteDataImageTokens(html, keys)
	if err != nil {
		return html, nil, err
	}
	return out, keys, nil
}

func collectNoteDataImages(html string) ([]decodedNoteImage, error) {
	z := xhtml.NewTokenizer(strings.NewReader(html))
	var out []decodedNoteImage
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			if err := z.Err(); err != nil && err != io.EOF {
				return nil, err
			}
			return out, nil
		}
		if tt != xhtml.StartTagToken && tt != xhtml.SelfClosingTagToken {
			continue
		}
		name, hasAttr := z.TagName()
		if string(name) != "img" || !hasAttr {
			continue
		}
		attrs := readNoteImgAttrs(z)
		src, ok := findNoteImgAttr(attrs, "src")
		if !ok {
			continue
		}
		mimeType, data, matched, err := parseNoteDataImageURI(src)
		if err != nil {
			return nil, err
		}
		if !matched {
			continue
		}
		out = append(out, decodedNoteImage{mime: mimeType, data: data})
	}
}

func rewriteNoteDataImageTokens(html string, keys []string) (string, error) {
	z := xhtml.NewTokenizer(strings.NewReader(html))
	var b strings.Builder
	idx := 0
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			if err := z.Err(); err != nil && err != io.EOF {
				return html, err
			}
			return b.String(), nil
		}
		raw := append([]byte(nil), z.Raw()...)
		if tt != xhtml.StartTagToken && tt != xhtml.SelfClosingTagToken {
			b.Write(raw)
			continue
		}
		name, hasAttr := z.TagName()
		if string(name) != "img" || !hasAttr {
			b.Write(raw)
			continue
		}
		attrs := readNoteImgAttrs(z)
		src, ok := findNoteImgAttr(attrs, "src")
		if !ok || !isSupportedNoteDataImageURI(src) {
			b.Write(raw)
			continue
		}
		if idx >= len(keys) {
			return html, fmt.Errorf("store: key count mismatch")
		}
		attrs = replaceNoteImgSrcWithKey(attrs, keys[idx])
		idx++
		b.WriteString("<img")
		for _, a := range attrs {
			b.WriteByte(' ')
			b.WriteString(a.Key)
			b.WriteString(`="`)
			b.WriteString(xhtml.EscapeString(a.Val))
			b.WriteByte('"')
		}
		b.WriteByte('>')
	}
}

func isSupportedNoteDataImageURI(src string) bool {
	s := strings.TrimSpace(src)
	if len(s) < 5 || !strings.EqualFold(s[:5], "data:") {
		return false
	}
	header, _, ok := strings.Cut(s[5:], ",")
	if !ok {
		return false
	}
	parts := strings.Split(header, ";")
	mimeType := strings.ToLower(strings.TrimSpace(parts[0]))
	if !allowedNoteImageMIMEs[mimeType] {
		return false
	}
	for _, p := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(p), "base64") {
			return true
		}
	}
	return false
}

func parseNoteDataImageURI(src string) (string, []byte, bool, error) {
	s := strings.TrimSpace(src)
	if len(s) < 5 || !strings.EqualFold(s[:5], "data:") {
		return "", nil, false, nil
	}
	header, payload, ok := strings.Cut(s[5:], ",")
	if !ok {
		return "", nil, false, nil
	}
	parts := strings.Split(header, ";")
	mimeType := strings.ToLower(strings.TrimSpace(parts[0]))
	if !allowedNoteImageMIMEs[mimeType] {
		return "", nil, false, nil
	}
	hasBase64 := false
	for _, p := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(p), "base64") {
			hasBase64 = true
			break
		}
	}
	if !hasBase64 {
		return "", nil, false, nil
	}
	clean := stripNoteASCIIWhitespace(payload)
	if clean == "" {
		return mimeType, nil, true, fmt.Errorf("store: empty base64 image payload")
	}
	maxEncodedLen := ((maxNoteImageBytes + 2) / 3) * 4
	if len(clean) > maxEncodedLen+4 {
		return mimeType, nil, true, fmt.Errorf("store: image exceeds %d bytes", maxNoteImageBytes)
	}
	data, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		return mimeType, nil, true, fmt.Errorf("store: invalid base64 image: %w", err)
	}
	if len(data) == 0 {
		return mimeType, nil, true, fmt.Errorf("store: empty base64 image payload")
	}
	if len(data) > maxNoteImageBytes {
		return mimeType, nil, true, fmt.Errorf("store: image exceeds %d bytes", maxNoteImageBytes)
	}
	return mimeType, data, true, nil
}

func stripNoteASCIIWhitespace(s string) string {
	var b bytes.Buffer
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\r', '\n':
			continue
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func readNoteImgAttrs(z *xhtml.Tokenizer) []xhtml.Attribute {
	var attrs []xhtml.Attribute
	for {
		k, v, more := z.TagAttr()
		attrs = append(attrs, xhtml.Attribute{Key: string(k), Val: string(v)})
		if !more {
			break
		}
	}
	return attrs
}

func findNoteImgAttr(attrs []xhtml.Attribute, key string) (string, bool) {
	for _, a := range attrs {
		if strings.EqualFold(a.Key, key) {
			return a.Val, true
		}
	}
	return "", false
}

func replaceNoteImgSrcWithKey(attrs []xhtml.Attribute, key string) []xhtml.Attribute {
	out := make([]xhtml.Attribute, 0, len(attrs)+1)
	wroteKey := false
	for _, a := range attrs {
		if strings.EqualFold(a.Key, "src") || strings.EqualFold(a.Key, "data-attachment-key") {
			if !wroteKey {
				out = append(out, xhtml.Attribute{Key: "data-attachment-key", Val: key})
				wroteKey = true
			}
			continue
		}
		out = append(out, a)
	}
	if !wroteKey {
		out = append(out, xhtml.Attribute{Key: "data-attachment-key", Val: key})
	}
	return out
}
