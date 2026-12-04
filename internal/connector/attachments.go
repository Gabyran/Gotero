package connector

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"mime"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type attachmentMeta struct {
	ID           string `json:"id"`
	URL          string `json:"url"`
	ContentType  string `json:"contentType"`
	ParentItemID string `json:"parentItemID"`
	Title        string `json:"title"`
	SessionID    string `json:"sessionID"`
}

func parseAttachmentMeta(r *request) (attachmentMeta, error) {
	raw := r.header.Get("X-Metadata")
	if raw == "" {
		return attachmentMeta{}, errStatus(400, "application/json", `{"error":"METADATA_NOT_PROVIDED"}`)
	}
	var meta attachmentMeta
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return attachmentMeta{}, errStatus(400, "application/json", `{"error":"INVALID_METADATA"}`)
	}
	meta.Title = decodeRFC2047(meta.Title)
	if meta.SessionID == "" {
		var probe map[string]any
		if json.Unmarshal([]byte(raw), &probe) == nil {
			if v, ok := probe["sessionID"].(string); ok {
				meta.SessionID = v
			}
		}
	}
	if meta.ContentType == "" {
		meta.ContentType = r.contentType
	}
	return meta, nil
}

func (s *Server) storeAttachment(ctx context.Context, parent Item, meta attachmentMeta, data []byte) (Item, error) {
	ct := normalizeContentType(meta.ContentType)
	title := meta.Title
	if title == "" {
		title = parent.Data.Title
		if title == "" {
			title = "Attachment"
		}
	}
	data2 := ItemData{
		ItemType:    ItemTypeAttachment,
		ParentItem:  parent.Key,
		Title:       title,
		URL:         meta.URL,
		ContentType: ct,
		LinkMode:    "imported_url",
		AccessDate:  nowSQL(),
		Filename:    attachmentFilename(title, meta.URL, ct),
	}
	saved, err := s.store.SaveItems(ctx, parent.Library.ID, []ItemData{data2})
	if err != nil {
		return Item{}, err
	}
	attachment := saved[0]
	if err := s.store.SaveFile(ctx, attachment.Key, File{
		Data:        data,
		ContentType: ct,
		Filename:    attachment.Data.Filename,
	}); err != nil {
		return Item{}, err
	}
	return attachment, nil
}

func (s *Server) storeStandaloneAttachment(ctx context.Context, target Target, meta attachmentMeta, data []byte) (Item, error) {
	ct := normalizeContentType(meta.ContentType)
	title := meta.Title
	if title == "" {
		title = meta.URL
	}
	data2 := ItemData{
		ItemType:    ItemTypeAttachment,
		Title:       title,
		URL:         meta.URL,
		ContentType: ct,
		LinkMode:    "imported_url",
		AccessDate:  nowSQL(),
		Filename:    attachmentFilename(title, meta.URL, ct),
		Collections: collectionKeys(target),
	}
	saved, err := s.store.SaveItems(ctx, target.Library.ID, []ItemData{data2})
	if err != nil {
		return Item{}, err
	}
	attachment := saved[0]
	if err := s.store.SaveFile(ctx, attachment.Key, File{
		Data:        data,
		ContentType: ct,
		Filename:    attachment.Data.Filename,
	}); err != nil {
		return Item{}, err
	}
	return attachment, nil
}

func (s *Server) autoRecognize(session *SaveSession, attachment Item) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	parent, err := s.recognizer().Recognize(ctx, attachment)
	if err != nil || parent.Key == "" {
		session.FinishRecognition(nil)
		return
	}
	data := attachment.Data.Clone()
	data.ParentItem = parent.Key
	if saved, err := s.store.SaveItems(ctx, attachment.Library.ID, []ItemData{data}); err == nil && len(saved) > 0 {
		session.AddItem(saved[0].Data.URL, saved[0])
	}
	session.FinishRecognition(&parent)
}

var mimeExtensions = map[string]string{
	"application/pdf":          ".pdf",
	"application/caj":          ".caj",
	"application/x-caj":        ".caj",
	"application/vnd.cnki.caj": ".caj",
	"application/epub+zip":     ".epub",
	"text/html":             ".html",
	"application/xhtml+xml": ".xhtml",
	"image/jpeg":            ".jpg",
	"image/png":             ".png",
	"image/gif":             ".gif",
	"image/webp":            ".webp",
	"image/svg+xml":         ".svg",
	"video/mp4":             ".mp4",
	"video/webm":            ".webm",
	"audio/mpeg":            ".mp3",
	"text/plain":            ".txt",
}

var unsafeFilenameChars = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)

func attachmentFilename(title, url, contentType string) string {
	base := strings.TrimSpace(title)
	if base == "" && url != "" {
		u := strings.Split(url, "?")[0]
		base = strings.TrimSuffix(path.Base(u), path.Ext(u))
	}
	base = unsafeFilenameChars.ReplaceAllString(base, "_")
	base = strings.Trim(base, " .")
	if base == "" {
		base = "Attachment"
	}
	if utf8.RuneCountInString(base) > 100 {
		base = string([]rune(base)[:100])
	}
	if ext := mimeExtensions[contentType]; ext != "" && !strings.EqualFold(path.Ext(base), ext) {
		base += ext
	}
	return base
}

func normalizeContentType(ct string) string {
	if ct == "" {
		return ""
	}
	if parsed, _, err := mime.ParseMediaType(ct); err == nil {
		ct = parsed
	}
	ct = strings.ToLower(strings.TrimSpace(ct))
	if ct == "application/x-caj" || ct == "application/vnd.cnki.caj" {
		return "application/caj"
	}
	return ct
}

func decodeRFC2047(value string) string {
	if !strings.Contains(value, "=?") {
		return value
	}
	var out strings.Builder
	rest := value
	for {
		i := strings.Index(rest, "=?")
		if i < 0 {
			out.WriteString(rest)
			return out.String()
		}
		out.WriteString(rest[:i])
		chunk := rest[i+2:]
		end := strings.Index(chunk, "?=")
		if end < 0 {
			out.WriteString(rest[i:])
			return out.String()
		}
		parts := strings.SplitN(chunk[:end], "?", 3)
		if len(parts) != 3 || !isRFC2047Encoding(parts[1]) {
			out.WriteString(rest[i : i+2])
			rest = chunk
			continue
		}
		out.WriteString(decodeRFC2047Word(parts[1], parts[2]))
		rest = chunk[end+2:]
	}
}

func isRFC2047Encoding(enc string) bool {
	switch enc {
	case "Q", "q", "B", "b":
		return true
	}
	return false
}

func decodeRFC2047Word(encoding, text string) string {
	var raw []byte
	if strings.EqualFold(encoding, "B") {
		decoded, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			return text
		}
		raw = decoded
	} else {
		text = strings.ReplaceAll(text, "_", " ")
		for i := 0; i < len(text); i++ {
			if text[i] == '=' && i+2 < len(text) {
				if b, err := strconv.ParseUint(text[i+1:i+3], 16, 8); err == nil {
					raw = append(raw, byte(b))
					i += 2
					continue
				}
			}
			raw = append(raw, text[i])
		}
	}
	if !utf8.Valid(raw) {
		return text
	}
	return string(raw)
}
