package note

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"strings"

	xhtml "golang.org/x/net/html"
)

const MaxNoteImageBytes = 20 << 20

var allowedImageMIMEs = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/webp": true,
	"image/gif":  true,
}

type decodedDataImage struct {
	mime string
	data []byte
}

func ExtractDataURIImages(html string, save func(mimeType string, data []byte) (string, error)) (string, []string, error) {
	decoded, err := collectDataImages(html)
	if err != nil {
		return html, nil, err
	}
	if len(decoded) == 0 {
		return html, nil, nil
	}
	if save == nil {
		return html, nil, fmt.Errorf("note: nil save callback")
	}
	keys := make([]string, len(decoded))
	for i, img := range decoded {
		k, err := save(img.mime, img.data)
		if err != nil {
			return html, nil, err
		}
		if k == "" {
			return html, nil, fmt.Errorf("note: empty attachment key returned")
		}
		keys[i] = k
	}
	out, err := rewriteDataImageTokens(html, keys)
	if err != nil {
		return html, nil, err
	}
	return out, keys, nil
}

func ResolveAttachmentImages(html string, resolve func(key string) (string, bool)) string {
	if resolve == nil || html == "" {
		return html
	}
	z := xhtml.NewTokenizer(strings.NewReader(html))
	var b strings.Builder
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			if err := z.Err(); err != nil && err != io.EOF {
				return html
			}
			return b.String()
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
		attrs := readTagAttrs(z)
		key, hasKey := findAttr(attrs, "data-attachment-key")
		if !hasKey || key == "" {
			b.Write(raw)
			continue
		}
		path, ok := resolve(key)
		if !ok || path == "" {
			b.Write(raw)
			continue
		}
		writeImgTag(&b, setImgAttr(attrs, "src", path))
	}
}

func collectDataImages(html string) ([]decodedDataImage, error) {
	z := xhtml.NewTokenizer(strings.NewReader(html))
	var out []decodedDataImage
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
		attrs := readTagAttrs(z)
		src, ok := findAttr(attrs, "src")
		if !ok {
			continue
		}
		mimeType, data, matched, err := parseDataImageURI(src)
		if err != nil {
			return nil, err
		}
		if !matched {
			continue
		}
		out = append(out, decodedDataImage{mime: mimeType, data: data})
	}
}

func rewriteDataImageTokens(html string, keys []string) (string, error) {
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
		attrs := readTagAttrs(z)
		src, ok := findAttr(attrs, "src")
		if !ok || !isSupportedDataImageURI(src) {
			b.Write(raw)
			continue
		}
		if idx >= len(keys) {
			return html, fmt.Errorf("note: key count mismatch")
		}
		attrs = replaceSrcWithAttachmentKey(attrs, keys[idx])
		idx++
		writeImgTag(&b, attrs)
	}
}

func isSupportedDataImageURI(src string) bool {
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
	if !allowedImageMIMEs[mimeType] {
		return false
	}
	for _, p := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(p), "base64") {
			return true
		}
	}
	return false
}

func parseDataImageURI(src string) (string, []byte, bool, error) {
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
	if !allowedImageMIMEs[mimeType] {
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
	clean := stripASCIIWhitespace(payload)
	if clean == "" {
		return mimeType, nil, true, fmt.Errorf("note: empty base64 image payload")
	}
	maxEncodedLen := ((MaxNoteImageBytes + 2) / 3) * 4
	if len(clean) > maxEncodedLen+4 {
		return mimeType, nil, true, fmt.Errorf("note: image exceeds %d bytes", MaxNoteImageBytes)
	}
	data, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		return mimeType, nil, true, fmt.Errorf("note: invalid base64 image: %w", err)
	}
	if len(data) == 0 {
		return mimeType, nil, true, fmt.Errorf("note: empty base64 image payload")
	}
	if len(data) > MaxNoteImageBytes {
		return mimeType, nil, true, fmt.Errorf("note: image exceeds %d bytes", MaxNoteImageBytes)
	}
	return mimeType, data, true, nil
}

func stripASCIIWhitespace(s string) string {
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

func readTagAttrs(z *xhtml.Tokenizer) []xhtml.Attribute {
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

func findAttr(attrs []xhtml.Attribute, key string) (string, bool) {
	for _, a := range attrs {
		if strings.EqualFold(a.Key, key) {
			return a.Val, true
		}
	}
	return "", false
}

func replaceSrcWithAttachmentKey(attrs []xhtml.Attribute, key string) []xhtml.Attribute {
	out := make([]xhtml.Attribute, 0, len(attrs)+1)
	wroteKey := false
	for _, a := range attrs {
		if strings.EqualFold(a.Key, "src") {
			if !wroteKey {
				out = append(out, xhtml.Attribute{Key: "data-attachment-key", Val: key})
				wroteKey = true
			}
			continue
		}
		if strings.EqualFold(a.Key, "data-attachment-key") {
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

func setImgAttr(attrs []xhtml.Attribute, key, val string) []xhtml.Attribute {
	out := make([]xhtml.Attribute, 0, len(attrs)+1)
	replaced := false
	for _, a := range attrs {
		if strings.EqualFold(a.Key, key) {
			if !replaced {
				out = append(out, xhtml.Attribute{Key: key, Val: val})
				replaced = true
			}
			continue
		}
		out = append(out, a)
	}
	if !replaced {
		out = append(out, xhtml.Attribute{Key: key, Val: val})
	}
	return out
}

func writeImgTag(b *strings.Builder, attrs []xhtml.Attribute) {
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
