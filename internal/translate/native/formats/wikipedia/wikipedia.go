package wikipedia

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
	id       = "3f50aaac-7acc-4350-acd0-59cb77faf620"
	label    = "Wikipedia Citation Templates"
	target   = "txt"
	priority = 100
)

var fieldMap = [][2]string{
	{"edition", "edition"},
	{"publisher", "publisher"},
	{"doi", "DOI"},
	{"isbn", "ISBN"},
	{"issn", "ISSN"},
	{"conference", "conferenceName"},
	{"volume", "volume"},
	{"issue", "issue"},
	{"pages", "pages"},
	{"number", "episodeNumber"},
}

var typeMap = map[string]string{
	"book":                "Cite book",
	"bookSection":         "Cite book",
	"journalArticle":      "Cite journal",
	"magazineArticle":     "Cite news",
	"newspaperArticle":    "Cite news",
	"thesis":              "Cite paper",
	"letter":              "Cite",
	"manuscript":          "Cite book",
	"interview":           "Cite interview",
	"film":                "Cite AV media",
	"artwork":             "Cite",
	"webpage":             "Cite web",
	"report":              "Cite conference",
	"bill":                "Cite",
	"hearing":             "Cite",
	"patent":              "Cite",
	"statute":             "Cite",
	"email":               "Cite email",
	"map":                 "Cite",
	"blogPost":            "Cite web",
	"instantMessage":      "Cite",
	"forumPost":           "Cite web",
	"audioRecording":      "Cite",
	"presentation":        "Cite paper",
	"videoRecording":      "Cite AV media",
	"tvBroadcast":         "Cite episode",
	"radioBroadcast":      "Cite episode",
	"podcast":             "Cite podcast",
	"computerProgram":     "Cite",
	"conferencePaper":     "Cite conference",
	"document":            "Cite",
	"encyclopediaArticle": "Cite encyclopedia",
	"dictionaryEntry":     "Cite encyclopedia",
}

var creatorTypeLabels = map[string]string{
	"author": "Author", "contributor": "Contributor", "editor": "Editor",
	"translator": "Translator", "seriesEditor": "Series Editor",
	"interviewee": "Interview With", "interviewer": "Interviewer",
	"director": "Director", "scriptwriter": "Scriptwriter",
	"producer": "Producer", "castMember": "Cast Member", "sponsor": "Sponsor",
	"counsel": "Counsel", "inventor": "Inventor", "attorneyAgent": "Attorney/Agent",
	"recipient": "Recipient", "performer": "Performer", "composer": "Composer",
	"wordsBy": "Words By", "cartographer": "Cartographer", "programmer": "Programmer",
	"artist": "Artist", "commenter": "Commenter", "presenter": "Presenter",
	"guest": "Guest", "podcaster": "Podcaster", "reviewedAuthor": "Reviewed Author",
	"cosponsor": "Cosponsor", "bookAuthor": "Book Author",
	"originalCreator": "Original Creator", "host": "Host", "narrator": "Narrator",
	"executiveProducer": "Executive Producer", "seriesCreator": "Series Creator",
	"chair": "Chair", "organizer": "Organizer", "creator": "Creator",
}

var (
	pageSeparatorRe = regexp.MustCompile(`[^0-9]+`)
	pmidExtraRe     = regexp.MustCompile(`(?m)^PMID\s*:\s*([0-9]+)`)
	pmcExtraRe      = regexp.MustCompile(`(?m)^PMCID\s*:\s*((?:PMC)?[0-9]+)`)
	pmidURLRe       = regexp.MustCompile(`(?i)www\.ncbi\.nlm\.nih\.gov/pubmed/([0-9]+)`)
	pmcURLRe        = regexp.MustCompile(`(?i)www\.ncbi\.nlm\.nih\.gov/pmc/articles/((?:PMC)?[0-9]+)`)
	jstorURLRe      = regexp.MustCompile(`(?i)www\.jstor\.org/stable/([^?#]+)`)
)

type creator struct {
	last        string
	first       string
	hasFirst    bool
	creatorType string
}

type sheet struct {
	keys   []string
	values map[string]any
}

func newSheet() *sheet {
	return &sheet{values: map[string]any{}}
}

func (s *sheet) set(key string, value any) {
	if _, ok := s.values[key]; !ok {
		s.keys = append(s.keys, key)
	}
	s.values[key] = value
}

func (s *sheet) text(key string) string {
	value, _ := s.values[key].(string)
	return value
}

func init() {
	native.Register(native.Format{
		ID:             id,
		Label:          label,
		Target:         target,
		Priority:       priority,
		DisplayOptions: map[string]any{"exportCharset": "UTF-8"},
		Export:         exportData,
	})
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	parser, err := cite.NewDateParser("en-US")
	if err != nil {
		return "", err
	}
	var out strings.Builder
	first := true
	for _, item := range in.Items {
		properties := itemProperties(item, parser)
		if !first {
			out.WriteString("\r\n")
		}
		first = false
		out.WriteString("{{")
		out.WriteString(templateType(item))
		for _, key := range properties.keys {
			if key == "authors" {
				authors, _ := properties.values[key].([]author)
				indexed := len(authors) > 1
				for i, entry := range authors {
					index := ""
					if i != 0 || indexed {
						index = strconv.Itoa(i + 1)
					}
					last := entry.last
					if last == "" {
						last = "undefined"
					}
					out.WriteString("| last" + index + " = " + last)
					if entry.first != "" {
						out.WriteString("| first" + index + " = " + entry.first)
					}
				}
				continue
			}
			value := properties.text(key)
			if value == "" {
				continue
			}
			out.WriteString("| " + key + " = " + escapeWiki(value))
		}
		out.WriteString("}}")
	}
	return out.String(), nil
}

type author struct {
	last  string
	first string
}

func templateType(item translate.Item) string {
	itemType, _ := item["itemType"].(string)
	if name, ok := typeMap[itemType]; ok {
		return name
	}
	return "Cite"
}

func itemProperties(item translate.Item, parser *cite.DateParser) *sheet {
	itemType, _ := item["itemType"].(string)
	kind := templateType(item)
	properties := newSheet()

	for _, mapping := range fieldMap {
		if value := field(item, mapping[1]); value != "" {
			properties.set(mapping[0], value)
		}
	}

	creators := creatorList(item)
	if len(creators) > 0 {
		switch kind {
		case "Cite episode":
			properties.set("credits", formatAuthors(creators, true))
		case "Cite AV media":
			properties.set("people", "")
			properties.set("people", formatFirstAuthor(creators, true))
			rest := creators[1:]
			if len(rest) > 0 {
				properties.set("people", properties.text("people")+", "+formatAuthors(rest, true))
			}
			if medium := field(item, "type"); medium != "" {
				properties.set("medium", medium)
			}
		case "Cite email":
			var authors []creator
			for _, entry := range creators {
				if entry.creatorType == "author" {
					authors = append(authors, entry)
				}
			}
			if len(authors) > 0 {
				properties.set("author", formatFirstAuthor(authors, false))
				if rest := authors[1:]; len(rest) > 0 {
					properties.set("author", properties.text("author")+", "+formatAuthors(rest, false))
				}
			}
		case "Cite interview":
			var interviewers, translators, interviewees []creator
			for _, entry := range creators {
				switch entry.creatorType {
				case "translator":
					translators = append(translators, entry)
				case "interviewer":
					interviewers = append(interviewers, entry)
				case "contributor":
				default:
					interviewees = append(interviewees, entry)
				}
			}
			if len(interviewers) > 0 {
				properties.set("interviewer", formatAuthors(interviewers[:1], false))
				if len(interviewers) > 1 {
					properties.set("cointerviewers", formatAuthors(interviewers[1:], false))
				}
			}
			if len(translators) > 0 {
				prefix := ""
				if current := properties.text("cointerviewers"); current != "" {
					prefix = current + ", "
				}
				properties.set("cointerviewers", prefix+formatAuthors(translators, false))
			}
			for i, interviewee := range interviewees {
				if i >= 4 {
					break
				}
				suffix := ""
				if i != 0 {
					suffix = strconv.Itoa(i + 1)
				}
				properties.set("last"+suffix, interviewee.last)
				properties.set("first"+suffix, interviewee.first)
			}
			if medium := field(item, "medium"); medium != "" {
				properties.set("type", medium)
			}
		default:
			var editors, translators, authors []creator
			for _, entry := range creators {
				switch entry.creatorType {
				case "translator":
					translators = append(translators, entry)
				case "editor":
					editors = append(editors, entry)
				case "contributor":
				default:
					authors = append(authors, entry)
				}
			}
			others := ""
			if len(editors) > 0 {
				editorText := formatAuthors(editors, false)
				if len(editors) == 1 {
					editorText += " (ed.)"
				} else {
					editorText += " (eds.)"
				}
				switch {
				case itemType == "bookSection", kind == "Cite conference", kind == "Cite encyclopedia":
					properties.set("editors", editorText)
				default:
					others = editorText
				}
			}
			if len(translators) > 0 {
				if others != "" {
					others += ", "
				}
				others += formatAuthors(translators, false) + " (trans.)"
			}
			if len(authors) > 0 {
				list := make([]author, 0, len(authors))
				for _, entry := range authors {
					list = append(list, author{last: entry.last, first: entry.first})
				}
				properties.set("authors", list)
			}
			if others != "" {
				properties.set("others", others)
			}
		}
	}

	if itemType == "bookSection" {
		properties.set("title", field(item, "publicationTitle"))
		properties.set("chapter", field(item, "title"))
	} else {
		properties.set("title", field(item, "title"))
		switch kind {
		case "Cite journal":
			properties.set("journal", field(item, "publicationTitle"))
		case "Cite conference":
			properties.set("booktitle", field(item, "publicationTitle"))
		case "Cite encyclopedia":
			properties.set("encyclopedia", field(item, "publicationTitle"))
		default:
			properties.set("work", field(item, "publicationTitle"))
		}
	}

	if kind == "Cite web" {
		if format := field(item, "type"); format != "" {
			properties.set("format", format)
		}
	}

	if place := field(item, "place"); place != "" {
		if kind == "Cite episode" {
			properties.set("city", place)
		} else {
			properties.set("location", place)
		}
	}

	switch {
	case field(item, "series") != "":
		properties.set("series", field(item, "series"))
	case field(item, "seriesTitle") != "":
		properties.set("series", field(item, "seriesTitle"))
	case field(item, "seriesText") != "":
		properties.set("series", field(item, "seriesText"))
	}

	accessDate := field(item, "accessDate")
	url := field(item, "url")
	if accessDate != "" && !(itemType == "journalArticle" && url == "") {
		properties.set("access-date", formatDate(accessDate))
	}

	if date := field(item, "date"); date != "" {
		if kind == "Cite email" {
			properties.set("senddate", formatDate(date))
		} else if parsed, ok := parseDate(parser, date); ok {
			if kind == "Cite email" {
				properties.set("senddate", parsed)
			} else {
				properties.set("date", parsed)
			}
		}
	}

	if runningTime := field(item, "runningTime"); runningTime != "" {
		if kind == "Cite episode" {
			properties.set("minutes", runningTime)
		} else {
			properties.set("time", runningTime)
		}
	}

	if url != "" && accessDate != "" {
		if itemType == "bookSection" {
			properties.set("chapterurl", url)
		} else {
			properties.set("url", url)
		}
	}

	if pages := properties.text("pages"); pages != "" {
		properties.set("pages", replaceFirstMatch(pageSeparatorRe, pages, "–"))
	}

	if extra := field(item, "extra"); extra != "" {
		if match := pmidExtraRe.FindStringSubmatch(extra); match != nil {
			properties.set("pmid", match[1])
		}
		if match := pmcExtraRe.FindStringSubmatch(extra); match != nil {
			properties.set("pmc", match[1])
		}
	}

	if url != "" {
		if !propertiesHas(properties, "pmid") {
			if match := pmidURLRe.FindStringSubmatch(url); match != nil {
				properties.set("pmid", match[1])
			}
		}
		if !propertiesHas(properties, "pmc") {
			if match := pmcURLRe.FindStringSubmatch(url); match != nil {
				properties.set("pmc", match[1])
			}
		}
		if !propertiesHas(properties, "jstor") {
			if match := jstorURLRe.FindStringSubmatch(url); match != nil {
				properties.set("jstor", match[1])
			}
		}
	}

	return properties
}

func replaceFirstMatch(re *regexp.Regexp, value, replacement string) string {
	location := re.FindStringIndex(value)
	if location == nil {
		return value
	}
	return value[:location[0]] + replacement + value[location[1]:]
}

func propertiesHas(properties *sheet, key string) bool {
	return properties.text(key) != ""
}

func parseDate(parser *cite.DateParser, value string) (string, bool) {
	date := parser.StrToDate(value)
	if date.Year == "" {
		return "", false
	}
	month := "00"
	if date.HasMonth {
		month = lpad(strconv.Itoa(date.Month+1), 2)
	}
	day := "00"
	if date.HasDay && date.Day != 0 {
		day = lpad(strconv.Itoa(date.Day), 2)
	}
	year := lpad(date.Year, 4)
	return formatDate(year + "-" + month + "-" + day + " "), true
}

func lpad(value string, length int) string {
	for len(value) < length {
		value = "0" + value
	}
	return value
}

func creatorList(item translate.Item) []creator {
	list, _ := item["creators"].([]any)
	out := make([]creator, 0, len(list))
	for _, raw := range list {
		entry, _ := raw.(map[string]any)
		_, hasFirst := entry["firstName"]
		out = append(out, creator{
			last:        creatorLastName(entry),
			first:       textValue(entry["firstName"]),
			hasFirst:    hasFirst,
			creatorType: textValue(entry["creatorType"]),
		})
	}
	return out
}

func creatorLastName(entry map[string]any) string {
	if lastName := textValue(entry["lastName"]); lastName != "" {
		return lastName
	}
	return textValue(entry["name"])
}

func formatAuthors(authors []creator, useTypes bool) string {
	text := ""
	for _, entry := range authors {
		text += ", "
		if entry.first != "" {
			text += entry.first
		}
		if entry.first != "" && entry.last != "" {
			text += " "
		}
		if entry.last != "" {
			text += entry.last
		}
		if useTypes {
			text += " (" + localizedCreatorType(entry.creatorType) + ")"
		}
	}
	if len(text) < 2 {
		return ""
	}
	return text[2:]
}

func formatFirstAuthor(authors []creator, useTypes bool) string {
	if len(authors) == 0 {
		return ""
	}
	first := authors[0]
	field := first.last
	if first.last != "" && first.first != "" {
		field += ", "
	}
	if first.hasFirst {
		field += first.first
	} else {
		field += "undefined"
	}
	if useTypes {
		field += " (" + localizedCreatorType(first.creatorType) + ")"
	}
	return field
}

func localizedCreatorType(creatorType string) string {
	if label, ok := creatorTypeLabels[creatorType]; ok {
		return label
	}
	return "false"
}

func formatDate(date string) string {
	index := strings.Index(date, " ")
	if index < 0 {
		return ""
	}
	date = date[:index]
	if len(date) >= 7 && date[4:7] == "-00" {
		return date[:4]
	}
	if len(date) >= 10 && date[7:10] == "-00" {
		return date[:7]
	}
	return date
}

func escapeWiki(value string) string {
	return strings.Replace(value, "|", "{{!}}", 1)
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
