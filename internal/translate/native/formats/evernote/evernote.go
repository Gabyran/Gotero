package evernote

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf16"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	id       = "18dd188a-9afc-4cd6-8775-1980c3ce0fbf"
	label    = "Simple Evernote Export"
	target   = "enex"
	priority = 50

	zoteroVersion = "5.0.78"
)

var (
	classAttributeRe = regexp.MustCompile(`(<[^>]*) class="[^"]+"([^>]*>)`)
	idAttributeRe    = regexp.MustCompile(`(<[^>]*) id="[^"]+"([^>]*>)`)
	documentTagsRe   = regexp.MustCompile(`</?(html|head|body)[^>]*>`)
	dateCharactersRe = regexp.MustCompile(`[-:]`)
	tagSeparatorRe   = regexp.MustCompile(`\s*,\s*`)
)

func init() {
	native.Register(native.Format{
		ID:             id,
		Label:          label,
		Target:         target,
		Priority:       priority,
		DisplayOptions: map[string]any{"exportNotes": true},
		Export:         exportData,
	})
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	exportNotes := true
	if value, ok := in.Options["exportNotes"].(bool); ok {
		exportNotes = value
	}
	var out strings.Builder
	out.WriteString("<?xml version='1.0' encoding='UTF-8'?>\n")
	out.WriteString("<!DOCTYPE en-export SYSTEM 'http://xml.evernote.com/pub/evernote-export.dtd'>\n")
	out.WriteString("<en-export application='Zotero' version='" + zoteroVersion + "'>\n")
	for _, item := range in.Items {
		out.WriteString(noteString(item, exportNotes))
	}
	out.WriteString("</en-export>\n")
	return out.String(), nil
}

func noteString(item translate.Item, exportNotes bool) string {
	var out strings.Builder
	out.WriteString("<note>\n")
	title := titleValue(item)
	if title == "" {
		title = "[Untitled]"
	}
	title = strings.ReplaceAll(title, "<", "&lt;")
	title = strings.ReplaceAll(title, ">", "&gt;")
	if jsLength(title) > 252 {
		title = jsTruncate(title, 252) + "..."
	}
	out.WriteString("    <title>" + title + "</title>\n")
	out.WriteString("    <content>\n")
	out.WriteString("        <![CDATA[<?xml version='1.0' encoding='UTF-8'?><!DOCTYPE en-note SYSTEM 'http://xml.evernote.com/pub/enml2.dtd'>\n")
	out.WriteString("        <en-note>\n")

	if exportNotes {
		if notes, ok := item["notes"].([]any); ok {
			for _, raw := range notes {
				note, _ := raw.(map[string]any)
				content := textValue(note["note"])
				content = classAttributeRe.ReplaceAllString(content, "$1$2")
				content = idAttributeRe.ReplaceAllString(content, "$1$2")
				content = documentTagsRe.ReplaceAllString(content, "")
				out.WriteString("            <div>" + content + "<br/></div>\n")
			}
		}
	}

	out.WriteString("        </en-note>]]>\n")
	out.WriteString("    </content>\n")
	out.WriteString("    <created>" + evernoteDate(item["dateAdded"]) + "</created>\n")
	out.WriteString("    <updated>" + evernoteDate(item["dateModified"]) + "</updated>\n")

	if tags, ok := item["tags"].([]any); ok {
		for _, raw := range tags {
			tag, _ := raw.(map[string]any)
			name := textValue(tag["tag"])
			name = tagSeparatorRe.ReplaceAllString(name, " / ")
			name = strings.ReplaceAll(name, "<", "&lt;")
			name = strings.ReplaceAll(name, ">", "&gt;")
			if jsLength(name) > 95 {
				name = jsTruncate(name, 95) + "..."
			}
			out.WriteString("    <tag>" + name + "</tag>\n")
		}
	}

	out.WriteString("    <note-attributes>\n")
	out.WriteString("        <source>web.clip</source>\n")
	url := "undefined"
	if value, ok := item["url"].(string); ok {
		url = value
	}
	out.WriteString("        <source-url>" + url + "</source-url>\n")
	out.WriteString("    </note-attributes>\n")
	out.WriteString("</note>\n")

	return strings.ReplaceAll(out.String(), "&", "&amp;")
}

func titleValue(item translate.Item) string {
	if title := textValue(item["title"]); title != "" {
		return title
	}
	itemType, _ := item["itemType"].(string)
	table := native.Schema()
	for _, candidate := range table.Fields(itemType) {
		if candidate == "title" || table.BaseField(itemType, candidate) != "title" {
			continue
		}
		if value := textValue(item[candidate]); value != "" {
			return value
		}
	}
	return ""
}

func jsLength(value string) int {
	return len(utf16.Encode([]rune(value)))
}

func jsTruncate(value string, length int) string {
	units := utf16.Encode([]rune(value))
	if len(units) <= length {
		return value
	}
	return string(utf16.Decode(units[:length]))
}

func evernoteDate(value any) string {
	text := textValue(value)
	text = dateCharactersRe.ReplaceAllString(text, "")
	text = strings.Replace(text, " ", "T", 1)
	return text + "Z"
}

func textValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}
