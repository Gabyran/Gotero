//go:build mygo_v0_pending

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

const noteSchemaVersion = "9"

type noteAnnotation struct {
	Key       string
	Type      string
	Text      string
	Comment   string
	Color     string
	PageLabel string
	Position  string
}

type noteCitation struct {
	AttachmentURI string
	ParentURI     string
	ItemData      map[string]any
}

type citationRef struct {
	URIs    []string `json:"uris"`
	Locator string   `json:"locator"`
}

type storedAnnotation struct {
	AttachmentURI string          `json:"attachmentURI"`
	AnnotationKey string          `json:"annotationKey,omitempty"`
	Color         string          `json:"color"`
	PageLabel     string          `json:"pageLabel"`
	Position      json.RawMessage `json:"position"`
	CitationItem  *citationRef    `json:"citationItem,omitempty"`
}

func jsonString(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "null"
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func uriComponent(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9':
			b.WriteByte(ch)
		case strings.IndexByte("-_.!~*'()", ch) >= 0:
			b.WriteByte(ch)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[ch>>4])
			b.WriteByte(hex[ch&15])
		}
	}
	return b.String()
}

func uriDecode(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", false
		}
		var v byte
		for _, ch := range []byte{s[i+1], s[i+2]} {
			v <<= 4
			switch {
			case ch >= '0' && ch <= '9':
				v |= ch - '0'
			case ch >= 'a' && ch <= 'f':
				v |= ch - 'a' + 10
			case ch >= 'A' && ch <= 'F':
				v |= ch - 'A' + 10
			default:
				return "", false
			}
		}
		b.WriteByte(v)
		i += 2
	}
	return b.String(), true
}

func noteText(s string) string {
	s = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", " ", "&nbsp;").Replace(s)
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	return strings.Join(lines, "<br>")
}

func cslJSON(data map[string]any) string {
	keys := make([]string, 0, len(data))
	for k := range data {
		if k != "id" && k != "type" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteByte('{')
	first := true
	write := func(k string, v any) {
		if !first {
			b.WriteByte(',')
		}
		first = false
		b.WriteString(jsonString(k))
		b.WriteByte(':')
		b.WriteString(jsonString(v))
	}
	for _, k := range []string{"id", "type"} {
		if v, ok := data[k]; ok {
			write(k, v)
		}
	}
	for _, k := range keys {
		write(k, data[k])
	}
	b.WriteByte('}')
	return b.String()
}

func citationItemJSON(c noteCitation) string {
	data := map[string]any{}
	for k, v := range c.ItemData {
		data[k] = v
	}
	data["id"] = c.ParentURI
	return `{"uris":` + jsonString([]string{c.ParentURI}) + `,"itemData":` + cslJSON(data) + `}`
}

var (
	romanesqueStart = regexp.MustCompile(`^[&a-zA-Z\x{0e01}-\x{0e5b}\x{00c0}-\x{017f}\x{0370}-\x{03ff}\x{0400}-\x{052f}\x{0590}-\x{05d4}\x{05d6}-\x{05ff}\x{1f00}-\x{1fff}\x{0600}-\x{06ff}\x{200c}\x{200d}\x{200e}\x{0218}\x{0219}\x{021a}\x{021b}\x{fb1d}-\x{fb4f}]`)
	romanesqueEnd   = regexp.MustCompile(`[.;:&a-zA-Z\x{0e01}-\x{0e5b}\x{00c0}-\x{017f}\x{0370}-\x{03ff}\x{0400}-\x{052f}\x{0590}-\x{05d4}\x{05d6}-\x{05ff}\x{1f00}-\x{1fff}\x{0600}-\x{06ff}\x{200c}\x{200d}\x{200e}\x{0218}\x{0219}\x{021a}\x{021b}\x{fb1d}-\x{fb4f}]$`)
	locatorRange    = regexp.MustCompile(`[\-–,]`)
)

func romanesque(s string) bool {
	return romanesqueStart.MatchString(s) || romanesqueEnd.MatchString(s)
}

func citationPreview(data map[string]any, locator string) string {
	var authors []string
	if list, ok := data["author"].([]any); ok {
		for _, it := range list {
			m, _ := it.(map[string]any)
			name, _ := m["family"].(string)
			if name == "" {
				name, _ = m["literal"].(string)
			}
			authors = append(authors, name)
		}
	}
	str := ""
	switch {
	case len(authors) == 1:
		str = authors[0]
	case len(authors) == 2:
		if romanesque(authors[0]) || romanesque(authors[1]) {
			str = authors[0] + " 和 " + authors[1]
		} else {
			str = authors[0] + "和" + authors[1]
		}
	case len(authors) > 2:
		str = authors[0] + " 等"
	}
	if title, _ := data["title"].(string); str == "" && title != "" {
		str = "“" + title + "”"
	}
	if issued, ok := data["issued"].(map[string]any); ok {
		if parts, ok := issued["date-parts"].([]any); ok && len(parts) > 0 {
			if first, ok := parts[0].([]any); ok && len(first) > 0 {
				year := fmt.Sprint(first[0])
				if year != "" && year != "0000" && year != "0" && year != "<nil>" {
					str += ", " + year
				}
			}
		}
	}
	if locator != "" {
		label := "p."
		if locatorRange.MatchString(locator) {
			label = "pp."
		}
		str += ", " + label + " " + locator
	}
	return str
}

var spaceRun = regexp.MustCompile(`\s\s+`)
var spaceBeforeP = regexp.MustCompile(`\s*(</p)`)

func annotationParagraph(a noteAnnotation, c *noteCitation) string {
	if a.Type == "ink" {
		return ""
	}
	if a.Text == "" && a.Comment == "" && a.Type != "image" {
		return ""
	}
	stored := storedAnnotation{AttachmentURI: "", AnnotationKey: a.Key, Color: a.Color, PageLabel: a.PageLabel, Position: json.RawMessage(compactJSON(a.Position))}
	citation := ""
	if c != nil {
		stored.AttachmentURI = c.AttachmentURI
		ref := &citationRef{URIs: []string{c.ParentURI}, Locator: a.PageLabel}
		stored.CitationItem = ref
		attr := `{"citationItems":[` + jsonString(ref) + `],"properties":{}}`
		preview := noteText(citationPreview(c.ItemData, a.PageLabel))
		citation = `<span class="citation" data-citation="` + uriComponent(attr) + `">(<span class="citation-item">` + preview + `</span>)</span>`
	}
	comment := noteText(strings.TrimSpace(a.Comment))
	var html string
	switch a.Type {
	case "highlight", "underline":
		text := noteText(strings.TrimSpace(a.Text))
		highlight := `<span class="` + a.Type + `" data-annotation="` + uriComponent(jsonString(stored)) + `">“` + text + `”</span>`
		html = "<p>" + highlight + " " + citation + " " + comment + "</p>"
	default:
		html = "<p>" + citation + " " + comment + "</p>"
	}
	html = spaceBeforeP.ReplaceAllString(html, "$1")
	html = spaceRun.ReplaceAllString(html, " ")
	return html
}

func compactJSON(s string) string {
	var buf bytes.Buffer
	if s == "" || json.Compact(&buf, []byte(s)) != nil {
		return `{"pageIndex":0,"rects":[]}`
	}
	return buf.String()
}

func newNoteHTML(paragraphs string, items []string) string {
	attr := ""
	if len(items) > 0 {
		attr = ` data-citation-items="` + uriComponent("["+strings.Join(items, ",")+"]") + `"`
	}
	return `<div` + attr + ` data-schema-version="` + noteSchemaVersion + `">` + paragraphs + `</div>`
}

var (
	divOpenTag       = regexp.MustCompile(`(?i)<div\b[^>]*>`)
	divAnyTag        = regexp.MustCompile(`(?i)<div\b[^>]*>|</div\s*>`)
	citationItemsAtt = regexp.MustCompile(`\sdata-citation-items="([^"]*)"`)
)

func appendNoteHTML(note, paragraphs, item, uri string) string {
	if strings.TrimSpace(note) == "" {
		var items []string
		if item != "" {
			items = []string{item}
		}
		return newNoteHTML(paragraphs, items)
	}
	open := []int(nil)
	for _, loc := range divOpenTag.FindAllStringIndex(note, -1) {
		if strings.Contains(note[loc[0]:loc[1]], "data-schema-version") {
			open = loc
			break
		}
	}
	if open == nil {
		var items []string
		if item != "" {
			items = []string{item}
		}
		return newNoteHTML(note+paragraphs, items)
	}
	depth := 0
	end := -1
	for _, loc := range divAnyTag.FindAllStringIndex(note[open[0]:], -1) {
		tag := note[open[0]+loc[0] : open[0]+loc[1]]
		if strings.HasPrefix(tag, "</") {
			depth--
			if depth == 0 {
				end = open[0] + loc[0]
				break
			}
		} else {
			depth++
		}
	}
	if end < 0 {
		end = len(note)
	}
	tag := note[open[0]:open[1]]
	newTag := tag
	if item != "" {
		newTag = withCitationItem(tag, item, uri)
	}
	return note[:open[0]] + newTag + note[open[1]:end] + paragraphs + note[end:]
}

func withCitationItem(tag, item, uri string) string {
	m := citationItemsAtt.FindStringSubmatchIndex(tag)
	if m == nil {
		i := strings.Index(strings.ToLower(tag), "<div") + len("<div")
		return tag[:i] + ` data-citation-items="` + uriComponent("["+item+"]") + `"` + tag[i:]
	}
	raw, ok := uriDecode(tag[m[2]:m[3]])
	var list []json.RawMessage
	if !ok || json.Unmarshal([]byte(raw), &list) != nil {
		list = nil
	}
	for _, it := range list {
		var probe struct {
			URIs []string `json:"uris"`
		}
		if json.Unmarshal(it, &probe) == nil {
			for _, u := range probe.URIs {
				if u == uri {
					return tag
				}
			}
		}
	}
	parts := make([]string, 0, len(list)+1)
	for _, it := range list {
		var buf bytes.Buffer
		if json.Compact(&buf, it) == nil {
			parts = append(parts, buf.String())
		}
	}
	parts = append(parts, item)
	return tag[:m[2]] + uriComponent("["+strings.Join(parts, ",")+"]") + tag[m[3]:]
}
