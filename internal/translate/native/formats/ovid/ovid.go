package ovid

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	translatorID = "59e7e93e-4ef0-4777-8388-d6eddb3261bf"
	label        = "OVID Tagged"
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

var ovidFieldMap = map[string]string{
	"TI": "title",
	"VI": "volume",
	"IP": "issue",
	"PL": "place",
	"PB": "publisher",
	"BT": "bookTitle",
	"JT": "publicationTitle",
	"TA": "journalAbbreviation",
	"PG": "pages",
	"PN": "patentNumber",
	"RO": "rights",
	"DG": "issueDate",
	"IB": "ISBN",
	"IS": "ISSN",
	"LG": "language",
	"EN": "edition",
	"DB": "libraryCatalog",
	"AB": "abstractNote",
	"AN": "callNumber",
}

var ovidInputTypeMap = map[string]string{
	"Book":                  "book",
	"Book Chapter":          "bookSection",
	"Book chapter":          "bookSection",
	"Chapter":               "bookSection",
	"Dissertation":          "thesis",
	"Dissertation Abstract": "thesis",
	"Journal Article":       "journalArticle",
	"Newspaper Article":     "newspaperArticle",
	"Video-Audio Media":     "videoRecording",
	"Technical Report":      "report",
	"Legal Case":            "case",
	"Legislation":           "statute",
	"Patent":                "patent",
}

var (
	ovidDetectRe     = regexp.MustCompile(`^VN\s{1,2}- Ovid Technologies`)
	ovidTagLineRe    = regexp.MustCompile(`^[A-Z0-9]+\s*-`)
	ovidTagRe        = regexp.MustCompile(`^[A-Z0-9]+`)
	ovidItemIDRe     = regexp.MustCompile(`^<\s*(\d+)\.\s*>\s*$`)
	ovidAuthorTailRe = regexp.MustCompile(`[0-9,+*\s]+$`)
	ovidPhDRe        = regexp.MustCompile(` Ph\.?D\.?.*`)
	ovidBracketRe    = regexp.MustCompile(`\[.+`)
	ovidDegreesRe    = regexp.MustCompile(`(?i)(\b(?:MD|[BM]Sc|[BM]A|MPH|MB)(,\s*)?)+$`)
	ovidTitleTailRe  = regexp.MustCompile(`(\.\s*)?(\[(Article|Report|Miscellaneous|References)\])?([.\s]*)?$`)
	ovidQuotedRe     = regexp.MustCompile(`^\s*"(.+)"\s*$`)
	ovidMonthRe      = regexp.MustCompile(`(?:[-/]?(?:Jan(?:uary)?|Feb(?:ruary)?|Mar(?:ch)?|Apr(?:il)?|May|Jun(?:e)?|Jul(?:y)?|Aug(?:ust)?|Sep(?:tember)?|Oct(?:ober)?|Nov(?:ember)?|Dec(?:ember)?))+\b`)
	ovidYearRe       = regexp.MustCompile(`\d{4}`)
	ovidVolIssRe     = regexp.MustCompile(`(\d+)\((\d+(?:-\d+)?)\)`)
	ovidVolRe        = regexp.MustCompile(`vol\.\s*(\d+)`)
	ovidYearVolRe    = regexp.MustCompile(`\d{4};(\d+):`)
	ovidNoRe         = regexp.MustCompile(`vol\.\s*\d+\s*,\s*no\.\s*(\d+)`)
	ovidColonPages   = regexp.MustCompile(`:\s*\d+-\d+`)
	ovidColonPageV   = regexp.MustCompile(`:\s*(\d+-\d+)`)
	ovidPPRe         = regexp.MustCompile(`pp\.\s*(\d+-\d+)`)
	ovidJournalRe    = regexp.MustCompile(`^\s*[J|j]ournal[-\s\w&:]+`)
	ovidCiteSplitRe  = regexp.MustCompile(`(\.|;|(,\s*vol\.))`)
	ovidEditorsRe    = regexp.MustCompile(`(.+?)\[Ed(itor|\.|\])`)
	ovidEditorHead   = regexp.MustCompile(`\[Ed(itor|\.|\]).*$`)
	ovidEditorTail   = regexp.MustCompile(`.*?\][,\s]*`)
	ovidBookTitleRe  = regexp.MustCompile(`.+\[Ed(?:\.|itor)?\][.\s]*(?:\(\d{4}\)\.)?([^.]+)`)
	ovidPageRangeRe  = regexp.MustCompile(`(\d+)-(\d+)`)
	ovidCommaAnyRe   = regexp.MustCompile(`,.`)
	ovidCallTailRe   = regexp.MustCompile(`[.\s]+$`)
)

func detect(text string) bool {
	i := 0
	for _, line := range splitLines(text) {
		line = strings.TrimLeftFunc(line, isJSSpace)
		if line == "" {
			continue
		}
		if ovidDetectRe.MatchString(line) {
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
	publishing     string
	citation       string
	hasCitation    bool
	pmid           string
	hasPMID        bool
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

	if tag == "DB" && value == "Books@Ovid" {
		item.Type = "book"
	}

	if field, ok := ovidFieldMap[tag]; ok {
		item.set(field, value)
		return
	}
	switch tag {
	case "PT", "DT":
		if t, ok := ovidInputTypeMap[value]; ok {
			item.Type = t
		}
	case "FA", "FED":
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
		for _, name := range strings.Split(value, ";") {
			name = ovidAuthorTailRe.ReplaceAllString(name, "")
			name = ovidPhDRe.ReplaceAllString(name, "")
			name = ovidBracketRe.ReplaceAllString(name, "")
			name = ovidDegreesRe.ReplaceAllString(name, "")
			item.CreatorsBackup = append(item.CreatorsBackup, cleanAuthor(name, creatorType, strings.Contains(value, ",")))
		}
	case "UI":
		item.pmid = "PMID: " + value
		item.hasPMID = true
	case "DI", "DO":
		if strings.Contains(value, "10.") {
			item.set("DOI", value)
		}
	case "YR":
		item.set("date", value)
	case "IN":
		item.set("institution", value)
	case "SO":
		item.citation = value
		item.hasCitation = true
	case "PU":
		item.publishing = value
	case "KW":
		for _, tag := range regexp.MustCompile(`;\s*`).Split(value, -1) {
			item.Tags = append(item.Tags, tag)
		}
	}
}

func firstMatch(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

func finalizeItem(item *importItem) {
	if len(item.Creators) == 0 && len(item.CreatorsBackup) > 0 {
		item.Creators = item.CreatorsBackup
	}
	item.CreatorsBackup = nil
	if item.Type == "" {
		item.Type = "journalArticle"
	}

	title := ovidTitleTailRe.ReplaceAllString(item.get("title"), "")
	title = ovidQuotedRe.ReplaceAllString(title, "$1")
	item.set("title", title)

	value := item.citation
	if value == "" && item.Type == "bookSection" {
		value = item.get("bookTitle")
	}

	if item.Type == "journalArticle" && value != "" {
		if year := ovidYearRe.FindString(value); year != "" {
			if item.get("date") == "" {
				item.set("date", year)
			}
		}
		if month := ovidMonthRe.FindString(value); month != "" {
			item.set("date", item.get("date")+" "+month)
		}
		if m := ovidVolIssRe.FindStringSubmatch(value); m != nil {
			item.set("volume", m[1])
			item.set("issue", m[2])
		}
		if m := ovidVolRe.FindStringSubmatch(value); m != nil {
			item.set("volume", m[1])
		}
		if item.get("volume") == "" {
			if m := ovidYearVolRe.FindStringSubmatch(value); m != nil {
				item.set("volume", m[1])
			}
		}
		if m := ovidNoRe.FindStringSubmatch(value); m != nil {
			item.set("issue", m[1])
		}
		if ovidColonPages.MatchString(value) {
			item.set("pages", firstMatch(ovidColonPageV, value))
		}
		if m := ovidPPRe.FindStringSubmatch(value); m != nil {
			item.set("pages", m[1])
		}
		if pub := ovidJournalRe.FindString(value); pub != "" {
			item.set("publicationTitle", pub)
		} else {
			prefix := value
			if loc := ovidCiteSplitRe.FindStringIndex(value); loc != nil {
				prefix = value[:loc[0]]
			}
			item.set("publicationTitle", trimInternal(prefix))
		}
		pub := item.get("publicationTitle")
		if loc := ovidMonthRe.FindStringIndex(pub); loc != nil {
			pub = pub[:loc[0]]
		}
		item.set("publicationTitle", pub)
	}

	if item.Type == "bookSection" && value != "" {
		if item.get("pages") == "" {
			if ovidColonPages.MatchString(value) {
				item.set("pages", firstMatch(ovidColonPageV, value))
			}
			if m := ovidPPRe.FindStringSubmatch(value); m != nil {
				item.set("pages", m[1])
			}
		}
		if ovidEditorsRe.MatchString(value) {
			for _, editor := range ovidEditorsRe.FindAllString(value, -1) {
				editor = ovidEditorHead.ReplaceAllString(editor, "")
				editor = ovidEditorTail.ReplaceAllString(editor, "")
				item.Creators = append(item.Creators, cleanAuthor(editor, "editor", true))
			}
		}
		if m := ovidBookTitleRe.FindStringSubmatch(value); m != nil {
			item.set("bookTitle", m[1])
		}
	}

	for i, c := range item.Creators {
		creator, _ := c.(map[string]any)
		lastName, _ := creator["lastName"].(string)
		if lastName != "" && lastName == strings.ToUpper(lastName) {
			creator["lastName"] = capitalizeTitle(strings.ToLower(lastName), true)
			item.Creators[i] = creator
		}
	}

	if pages := item.get("pages"); pages != "" {
		if m := ovidPageRangeRe.FindStringSubmatchIndex(pages); m != nil {
			start := pages[m[2]:m[3]]
			end := pages[m[4]:m[5]]
			diff := len(start) - len(end)
			if diff > 0 {
				end = start[:diff] + end
				newRange := start + "-" + end
				item.set("pages", pages[:m[0]]+newRange+pages[m[1]:])
			}
		}
	}

	if (item.Type == "book" || item.Type == "bookSection") && item.get("publisher") == "" {
		item.set("publisher", item.publishing)
	}

	if pub := item.get("publisher"); pub != "" {
		if ovidCommaAnyRe.MatchString(pub) {
			if idx := strings.Index(pub, ","); idx >= 0 && idx+1 < len(pub) {
				item.set("place", pub[idx+1:])
				item.set("publisher", pub[:idx])
			}
		}
	}

	if item.Type == "thesis" && item.get("institution") != "" {
		inst := item.get("institution")
		if idx := strings.LastIndex(inst, ":"); idx >= 0 {
			inst = strings.TrimLeftFunc(inst[idx+1:], isJSSpace)
		}
		item.set("publisher", inst)
		delete(item.Fields, "institution")
	}

	if isbn := item.get("ISBN"); isbn != "" {
		item.set("ISBN", cleanISBN(isbn))
	}
	if issn := item.get("ISSN"); issn != "" {
		item.set("ISSN", cleanISSN(issn))
	}
	if doi := item.get("DOI"); doi != "" {
		item.set("DOI", cleanDOI(doi))
	}
	if callNumber := item.get("callNumber"); callNumber != "" {
		item.set("callNumber", ovidCallTailRe.ReplaceAllString(callNumber, ""))
	}

	if strings.Contains(item.get("libraryCatalog"), "MEDLINE") && item.hasPMID {
		item.set("extra", item.pmid)
	}

	item.publishing = ""
	item.citation = ""
	item.hasCitation = false
}

func (it *importItem) apiMap() map[string]any {
	m := map[string]any{"itemType": it.Type}
	for k, v := range it.Fields {
		v = trimJS(v)
		if v != "" {
			m[k] = v
		}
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
	potentialItemID := ""
	for idx < len(lines) {
		line := strings.TrimLeftFunc(lines[idx], isJSSpace)
		idx++
		if m := ovidItemIDRe.FindStringSubmatch(line); m != nil {
			potentialItemID = m[1]
		}
		if ovidTagLineRe.MatchString(line) {
			first = line
			found = true
			break
		}
	}
	if !found {
		return &native.ImportOutput{Items: items}, nil
	}

	tag := ovidTagRe.FindString(first)
	data := ""
	if dash := strings.Index(first, "-"); dash >= 0 {
		data = first[dash+1:]
	}
	item := newImportItem()

	finish := func(it *importItem) {
		finalizeItem(it)
		items = append(items, native.APIJSON(it.apiMap())...)
	}

	for idx < len(lines) {
		line := strings.TrimLeftFunc(lines[idx], isJSSpace)
		idx++
		if m := ovidItemIDRe.FindStringSubmatch(line); m != nil && potentialItemID == "" {
			potentialItemID = m[1]
		}
		if ovidTagLineRe.MatchString(line) {
			if tag != "" {
				processTag(item, tag, data)
			}
			tag = ovidTagRe.FindString(line)
			if tag == "VN" {
				finish(item)
				item = newImportItem()
				potentialItemID = ""
			}
			data = ""
			if dash := strings.Index(line, "-"); dash >= 0 {
				data = line[dash+1:]
			}
			continue
		}
		if tag != "" {
			data += " " + line
		}
	}

	if tag != "" {
		processTag(item, tag, data)
		finish(item)
	}
	return &native.ImportOutput{Items: items}, nil
}
