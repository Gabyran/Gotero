package medline

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	translatorID = "9ec64cfd-bea7-472a-9557-493c0c26b0fb"
	label        = "MEDLINE/nbib"
	target       = "txt"
	priority     = 100
)

func init() {
	native.Register(native.Format{
		ID:       translatorID,
		Label:    label,
		Target:   target,
		Priority: priority,
		Detect:   detect,
		Import:   importAll,
	})
}

var medlineFieldMap = map[string]string{
	"TI":   "title",
	"VI":   "volume",
	"IP":   "issue",
	"PL":   "place",
	"PB":   "publisher",
	"BTI":  "bookTitle",
	"JT":   "publicationTitle",
	"TA":   "journalAbbreviation",
	"PG":   "pages",
	"CI":   "rights",
	"ISBN": "ISBN",
	"ISSN": "ISSN",
	"LA":   "language",
	"EN":   "edition",
	"AB":   "abstractNote",
}

var medlineInputTypeMap = map[string]string{
	"Book":              "book",
	"Books":             "book",
	"Book Chapter":      "bookSection",
	"Case Reports":      "journalArticle",
	"Case Report":       "journalArticle",
	"Journal Article":   "journalArticle",
	"Newspaper Article": "newspaperArticle",
	"Video-Audio Media": "videoRecording",
	"Technical Report":  "report",
	"Legal Case":        "case",
	"Preprint":          "preprint",
	"Legislation":       "statute",
}

var (
	medlineTagLineRe = regexp.MustCompile(`^[A-Z0-9]+\s*-`)
	medlineTagRe     = regexp.MustCompile(`^[A-Z0-9]+`)
	medlinePMIDRe    = regexp.MustCompile(`^PMID( {1,2})?- `)
	medlineOIDRe     = regexp.MustCompile(`E[JD]\d+`)
	medlineAuthorRe  = regexp.MustCompile(`\s([A-Z]+)$`)
	medlineDOIRe     = regexp.MustCompile(`\s*\[doi\]`)
	medlinePIIRe     = regexp.MustCompile(`\s*\[pii\]`)
	medlineRangeRe   = regexp.MustCompile(`(\d+)-(\d+)`)
	medlineUnivRe    = regexp.MustCompile(`,\s*([^,]+ University)`)
	medlineUnivTest  = regexp.MustCompile(`,[^,]+ University`)
)

func detect(text string) bool {
	i := 0
	for _, line := range splitLines(text) {
		line = strings.TrimLeftFunc(line, isJSSpace)
		if line == "" {
			continue
		}
		if medlinePMIDRe.MatchString(line) || strings.Contains(line, "OWN - ERIC") {
			return true
		}
		if i > 3 {
			return false
		}
		i++
	}
	return false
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
	Type           string
	Fields         map[string]string
	Creators       []any
	CreatorsBackup []any
	Tags           []string
	Attachments    []any
	citation       string
	itemTypeBackup string
	hasCitation    bool
	hasExtra       bool
	extra          string
	pagesBackup    string
	hasPagesBackup bool
}

func newImportItem() *importItem {
	return &importItem{Fields: map[string]string{}}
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
	if field, ok := medlineFieldMap[tag]; ok {
		item.set(field, value)
		return
	}
	switch tag {
	case "PT":
		if t, ok := medlineInputTypeMap[value]; ok {
			item.Type = t
		} else if strings.Contains(value, "Dissertation") {
			item.Type = "thesis"
		} else if strings.Contains(value, "Report") {
			item.itemTypeBackup = "report"
		}
	case "FAU", "FED":
		creatorType := "author"
		if tag == "FED" {
			creatorType = "editor"
		}
		item.Creators = append(item.Creators, cleanAuthor(value, creatorType, strings.Contains(value, ",")))
	case "AU", "ED":
		creatorType := "author"
		if tag == "ED" {
			creatorType = "editor"
		}
		value = medlineAuthorRe.ReplaceAllString(value, ", $1")
		item.CreatorsBackup = append(item.CreatorsBackup, cleanAuthor(value, creatorType, strings.Contains(value, ",")))
	case "OID":
		if medlineOIDRe.MatchString(value) {
			item.extra = "ERIC Number: " + value
			item.hasExtra = true
		}
	case "PMID":
		item.extra = "PMID: " + value
		item.hasExtra = true
	case "PMC":
		item.extra = item.extra + " \nPMCID: " + value
		item.hasExtra = true
	case "IS":
		if issn := cleanISSN(value); issn != "" {
			if cur := item.get("ISSN"); cur != "" {
				item.set("ISSN", cur+" "+issn)
			} else {
				item.set("ISSN", issn)
			}
		} else if isbn := cleanISBN(value); isbn != "" {
			if cur := item.get("ISBN"); cur != "" {
				item.set("ISBN", cur+" "+isbn)
			} else {
				item.set("ISBN", isbn)
			}
		}
	case "AID":
		if strings.Contains(value, "[doi]") {
			item.set("DOI", medlineDOIRe.ReplaceAllString(value, ""))
		}
	case "DP":
		item.set("date", value)
	case "SO":
		item.citation = value
		item.hasCitation = true
	case "LID":
		if strings.HasPrefix(value, "http") {
			item.Attachments = append(item.Attachments, map[string]any{"url": value, "title": "Catalog Link", "snapshot": false})
		} else if strings.Contains(value, "[pii]") {
			item.pagesBackup = medlinePIIRe.ReplaceAllString(value, "")
			item.hasPagesBackup = true
		}
	case "MH", "OT", "KW":
		item.Tags = append(item.Tags, value)
	}
}

func finalizeItem(item *importItem) {
	if len(item.Creators) == 0 && len(item.CreatorsBackup) > 0 {
		item.Creators = item.CreatorsBackup
	}
	item.CreatorsBackup = nil

	if pages := item.get("pages"); pages != "" {
		fullPageRange := ""
		hasFull := false
		lastIndex := 0
		for lastIndex <= len(pages) {
			loc := medlineRangeRe.FindStringSubmatchIndex(pages[lastIndex:])
			if loc == nil {
				break
			}
			start := pages[lastIndex+loc[2] : lastIndex+loc[3]]
			end := pages[lastIndex+loc[4] : lastIndex+loc[5]]
			diff := len(start) - len(end)
			if diff > 0 {
				end = start[:diff] + end
				newRange := start + "-" + end
				fullPageRange = pages[:lastIndex+loc[0]] + newRange + pages[lastIndex+loc[1]:]
				lastIndex += loc[0] + len(newRange)
			} else {
				lastIndex += loc[1]
			}
			hasFull = hasFull || diff > 0
		}
		if hasFull {
			item.set("pages", fullPageRange)
		}
	} else if item.hasPagesBackup {
		item.set("pages", item.pagesBackup)
	}
	item.hasPagesBackup = false

	if issn := item.get("ISSN"); issn != "" {
		if strings.Contains(issn, " ") {
			var unique []string
			seen := map[string]bool{}
			for _, part := range medlineSpaceRe.Split(issn, -1) {
				if !seen[part] {
					seen[part] = true
					unique = append(unique, part)
				}
			}
			item.set("ISSN", strings.Join(unique, " "))
		} else {
			item.set("ISSN", cleanISSN(medlineISSNPrefixRe.ReplaceAllString(issn, "")))
		}
	}
	if isbn := item.get("ISBN"); isbn != "" {
		item.set("ISBN", cleanISBN(strings.Replace(isbn, "ISBN-", "", 1)))
	}

	switch item.Type {
	case "book":
		if pub := item.get("publicationTitle"); pub != "" {
			item.set("publisher", pub)
		}
		delete(item.Fields, "publicationTitle")
	case "thesis":
		if item.hasCitation && medlineUnivTest.MatchString(item.citation) {
			if m := medlineUnivRe.FindStringSubmatch(item.citation); m != nil {
				item.set("university", m[1])
			}
		}
		if archive := item.get("publicationTitle"); archive != "" {
			item.set("archive", archive)
		}
		delete(item.Fields, "publicationTitle")
	case "":
		if item.itemTypeBackup != "" && (!item.hasExtra || !strings.Contains(item.extra, "ERIC Number: EJ")) {
			item.Type = item.itemTypeBackup
			if inst := item.get("publicationTitle"); inst != "" {
				item.set("institution", inst)
			}
			delete(item.Fields, "publicationTitle")
		} else {
			item.Type = "journalArticle"
		}
	}

	item.citation = ""
	item.itemTypeBackup = ""
	if item.Type == "book" {
		bookTitle := item.get("bookTitle")
		delete(item.Fields, "title")
		item.set("title", bookTitle)
	}
}

var (
	medlineISSNPrefixRe = regexp.MustCompile(`E?ISSN-`)
	medlineSpaceRe      = regexp.MustCompile(`\s`)
)

func (it *importItem) apiMap() map[string]any {
	m := map[string]any{"itemType": it.Type}
	for k, v := range it.Fields {
		v = strings.TrimSpace(v)
		if v != "" {
			m[k] = v
		}
	}
	if it.extra != "" {
		m["extra"] = it.extra
	}
	creators := []any{}
	creators = append(creators, it.Creators...)
	m["creators"] = creators
	tags := []any{}
	for _, tag := range it.Tags {
		tags = append(tags, tag)
	}
	m["tags"] = tags
	return m
}

func importAll(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	lines := splitLines(in.Text)
	items := []translate.Item{}
	idx := 0
	first := ""
	found := false
	for idx < len(lines) {
		line := lines[idx]
		idx++
		if medlineTagLineRe.MatchString(line) {
			first = line
			found = true
			break
		}
	}
	if !found {
		return &native.ImportOutput{Items: items}, nil
	}

	tag := medlineTagRe.FindString(first)
	data := ""
	if dash := strings.Index(first, "-"); dash >= 0 {
		data = first[dash+1:]
	}
	item := newImportItem()

	for idx < len(lines) {
		line := lines[idx]
		idx++
		if line == "" {
			if tag != "" {
				processTag(item, tag, data)
				tag = ""
				data = ""
				finalizeItem(item)
				items = append(items, native.APIJSON(item.apiMap())...)
				item = newImportItem()
			}
			continue
		}
		if medlineTagLineRe.MatchString(line) {
			if tag != "" {
				processTag(item, tag, data)
			}
			tag = medlineTagRe.FindString(line)
			data = ""
			if dash := strings.Index(line, "-"); dash >= 0 {
				data = trimJS(line[dash+1:])
			}
			continue
		}
		if tag != "" {
			data += " " + strings.TrimLeftFunc(line, isJSSpace)
		}
	}

	if tag != "" {
		processTag(item, tag, data)
		finalizeItem(item)
		items = append(items, native.APIJSON(item.apiMap())...)
	}
	return &native.ImportOutput{Items: items}, nil
}
