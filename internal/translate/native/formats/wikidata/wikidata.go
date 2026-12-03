package wikidata

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"gotero/internal/cite"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	id       = "51e5355d-9974-484f-80b9-f84d2b55782e"
	label    = "Wikidata QuickStatements"
	target   = "txt"
	priority = 100
)

var typeMapping = map[string]string{
	"artwork":             "Q838948",
	"audioRecording":      "Q30070318",
	"bill":                "Q686822",
	"blogPost":            "Q17928402",
	"book":                "Q3331189",
	"bookSection":         "Q1980247",
	"case":                "Q2334719",
	"computerProgram":     "Q40056",
	"conferencePaper":     "Q23927052",
	"dictionaryEntry":     "Q30070414",
	"document":            "Q49848",
	"email":               "Q30070439",
	"encyclopediaArticle": "Q17329259",
	"film":                "Q11424",
	"forumPost":           "Q7216866",
	"hearing":             "Q30070550",
	"instantMessage":      "Q30070565",
	"interview":           "Q178651",
	"journalArticle":      "Q13442814",
	"letter":              "Q133492",
	"magazineArticle":     "Q30070590",
	"manuscript":          "Q87167",
	"map":                 "Q4006",
	"newspaperArticle":    "Q5707594",
	"patent":              "Q253623",
	"podcast":             "Q24634210",
	"presentation":        "Q604733",
	"radioBroadcast":      "Q1555508",
	"report":              "Q10870555",
	"statute":             "Q820655",
	"thesis":              "Q1266946",
	"tvBroadcast":         "Q15416",
	"videoRecording":      "Q30070675",
	"webpage":             "Q36774",
	"dataset":             "Q1172284",
	"figure":              "Q30070753",
	"musical_score":       "Q187947",
	"pamphlet":            "Q190399",
	"review":              "Q265158",
	"review-book":         "Q637866",
	"treaty":              "Q131569",
}

var propertyMapping = [][2]string{
	{"P356", "DOI"},
	{"P953", "url"},
	{"P478", "volume"},
	{"P433", "issue"},
	{"P304", "pages"},
	{"P1104", "numPages"},
	{"P393", "edition"},
}

var nonStringProperties = map[string]bool{"P1104": true}

var languageMapping = map[string]string{
	"en": "Q1860", "zh": "Q7850", "ru": "Q7737", "fr": "Q150", "ja": "Q5287",
	"de": "Q188", "es": "Q1321", "sr": "Q9299", "pl": "Q809", "cs": "Q9056",
	"it": "Q652", "cy": "Q9309", "pt": "Q5146", "nl": "Q7411", "sv": "Q9027",
	"ar": "Q13955", "ko": "Q9176", "hu": "Q9067", "da": "Q9035", "fi": "Q1412",
	"eu": "Q8752", "he": "Q9288", "la": "Q397", "nb": "Q25167", "no": "Q9043",
	"el": "Q9129", "tr": "Q256", "ca": "Q7026", "sl": "Q9063", "ro": "Q7913",
	"is": "Q294", "grc": "Q35497", "uk": "Q8798", "fa": "Q9168", "hy": "Q8785",
	"ta": "Q5885",
}

var identifierMapping = map[string]string{
	"PMID":            "P698",
	"PMCID":           "P932",
	"JSTOR ID":        "P888",
	"arXiv":           "P818",
	"Open Library ID": "P648",
	"OCLC":            "P243",
	"IMDb ID":         "P345",
	"Google-Books-ID": "P675",
	"OpenAlex":        "P10283",
	"CorpusID":        "P8299",
	"WOS":             "P8372",
	"MAG":             "P6366",
}

var (
	pagesRangeRe  = regexp.MustCompile(`^(\d+)[–-](\d+)$`)
	itemTypeRe    = regexp.MustCompile(`itemType: ([\w-]+)($|\n)`)
	upperCaseRe   = regexp.MustCompile(`[A-Z]`)
	qidRe         = regexp.MustCompile(`(?m)^QID: `)
	propertyKeyRe = regexp.MustCompile(`^P\d+$`)
	entityValueRe = regexp.MustCompile(`^Q\d+$`)
)

func init() {
	native.Register(native.Format{
		ID:       id,
		Label:    label,
		Target:   target,
		Priority: priority,
		Export:   exportData,
	})
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	parser, err := cite.NewDateParser("en-US")
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, item := range in.Items {
		if extra := field(item, "extra"); extra != "" && qidRe.MatchString(extra) {
			continue
		}
		out.WriteString(itemToQuickStatements(item, parser))
	}
	return out.String(), nil
}

func itemToQuickStatements(source translate.Item, parser *cite.DateParser) string {
	item := translate.Item{}
	for key, value := range source {
		item[key] = value
	}
	statements := []string{"CREATE"}
	add := func(args ...string) {
		statements = append(statements, "LAST\t"+strings.Join(args, "\t"))
	}

	pages := field(item, "pages")
	if pages != "" && field(item, "numPages") == "" {
		if match := pagesRangeRe.FindStringSubmatch(pages); match != nil {
			first, _ := strconv.Atoi(match[1])
			last, _ := strconv.Atoi(match[2])
			setField(item, "numPages", strconv.Itoa(last-first+1))
		}
	}
	if edition := field(item, "edition"); edition != "" {
		if parsed, ok := leadingInt(edition); ok {
			if parsed == 1 {
				setField(item, "edition", "")
			} else {
				setField(item, "edition", strconv.Itoa(parsed))
			}
		} else {
			setField(item, "edition", "")
		}
	}

	itemType, _ := item["itemType"].(string)
	if extra := field(item, "extra"); extra != "" {
		if match := itemTypeRe.FindStringSubmatch(extra); match != nil {
			itemType = match[1]
		}
	}
	if qid, ok := typeMapping[itemType]; ok {
		add("P31", qid)
	}

	description := upperCaseRe.ReplaceAllStringFunc(itemType, func(match string) string {
		return " " + strings.ToLower(match)
	})
	switch {
	case field(item, "publicationTitle") != "" && (itemType == "journalArticle" || itemType == "magazineArticle" || itemType == "newspaperArticle"):
		description += " from '" + field(item, "publicationTitle") + "'"
	case field(item, "proceedingsTitle") != "" && itemType == "conferencePaper":
		description += " from '" + field(item, "proceedingsTitle") + "'"
	case field(item, "bookTitle") != "" && itemType == "bookSection":
		description += " from '" + field(item, "bookTitle") + "'"
	case field(item, "encyclopediaTitle") != "" && itemType == "encyclopediaArticle":
		description += " from '" + field(item, "encyclopediaTitle") + "'"
	case field(item, "university") != "" && itemType == "thesis":
		description += " from '" + field(item, "university") + "'"
	}
	if date := field(item, "date"); date != "" {
		if year := parser.StrToDate(date).Year; year != "" {
			description += " published in " + year
		}
	}
	add("Den", `"`+description+`"`)

	for _, mapping := range propertyMapping {
		value := field(item, mapping[1])
		if value == "" {
			continue
		}
		if nonStringProperties[mapping[0]] {
			add(mapping[0], value)
			continue
		}
		add(mapping[0], `"`+value+`"`)
	}

	index := 1
	if creators, ok := item["creators"].([]any); ok {
		for _, raw := range creators {
			creator, _ := raw.(map[string]any)
			value := creatorLastName(creator)
			if firstName := textValue(creator["firstName"]); firstName != "" {
				value = firstName + " " + value
			}
			if textValue(creator["creatorType"]) == "author" {
				add("P2093", `"`+value+`"`, "P1545", `"`+strconv.Itoa(index)+`"`)
				index++
			}
		}
	}

	if date := field(item, "date"); date != "" {
		formatted := strToISO(parser, date)
		switch len(formatted) {
		case 4:
			formatted += "-00-00T00:00:00Z/9"
		case 7:
			formatted += "-00T00:00:00Z/10"
		case 10:
			formatted += "T00:00:00Z/11"
		default:
			formatted += "/11"
		}
		add("P577", "+"+formatted)
	}

	dependingWork := false
	switch itemType {
	case "bookSection", "conferencePaper", "dictionaryEntry", "encyclopediaArticle",
		"journalArticle", "magazineArticle", "newspaperArticle":
		dependingWork = true
	}
	if isbn := field(item, "ISBN"); isbn != "" && !dependingWork {
		digits := strings.ReplaceAll(isbn, "-", "")
		if len(digits) == 13 {
			add("P212", `"`+isbn+`"`)
		}
		if len(digits) == 10 {
			add("P957", `"`+isbn+`"`)
		}
	}

	title := field(item, "title")
	if title == "" {
		title = "undefined"
	}
	add("Lmul", `"`+title+`"`)

	language := strings.ToLower(field(item, "language"))
	if qid, ok := languageMapping[language]; ok && language != "" {
		add("L"+language, `"`+title+`"`)
		add("P1476", language+`:"`+title+`"`)
		add("P407", qid)
	} else {
		add("Len", `"`+title+`"`)
		add("P1476", `und:"`+title+`"`)
	}

	if extra := field(item, "extra"); extra != "" {
		for _, line := range strings.Split(extra, "\n") {
			colon := strings.Index(line, ":")
			if colon < 0 {
				continue
			}
			key := line[:colon]
			value := strings.TrimSpace(line[colon+1:])
			if property, ok := identifierMapping[key]; ok {
				add(property, `"`+value+`"`)
			}
			if propertyKeyRe.MatchString(key) {
				if entityValueRe.MatchString(value) {
					add(key, value)
				} else {
					add(key, `"`+value+`"`)
				}
			}
		}
	}

	return strings.Join(statements, "\n") + "\n"
}

func setField(item translate.Item, key, value string) {
	item[key] = value
}

func leadingInt(value string) (int, bool) {
	index := 0
	for index < len(value) && value[index] >= '0' && value[index] <= '9' {
		index++
	}
	if index == 0 {
		return 0, false
	}
	parsed, err := strconv.Atoi(value[:index])
	if err != nil {
		return 0, false
	}
	return parsed, true
}

func creatorLastName(creator map[string]any) string {
	if lastName := textValue(creator["lastName"]); lastName != "" {
		return lastName
	}
	return textValue(creator["name"])
}

func strToISO(parser *cite.DateParser, value string) string {
	date := parser.StrToDate(value)
	if date.Year == "" {
		return ""
	}
	out := lpad(date.Year, 4)
	if date.HasMonth {
		out += "-" + lpad(strconv.Itoa(date.Month+1), 2)
		if date.HasDay && date.Day != 0 {
			out += "-" + lpad(strconv.Itoa(date.Day), 2)
		}
	}
	return out
}

func lpad(value string, length int) string {
	for len(value) < length {
		value = "0" + value
	}
	return value
}

func field(item translate.Item, name string) string {
	if value := textValue(item[name]); value != "" {
		return value
	}
	itemType, _ := item["itemType"].(string)
	table := native.Schema()
	for _, candidate := range table.Fields(itemType) {
		if candidate == name {
			continue
		}
		if table.BaseField(itemType, candidate) != name {
			continue
		}
		if value := textValue(item[candidate]); value != "" {
			return value
		}
	}
	return ""
}

func textValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	}
	return ""
}
