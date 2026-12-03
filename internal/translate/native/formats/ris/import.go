package ris

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gotero/internal/cite"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	translatorID = "32d59d2d-b65a-4da4-b0a3-bdd3cfb979e7"
	label        = "RIS"
	target       = "ris"
	priority     = 100
)

func init() {
	native.Register(native.Format{
		ID:       translatorID,
		Label:    label,
		Target:   target,
		Priority: priority,
		DisplayOptions: map[string]any{
			"exportCharset":  "UTF-8",
			"exportNotes":    true,
			"exportFileData": false,
		},
		Detect: detect,
		Import: importAll,
		Export: exportAll,
	})
}

func detect(text string) bool {
	i := 0
	for _, line := range splitInputLines(text) {
		line = strings.TrimLeftFunc(line, isSpace)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "TY - ") || strings.HasPrefix(line, "TY  - ") {
			return true
		}
		if i > 3 {
			return false
		}
		i++
	}
	return false
}

func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r' || r == 0xA0
}

type importItem struct {
	Type        string
	Fields      map[string]string
	Creators    []any
	Tags        []string
	Notes       []any
	Attachments []any

	backupPublicationTitle string
	backupNumPages         string
	backupEndPage          string
	backupDateField        string
	backupDateValue        string
	hasBackupDate          bool
	backupAccessDateField  string
	backupAccessDateValue  string
	hasBackupAccessDate    bool
}

func newImportItem(itemType string) *importItem {
	return &importItem{Type: itemType, Fields: map[string]string{}}
}

func (it *importItem) get(field string) string {
	return it.Fields[field]
}

func (it *importItem) addAttachments(kind, value string) {
	for _, line := range strings.Split(value, "\n") {
		path := internalPdfRe.ReplaceAllString(strings.TrimSpace(line), "PDF/")
		if path == "" {
			continue
		}
		title := attachmentTitle(path)
		mime := ""
		switch kind {
		case "HTML":
			title = "Full Text (HTML)"
			mime = "text/html"
		case "PDF":
			mime = "application/pdf"
		}
		it.Attachments = append(it.Attachments, map[string]any{"title": title, "path": path, "mimeType": mime})
	}
}

func attachmentTitle(path string) string {
	name := path[strings.LastIndexAny(path, "/\\")+1:]
	if name == "" {
		return "Attachment"
	}
	if i := strings.LastIndex(name, "."); i > 0 {
		if ext := len(name) - i - 1; ext >= 1 && ext <= 8 {
			name = name[:i]
		}
	}
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decoded
	}
	return name
}

func (it *importItem) set(field, value string) {
	if value == "" {
		delete(it.Fields, field)
		return
	}
	it.Fields[field] = value
}

var (
	tagsSplitRe    = regexp.MustCompile(`\s*(?:[\r\n]+\s*)+(?:%K\s+)?|\s*(?:;\s*)+`)
	creatorCommaRe = regexp.MustCompile(`\s*,\s*`)
	htmlTagRe      = regexp.MustCompile(`<[^>]+>`)
	risDateRe      = regexp.MustCompile(`^(\d+)(?:/(\d{0,2})(?:/(\d{0,2})(?:(?:/|\s)([^/]*))?)?)?$`)
	fourDigitsRe   = regexp.MustCompile(`\b\d{4}\b`)
	dayNumberRe    = regexp.MustCompile(`\b(?:[1-3]\d|[1-9])\b`)
	lettersRe      = regexp.MustCompile(`[A-Za-z]+`)
	timeRe         = regexp.MustCompile(`\b([0-2]?[1-9]):(\d{2})(?::(\d{2}))\s*(am|pm)?`)
	backupYearRe   = regexp.MustCompile(`\b0000\b`)
	leadingZeroRe  = regexp.MustCompile(`^0+`)
	dateParserOnce sync.Once
	dateParser     *cite.DateParser
	internalPdfRe  = regexp.MustCompile(`(?i)^internal-pdf://`)
)

func dateParse(input string) (year string, month int, hasMonth bool, day int, hasDay bool, part string) {
	dateParserOnce.Do(func() {
		dateParser, _ = cite.NewDateParser("en-US")
	})
	if dateParser == nil {
		return "", 0, false, 0, false, ""
	}
	d := dateParser.StrToDate(input)
	return d.Year, d.Month, d.HasMonth, d.Day, d.HasDay, d.Part
}

func dateRIStoZotero(risDate, zField string) string {
	var date []string
	timeCheck := ""
	if m := risDateRe.FindStringSubmatch(risDate); m != nil {
		date = []string{m[1], m[2], m[3]}
		timeCheck = m[4]
	} else {
		hasYear := fourDigitsRe.FindString(risDate) != ""
		d := dayNumberRe.FindString(risDate)
		monthName := lettersRe.FindString(risDate)
		if !hasYear && monthName != "" {
			out := "0000 " + monthName
			if d != "" {
				out += " " + d
			}
			return out
		}
		if zField != "accessDate" {
			return risDate
		}
		year, month, hasMonth, day, hasDay, _ := dateParse(risDate)
		if year == "" {
			return risDate
		}
		date = []string{year, "", ""}
		if hasMonth {
			date[1] = strconv.Itoa(month + 1)
		}
		if hasDay {
			date[2] = strconv.Itoa(day)
		}
	}

	for i := 0; i < 3; i++ {
		if i < len(date) {
			date[i] = leadingZeroRe.ReplaceAllString(date[i], "")
		}
		if i >= len(date) || date[i] == "" {
			if i < len(date) {
				date = date[:i]
			}
			break
		}
	}

	if zField == "accessDate" {
		if len(date) == 0 || date[0] == "" {
			return risDate
		}
		monthNum := 1
		if len(date) > 1 && date[1] != "" {
			n, _ := strconv.Atoi(date[1])
			if n != 0 {
				monthNum = n
			}
		}
		dayNum := 1
		if len(date) > 2 && date[2] != "" {
			dayNum, _ = strconv.Atoi(date[2])
		}
		yearNum, _ := strconv.Atoi(date[0])

		var hour, minute, second int
		hasTime := false
		if timeCheck != "" {
			if tm := timeRe.FindStringSubmatch(timeCheck); tm != nil {
				hour, _ = strconv.Atoi(tm[1])
				minute, _ = strconv.Atoi(tm[2])
				second = 0
				if tm[3] != "" {
					second, _ = strconv.Atoi(tm[3])
				}
				if tm[4] != "" {
					suffix := strings.ToLower(tm[4])
					if suffix == "pm" && hour < 12 {
						hour += 12
					} else if suffix == "am" && hour == 12 {
						hour = 0
					}
				}
				hasTime = true
			}
		}

		var t time.Time
		if hasTime {
			t = time.Date(yearNum, time.Month(monthNum), dayNum, hour, minute, second, 0, time.UTC)
		} else {
			t = time.Date(yearNum, time.Month(monthNum), dayNum, 0, 0, 0, 0, time.UTC)
		}
		if hasTime {
			return t.Format("2006-01-02 15:04:05")
		}
		return t.Format("2006-01-02")
	}

	if len(date) == 0 {
		return ""
	}
	out := padLeft(date[0], 4)
	if len(date) > 1 && date[1] != "" {
		out += "-" + padLeft(date[1], 2)
		if len(date) > 2 && date[2] != "" {
			out += "-" + padLeft(date[2], 2)
		}
	}
	return out
}

func padLeft(s string, width int) string {
	for len(s) < width {
		s = "0" + s
	}
	return s
}

func processTag(item *importItem, tv *tagValue, allowDeprecated bool) bool {
	tag := tv.tag
	value := strings.TrimSpace(tv.value)
	if value == "" {
		return false
	}
	if !allowDeprecated && importFields.isDeprecated(tag) {
		return false
	}

	zField := importFields.getField(item.Type, tag)
	if zField == "" {
		zField = "unknown"
	}
	parts := strings.Split(zField, "/")

	var v any = value
	processFields := true

	if tag != "N1" && tag != "RN" && tag != "AB" {
		value = unescapeHTML(value)
		v = value
	}

	switch tag {
	case "N1", "RN":
		if item.get("title") == value {
			v = nil
			processFields = false
		} else if !htmlTagRe.MatchString(value) {
			note := strings.ReplaceAll(value, "\n\n", "</p><p>")
			note = strings.ReplaceAll(note, "\n", "<br/>")
			note = strings.ReplaceAll(note, "\t", "&nbsp;&nbsp;&nbsp;&nbsp;")
			note = strings.ReplaceAll(note, "  ", "&nbsp;&nbsp;")
			v = "<p>" + note + "</p>"
		}
	case "EP":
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
	case "M1":
		if parts[0] == "accessDate" {
			item.backupAccessDateField = parts[0]
			item.backupAccessDateValue = dateRIStoZotero(value, parts[0])
			item.hasBackupAccessDate = true
			v = nil
			processFields = false
		}
	case "M3":
		if parts[0] == "DOI" {
			if clean := cleanDOI(value); clean != "" {
				v = clean
			} else {
				parts[0] = "unknown"
			}
		}
	case "VL":
		if parts[0] == "accessDate" {
			if !item.hasBackupAccessDate {
				item.backupAccessDateField = parts[0]
				item.backupAccessDateValue = dateRIStoZotero(value, parts[0])
				item.hasBackupAccessDate = true
			}
			v = nil
			processFields = false
		}
	case "PY":
		item.backupDateField = parts[0]
		item.backupDateValue = dateRIStoZotero(value, parts[0])
		item.hasBackupDate = true
		v = nil
		processFields = false
	case "UR":
		if strings.Contains(value, "PM:") {
			v = "PMID: " + value[3:]
			parts = []string{"extra"}
		}
	}

	if processFields {
		switch parts[0] {
		case "__ignore":
			v = nil
		case "backupPublicationTitle":
			item.backupPublicationTitle = value
			v = nil
		case "creators":
			role := ""
			if len(parts) > 1 {
				role = parts[1]
			}
			lName := creatorCommaRe.Split(value, -1)[0]
			fName := ""
			if len(lName) <= len(value) {
				fName = strings.TrimPrefix(value[len(lName):], ",")
				fName = strings.TrimLeftFunc(fName, isSpace)
			}
			creator := map[string]any{"lastName": lName, "creatorType": role}
			if fName == "" {
				creator["fieldMode"] = 1
			} else {
				creator["firstName"] = fName
			}
			v = creator
		case "date", "accessDate", "filingDate", "issueDate", "dateEnacted", "dateDecided":
			v = dateRIStoZotero(value, parts[0])
		case "tags":
			list := tagsSplitRe.Split(value, -1)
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
			kind := ""
			if len(parts) > 1 {
				kind = parts[1]
			}
			item.addAttachments(kind, value)
			v = nil
		case "unsupported":
			if len(parts) > 1 && parts[1] != "" {
				text, _ := v.(string)
				v = parts[1] + ": " + text
			}
		}
	}

	applyValue(item, parts[0], v)
	return true
}

func applyValue(item *importItem, zField string, v any) {
	if v == nil {
		return
	}
	if zField == "" || zField == "unknown" || zField == "unsupported" {
		return
	}
	switch zField {
	case "notes":
		list, _ := v.([]any)
		if list == nil {
			list = []any{v}
		}
		item.Notes = append(item.Notes, list...)
	case "creators":
		item.Creators = append(item.Creators, v)
	case "tags":
		switch list := v.(type) {
		case []string:
			item.Tags = append(item.Tags, list...)
		case string:
			item.Tags = append(item.Tags, list)
		}
	case "attachments":
	case "extra":
		s, _ := v.(string)
		if cur := item.get("extra"); cur != "" {
			item.set("extra", cur+"\n"+s)
		} else {
			item.set("extra", s)
		}
	case "DOI":
		s, _ := v.(string)
		item.set("DOI", cleanDOI(s))
	default:
		s, ok := v.(string)
		if !ok {
			return
		}
		if item.get(zField) == "" {
			item.set(zField, s)
		}
	}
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
		} else {
			item.set(item.backupDateField, backupYearRe.ReplaceAllString(item.get(item.backupDateField), item.backupDateValue))
		}
		item.hasBackupDate = false
	}

	if item.hasBackupAccessDate {
		if item.get(item.backupAccessDateField) == "" {
			item.set(item.backupAccessDateField, item.backupAccessDateValue)
		}
		item.hasBackupAccessDate = false
	}

	if doi := item.get("DOI"); doi != "" {
		if clean := cleanDOI(doi); clean != "" {
			item.set("DOI", clean)
		}
	}

	if item.get("journalAbbreviation") != "" && item.get("publicationTitle") == "" {
		item.set("publicationTitle", item.get("journalAbbreviation"))
	}

	if item.get("shortTitle") != "" && item.get("title") == "" {
		item.set("title", item.get("shortTitle"))
	}

	if len(item.Tags) == 1 {
		list := creatorCommaRe.Split(item.Tags[0], -1)
		if len(list) > 0 && list[0] == "" {
			list = list[1:]
		}
		if len(list) > 0 && list[len(list)-1] == "" {
			list = list[:len(list)-1]
		}
		item.Tags = list
	}
}

var novelSuffixRe = regexp.MustCompile(`(?i)\s*:\s*a novel\s*$`)

func (it *importItem) apiMap() map[string]any {
	fields := map[string]string{}
	for k, v := range it.Fields {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		fields[k] = v
	}
	if title := fields["title"]; title != "" {
		if it.Type == "book" || it.Type == "bookSection" {
			title = novelSuffixRe.ReplaceAllString(title, "")
			fields["title"] = title
		}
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
	if len(it.Attachments) > 0 {
		m["attachments"] = it.Attachments
	}
	return m
}

func importAll(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	items := []translate.Item{}
	var attachments []translate.Attachment
	reader := newRISReader(in.Text)
	proCite := &proCiteCleaner{}
	for {
		e := reader.nextEntry()
		if e == nil {
			break
		}
		itemType := ""
		if ty, ok := e.first("TY"); ok {
			risType := strings.ToUpper(strings.TrimSpace(ty.value))
			itemType = risImportTypeMap[risType]
		}
		if itemType == "" {
			itemType = "journalArticle"
		}
		item := newImportItem(itemType)
		proCite.cleanTags(e, itemType)
		endNoteClean(e)
		citaviClean(e)

		var deferred []*tagValue
		for _, tv := range e.pairs {
			if tv.tag == "TY" || tv.tag == "ER" {
				continue
			}
			if !processTag(item, tv, false) {
				deferred = append(deferred, tv)
			}
		}
		for _, tv := range deferred {
			processTag(item, tv, true)
		}
		completeItem(item)
		its, atts := native.APIJSONWithAttachments(item.apiMap())
		items = append(items, its...)
		attachments = append(attachments, atts...)
	}
	return &native.ImportOutput{Items: items, Attachments: attachments}, nil
}

func cleanDOI(x string) string {
	if strings.HasPrefix(x, "http:") || strings.HasPrefix(x, "https:") {
		if decoded, err := url.PathUnescape(x); err == nil {
			x = decoded
		}
	}
	opening := strings.Index(x, "%3C")
	if opening != -1 && opening < strings.Index(x, "%3E") {
		x = strings.ReplaceAll(x, "%3C", "<")
		x = strings.ReplaceAll(x, "%3E", ">")
	}
	loc := doiRe.FindStringIndex(x)
	if loc == nil {
		return ""
	}
	result := x[loc[0]:loc[1]]
	if n := len(result); n > 0 {
		trailing := result[n-1]
		if trailing == ']' || trailing == ')' || trailing == '}' {
			openingBracket := byte('[')
			switch trailing {
			case ')':
				openingBracket = '('
			case '}':
				openingBracket = '{'
			}
			before := x[:loc[0]]
			if strings.LastIndexByte(before, openingBracket) > strings.LastIndexByte(before, trailing) {
				result = result[:n-1]
			}
		}
	}
	return result
}

var doiRe = regexp.MustCompile(`10(?:\.[0-9]{4,})?/[^\s]*[^\s.,]`)
