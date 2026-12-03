package mdexport

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gotero/internal/reader"
)

type Meta struct {
	Title      string
	Creators   []string
	Year       string
	DOI        string
	URL        string
	ItemKey    string
	Tags       []string
	FileStem   string
	ColorNames map[string]string
}

type ImageSource func(annotationKey string) ([]byte, error)

const (
	typHighlight = "highlight"
	typUnderline = "underline"
	typNote      = "note"
	typImage     = "image"
)

func Render(meta Meta, anns []reader.Annotation) string {
	var b strings.Builder
	b.WriteString("---\n")
	writeField(&b, "title", meta.Title)
	if creators := nonEmpty(meta.Creators); len(creators) > 0 {
		b.WriteString("authors:\n")
		for _, c := range creators {
			b.WriteString("  - ")
			b.WriteString(yamlScalar(c))
			b.WriteString("\n")
		}
	}
	writeField(&b, "year", meta.Year)
	writeField(&b, "doi", meta.DOI)
	writeField(&b, "url", meta.URL)
	if tags := nonEmpty(meta.Tags); len(tags) > 0 {
		b.WriteString("tags:\n")
		for _, t := range tags {
			b.WriteString("  - ")
			b.WriteString(yamlScalar(t))
			b.WriteString("\n")
		}
	}
	writeField(&b, "zotero-key", meta.ItemKey)
	b.WriteString("---\n")
	b.WriteString("# ")
	b.WriteString(meta.Title)

	list := make([]reader.Annotation, len(anns))
	copy(list, anns)
	sort.SliceStable(list, func(i, j int) bool {
		si, sj := list[i].Data.AnnotationSortIndex, list[j].Data.AnnotationSortIndex
		if si != sj {
			return si < sj
		}
		return keyOf(list[i]) < keyOf(list[j])
	})

	var blocks []string
	prevPage := ""
	for _, a := range list {
		body := annotationBody(a, meta.ColorNames)
		if body == "" {
			continue
		}
		page := a.Data.AnnotationPageLabel
		if page != "" && page != prevPage {
			blocks = append(blocks, "## 第 "+page+" 页")
		}
		if page != "" {
			prevPage = page
		}
		blocks = append(blocks, body)
		if tags := annotationTags(a); tags != "" {
			blocks = append(blocks, tags)
		}
	}
	if len(blocks) > 0 {
		b.WriteString("\n\n")
		b.WriteString(strings.Join(blocks, "\n\n"))
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func Export(dir string, meta Meta, anns []reader.Annotation, img ImageSource) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	writeImages(dir, anns, img)
	mdPath := filepath.Join(dir, fileName(meta)+".md")
	if err := os.WriteFile(mdPath, []byte(Render(meta, anns)), 0o644); err != nil {
		return "", err
	}
	return mdPath, nil
}

func writeImages(dir string, anns []reader.Annotation, img ImageSource) {
	hasImage := false
	for _, a := range anns {
		if a.Data.AnnotationType == typImage {
			hasImage = true
			break
		}
	}
	if !hasImage {
		return
	}
	imgDir := filepath.Join(dir, "images")
	if err := os.MkdirAll(imgDir, 0o755); err != nil {
		return
	}
	if img == nil {
		return
	}
	for _, a := range anns {
		if a.Data.AnnotationType != typImage {
			continue
		}
		key := keyOf(a)
		if key == "" {
			continue
		}
		data, err := img(key)
		if err != nil {
			continue
		}
		_ = os.WriteFile(filepath.Join(imgDir, key+".png"), data, 0o644)
	}
}

func annotationBody(a reader.Annotation, colorNames map[string]string) string {
	d := a.Data
	switch d.AnnotationType {
	case typHighlight, typUnderline:
		body := ""
		if d.AnnotationText != "" {
			emoji := ""
			if d.AnnotationType == typHighlight {
				emoji = colorLabel(d.AnnotationColor, colorNames)
			}
			body = quoteBlock(d.AnnotationText, emoji)
		}
		if d.AnnotationComment != "" {
			if body != "" {
				body += "\n\n"
			}
			body += d.AnnotationComment
		}
		return body
	case typNote:
		return d.AnnotationComment
	case typImage:
		body := "![](images/" + keyOf(a) + ".png)"
		if d.AnnotationComment != "" {
			body += "\n\n" + d.AnnotationComment
		}
		return body
	}
	return ""
}

func quoteBlock(text, emoji string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var b strings.Builder
	for i, line := range lines {
		if i > 0 {
			b.WriteString("\n")
			b.WriteString("> ")
		} else if emoji != "" {
			b.WriteString("> ")
			b.WriteString(emoji)
			b.WriteString(" ")
		} else {
			b.WriteString("> ")
		}
		b.WriteString(line)
	}
	return b.String()
}

func colorLabel(color string, names map[string]string) string {
	emoji := colorEmoji(color)
	name := strings.TrimSpace(names[strings.ToLower(strings.TrimSpace(color))])
	switch {
	case name != "" && emoji != "":
		return emoji + "「" + name + "」"
	case name != "":
		return "「" + name + "」"
	}
	return emoji
}

func colorEmoji(color string) string {
	switch strings.ToLower(strings.TrimSpace(color)) {
	case "#ffd400":
		return "🟡"
	case "#ff6666":
		return "🔴"
	case "#5fb236":
		return "🟢"
	case "#2ea8e5":
		return "🔵"
	case "#a28ae5":
		return "🟣"
	}
	return ""
}

func annotationTags(a reader.Annotation) string {
	var parts []string
	for _, t := range a.Data.Tags {
		name := strings.TrimSpace(t.Tag)
		if name == "" {
			continue
		}
		parts = append(parts, "#"+strings.ReplaceAll(name, " ", "_"))
	}
	return strings.Join(parts, " ")
}

func keyOf(a reader.Annotation) string {
	if a.Key != "" {
		return a.Key
	}
	return a.Data.Key
}

func nonEmpty(values []string) []string {
	var out []string
	for _, v := range values {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func writeField(b *strings.Builder, key, value string) {
	if value == "" {
		return
	}
	b.WriteString(key)
	b.WriteString(": ")
	b.WriteString(yamlScalar(value))
	b.WriteString("\n")
}

func yamlScalar(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func fileName(meta Meta) string {
	if meta.FileStem != "" {
		return meta.FileStem
	}
	var b strings.Builder
	for _, r := range meta.Title {
		if r < 0x20 || r == 0x7f {
			continue
		}
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			continue
		}
		b.WriteRune(r)
	}
	name := strings.TrimSpace(b.String())
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = meta.ItemKey
	}
	if name == "" {
		name = "annotations"
	}
	return name
}

func FileName(meta Meta) string {
	return fileName(meta)
}
