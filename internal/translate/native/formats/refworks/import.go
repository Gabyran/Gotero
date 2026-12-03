package refworks

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

type importItem struct {
	Type        string
	Fields      map[string]string
	Creators    []any
	Tags        []string
	Notes       []any
	Attachments []any
	Unknown     []string
	Unsupported []string

	backupPublicationTitle string
	backupNumPages         string
	backupEndPage          string
	backupDateField        string
	backupDateValue        string
	hasBackupDate          bool
}

func newImportItem(itemType string) *importItem {
	return &importItem{Type: itemType, Fields: map[string]string{}}
}

func (it *importItem) get(field string) string { return it.Fields[field] }

func (it *importItem) set(field, value string) {
	if value == "" {
		delete(it.Fields, field)
		return
	}
	it.Fields[field] = value
}

var (
	rwTagsSplitRe  = regexp.MustCompile(`\s*(?:[\r\n]+\s*)+|\s*(?:;\s*)+`)
	rwCreatorRe    = regexp.MustCompile(`\s*,\s*`)
	rwHTMLTagRe    = regexp.MustCompile(`<[^>]+>`)
	rwDomainRe     = regexp.MustCompile(`(?i)^https?://([^/]+)`)
	rwCommaSpaceRe = regexp.MustCompile(`\s*(?:,\s*)+`)
	rwFourDigitsRe = regexp.MustCompile(`\d{4}`)
)

type rwEntry struct {
	raw   string
	tag   string
	value string
}

type rwReader struct {
	lines  []string
	at     int
	buffer string
	hasBuf bool
}

func (r *rwReader) next() *rwEntry {
	var entry *rwEntry
	lastLineLength := 0
	if r.hasBuf {
		m := rwFormatRe.FindStringSubmatch(r.buffer)
		if m != nil {
			entry = &rwEntry{raw: m[0], tag: m[1], value: m[2]}
			lastLineLength = len(m[2])
		}
		r.hasBuf = false
	}

	for r.at < len(r.lines) {
		nextLine := r.lines[r.at]
		r.at++
		m := rwFormatRe.FindStringSubmatch(nextLine)
		if m != nil && entry != nil {
			r.buffer = m[0]
			r.hasBuf = true
			return entry
		}
		if m != nil {
			entry = &rwEntry{raw: m[0], tag: m[1], value: m[2]}
			lastLineLength = len(m[2])
			continue
		}
		if entry == nil {
			continue
		}
		if entry.tag == "AB" || entry.tag == "NO" {
			if lastLineLength < 60 {
				nextLine = "\r\n" + nextLine
			}
		}
		if entry.tag == "K1" {
			nextLine = "\r\n" + nextLine
		}
		if !strings.HasSuffix(entry.value, " ") {
			nextLine = " " + nextLine
		}
		entry.raw += nextLine
		entry.value += nextLine
	}
	return entry
}

func processTag(item *importItem, e *rwEntry) {
	tag := e.tag
	value := trimJS(e.value)
	rawLine := e.raw

	zField := importFields.first(item.Type, tag)
	if zField == "" {
		zField = "unknown"
	}
	if value == "" {
		return
	}
	parts := strings.Split(zField, "/")

	if tag != "NO" && tag != "AB" {
		value = unescapeHTML(value)
	}

	var v any = value
	processFields := true
	switch tag {
	case "NO":
		if item.get("title") == value {
			v = nil
		} else if !rwHTMLTagRe.MatchString(value) {
			note := strings.ReplaceAll(value, "\n\n", "</p><p>")
			note = strings.ReplaceAll(note, "\n", "<br/>")
			note = strings.ReplaceAll(note, "\t", "&nbsp;&nbsp;&nbsp;&nbsp;")
			note = strings.ReplaceAll(note, "  ", "&nbsp;&nbsp;")
			v = "<p>" + note + "</p>"
		}
	case "OP":
		if pages := item.get("pages"); pages != "" {
			if !strings.Contains(pages, "-") {
				item.set("pages", pages+"-"+value)
			} else {
				item.backupNumPages = value
			}
			v = nil
		} else {
			item.backupEndPage = value
			v = nil
		}
	case "YR":
		item.backupDateField = parts[0]
		item.backupDateValue = dateRWtoZotero(value)
		item.hasBackupDate = true
		v = nil
		processFields = false
	}

	if processFields {
		switch parts[0] {
		case "backupPublicationTitle":
			item.backupPublicationTitle = value
			v = nil
		case "creators":
			fields := rwCreatorRe.Split(value, -1)
			creator := map[string]any{"lastName": fields[0]}
			if len(fields) > 1 {
				creator["firstName"] = fields[1]
			}
			if len(parts) > 1 {
				creator["creatorType"] = parts[1]
			}
			v = creator
		case "date", "accessDate", "filingDate", "issueDate", "dateEnacted", "dateDecided":
			v = dateRWtoZotero(value)
		case "tags":
			list := rwTagsSplitRe.Split(value, -1)
			if len(list) > 0 && list[0] == "" {
				list = list[1:]
			}
			if len(list) > 0 && list[len(list)-1] == "" {
				list = list[:len(list)-1]
			}
			if len(list) == 0 {
				v = nil
			} else {
				v = list
			}
		case "notes":
			note, _ := v.(string)
			if len(parts) > 1 && parts[1] != "" {
				note = parts[1] + ": " + note
			}
			v = map[string]any{"note": note}
		case "attachments":
			title := "Link"
			if m := rwDomainRe.FindStringSubmatch(value); m != nil {
				title = m[1] + " Link"
			}
			v = map[string]any{"path": value, "title": title, "mimeType": "text/html"}
		case "unsupported":
			if len(parts) > 1 && parts[1] != "" {
				text, _ := v.(string)
				v = parts[1] + ": " + text
			}
		}
	}

	applyValue(item, parts[0], v, rawLine)
}

func applyValue(item *importItem, zField string, v any, rawLine string) {
	if v == nil {
		return
	}
	if zField == "" || zField == "unknown" {
		item.Unknown = append(item.Unknown, rawLine)
		return
	}
	if zField == "unsupported" {
		item.Unsupported = append(item.Unsupported, toString(v))
		return
	}
	if zField != "creators" && zField != "tags" && zField != "notes" && zField != "attachments" {
		if !native.Schema().ValidField(item.Type, zField) {
			item.Unknown = append(item.Unknown, rawLine)
			return
		}
	}
	switch zField {
	case "notes":
		switch list := v.(type) {
		case []any:
			item.Notes = append(item.Notes, list...)
		default:
			item.Notes = append(item.Notes, v)
		}
	case "attachments":
		item.Attachments = append(item.Attachments, v)
	case "creators":
		item.Creators = append(item.Creators, v)
	case "tags":
		switch list := v.(type) {
		case []string:
			item.Tags = append(item.Tags, list...)
		case string:
			item.Tags = append(item.Tags, list)
		}
	case "extra":
		text, _ := v.(string)
		if cur := item.get("extra"); cur != "" {
			item.set("extra", cur+"; "+text)
		} else {
			item.set("extra", text)
		}
	default:
		text, ok := v.(string)
		if !ok {
			return
		}
		if cur := item.get(zField); cur != "" {
			if cur != text {
				item.Notes = append(item.Notes, map[string]any{"note": rawLine})
			}
		} else {
			item.set(zField, text)
		}
	}
}

func toString(v any) string {
	s, _ := v.(string)
	return s
}

var novelSuffixRe = regexp.MustCompile(`(?i)\s*:\s*a novel\s*$`)

var monthNames = []string{
	"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December",
}

func splitRWDate(s string) []string {
	var parts []string
	start := 0
	i := 0
	for i < len(s) {
		if s[i] != '/' {
			i++
			continue
		}
		segEnd := i
		for segEnd > start && isASCIISpace(s[segEnd-1]) {
			segEnd--
		}
		k := i + 1
		for k < len(s) && isASCIISpace(s[k]) {
			k++
		}
		z := k
		for z < len(s) && s[z] == '0' {
			z++
		}
		if z > k && z < len(s) && s[z] >= '0' && s[z] <= '9' {
			k = z
		}
		parts = append(parts, s[start:segEnd])
		start = k
		i = k
	}
	parts = append(parts, s[start:])
	return parts
}

func isASCIISpace(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\v', '\f', '\r':
		return true
	}
	return false
}

func dateRWtoZotero(value string) string {
	parts := splitRWDate(value)
	if len(parts) == 1 {
		return value
	}
	trimmed := make([]string, 3)
	for i := 0; i < 3 && i < len(parts); i++ {
		trimmed[i] = parts[i]
	}
	i := 0
	for ; i < 3; i++ {
		if trimmed[i] == "" {
			break
		}
		if n, ok := jsParseInt(trimmed[i]); !ok || n == 0 {
			break
		}
	}
	year := ""
	month := -1
	day := ""
	if i > 0 {
		year = trimmed[0]
	}
	if i > 1 {
		if n, ok := jsParseInt(trimmed[1]); ok {
			month = n - 1
		}
	}
	if i > 2 {
		day = trimmed[2]
	}
	part := ""
	if len(parts) > 3 {
		part = parts[3]
	}
	return formatDate(year, month, day, part)
}

func jsParseInt(s string) (int, bool) {
	i := 0
	for i < len(s) && isASCIISpace(s[i]) {
		i++
	}
	start := i
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == digits {
		return 0, false
	}
	n, err := strconv.Atoi(s[start:i])
	if err != nil {
		return 0, false
	}
	return n, true
}

func formatDate(year string, month int, day, part string) string {
	var b strings.Builder
	if part != "" {
		b.WriteString(part + " ")
	}
	if month >= 0 && month < len(monthNames) {
		b.WriteString(monthNames[month])
		if day != "" && day != "0" {
			b.WriteString(" " + day + ", ")
		} else {
			b.WriteString(" ")
		}
	}
	if year != "" {
		b.WriteString(year)
	}
	return b.String()
}

func completeItem(item *importItem) {
	if item.backupPublicationTitle != "" {
		if item.get("publicationTitle") == "" {
			item.set("publicationTitle", item.backupPublicationTitle)
		}
		item.backupPublicationTitle = ""
	}
	if item.backupNumPages != "" {
		if item.get("numPages") == "" {
			item.set("numPages", item.backupNumPages)
		}
		item.backupNumPages = ""
	}
	if item.backupEndPage != "" {
		if item.get("pages") == "" {
			item.set("pages", item.backupEndPage)
		} else if !strings.Contains(item.get("pages"), "-") {
			item.set("pages", item.get("pages")+"-"+item.backupEndPage)
		} else if item.get("numPages") == "" {
			item.set("numPages", item.backupEndPage)
		}
		item.backupEndPage = ""
	}
	if item.hasBackupDate {
		if item.get(item.backupDateField) == "" {
			item.set(item.backupDateField, item.backupDateValue)
		} else if !rwFourDigitsRe.MatchString(item.get(item.backupDateField)) {
			item.set(item.backupDateField, item.get(item.backupDateField)+" "+item.backupDateValue)
		}
		item.hasBackupDate = false
	}
	if doi := item.get("DOI"); doi != "" {
		item.set("DOI", cleanDOI(doi))
	}
	if item.get("journalAbbreviation") != "" && item.get("publicationTitle") == "" {
		item.set("publicationTitle", item.get("journalAbbreviation"))
	}
	if item.get("shortTitle") != "" && item.get("title") == "" {
		item.set("title", item.get("shortTitle"))
	}
	if len(item.Tags) == 1 {
		list := rwCommaSpaceRe.Split(item.Tags[0], -1)
		if len(list) > 0 && list[0] == "" {
			list = list[1:]
		}
		if len(list) > 0 && list[len(list)-1] == "" {
			list = list[:len(list)-1]
		}
		item.Tags = list
	}

	var note strings.Builder
	for _, s := range item.Unsupported {
		note.WriteString(s + "<br/>")
	}
	for _, s := range item.Unknown {
		note.WriteString(s + "<br/>")
	}
	if note.Len() > 0 {
		text := "The following values have no corresponding Zotero field:<br/>" + note.String()
		item.Notes = append(item.Notes, map[string]any{"note": trimJS(text)})
	}
	item.Unsupported = nil
	item.Unknown = nil
}

func (it *importItem) apiMap() map[string]any {
	fields := map[string]string{}
	for k, v := range it.Fields {
		v = strings.TrimSpace(v)
		if v != "" {
			fields[k] = v
		}
	}
	if title := fields["title"]; title != "" {
		if it.Type == "book" || it.Type == "bookSection" {
			title = novelSuffixRe.ReplaceAllString(title, "")
		}
		title = trimJS(title)
		fields["title"] = title
		if title == fields["shortTitle"] {
			delete(fields, "shortTitle")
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
	items := []translate.Item{}
	reader := &rwReader{lines: splitLines(in.Text)}
	entry := reader.next()
	for entry != nil && entry.tag != "RT" {
		entry = reader.next()
	}
	var item *importItem
	for entry != nil {
		switch entry.tag {
		case "RT":
			if item != nil {
				completeItem(item)
				items = append(items, native.APIJSON(item.apiMap())...)
			}
			itemType := rwImportTypeMap[trimJS(entry.value)]
			if itemType == "" {
				itemType = "journalArticle"
			}
			item = newImportItem(itemType)
		default:
			if item != nil {
				processTag(item, entry)
			}
		}
		entry = reader.next()
	}
	if item != nil {
		completeItem(item)
		items = append(items, native.APIJSON(item.apiMap())...)
	}
	return &native.ImportOutput{Items: items}, nil
}
