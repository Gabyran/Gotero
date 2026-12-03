package unixref

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"gotero/internal/translate/native"
)

const formatID = "93514073-b541-4e02-9180-c36d2f3bb401"

var (
	markupRe          = regexp.MustCompile(`(?i)<(/?)(\w+)[^<>]*>`)
	cdataRe           = regexp.MustCompile(`(?s)<!\[CDATA\[([\s\S]*?)\]\]>`)
	spaceSubRe        = regexp.MustCompile(`\s+<(sub|sup)>`)
	controlRe         = regexp.MustCompile(`[\x{007F}-\x{009F}]`)
	controlStripRe    = regexp.MustCompile(`[\x{0000}-\x{001F}\x{007F}-\x{009F}]`)
	thesisTypeTrimRe  = regexp.MustCompile(`\(.+\)`)
	trailingColonRe   = regexp.MustCompile(`:$`)
	supportedMarkup   = map[string]bool{"i": true, "b": true, "sub": true, "sup": true, "span": true, "sc": true}
	transformedMarkup = map[string][2]string{
		"scp": {`<span style="font-variant:small-caps;">`, `</span>`},
	}
)

func init() {
	native.Register(native.Format{
		ID:       formatID,
		Label:    "Crossref Unixref XML",
		Target:   "xml",
		Priority: 100,
		Detect:   detect,
		Import:   importData,
	})
}

func detect(text string) bool {
	lines := strings.SplitN(text, "\n", 10)
	checked := 0
	for _, line := range lines {
		if line == "" {
			continue
		}
		if strings.Contains(line, "<crossref>") {
			return true
		}
		checked++
		if checked > 8 {
			return false
		}
	}
	return false
}

func innerXML(n *xmlNode) string {
	return n.innerXML()
}

func removeUnsupportedMarkup(text string) string {
	text = cdataRe.ReplaceAllString(text, "$1")
	return markupRe.ReplaceAllStringFunc(text, func(m string) string {
		groups := markupRe.FindStringSubmatch(m)
		name := strings.ToLower(groups[2])
		if supportedMarkup[name] {
			return m
		}
		if replacement, ok := transformedMarkup[name]; ok {
			if groups[1] == "/" {
				return replacement[1]
			}
			return replacement[0]
		}
		return ""
	})
}

func capitalizeName(value string) string {
	parts := strings.Split(value, " ")
	for i, part := range parts {
		if part == "" {
			continue
		}
		if strings.ToUpper(part) != part && strings.ToLower(part) != part {
			continue
		}
		runes := []rune(strings.ToLower(part))
		previousLetter := false
		for j, r := range runes {
			if unicode.IsLetter(r) && !previousLetter {
				runes[j] = unicode.ToUpper(r)
			}
			previousLetter = unicode.IsLetter(r)
		}
		parts[i] = string(runes)
	}
	return strings.Join(parts, " ")
}

func fixAuthorCapitalization(value string) string {
	return capitalizeName(value)
}

func union(node *xmlNode, paths ...string) []*xmlNode {
	for _, path := range paths {
		if found := node.find(path); len(found) > 0 {
			return found
		}
	}
	return nil
}

func parseCreators(node *xmlNode, item map[string]any, override map[string]any) {
	contributors := node.find("contributors/organization")
	contributors = append(contributors, node.find("contributors/person_name")...)
	if len(contributors) == 0 {
		contributors = node.find("organization")
		contributors = append(contributors, node.find("person_name")...)
	}
	for _, creatorXML := range contributors {
		creator := map[string]any{}
		role := creatorXML.attr("contributor_role")
		if override != nil {
			if v, ok := override[role]; ok {
				creator["creatorType"] = v
			}
		}
		if _, ok := creator["creatorType"]; !ok {
			switch role {
			case "author", "editor", "translator":
				creator["creatorType"] = role
			default:
				creator["creatorType"] = "contributor"
			}
		}
		if creator["creatorType"] == nil {
			continue
		}
		switch creatorXML.name {
		case "organization":
			creator["fieldMode"] = 1
			creator["lastName"] = creatorXML.textContent()
		case "person_name":
			firstName := fixAuthorCapitalization(text(creatorXML, "given_name"))
			creator["firstName"] = firstName
			creator["lastName"] = fixAuthorCapitalization(text(creatorXML, "surname"))
			if firstName == "" {
				creator["fieldMode"] = 1
			}
		}
		pushCreator(item, creator)
	}
}

func parseDate(nodes []*xmlNode) string {
	if len(nodes) == 0 {
		return ""
	}
	year := text(nodes[0], "year")
	month := text(nodes[0], "month")
	day := text(nodes[0], "day")
	if year == "" {
		return ""
	}
	if month != "" {
		if day != "" {
			return year + "-" + month + "-" + day
		}
		return month + "/" + year
	}
	return year
}

func newItem(itemType string) map[string]any {
	return map[string]any{
		"itemType": itemType,
		"creators": []any{},
		"tags":     []any{},
		"notes":    []any{},
	}
}

func setString(item map[string]any, name, value string) {
	if value == "" {
		return
	}
	item[name] = value
}

func pushCreator(item map[string]any, creator map[string]any) {
	list, _ := item["creators"].([]any)
	item["creators"] = append(list, creator)
}

func pushNote(item map[string]any, note string) {
	list, _ := item["notes"].([]any)
	item["notes"] = append(list, map[string]any{"note": note})
}

func fixEncoding(item map[string]any) {
	for name, raw := range item {
		s, ok := raw.(string)
		if !ok {
			continue
		}
		if !controlRe.MatchString(s) {
			item[name] = s
			continue
		}
		buf := make([]byte, 0, len(s))
		ok = true
		for _, r := range s {
			if r > 0xFF {
				ok = false
				break
			}
			buf = append(buf, byte(r))
		}
		if ok && utf8.Valid(buf) {
			item[name] = string(buf)
			continue
		}
		item[name] = controlStripRe.ReplaceAllString(s, "")
	}
}

func parseRecord(record *xmlNode) (map[string]any, error) {
	var itemXML, refXML, metadataXML, seriesXML *xmlNode
	itemType := "document"
	item := newItem(itemType)

	if found := record.find("crossref/journal"); len(found) > 0 {
		itemXML = found[0]
		itemType = "journalArticle"
		refXML = itemXML.findOne("journal_article")
		metadataXML = itemXML.findOne("journal_metadata")
		item = newItem(itemType)
		setString(item, "publicationTitle", text(metadataXML, "full_title[1]"))
		setString(item, "journalAbbreviation", text(metadataXML, "abbrev_title[1]"))
		setString(item, "volume", text(itemXML, "journal_issue/journal_volume/volume"))
		setString(item, "issue", text(itemXML, "journal_issue/journal_volume/issue"))
		if _, ok := item["issue"]; !ok {
			setString(item, "issue", text(itemXML, "journal_issue/issue"))
		}
	} else if found := record.find("crossref/report-paper"); len(found) > 0 {
		itemXML = found[0]
		itemType = "report"
		refXML = itemXML.findOne("report-paper_metadata")
		if refXML == nil {
			refXML = itemXML.findOne("report-paper_series_metadata")
			if refXML != nil {
				seriesXML = refXML.findOne("series_metadata")
			}
		}
		metadataXML = refXML
		item = newItem(itemType)
		reportNumber := text(refXML, "publisher_item/item_number")
		if reportNumber == "" {
			reportNumber = text(refXML, "volume")
		}
		setString(item, "reportNumber", reportNumber)
		setString(item, "institution", text(refXML, "publisher/publisher_name"))
		setString(item, "place", text(refXML, "publisher/publisher_place"))
	} else if found := record.find("crossref/book"); len(found) > 0 {
		itemXML = found[0]
		componentType := text(itemXML, "content_item/@component_type")
		if componentType != "" {
			itemType = "bookSection"
			item = newItem(itemType)
			refXML = itemXML.findOne("content_item")
			metadataXML = firstOf(itemXML, "book_metadata", "book_series_metadata", "book_set_metadata")
			bookTitle := text(metadataXML, "titles[1]/title[1]")
			if bookTitle == "" {
				bookTitle = text(metadataXML, "series_metadata/titles[1]/title[1]")
			}
			setString(item, "bookTitle", bookTitle)
			seriesXML = metadataXML.findOne("series_metadata")
			parseCreators(metadataXML, item, map[string]any{"author": "bookAuthor"})
		} else {
			itemType = "book"
			item = newItem(itemType)
			refXML = firstOf(itemXML, "book_metadata", "book_series_metadata", "book_set_metadata")
			metadataXML = refXML
			if refXML != nil {
				seriesXML = refXML.findOne("series_metadata")
			}
		}
		setString(item, "place", text(metadataXML, "publisher/publisher_place"))
	} else if found := record.find("crossref/standard"); len(found) > 0 {
		itemXML = found[0]
		itemType = "standard"
		item = newItem(itemType)
		refXML = itemXML.findOne("standard_metadata")
		metadataXML = refXML
	} else if found := record.find("crossref/conference"); len(found) > 0 {
		itemXML = found[0]
		itemType = "conferencePaper"
		item = newItem(itemType)
		refXML = itemXML.findOne("conference_paper")
		metadataXML = itemXML.findOne("proceedings_metadata")
		if metadataXML != nil {
			seriesXML = metadataXML.findOne("proceedings_metadata")
		}
		setString(item, "publicationTitle", text(metadataXML, "proceedings_title"))
		setString(item, "place", text(itemXML, "event_metadata/conference_location"))
		setString(item, "conferenceName", text(itemXML, "event_metadata/conference_name"))
	} else if found := record.find("crossref/database"); len(found) > 0 {
		itemXML = found[0]
		itemType = "dataset"
		item = newItem(itemType)
		refXML = itemXML.findOne("dataset")
		metadataXML = itemXML.findOne("database_metadata")
		pubDate := []*xmlNode{}
		if refXML != nil {
			pubDate = refXML.find("database_date/publication_date")
		}
		if len(pubDate) == 0 && metadataXML != nil {
			pubDate = metadataXML.find("database_date/publication_date")
		}
		setString(item, "date", parseDate(pubDate))
		if text(refXML, "contributors") == "" {
			parseCreators(metadataXML, item, nil)
		}
		if text(metadataXML, "publisher") == "" {
			setString(item, "institution", text(metadataXML, "institution/institution_name"))
		}
	} else if found := record.find("crossref/dissertation"); len(found) > 0 {
		itemXML = found[0]
		itemType = "thesis"
		item = newItem(itemType)
		refXML = itemXML
		metadataXML = itemXML
		setString(item, "date", parseDate(itemXML.find("approval_date[1]")))
		setString(item, "university", text(itemXML, "institution/institution_name"))
		setString(item, "place", text(itemXML, "institution/institution_place"))
		if degree := text(itemXML, "degree"); degree != "" {
			setString(item, "thesisType", strings.TrimSpace(thesisTypeTrimRe.ReplaceAllString(degree, "")))
		}
	} else if found := record.find("crossref/posted_content"); len(found) > 0 {
		itemXML = found[0]
		if text(itemXML, "./@type") == "preprint" {
			itemType = "preprint"
			item = newItem(itemType)
			setString(item, "repository", text(itemXML, "group_title"))
		} else {
			itemType = "blogPost"
			item = newItem(itemType)
			setString(item, "blogTitle", text(itemXML, "institution/institution_name"))
		}
		refXML = itemXML
		metadataXML = itemXML
		setString(item, "date", parseDate(itemXML.find("posted_date")))
	} else if found := record.find("crossref/peer_review"); len(found) > 0 {
		itemXML = found[0]
		itemType = "manuscript"
		item = newItem(itemType)
		refXML = itemXML
		metadataXML = itemXML
		setString(item, "date", parseDate(itemXML.find("reviewed_date")))
		if len(itemXML.find("/contributors/anonymous")) > 0 {
			pushCreator(item, map[string]any{"lastName": "Anonymous Reviewer", "fieldMode": 1, "creatorType": "author"})
		}
		item["type"] = "peer review"
		if reviewOf := text(itemXML, "//related_item/inter_work_relation"); reviewOf != "" {
			identifierType := text(itemXML, "//related_item/inter_work_relation/@identifier-type")
			var identifier string
			switch identifierType {
			case "doi":
				identifier = `<a href="https://doi.org/` + reviewOf + `">https://doi.org/` + reviewOf + `</a>`
			case "url":
				identifier = `<a href="` + reviewOf + `">` + reviewOf + `</a>`
			default:
				identifier = reviewOf
			}
			pushNote(item, "Review of "+identifier)
		}
	} else {
		item = newItem(itemType)
	}

	if refXML == nil {
		refXML = itemXML
	}
	if metadataXML == nil {
		metadataXML = refXML
	}
	if refXML == nil {
		return nil, errUnsupported
	}

	setString(item, "abstractNote", firstText(refXML, "description", "abstract"))
	setString(item, "language", text(metadataXML, "./@language"))
	setString(item, "ISBN", text(metadataXML, "isbn"))
	setString(item, "ISSN", text(metadataXML, "issn"))
	setString(item, "publisher", text(metadataXML, "publisher/publisher_name"))
	setString(item, "edition", text(metadataXML, "edition_number"))
	if _, ok := item["volume"]; !ok {
		setString(item, "volume", text(metadataXML, "volume"))
	}

	var override map[string]any
	if itemType == "bookSection" {
		override = map[string]any{"editor": nil}
	}
	parseCreators(refXML, item, override)

	if seriesXML != nil {
		parseCreators(seriesXML, item, map[string]any{"editor": "seriesEditor"})
		seriesTitle := text(seriesXML, "titles[1]/title[1]")
		setString(item, "series", seriesTitle)
		setString(item, "seriesNumber", text(seriesXML, "series_number"))
		setString(item, "reportType", seriesTitle)
	}

	pubDate := refXML.find(`publication_date[@media_type="print"]`)
	if len(pubDate) == 0 {
		pubDate = refXML.find("publication_date")
	}
	if len(pubDate) == 0 {
		pubDate = metadataXML.find(`publication_date[@media_type="print"]`)
	}
	if len(pubDate) == 0 {
		pubDate = metadataXML.find("publication_date")
	}
	if len(pubDate) > 0 {
		setString(item, "date", parseDate(pubDate))
	}

	if pages := refXML.find("pages[1]"); len(pages) > 0 {
		pagerange := text(pages[0], "first_page[1]")
		if lastPage := text(pages[0], "last_page[1]"); lastPage != "" {
			pagerange += "-" + lastPage
		}
		item["pages"] = pagerange
	} else {
		setString(item, "pages", text(refXML, "publisher_item/item_number"))
	}

	doi := text(refXML, "doi_data/doi")
	setString(item, "DOI", doi)
	if doi != "" && !native.Schema().ValidField(itemType, "DOI") {
		if extra, _ := item["extra"].(string); extra != "" {
			item["extra"] = extra + "\nDOI: " + doi
		} else {
			item["extra"] = "DOI: " + doi
		}
		delete(item, "DOI")
	}

	setString(item, "rights", text(refXML, "program/license_ref[1]"))
	setString(item, "url", text(refXML, "doi_data/resource"))

	var titleNode *xmlNode
	if found := refXML.find("titles[1]/title[1]"); len(found) > 0 {
		titleNode = found[0]
	} else if metadataXML != nil {
		if found := metadataXML.find("titles[1]/title[1]"); len(found) > 0 {
			titleNode = found[0]
		}
	}
	if titleNode != nil {
		title := trimInternal(removeUnsupportedMarkup(innerXML(titleNode)))
		var subtitle string
		if found := refXML.find("titles[1]/subtitle[1]"); len(found) > 0 {
			subtitle = trimInternal(removeUnsupportedMarkup(innerXML(found[0])))
		}
		if subtitle != "" {
			title = trailingColonRe.ReplaceAllString(title, "") + ": " + subtitle
		}
		item["title"] = spaceSubRe.ReplaceAllString(title, "<$1>")
	}
	if title, _ := item["title"].(string); title == "" {
		item["title"] = "[No title found]"
	}

	fixEncoding(item)
	return item, nil
}

func firstOf(node *xmlNode, paths ...string) *xmlNode {
	if node == nil {
		return nil
	}
	for _, path := range paths {
		if found := node.findOne(path); found != nil {
			return found
		}
	}
	return nil
}

func firstText(node *xmlNode, paths ...string) string {
	if node == nil {
		return ""
	}
	for _, path := range paths {
		if value := text(node, path); value != "" {
			return value
		}
	}
	return ""
}

var errUnsupported = errors.New("unixref: unsupported record type")

func Parse(input string) ([]map[string]any, error) {
	doc, err := parseXML(input)
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for _, record := range doc.find("//doi_records/doi_record") {
		if message := text(record, "crossref/error"); message != "" {
			return nil, &queryError{message: message}
		}
		item, err := parseRecord(record)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

type queryError struct {
	message string
}

func (e *queryError) Error() string {
	return e.message
}

func importData(_ context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	items, err := Parse(in.Text)
	if err != nil {
		return nil, err
	}
	return &native.ImportOutput{Items: native.APIJSONAll(items)}, nil
}
