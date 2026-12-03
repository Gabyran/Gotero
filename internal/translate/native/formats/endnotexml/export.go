package endnotexml

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

var exportFields = []string{
	"database", "source-app", "rec-number", "ref-type", "contributors",
	"auth-address", "auth-affilation", "titles", "periodical", "pages", "volume",
	"number", "issue", "secondary-volume", "secondary-issue", "num-vols", "edition",
	"section", "reprint-edition", "reprint-status", "keywords", "dates", "pub-location",
	"publisher", "orig-pub", "isbn", "accession-num", "call-num", "report-id", "coden",
	"electronic-resource-num", "abstract", "label", "image", "caption", "notes",
	"research-notes", "work-type", "reviewed-item", "availability", "remote-source",
	"meeting-place", "work-location", "work-extent", "pack-method", "size", "repro-ratio",
	"remote-database-name", "remote-database-provider", "language", "urls", "access-date",
	"modified-date", "custom1", "custom2", "custom3", "custom4", "custom5", "custom6",
	"custom7", "misc1", "misc2", "misc3",
}

var titleFields = []string{"title", "secondary-title", "tertiary-title", "alt-title", "short-title", "translated-title"}

var authorFields = []string{"authors", "secondary-authors", "tertiary-authors", "subsidiary-authors", "translated-authors"}

var exportItemType = map[string]string{
	"artwork":             "Artwork",
	"audioRecording":      "Music",
	"bill":                "Bill",
	"blogPost":            "Blog",
	"book":                "Book",
	"bookSection":         "Book Section",
	"case":                "Case",
	"computerProgram":     "Computer Program",
	"conferencePaper":     "Conference Proceedings",
	"dictionaryEntry":     "Dictionary",
	"document":            "Generic",
	"mail":                "Personal Communication",
	"encyclopediaArticle": "Encyclopedia",
	"film":                "Film or Broadcast",
	"forumPost":           "Web Page",
	"hearing":             "Hearing",
	"instantMessage":      "Personal Communication",
	"interview":           "Personal Communication",
	"journalArticle":      "Journal Article",
	"letter":              "Personal Communication",
	"magazineArticle":     "Magazine Article",
	"manuscript":          "Manuscript",
	"map":                 "Map",
	"newspaperArticle":    "Newspaper Article",
	"patent":              "Patent",
	"podcast":             "Film or Broadcast",
	"presentation":        "Conference Paper",
	"radioBroadcast":      "Film or Broadcast",
	"report":              "Report",
	"statute":             "Statute",
	"thesis":              "Thesis",
	"tvBroadcast":         "Film or Broadcast",
	"videoRecording":      "Audiovisual Material",
	"webpage":             "Web Page",
}

var exportRefNumber = map[string]string{
	"artwork":             "2",
	"videoRecording":      "3",
	"bill":                "4",
	"blogPost":            "56",
	"book":                "6",
	"bookSection":         "5",
	"case":                "6",
	"computerProgram":     "9",
	"presentation":        "47",
	"conferencePaper":     "10",
	"dictionaryEntry":     "52",
	"encyclopediaArticle": "53",
	"film":                "21",
	"podcast":             "21",
	"radioBroadcast":      "21",
	"tvBroadcast":         "21",
	"document":            "13",
	"hearing":             "14",
	"journalArticle":      "17",
	"magazineArticle":     "19",
	"manuscript":          "36",
	"map":                 "20",
	"audioRecording":      "61",
	"newspaperArticle":    "23",
	"patent":              "25",
	"email":               "26",
	"instantMessage":      "26",
	"interview":           "26",
	"letter":              "26",
	"report":              "27",
	"statute":             "31",
	"thesis":              "32",
	"forumPost":           "12",
	"webpage":             "12",
}

var baseFieldAliases = map[string]string{
	"version": "versionNumber",
}

func str(item translate.Item, field string) string {
	if field == "" {
		return ""
	}
	if v, ok := item[field].(string); ok && v != "" {
		return v
	}
	itemType, _ := item["itemType"].(string)
	schema := native.Schema()
	if schema.ValidField(itemType, field) {
		return ""
	}
	target := schema.FieldForBase(itemType, field)
	if target == "" {
		target = baseFieldAliases[field]
	}
	if target == "" || target == field {
		return ""
	}
	value, _ := item[target].(string)
	return value
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	root := newElem("xml")
	records := newElem("records")
	exportNotes := boolOption(in.Options, "exportNotes")
	exportFileData := boolOption(in.Options, "exportFileData")
	for _, item := range in.Items {
		itemType, _ := item["itemType"].(string)
		if itemType == "note" || itemType == "attachment" {
			continue
		}
		records.add(exportRecord(item, exportNotes, exportFileData))
	}
	root.add(records)
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	sb.WriteString("\n")
	root.write(&sb, textEscaper.Replace)
	return sb.String(), nil
}

func boolOption(options map[string]any, name string) bool {
	if options == nil {
		return false
	}
	if v, ok := options[name].(bool); ok {
		return v
	}
	return false
}

func exportRecord(item translate.Item, exportNotes, exportFileData bool) *elem {
	itemType, _ := item["itemType"].(string)
	record := newElem("record")
	for _, field := range exportFields {
		switch field {
		case "database":
			mapProperty(record, "database", "MyLibrary").set("name", "MyLibrary")
		case "source-app":
			mapProperty(record, "source-app", "Zotero").set("name", "Zotero")
		case "ref-type":
			number, ok := exportRefNumber[itemType]
			if !ok {
				continue
			}
			el := mapProperty(record, "ref-type", number)
			if label, ok := exportItemType[itemType]; ok {
				el.set("name", label)
			}
		case "titles":
			titles := newElem("titles")
			for _, titleField := range titleFields {
				zfield := getField(titleField, itemType)
				if value := str(item, zfield); value != "" {
					mapProperty(titles, titleField, value)
				}
			}
			record.add(titles)
		case "contributors":
			creators, _ := item["creators"].([]any)
			if len(creators) == 0 {
				continue
			}
			contributors := newElem("contributors")
			var custom4 []string
			for _, authorField := range authorFields {
				custom4 = nil
				creatorNode := newElem(authorField)
				role := getField(authorField, itemType)
				for _, raw := range creators {
					creator, _ := raw.(map[string]any)
					creatorType, _ := creator["creatorType"].(string)
					lastName, _ := creator["lastName"].(string)
					firstName, _ := creator["firstName"].(string)
					name := lastName
					if name == "" {
						name, _ = creator["name"].(string)
					}
					if firstName != "" {
						name += ", " + firstName
					}
					if creatorType == role && role != "" {
						mapProperty(creatorNode, "author", name)
					} else if creatorType == "attorneyAgent" {
						custom4 = append(custom4, name)
					}
				}
				if len(creatorNode.kids) > 0 {
					contributors.add(creatorNode)
				}
			}
			if len(custom4) > 0 {
				mapProperty(record, "custom4", strings.Join(custom4, "; "))
			}
			record.add(contributors)
		case "dates":
			dates := newElem("dates")
			zfield := getField("pub-dates", itemType)
			if value := str(item, zfield); value != "" {
				if year := dateYear(value); year != "" {
					mapProperty(dates, "year", year)
				}
				pubDates := newElem("pub-dates")
				dates.add(pubDates)
				mapProperty(pubDates, "date", value)
			}
			record.add(dates)
		case "periodical":
			periodical := newElem("periodical")
			if value := str(item, getField("full-title", itemType)); value != "" {
				mapProperty(periodical, "full-title", value)
			}
			if value := str(item, getField("abbr-1", itemType)); value != "" {
				mapProperty(periodical, "abbr-1", value)
			}
			if len(periodical.kids) > 0 {
				record.add(periodical)
			}
		case "keywords":
			tags, _ := item["tags"].([]any)
			if len(tags) == 0 {
				continue
			}
			keywords := newElem("keywords")
			for _, raw := range tags {
				tag := ""
				switch t := raw.(type) {
				case string:
					tag = t
				case map[string]any:
					tag, _ = t["tag"].(string)
				}
				mapProperty(keywords, "keyword", tag)
			}
			record.add(keywords)
		case "research-notes":
			notes, _ := item["notes"].([]any)
			if len(notes) == 0 || !exportNotes {
				continue
			}
			var sb strings.Builder
			for _, raw := range notes {
				note := ""
				switch n := raw.(type) {
				case string:
					note = n
				case map[string]any:
					note, _ = n["note"].(string)
				}
				sb.WriteString("<p>" + note + "</p>")
			}
			mapProperty(record, "research-notes", sb.String())
		case "urls":
			urls := newElem("urls")
			if value := str(item, "url"); value != "" {
				webURLs := newElem("web-urls")
				urls.add(webURLs)
				mapProperty(webURLs, "url", value)
			}
			if attachments, _ := item["attachments"].([]any); len(attachments) > 0 {
				pdfURLs := newElem("pdf-urls")
				textURLs := newElem("text-urls")
				for _, raw := range attachments {
					attachment, _ := raw.(map[string]any)
					path := ""
					if exportFileData {
						if p, _ := attachment["defaultPath"].(string); p != "" {
							path = "internal-pdf://" + strings.TrimPrefix(p, "files/")
						}
					}
					if path == "" {
						if p, ok := attachment["localPath"].(string); ok && p != "" {
							path = p
						} else if p, ok := attachment["url"].(string); ok {
							path = p
						}
					}
					if path == "" {
						continue
					}
					if mimeType, _ := attachment["mimeType"].(string); mimeType == "application/pdf" {
						mapProperty(pdfURLs, "url", path)
					} else {
						mapProperty(textURLs, "url", path)
					}
				}
				if len(pdfURLs.kids) > 0 {
					urls.add(pdfURLs)
				}
				if len(textURLs.kids) > 0 {
					urls.add(textURLs)
				}
			}
			if len(urls.kids) > 0 {
				record.add(urls)
			}
		default:
			zfield := getField(field, itemType)
			if value := str(item, zfield); value != "" {
				mapProperty(record, field, value)
			}
		}
	}
	return record
}

func mapProperty(parent *elem, name, value string) *elem {
	if value == "" {
		return nil
	}
	el := newElem(name)
	nodes := convertZoteroMarkup(value)
	if len(nodes) == 1 && len(nodes[0].format) == 0 {
		el.addText(nodes[0].text)
	} else {
		for _, n := range nodes {
			style := newElem("style")
			if len(n.format) == 0 {
				style.set("face", "normal")
			} else {
				style.set("face", strings.Join(n.format, " "))
			}
			style.addText(n.text)
			el.add(style)
		}
	}
	parent.add(el)
	return el
}

type markupNode struct {
	text   string
	format []string
}

var (
	markupMap = map[string][]string{
		"I":      {"italic"},
		"EM":     {"italic"},
		"B":      {"bold"},
		"STRONG": {"bold"},
		"SUP":    {"superscript"},
		"SUB":    {"subscript"},
		"U":      {"underline"},
		"SC":     {},
		"SPAN":   {"span"},
	}
	brRe     = regexp.MustCompile(`(?i)\s*<br\s*/?>\s*`)
	closePRe = regexp.MustCompile(`(?i)(?:\s*</p>\s*)+`)
	openPRe  = regexp.MustCompile(`(?i)\s*<p(?:\s.*?)?>\s*`)
	newlines = regexp.MustCompile(`\n{3,}`)
)

func arrayDiff(a, b []string) []string {
	var out []string
	for _, v := range a {
		found := false
		for _, w := range b {
			if v == w {
				found = true
				break
			}
		}
		if !found {
			out = append(out, v)
		}
	}
	return out
}

func convertZoteroMarkup(value string) []markupNode {
	value = brRe.ReplaceAllString(value, "\n")
	value = closePRe.ReplaceAllString(value, "\n\n")
	value = openPRe.ReplaceAllString(value, "\n\n")
	value = strings.TrimSpace(value)

	type openTag struct {
		name   string
		format []string
	}
	var tags []openTag
	var formatting []string
	var nodes []markupNode
	current := ""
	next := 0
	for _, m := range markupTagRe.FindAllStringSubmatchIndex(value, -1) {
		closing := m[2] >= 0 && value[m[2]:m[3]] == "/"
		tagName := strings.ToUpper(value[m[4]:m[5]])
		format := markupMap[tagName]
		if format == nil {
			format = []string{}
		}
		var formatDiff []string
		var oldFormatting []string
		if !closing {
			if tagName == "SPAN" && m[6] >= 0 {
				attrs := value[m[6]:m[7]]
				if regexp.MustCompile(`(?i)\bstyle\s*=`).MatchString(attrs) {
					if regexp.MustCompile(`(?i)text-decoration\s*:[^'";]*\bunderline\b`).MatchString(attrs) {
						format = []string{"underline"}
					} else {
						format = []string{}
					}
				}
			}
			formatDiff = arrayDiff(format, formatting)
			tags = append(tags, openTag{tagName, formatDiff})
			oldFormatting = formatting
			formatting = append(append([]string{}, formatting...), formatDiff...)
		} else {
			j := -1
			for k := len(tags) - 1; k >= 0; k-- {
				if tags[k].name == tagName {
					j = k
					break
				}
			}
			if j < 0 {
				next = m[1]
				continue
			}
			formatDiff = nil
			var tag openTag
			for {
				tag = tags[len(tags)-1]
				tags = tags[:len(tags)-1]
				formatDiff = append(formatDiff, tag.format...)
				if tag.name == tagName {
					break
				}
			}
			oldFormatting = formatting
			formatting = arrayDiff(formatting, formatDiff)
		}

		if next < m[0] {
			current += value[next:m[0]]
		}
		next = m[1]
		if len(formatDiff) > 0 && current != "" {
			nodes = append(nodes, markupNode{newlines.ReplaceAllString(current, "\n\n"), oldFormatting})
			current = ""
		}
	}
	if next < len(value) {
		current += value[next:]
	}
	if current != "" {
		nodes = append(nodes, markupNode{newlines.ReplaceAllString(current, "\n\n"), formatting})
	}
	return nodes
}

var (
	slashDateRe = regexp.MustCompile(`^(.*?)\b([0-9]{1,4})(?:([\-\/\.\x{5e74}])([0-9]{1,2}))?(?:([\-\/\.\x{6708}])([0-9]{1,4}))?((?:\b|[^0-9]).*?)$`)
	yearOnlyRe  = regexp.MustCompile(`(?i)^(.*?)\b((?:circa |around |about |c\.? ?)?[0-9]{1,4}(?: ?B\.? ?C\.?(?: ?E\.?)?| ?C\.? ?E\.?| ?A\.? ?D\.?)|[0-9]{3,4})\b(.*?)$`)
)

func dateYear(value string) string {
	value = trimInternal(value)
	if value == "" {
		return ""
	}
	if m := slashDateRe.FindStringSubmatch(value); m != nil {
		sane := m[5] == "" || m[3] == "" || m[3] == m[5] || (m[3] == "年" && m[5] == "月")
		allParts := m[2] != "" && m[4] != "" && m[6] != ""
		whole := m[1] == "" && m[7] == ""
		if sane && (allParts || whole) {
			var year, month, day string
			longYear := false
			switch {
			case len(m[2]) == 3 || len(m[2]) == 4 || m[3] == "年":
				year, month, day = m[2], m[4], m[6]
				longYear = len(year) > 2
			case m[2] != "" && m[4] == "" && m[6] != "":
				month, year = m[2], m[6]
			default:
				month, day, year = m[2], m[4], m[6]
				_ = day
			}
			if year != "" {
				y, _ := strconv.Atoi(year)
				if y > 0 && y < 100 && !longYear {
					// two-digit years are expanded relative to the current century
					y += 2000
				}
				monthNum := 0
				if month != "" {
					monthNum, _ = strconv.Atoi(month)
				}
				dayNum := 0
				if day != "" {
					dayNum, _ = strconv.Atoi(day)
				}
				if monthNum > 12 {
					monthNum, dayNum = dayNum, monthNum
				}
				if (monthNum == 0 || monthNum <= 12) && (dayNum == 0 || dayNum <= 31) {
					return strconv.Itoa(y)
				}
			}
		}
	}
	if m := yearOnlyRe.FindStringSubmatch(value); m != nil {
		return m[2]
	}
	return ""
}
