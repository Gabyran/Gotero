package cite

import (
	"regexp"
	"strings"
	"unicode"
)

var extraLineRe = regexp.MustCompile(`(?m)^([A-Za-z \-]+)(:\s*.+)`)

var extraStandardFields = map[string]bool{
	"abstract": true, "accessed": true, "annote": true, "archive": true,
	"archive-place": true, "author": true, "authority": true, "call-number": true,
	"chapter-number": true, "citation-label": true, "citation-number": true,
	"collection-editor": true, "collection-number": true, "collection-title": true,
	"composer": true, "container": true, "container-author": true,
	"container-title": true, "container-title-short": true, "dimensions": true,
	"director": true, "edition": true, "editor": true, "editorial-director": true,
	"event": true, "event-date": true, "event-place": true,
	"first-reference-note-number": true, "genre": true, "illustrator": true,
	"interviewer": true, "issue": true, "issued": true, "jurisdiction": true,
	"keyword": true, "language": true, "locator": true, "medium": true,
	"note": true, "number": true, "number-of-pages": true, "number-of-volumes": true,
	"original-author": true, "original-date": true, "original-publisher": true,
	"original-publisher-place": true, "original-title": true, "page": true,
	"page-first": true, "publisher": true, "publisher-place": true, "recipient": true,
	"references": true, "reviewed-author": true, "reviewed-title": true, "scale": true,
	"section": true, "source": true, "status": true, "submitted": true, "title": true,
	"title-short": true, "translator": true, "type": true, "version": true,
	"volume": true, "year-suffix": true,
}

var extraUpperFields = map[string]bool{
	"doi": true, "isbn": true, "issn": true, "pmcid": true, "pmid": true, "url": true,
}

var zoteroFieldCamelRe = regexp.MustCompile(` ([A-Z])`)

func ExtraToCSL(extra string) string {
	return extraLineRe.ReplaceAllStringFunc(extra, func(line string) string {
		match := extraLineRe.FindStringSubmatch(line)
		if match == nil {
			return line
		}
		original := match[1]
		value := match[2]
		field := strings.ReplaceAll(strings.ToLower(original), " ", "-")
		switch {
		case extraStandardFields[field]:
		case extraUpperFields[field]:
			field = strings.ToUpper(field)
		case field == "archive-location":
			field = "archive_location"
		default:
			zoteroField := zoteroFieldCamelRe.ReplaceAllString(original, "$1")
			runes := []rune(zoteroField)
			if len(runes) > 1 && unicode.IsLower(runes[1]) {
				runes[0] = unicode.ToLower(runes[0])
			}
			zoteroField = string(runes)
			if cslField, ok := schemaFieldToCSL(zoteroField); ok {
				field = cslField
			} else {
				field = original
			}
		}
		return field + value
	})
}

func schemaFieldToCSL(field string) (string, bool) {
	loaded, err := getSchema()
	if err != nil {
		return "", false
	}
	cslField, ok := loaded.fieldToCSL[field]
	return cslField, ok
}
