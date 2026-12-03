package primo

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"gotero/internal/translate/native"
)

const formatID = "efd737c9-a227-4113-866e-d57fbc0684ca"

var (
	titleColonRe       = regexp.MustCompile(`\s*:`)
	titleSlashRe       = regexp.MustCompile(` / [^/]+$`)
	eightDigitsRe      = regexp.MustCompile(`\d\d\d\d\d\d\d\d`)
	digitsRe           = regexp.MustCompile(`\d+`)
	seriesNumberRe     = regexp.MustCompile(`^(.*);\s*(\d+)`)
	subjectSplitRe     = regexp.MustCompile(` (?:/|--|;) `)
	publisherCleanRe   = regexp.MustCompile(`,\s*c?\d+|[()[\]]`)
	publisherQuoteRe   = regexp.MustCompile(`^\s*"|,?"\s*$`)
	urlInLinkRe        = regexp.MustCompile(`\$\$U(.+?)\$\$`)
	callNumberBrowseRe = regexp.MustCompile(`\$\$D(.+?)\$`)
	callNumberLccRe    = regexp.MustCompile(`\$\$2\(?(.+?)(?:\s*\))?\$`)
	sourceLibraryRe    = regexp.MustCompile(`^(?:\$\$V)?(?:\d+)?(.+?)_`)
	permalinkRe        = regexp.MustCompile(`href="(.+?)"`)
	stripAuthorityRe   = regexp.MustCompile(`^(.*)\$\$Q(.*)$`)
	stripYearsRe       = regexp.MustCompile(`\s*,?\s*\(?\d{4}-?(\d{4}|\.{3})?\)?`)
	stripTypeRe        = regexp.MustCompile(`(\s*,?\s*[[(][^()]*[\])])+$`)
	stripColonRe       = regexp.MustCompile(`\s*:\s+`)
	stripNLRRe         = regexp.MustCompile(`\bNLR10::.*`)
	stripZeroRe        = regexp.MustCompile(`\$\$0.*`)
	stripEightRe       = regexp.MustCompile(`\$\$8.*`)
	creatorSplitRe     = regexp.MustCompile(`\s*;\s*`)
	creatorLangRe      = regexp.MustCompile(`\$\$8(\w+)`)
	numPagesRe         = regexp.MustCompile(`(?i)\[?\b((?:[ivxlcdm\d]+[ \-,]*)+)\]?\s+[fps]\b`)
	pageRangeExtraRe   = regexp.MustCompile(`[ \-,]+`)
	htmlEntityRe       = regexp.MustCompile(`&(?:amp|lt|gt|quot|apos|nbsp|#\d+|#x[0-9a-fA-F]+);`)
)

var htmlEntities = map[string]string{
	"&amp;":  "&",
	"&lt;":   "<",
	"&gt;":   ">",
	"&quot;": `"`,
	"&apos;": "'",
	"&nbsp;": " ",
}

func init() {
	native.Register(native.Format{
		ID:       formatID,
		Label:    "Primo Normalized XML",
		Target:   "xml",
		Priority: 100,
		Detect:   detect,
		Import:   importData,
	})
}

func detect(text string) bool {
	if len(text) > 1000 {
		text = text[:1000]
	}
	return strings.Contains(text, "http://www.exlibrisgroup.com/xsd/primo/primo_nm_bib")
}

func unescapeHTML(s string) string {
	return htmlEntityRe.ReplaceAllStringFunc(s, func(m string) string {
		if v, ok := htmlEntities[m]; ok {
			return v
		}
		if strings.HasPrefix(m, "&#x") || strings.HasPrefix(m, "&#X") {
			return decodeEntityNumber(m[3:len(m)-1], 16)
		}
		if strings.HasPrefix(m, "&#") {
			return decodeEntityNumber(m[2:len(m)-1], 10)
		}
		return m
	})
}

func decodeEntityNumber(digits string, base int) string {
	value := 0
	for i := 0; i < len(digits); i++ {
		c := digits[i]
		var d int
		switch {
		case c >= '0' && c <= '9':
			d = int(c - '0')
		case base == 16 && c >= 'a' && c <= 'f':
			d = int(c-'a') + 10
		case base == 16 && c >= 'A' && c <= 'F':
			d = int(c-'A') + 10
		default:
			return ""
		}
		value = value*base + d
	}
	return string(rune(value))
}

func itemTypeFor(value string) string {
	switch strings.ToLower(value) {
	case "book", "buch", "ebook", "pbook", "pbooks", "print_book", "books", "score", "journal":
		return "book"
	case "book_chapter":
		return "bookSection"
	case "audio", "audios", "sound_recording":
		return "audioRecording"
	case "video", "videos", "dvd":
		return "videoRecording"
	case "computer_file":
		return "computerProgram"
	case "report":
		return "report"
	case "webpage":
		return "webpage"
	case "article", "review":
		return "journalArticle"
	case "thesis", "dissertation", "dissertations":
		return "thesis"
	case "archive_manuscript", "archival_materials", "manuscripts", "archival_material_manuscript", "object":
		return "manuscript"
	case "map", "maps":
		return "map"
	case "reference_entry":
		return "encyclopediaArticle"
	case "image", "images":
		return "artwork"
	case "newspaper_article":
		return "newspaperArticle"
	case "conference_proceeding", "conference_proceedings":
		return "conferencePaper"
	}
	return "document"
}

func stripAuthor(value string) string {
	if m := stripAuthorityRe.FindStringSubmatch(value); m != nil {
		value = m[2]
	}
	value = stripYearsRe.ReplaceAllString(value, "")
	value = stripTypeRe.ReplaceAllString(value, "")
	value = stripColonRe.ReplaceAllString(value, " ")
	value = stripNLRRe.ReplaceAllString(value, "")
	value = stripZeroRe.ReplaceAllString(value, "")
	value = stripEightRe.ReplaceAllString(value, "")
	return value
}

var (
	dashCharsRe = regexp.MustCompile(`[\x{002D}\x{00AD}\x{2010}-\x{2015}\x{2043}\x{2212}]+`)
	isbnSpaceRe = regexp.MustCompile(`\s+`)
	isbnScanRe  = regexp.MustCompile(`\b(?:97[89]\s*(?:\d\s*){9}\d|(?:\d\s*){9}[\dX])\b`)
	issnScanRe  = regexp.MustCompile(`\b(?:\d\s*){7}[\dX]\b`)
)

func atoiDigit(c byte) int {
	if c == 'X' {
		return 10
	}
	return int(c - '0')
}

func isValidISBN(candidate string) bool {
	switch len(candidate) {
	case 10:
		sum := 0
		for i := 0; i < 9; i++ {
			sum += atoiDigit(candidate[i]) * (10 - i)
		}
		sum += atoiDigit(candidate[9])
		return sum%11 == 0
	case 13:
		sum := 0
		for i := 0; i < 12; i += 2 {
			sum += atoiDigit(candidate[i])
		}
		for i := 1; i < 12; i += 2 {
			sum += atoiDigit(candidate[i]) * 3
		}
		sum += atoiDigit(candidate[12])
		return sum%10 == 0
	}
	return false
}

func cleanISBN(value string) string {
	cleaned := dashCharsRe.ReplaceAllString(strings.ToUpper(value), "")
	for _, match := range isbnScanRe.FindAllString(cleaned, -1) {
		candidate := isbnSpaceRe.ReplaceAllString(match, "")
		if isValidISBN(candidate) {
			return candidate
		}
	}
	return ""
}

func cleanISSN(value string) string {
	cleaned := dashCharsRe.ReplaceAllString(strings.ToUpper(value), "")
	for _, match := range issnScanRe.FindAllString(cleaned, -1) {
		candidate := isbnSpaceRe.ReplaceAllString(match, "")
		sum := 0
		for i := 0; i < 7; i++ {
			sum += atoiDigit(candidate[i]) * (8 - i)
		}
		sum += atoiDigit(candidate[7])
		if sum%11 == 0 {
			return candidate[:4] + "-" + candidate[4:]
		}
	}
	return ""
}

func extractNumPages(value string) string {
	m := numPagesRe.FindStringSubmatch(value)
	if m == nil {
		return ""
	}
	cleaned := pageRangeExtraRe.ReplaceAllString(strings.TrimSpace(m[1]), "+")
	return strings.ToLower(cleaned)
}

func fetchCreators(item map[string]any, creators []*xmlNode, creatorType string, splitGuidance map[string]string) {
	filterByLanguage := ""
	for _, node := range creators {
		parts := creatorSplitRe.Split(unescapeHTML(node.textContent()), -1)
		for _, part := range parts {
			if m := creatorLangRe.FindStringSubmatch(part); m != nil {
				if filterByLanguage == "" {
					filterByLanguage = m[1]
				} else if filterByLanguage != m[1] {
					continue
				}
			}
			candidate := strings.ReplaceAll(stripAuthor(part), ".", "")
			guidance := splitGuidance[strings.ToLower(candidate)]
			if guidance == "" {
				guidance = candidate
			}
			creator := cleanAuthor(guidance, creatorType, true)
			if creator["firstName"] == "" {
				delete(creator, "firstName")
				creator["fieldMode"] = 1
			}
			list, _ := item["creators"].([]any)
			item["creators"] = append(list, creator)
		}
	}
}

func dedupe(values []string) []string {
	out := []string{}
	for _, value := range values {
		found := false
		for _, existing := range out {
			if existing == value {
				found = true
				break
			}
		}
		if !found {
			out = append(out, value)
		}
	}
	return out
}

func Parse(text string) ([]map[string]any, error) {
	doc, err := parseXML(text)
	if err != nil {
		return nil, err
	}

	itemTypeValue := valueOf(doc, "//p:display/p:type")
	if itemTypeValue == "" {
		itemTypeValue = valueOf(doc, "//p:facets/p:rsrctype")
	}
	if itemTypeValue == "" {
		itemTypeValue = valueOf(doc, "//p:search/p:rsrctype")
	}
	if itemTypeValue == "" {
		return nil, errors.New("Could not locate item type")
	}

	item := map[string]any{
		"itemType": itemTypeFor(itemTypeValue),
		"creators": []any{},
		"tags":     []any{},
		"notes":    []any{},
	}
	itemType, _ := item["itemType"].(string)
	if itemType == "document" {
		if risType := valueOf(doc, "//p:addata/p:ristype"); strings.ToUpper(risType) == "THES" {
			item["itemType"] = "thesis"
			itemType = "thesis"
		}
	}

	if title := valueOf(doc, "//p:display/p:title"); title != "" {
		title = unescapeHTML(title)
		title = titleColonRe.ReplaceAllString(title, ":")
		title = titleSlashRe.ReplaceAllString(title, "")
		item["title"] = title
	}

	creators := doc.find("//p:display/p:creator")
	contributors := doc.find("//p:display/p:contributor")
	if len(creators) == 0 && len(contributors) > 0 {
		creators = contributors
		contributors = nil
	}

	splitGuidance := map[string]string{}
	for _, node := range doc.find("//p:addata/p:addau|//p:addata/p:au") {
		author := stripAuthor(node.textContent())
		if !strings.Contains(author, ",") {
			continue
		}
		fields := strings.Split(author, ",")
		if len(fields) > 2 {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(fields[1])) + " " + strings.ToLower(strings.TrimSpace(fields[0]))
		splitGuidance[strings.ReplaceAll(name, ".", "")] = author
	}

	fetchCreators(item, creators, "author", splitGuidance)
	fetchCreators(item, contributors, "contributor", splitGuidance)

	if place := valueOf(doc, "//p:addata/p:cop"); place != "" {
		item["place"] = place
	}
	publisher := valueOf(doc, "//p:addata/p:pub")
	if publisher == "" {
		publisher = valueOf(doc, "//p:display/p:publisher")
	}
	if publisher != "" {
		publisher = publisherCleanRe.ReplaceAllString(publisher, "")
		publisher = publisherQuoteRe.ReplaceAllString(publisher, "")
		item["publisher"] = publisher
		pubplace := strings.Split(unescapeHTML(publisher), " : ")
		if len(pubplace) > 1 {
			possiblePlace := pubplace[0]
			if place, _ := item["place"].(string); place == "" {
				item["publisher"] = publisherQuoteRe.ReplaceAllString(pubplace[1], "")
				item["place"] = possiblePlace
			}
			if place, _ := item["place"].(string); place != "" && place == possiblePlace {
				item["publisher"] = publisherQuoteRe.ReplaceAllString(pubplace[1], "")
			}
		}
		if place, _ := item["place"].(string); place != "" {
			cleanedPublisher, _ := item["publisher"].(string)
			if strings.HasPrefix(cleanedPublisher, place) {
				item["publisher"] = cleanedPublisher[len(place):]
			}
		}
	}

	date := valueOf(doc, "//p:addata/p:date")
	if date == "" {
		date = valueOf(doc, "//p:addata/p:risdate")
	}
	if date != "" && eightDigitsRe.MatchString(date) {
		item["date"] = date[0:4] + "-" + date[4:6] + "-" + date[6:8]
	} else {
		creationDate := valueOf(doc, "//p:display/p:creationdate|//p:search/p:creationdate")
		if m := digitsRe.FindString(creationDate); m != "" {
			item["date"] = m
		}
	}

	if language := valueOf(doc, "(//p:display/p:language|//p:facets/p:language)[1]"); language != "" {
		item["language"] = language
	}

	if pages := valueOf(doc, "//p:display/p:format"); itemType == "book" && pages != "" && digitsRe.MatchString(pages) {
		item["numPages"] = extractNumPages(pages)
	}

	if series := valueOf(doc, "(//p:addata/p:seriestitle)[1]"); series != "" {
		item["series"] = series
		if m := seriesNumberRe.FindStringSubmatch(series); m != nil {
			item["series"] = strings.TrimSpace(m[1])
			item["seriesNumber"] = m[2]
		}
	}

	if isbn := valueOf(doc, "//p:addata/p:isbn"); isbn != "" {
		item["ISBN"] = cleanISBN(isbn)
	}
	if issn := valueOf(doc, "//p:addata/p:issn"); issn != "" {
		item["ISSN"] = cleanISSN(issn)
	}

	locators := valueOf(doc, "//p:display/p:identifier")
	_, hasISBN := item["ISBN"]
	_, hasISSN := item["ISSN"]
	if !hasISBN && !hasISSN && locators != "" {
		item["ISBN"] = cleanISBN(locators)
		item["ISSN"] = cleanISSN(locators)
	}

	if edition := valueOf(doc, "//p:display/p:edition"); edition != "" {
		item["edition"] = edition
	}

	subjects := doc.find("//p:display/p:subject")
	if len(subjects) == 0 {
		subjects = doc.find("//p:search/p:subject")
	}
	for _, subject := range subjects {
		chain := trimInternal(subject.textContent())
		for _, tag := range subjectSplitRe.Split(chain, -1) {
			list, _ := item["tags"].([]any)
			item["tags"] = append(list, tag)
		}
	}

	abstract := valueOf(doc, "//p:display/p:description")
	if abstract == "" {
		abstract = valueOf(doc, "//p:addata/p:abstract")
	}
	if abstract != "" {
		item["abstractNote"] = unescapeHTML(abstract)
	}

	if doi := valueOf(doc, "//p:addata/p:doi"); doi != "" {
		item["DOI"] = doi
	}
	if issue := valueOf(doc, "//p:addata/p:issue"); issue != "" {
		item["issue"] = issue
	}
	if volume := valueOf(doc, "//p:addata/p:volume"); volume != "" {
		item["volume"] = volume
	}
	if publicationTitle := valueOf(doc, "//p:addata/p:jtitle"); publicationTitle != "" {
		item["publicationTitle"] = publicationTitle
	}
	if itemType != "book" {
		if bookTitle := valueOf(doc, "//p:addata/p:btitle"); bookTitle != "" {
			item["bookTitle"] = bookTitle
		}
	}

	startPage := valueOf(doc, "//p:addata/p:spage")
	endPage := valueOf(doc, "//p:addata/p:epage")
	overallPages := valueOf(doc, "//p:addata/p:pages")
	pageRangeTypes := map[string]bool{
		"journalArticle": true, "magazineArticle": true, "newspaperArticle": true,
		"dictionaryEntry": true, "encyclopediaArticle": true, "conferencePaper": true,
	}
	switch {
	case startPage != "" && endPage != "":
		item["pages"] = startPage + "\u2013" + endPage
	case overallPages != "":
		if pageRangeTypes[itemType] {
			item["pages"] = overallPages
		} else {
			item["numPages"] = overallPages
		}
	case startPage != "":
		item["pages"] = startPage
	case endPage != "":
		item["pages"] = endPage
	}

	if link := valueOf(doc, "//p:links/p:linktorsrc"); strings.Contains(link, "$$U") {
		if m := urlInLinkRe.FindStringSubmatch(link); m != nil {
			item["url"] = m[1]
		}
	}

	if findingAid := valueOf(doc, "//p:links/p:linktofa"); strings.Contains(findingAid, "$$U") {
		if m := urlInLinkRe.FindStringSubmatch(findingAid); m != nil {
			attachments, _ := item["attachments"].([]any)
			item["attachments"] = append(attachments, map[string]any{
				"url":      m[1],
				"title":    "Finding Aid",
				"snapshot": false,
			})
		}
	}

	callNumbers := []string{}
	for _, node := range doc.find("//p:browse/p:callnumber") {
		if m := callNumberBrowseRe.FindStringSubmatch(node.textContent()); m != nil {
			callNumbers = append(callNumbers, m[1])
		}
	}
	if len(callNumbers) == 0 {
		for _, node := range doc.find("//p:display/p:availlibrary|//p:delivery/p:bestlocation/p:callNumber") {
			if m := callNumberLccRe.FindStringSubmatch(node.textContent()); m != nil {
				callNumbers = append(callNumbers, m[1])
			} else {
				callNumbers = append(callNumbers, node.textContent())
			}
		}
	}
	if len(callNumbers) > 0 {
		item["callNumber"] = strings.Join(dedupe(callNumbers), ", ")
	}

	source := valueOf(doc, "//p:delivery/p:bestlocation/p:organization")
	if source == "" {
		source = valueOf(doc, "//p:control/p:sourceid")
	}
	library := ""
	if source != "" {
		if m := sourceLibraryRe.FindStringSubmatch(source); m != nil {
			library = m[1]
		}
	}
	if library == "HVD" {
		if hollis := valueOf(doc, "//p:display/p:lds01"); hollis != "" {
			item["extra"] = "HOLLIS number: " + hollis
		}
		for _, node := range doc.find("//p:display/p:lds03") {
			if m := permalinkRe.FindStringSubmatch(node.textContent()); m != nil {
				attachments, _ := item["attachments"].([]any)
				item["attachments"] = append(attachments, map[string]any{
					"url":      m[1],
					"title":    "HOLLIS Permalink",
					"mimeType": "text/html",
					"snapshot": false,
				})
			}
		}
	}

	for name, value := range item {
		text, ok := value.(string)
		if !ok {
			continue
		}
		text = strings.TrimSpace(text)
		if text == "" {
			delete(item, name)
			continue
		}
		item[name] = text
	}

	return []map[string]any{item}, nil
}

func importData(_ context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	items, err := Parse(in.Text)
	if err != nil {
		return nil, err
	}
	its, atts := native.APIJSONAllWithAttachments(items)
	return &native.ImportOutput{Items: its, Attachments: atts}, nil
}
