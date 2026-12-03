package notehtml

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate/native"
)

const (
	id       = "897a81c2-9f60-4bec-ae6b-85a5030b8be5"
	label    = "Note HTML"
	target   = "html"
	priority = 50
)

var (
	schemaVersionOpenRe = regexp.MustCompile(`(?is)^<div[^>]*data-schema-version="[^"]*"[^>]*>`)
	htmlTagRe           = regexp.MustCompile(`(?s)<[^>]*>`)
	dataCitationRe      = regexp.MustCompile(`\sdata-citation="[^"]*"`)
	dataAnnotationRe    = regexp.MustCompile(`\sdata-annotation="[^"]*"`)
	entityRe            = regexp.MustCompile(`&(#[0-9]+|#[xX][0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]*);`)
)

func init() {
	native.Register(native.Format{
		ID:             id,
		Label:          label,
		Target:         target,
		Priority:       priority,
		DisplayOptions: map[string]any{"includeAppLinks": false},
		Export:         exportData,
	})
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	var notes []string
	for _, item := range in.Items {
		itemType, _ := item["itemType"].(string)
		if itemType != "note" && itemType != "attachment" {
			continue
		}
		note, _ := item["note"].(string)
		note = unwrapSchemaVersion(note)
		note = dataCitationRe.ReplaceAllString(note, "")
		note = dataAnnotationRe.ReplaceAllString(note, "")
		if strings.TrimSpace(textContent(note)) == "" {
			continue
		}
		notes = append(notes, `<div class="zotero-note">`+note+`</div>`)
	}
	var out strings.Builder
	out.WriteString("<!DOCTYPE html><html><head><meta charset=\"utf-8\"></head><body>")
	out.WriteString(`<div class="zotero-notes">`)
	out.WriteString(strings.Join(notes, "<hr>"))
	out.WriteString("</div></body></html>")
	return out.String(), nil
}

func unwrapSchemaVersion(note string) string {
	trimmed := strings.TrimSpace(note)
	location := schemaVersionOpenRe.FindStringIndex(trimmed)
	if location == nil || !strings.HasSuffix(trimmed, "</div>") {
		return note
	}
	inner := trimmed[location[1] : len(trimmed)-len("</div>")]
	return inner
}

func textContent(note string) string {
	text := htmlTagRe.ReplaceAllString(note, "")
	return unescapeEntities(text)
}

func unescapeEntities(value string) string {
	return entityRe.ReplaceAllStringFunc(value, func(entity string) string {
		body := entity[1 : len(entity)-1]
		switch body {
		case "amp":
			return "&"
		case "lt":
			return "<"
		case "gt":
			return ">"
		case "quot":
			return "\""
		case "apos":
			return "'"
		case "nbsp":
			return "\u00a0"
		}
		return entity
	})
}
