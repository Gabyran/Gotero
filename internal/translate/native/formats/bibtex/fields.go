package bibtex

import (
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"gotero/internal/translate/native"
)

var fieldMap = map[string]string{
	"address":     "place",
	"chapter":     "section",
	"edition":     "edition",
	"type":        "type",
	"series":      "series",
	"title":       "title",
	"volume":      "volume",
	"copyright":   "rights",
	"isbn":        "ISBN",
	"issn":        "ISSN",
	"shorttitle":  "shortTitle",
	"url":         "url",
	"doi":         "DOI",
	"abstract":    "abstractNote",
	"nationality": "country",
	"language":    "language",
	"assignee":    "assignee",
}

var inputFieldMap = map[string]string{
	"booktitle":    "publicationTitle",
	"school":       "publisher",
	"publisher":    "publisher",
	"issue":        "issue",
	"journaltitle": "publicationTitle",
	"shortjournal": "journalAbbreviation",
	"eventtitle":   "conferenceName",
	"pagetotal":    "numPages",
	"version":      "version",
}

var extraIdentifiers = map[string]string{
	"lccn":     "LCCN",
	"mrnumber": "MR",
	"zmnumber": "Zbl",
	"pmid":     "PMID",
	"pmcid":    "PMCID",
}

var revExtraIds = func() map[string]string {
	m := map[string]string{"DOI": "doi"}
	for field, label := range extraIdentifiers {
		m[label] = field
	}
	return m
}()

var eprintIds = map[string]string{
	"arxiv":       "arXiv",
	"jstor":       "JSTOR",
	"pubmed":      "PMID",
	"hdl":         "HDL",
	"googlebooks": "GoogleBooksID",
}

var bibtex2zoteroTypeMap = map[string]string{
	"book":          "book",
	"inbook":        "bookSection",
	"incollection":  "bookSection",
	"article":       "journalArticle",
	"patent":        "patent",
	"phdthesis":     "thesis",
	"unpublished":   "manuscript",
	"inproceedings": "conferencePaper",
	"conference":    "conferencePaper",
	"techreport":    "report",
	"booklet":       "book",
	"manual":        "book",
	"mastersthesis": "thesis",
	"misc":          "document",
	"proceedings":   "book",
	"online":        "webpage",
	"electronic":    "webpage",
	"thesis":        "thesis",
	"letter":        "letter",
	"movie":         "film",
	"artwork":       "artwork",
	"report":        "report",
	"legislation":   "bill",
	"jurisdiction":  "case",
	"audio":         "audioRecording",
	"video":         "videoRecording",
	"software":      "computerProgram",
	"inreference":   "encyclopediaArticle",
	"collection":    "book",
	"mvbook":        "book",
}

type Extra struct {
	Raw   string
	Field string
	Value string
}

func parseExtraFields(extra string) []Extra {
	lines := regexpSplitLines(extra)
	fields := make([]Extra, 0, len(lines))
	for _, line := range lines {
		rec := Extra{Raw: line}
		trimmed := jsTrim(line)
		splitAt := strings.Index(trimmed, ":")
		if splitAt > 1 {
			rec.Field = jsTrim(trimmed[:splitAt])
			rec.Value = jsTrim(trimmed[splitAt+1:])
		}
		fields = append(fields, rec)
	}
	return fields
}

func extraFieldsToString(extra []Extra) string {
	var b strings.Builder
	for _, rec := range extra {
		b.WriteString("\n")
		if rec.Raw != "" {
			b.WriteString(rec.Raw)
		} else {
			b.WriteString(rec.Field + ": " + rec.Value)
		}
	}
	return strings.TrimPrefix(b.String(), "\n")
}

func regexpSplitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\r' || s[i] == '\n' {
			out = append(out, s[start:i])
			for i < len(s) && (s[i] == '\r' || s[i] == '\n') {
				i++
			}
			start = i
			i--
		}
	}
	out = append(out, s[start:])
	return out
}

type convItem struct {
	kind            string
	fields          map[string]any
	creators        []any
	tags            []any
	notes           []any
	attachments     []any
	extra           []Extra
	eprint          string
	eprinttype      string
	backupLocation  string
	venue           string
	backupPublisher string
	itemID          string
}

func newConvItem(kind string) *convItem {
	return &convItem{kind: kind, fields: map[string]any{}}
}

func (it *convItem) set(name, value string) {
	it.fields[name] = jsTrim(value)
}

func (it *convItem) get(name string) string {
	v, _ := it.fields[name].(string)
	return v
}

func (it *convItem) has(name string) bool {
	v, _ := it.fields[name].(string)
	return v != ""
}

func monthIndex(name string) int {
	lower := strings.ToLower(jsTrim(name))
	for i, m := range longMonths {
		if strings.ToLower(m) == lower {
			return i
		}
	}
	for i, m := range shortMonths {
		if m == lower {
			return i
		}
	}
	if n, ok := atoi(lower); ok && n >= 1 && n <= 12 {
		return n - 1
	}
	return -1
}

func dateFieldsToDate(year, month, day string) string {
	if year == "" {
		return ""
	}
	if month == "" {
		return strToISO(year)
	}
	if strings.Contains(month, year) {
		if day != "" {
			return strToISO(month + "-" + day)
		}
		return strToISO(month)
	}
	if index := monthIndex(month); index >= 0 {
		date := lpad(year, "0", 4) + "-" + lpad(itoa(index+1), "0", 2)
		if n, ok := atoi(jsTrim(day)); ok {
			date += "-" + lpad(itoa(n), "0", 2)
		}
		return date
	}
	date := year + "-" + month
	if day != "" {
		date += "-" + day
	}
	return strToISO(date)
}

var (
	doiRe                 = regexp.MustCompile(`10(?:\.[0-9]{4,})?/[^\s]*[^\s.,]`)
	subtitlePunctEndRe    = regexp.MustCompile(`[-\x{2013}\x{2014}:!?.;]$`)
	subtitlePunctStartRe  = regexp.MustCompile(`^[-\x{2013}\x{2014}:.;\x{00A1}\x{00BF}]`)
	mendeleyBackslashRe   = regexp.MustCompile(`\$\\backslash\$`)
	mendeleyBraceRe       = regexp.MustCompile(`([^\\](?:\\\\)*)\\(.)\{\}`)
	decodePathComponentRe = regexp.MustCompile(`\\([^A-Za-z0-9.])`)
)

func cleanDOI(x string) string {
	if strings.HasPrefix(x, "http:") || strings.HasPrefix(x, "https:") {
		if decoded, err := url.QueryUnescape(x); err == nil {
			x = decoded
		}
	}
	if loc := strings.Index(x, "%3C"); loc != -1 && loc < strings.Index(x, "%3E") {
		x = strings.ReplaceAll(x, "%3C", "<")
		x = strings.ReplaceAll(x, "%3E", ">")
	}
	m := doiRe.FindStringIndex(x)
	if m == nil {
		return ""
	}
	result := x[m[0]:m[1]]
	if strings.ContainsRune("])}", rune(result[len(result)-1])) {
		trailing := result[len(result)-1]
		opening := map[byte]byte{']': '[', ')': '(', '}': '{'}[trailing]
		before := x[:m[0]]
		if !strings.ContainsRune(before, rune(opening)) {
			result = result[:len(result)-1]
		}
	}
	return result
}

func (p *parser) processField(it *convItem, field, value, rawValue string) {
	if jsTrim(value) == "" {
		return
	}
	if zf, ok := fieldMap[field]; ok {
		if field == "doi" && !native.Schema().ValidField(it.kind, "DOI") {
			if d := cleanDOI(value); d != "" {
				it.extra = append(it.extra, Extra{Field: "DOI", Value: d})
			}
		}
		if field == "url" {
			it.set("url", rawValue)
		} else {
			it.set(zf, value)
		}
		return
	}
	if zf, ok := inputFieldMap[field]; ok {
		it.set(zf, value)
		return
	}
	switch field {
	case "subtitle":
		title := jsTrim(it.get("title"))
		value = jsTrim(value)
		if !subtitlePunctEndRe.MatchString(title) && !subtitlePunctStartRe.MatchString(value) {
			title += ": "
		} else if title != "" {
			title += " "
		}
		it.fields["title"] = title + value
	case "journal":
		if it.has("publicationTitle") {
			it.set("journalAbbreviation", value)
		} else {
			it.set("publicationTitle", value)
		}
	case "fjournal":
		if it.has("publicationTitle") {
			it.set("journalAbbreviation", it.get("publicationTitle"))
		}
		it.set("publicationTitle", value)
	case "author", "editor", "translator":
		p.parseCreators(it, field, rawValue)
	case "institution", "organization":
		it.backupPublisher = jsTrim(value)
	case "location":
		it.backupLocation = jsTrim(value)
	case "number":
		switch it.kind {
		case "report":
			it.set("reportNumber", value)
		case "book", "bookSection":
			it.set("seriesNumber", value)
		case "patent":
			it.set("patentNumber", value)
		default:
			it.set("issue", value)
		}
	case "day":
		it.set("day", value)
	case "month":
		lower := strings.ToLower(value)
		for i, m := range shortMonths {
			if m == lower {
				value = longMonths[i]
				break
			}
		}
		it.set("month", value)
	case "year":
		it.set("year", value)
	case "date":
		it.set("date", value)
	case "pages":
		switch it.kind {
		case "book", "thesis", "manuscript":
			it.set("numPages", value)
		default:
			it.set("pages", strings.ReplaceAll(value, "--", "\u2013"))
		}
	case "note":
		isExtraID := false
		for _, label := range extraIdentifiers {
			if strings.HasPrefix(jsTrim(value), label) {
				isExtraID = true
			}
		}
		if isExtraID {
			it.extra = append(it.extra, Extra{Raw: jsTrim(value)})
		} else {
			it.notes = append(it.notes, map[string]any{"note": text2html(value)})
		}
	case "howpublished":
		if utf8.RuneCountInString(value) >= 7 {
			prefix := string([]rune(value)[:7])
			if prefix == "http://" || prefix == "https:/" || prefix == "mailto:" {
				it.set("url", value)
			} else {
				it.extra = append(it.extra, Extra{Field: "Published", Value: jsTrim(value)})
			}
		}
	case "lastchecked", "urldate":
		it.set("accessDate", value)
	case "keywords", "keyword":
		parts := keywordDelimRe.Split(value, -1)
		tags := make([]any, 0, len(parts))
		for _, part := range parts {
			tags = append(tags, part)
		}
		it.tags = tags
	case "comment", "annote", "review", "notes":
		it.notes = append(it.notes, map[string]any{"note": text2html(value)})
	case "pdf", "path":
		it.attachments = append(it.attachments, map[string]any{"path": value, "mimeType": "application/pdf"})
	case "sentelink":
		it.attachments = append(it.attachments, map[string]any{"path": strings.SplitN(value, ",", 2)[0], "mimeType": "application/pdf"})
	case "file":
		p.parseFileField(it, rawValue)
	case "eprint", "eprinttype":
		if field == "eprint" {
			it.eprint = value
		} else {
			it.eprinttype = value
		}
		if it.eprint == "" || it.eprinttype == "" {
			return
		}
		label, ok := eprintIds[strings.ToLower(jsTrim(it.eprinttype))]
		if !ok {
			return
		}
		it.extra = append(it.extra, Extra{Field: label, Value: jsTrim(it.eprint)})
		it.eprint = ""
		it.eprinttype = ""
	default:
		if label, ok := extraIdentifiers[field]; ok {
			it.extra = append(it.extra, Extra{Field: label, Value: jsTrim(value)})
		} else if p.keepUnknownFields {
			it.keepUnknown(field, value)
		}
	}
}

func (p *parser) parseCreators(it *convItem, field, rawValue string) {
	names := splitUnprotected(jsTrim(rawValue), andDelimRe)
	for _, name := range names {
		if name == "" {
			continue
		}
		pieces := splitUnprotected(name, commaDelimRe)
		var creator map[string]any
		if len(pieces) > 1 {
			firstName := pieces[len(pieces)-1]
			lastName := unescapeBibTeX(pieces[0])
			if len(pieces) > 2 {
				firstName += ", " + strings.Join(pieces[1:len(pieces)-1], ", ")
			}
			creator = map[string]any{
				"firstName":   unescapeBibTeX(firstName),
				"lastName":    lastName,
				"creatorType": field,
			}
		} else if len(splitUnprotected(name, spaceDelimRe)) > 1 {
			creator = cleanAuthor(unescapeBibTeX(name), field, false)
		} else {
			creator = map[string]any{
				"lastName":    unescapeBibTeX(name),
				"creatorType": field,
				"fieldMode":   1,
			}
		}
		it.creators = append(it.creators, creator)
	}
}

func (p *parser) parseFileField(it *convItem, rawValue string) {
	value := mendeleyBackslashRe.ReplaceAllString(rawValue, `\`)
	value = mendeleyBraceRe.ReplaceAllString(value, "$1$2")
	start := 0
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			continue
		}
		if value[i] == ';' {
			if att := parseFilePathRecord(value[start:i]); att != nil {
				it.attachments = append(it.attachments, att)
			}
			start = i + 1
		}
	}
	if att := parseFilePathRecord(value[start:]); att != nil {
		it.attachments = append(it.attachments, att)
	}
}

func parseFilePathRecord(record string) map[string]any {
	start := 0
	var fields []string
	for i := 0; i < len(record); i++ {
		if record[i] == '\\' {
			i++
			continue
		}
		if record[i] == ':' {
			if pathDriveColon(record, start, i) {
				continue
			}
			fields = append(fields, decodeFilePathComponent(record[start:i]))
			start = i + 1
		}
	}
	fields = append(fields, decodeFilePathComponent(record[start:]))
	if len(fields) != 3 && len(fields) != 1 {
		return nil
	}
	attachment := map[string]any{}
	if len(fields) == 3 {
		title := jsTrim(fields[0])
		if title == "" {
			title = "Attachment"
		}
		attachment["title"] = title
		attachment["path"] = fields[1]
		mime := fields[2]
		if strings.Contains(strings.ToLower(mime), "pdf") {
			mime = "application/pdf"
		}
		attachment["mimeType"] = mime
	} else {
		attachment["title"] = "Attachment"
		attachment["path"] = fields[0]
	}
	path := jsTrim(attachment["path"].(string))
	if path == "" {
		return nil
	}
	attachment["path"] = path
	return attachment
}

func pathDriveColon(record string, start, i int) bool {
	if i != start+1 || i+1 >= len(record) {
		return false
	}
	c := record[start]
	if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
		return false
	}
	sep := record[i+1]
	return sep == '\\' || sep == '/'
}

func decodeFilePathComponent(value string) string {
	if value == "" {
		return ""
	}
	return decodePathComponentRe.ReplaceAllString(value, "$1")
}
