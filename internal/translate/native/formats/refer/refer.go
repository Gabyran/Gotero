package refer

import (
	"context"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	translatorID = "881f60f2-0802-411a-9228-ce5f47b64c7d"
	label        = "Refer/BibIX"
	target       = "txt"
	priority     = 100
)

func init() {
	native.Register(native.Format{
		ID:             translatorID,
		Label:          label,
		Target:         target,
		Priority:       priority,
		DisplayOptions: map[string]any{"exportCharset": "UTF-8"},
		Detect:         detect,
		Import:         importAll,
		Export:         exportAll,
	})
}

var fieldMap = map[string]string{
	"T": "title",
	"S": "series",
	"V": "volume",
	"N": "issue",
	"C": "place",
	"I": "publisher",
	"R": "type",
	"P": "pages",
	"W": "archiveLocation",
	"*": "rights",
	"@": "ISBN",
	"L": "callNumber",
	"M": "accessionNumber",
	"U": "url",
	"7": "edition",
	"X": "abstractNote",
	"G": "language",
}

var inputFieldMap = map[string]string{
	"J": "publicationTitle",
	"B": "publicationTitle",
	"9": "type",
}

var typeMap = map[string]string{
	"book":                "Book",
	"bookSection":         "Book Section",
	"journalArticle":      "Journal Article",
	"magazineArticle":     "Magazine Article",
	"newspaperArticle":    "Newspaper Article",
	"thesis":              "Thesis",
	"letter":              "Personal Communication",
	"manuscript":          "Unpublished Work",
	"interview":           "Personal Communication",
	"film":                "Film or Broadcast",
	"artwork":             "Artwork",
	"webpage":             "Web Page",
	"report":              "Report",
	"bill":                "Bill",
	"case":                "Case",
	"hearing":             "Hearing",
	"patent":              "Patent",
	"statute":             "Statute",
	"email":               "Personal Communication",
	"map":                 "Map",
	"blogPost":            "Web Page",
	"instantMessage":      "Personal Communication",
	"forumPost":           "Web Page",
	"audioRecording":      "Audiovisual Material",
	"presentation":        "Report",
	"videoRecording":      "Audiovisual Material",
	"tvBroadcast":         "Film or Broadcast",
	"radioBroadcast":      "Film or Broadcast",
	"podcast":             "Audiovisual Material",
	"computerProgram":     "Computer Program",
	"conferencePaper":     "Conference Paper",
	"document":            "Generic",
	"encyclopediaArticle": "Encyclopedia",
	"dictionaryEntry":     "Dictionary",
}

var inputTypeMap = map[string]string{
	"Ancient Text":             "book",
	"Audio":                    "audioRecording",
	"Audiovisual Material":     "videoRecording",
	"Generic":                  "book",
	"Chart or Table":           "artwork",
	"Classical Work":           "book",
	"Conference Proceedings":   "conferencePaper",
	"Conference Paper":         "conferencePaper",
	"Edited Book":              "book",
	"Electronic Article":       "journalArticle",
	"Electronic Book":          "book",
	"Equation":                 "artwork",
	"Figure":                   "artwork",
	"Government Document":      "document",
	"Grant":                    "document",
	"Legal Rule or Regulation": "statute",
	"Online Database":          "webpage",
	"Online Multimedia":        "webpage",
	"Electronic Source":        "webpage",
}

func detect(text string) bool {
	matched := 0
	for _, line := range splitLines(text) {
		line = strings.TrimLeftFunc(line, isJSSpace)
		if line == "" {
			continue
		}
		if matchesReferLine(line) {
			matched++
			if matched == 2 {
				return true
			}
			continue
		}
		return false
	}
	return false
}

func matchesReferLine(line string) bool {
	runes := []rune(line)
	if len(runes) < 4 {
		return false
	}
	if runes[0] != '%' {
		return false
	}
	r := runes[1]
	if !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '*' && r != '$' {
		return false
	}
	return runes[2] == ' ' && len(runes) > 3
}

func splitLines(text string) []string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

type importItem struct {
	Type     string
	Fields   map[string]string
	Creators []any
	Tags     []string
	Notes    []any
}

func newItem() *importItem {
	return &importItem{Type: inputTypeMap["Generic"], Fields: map[string]string{}}
}

func (it *importItem) get(field string) string { return it.Fields[field] }

func (it *importItem) set(field, value string) {
	if value == "" {
		delete(it.Fields, field)
		return
	}
	it.Fields[field] = value
}

func processTag(item *importItem, tag, value string) {
	value = trimJS(value)
	if field, ok := fieldMap[tag]; ok {
		if item.get(field) != "" {
			item.set(field, item.get(field)+", "+value)
		} else {
			item.set(field, value)
		}
		return
	}
	if field, ok := inputFieldMap[tag]; ok {
		item.set(field, value)
		return
	}
	switch tag {
	case "0":
		if t, ok := inputTypeMap[value]; ok {
			item.Type = t
		} else {
			for name, label := range typeMap {
				if value == label {
					item.Type = name
					break
				}
			}
		}
	case "A", "E", "Y":
		creatorType := "author"
		if tag == "E" {
			creatorType = "editor"
		} else if tag == "Y" {
			creatorType = "translator"
		}
		item.Creators = append(item.Creators, cleanAuthor(value, creatorType, strings.Contains(value, ",")))
	case "Q":
		item.Creators = append(item.Creators, map[string]any{"creatorType": "author", "lastName": value, "fieldMode": 1})
	case "H", "O":
		if cur := item.get("extra"); cur != "" {
			item.set("extra", cur+"\n"+value)
		} else {
			item.set("extra", value)
		}
	case "Z":
		item.Notes = append(item.Notes, map[string]any{"note": value})
	case "D":
		if cur := item.get("date"); cur != "" {
			if !strings.Contains(cur, value) {
				item.set("date", cur+" "+value)
			}
		} else {
			item.set("date", value)
		}
	case "8":
		if cur := item.get("date"); cur != "" {
			if !strings.Contains(value, cur) {
				item.set("date", cur+" "+value)
			}
		} else {
			item.set("date", value)
		}
	case "K":
		item.Tags = append(item.Tags, strings.Split(value, "\n")...)
	}
}

func (it *importItem) apiMap() map[string]any {
	fields := map[string]string{}
	for k, v := range it.Fields {
		v = strings.TrimSpace(v)
		if v != "" {
			fields[k] = v
		}
	}
	m := map[string]any{"itemType": it.Type}
	for k, v := range fields {
		m[k] = v
	}
	creators := []any{}
	creators = append(creators, it.Creators...)
	m["creators"] = creators
	tags := []any{}
	for _, tag := range it.Tags {
		tags = append(tags, tag)
	}
	m["tags"] = tags
	if len(it.Notes) > 0 {
		m["notes"] = it.Notes
	}
	return m
}

func importAll(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	lines := splitLines(in.Text)
	items := []translate.Item{}
	idx := 0
	first := ""
	found := false
	for idx < len(lines) {
		line := strings.TrimLeftFunc(lines[idx], isJSSpace)
		idx++
		if strings.HasPrefix(line, "%") {
			first = line
			found = true
			break
		}
	}
	if !found {
		return &native.ImportOutput{Items: items}, nil
	}
	runes := []rune(first)
	tag := ""
	if len(runes) > 1 {
		tag = string(runes[1])
	}
	data := substrRunes(runes, 3)
	item := newItem()

	flush := func() {
		if tag != "" {
			processTag(item, tag, data)
			tag = ""
			data = ""
			items = append(items, native.APIJSON(item.apiMap())...)
			item = newItem()
		}
	}

	for ; idx < len(lines); idx++ {
		line := strings.TrimLeftFunc(lines[idx], isJSSpace)
		if line == "" {
			flush()
			continue
		}
		runes := []rune(line)
		if runes[0] == '%' && len(runes) > 2 && runes[2] == ' ' {
			if tag != "" {
				processTag(item, tag, data)
			}
			tag = string(runes[1])
			data = substrRunes(runes, 3)
			continue
		}
		if tag != "" {
			data += "\n" + line
		}
	}
	if tag != "" {
		processTag(item, tag, data)
		items = append(items, native.APIJSON(item.apiMap())...)
	}
	return &native.ImportOutput{Items: items}, nil
}

func substrRunes(runes []rune, start int) string {
	if start >= len(runes) {
		return ""
	}
	return string(runes[start:])
}

func exportAll(ctx context.Context, in native.ExportInput) (string, error) {
	var b strings.Builder
	for _, raw := range in.Items {
		item := legacyItem(raw)
		itemType, _ := item["itemType"].(string)
		if itemType == "note" || itemType == "attachment" {
			continue
		}
		typ := typeMap[itemType]
		if typ == "" {
			typ = "Generic"
		}
		addTag(&b, "0", typ)

		for _, tag := range exportFieldOrder {
			if value := toString(item[fieldMap[tag]]); value != "" {
				addTag(&b, tag, value)
			}
		}

		if pub := toString(item["publicationTitle"]); pub != "" {
			if itemType == "journalArticle" {
				addTag(&b, "J", pub)
			} else {
				addTag(&b, "B", pub)
			}
		}

		for _, creator := range creatorsOf(item) {
			referTag := "A"
			switch toString(creator["creatorType"]) {
			case "editor":
				referTag = "E"
			case "translator":
				referTag = "?"
			}
			name := toString(creator["lastName"])
			if first := toString(creator["firstName"]); first != "" {
				name += ", " + first
			}
			addTag(&b, referTag, name)
		}

		addTag(&b, "D", toString(item["date"]))

		if tags, ok := item["tags"].([]any); ok && len(tags) > 0 {
			var keywordTag strings.Builder
			for _, t := range tags {
				keywordTag.WriteString("\r\n")
				switch v := t.(type) {
				case map[string]any:
					keywordTag.WriteString(toString(v["tag"]))
				case string:
					keywordTag.WriteString(v)
				}
			}
			s := keywordTag.String()
			if len(s) >= 2 {
				s = s[2:]
			}
			addTag(&b, "K", s)
		}

		b.WriteString("\r\n")
	}
	return b.String(), nil
}

var exportFieldOrder = []string{"7", "T", "S", "V", "N", "C", "I", "R", "P", "W", "*", "@", "L", "M", "U", "X", "G"}

func addTag(b *strings.Builder, tag, value string) {
	if value == "" {
		return
	}
	b.WriteString("%" + tag + " " + value + "\r\n")
}

func toString(v any) string {
	s, _ := v.(string)
	return s
}

func creatorsOf(item map[string]any) []map[string]any {
	var out []map[string]any
	if list, ok := item["creators"].([]any); ok {
		for _, c := range list {
			if m, ok := c.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}
