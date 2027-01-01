package bibtex

import (
	"fmt"
	"regexp"
	"strings"

	"gotero/internal/bibfields"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

var zotero2bibtexTypeMap = map[string]string{
	"book":             "book",
	"bookSection":      "incollection",
	"journalArticle":   "article",
	"magazineArticle":  "article",
	"newspaperArticle": "article",
	"thesis":           "phdthesis",
	"letter":           "misc",
	"manuscript":       "unpublished",
	"patent":           "patent",
	"interview":        "misc",
	"film":             "misc",
	"artwork":          "misc",
	"webpage":          "misc",
	"conferencePaper":  "inproceedings",
	"report":           "techreport",
}

var caseProtectedFields = map[string]bool{
	"title":      true,
	"type":       true,
	"shorttitle": true,
	"booktitle":  true,
	"series":     true,
}

var (
	andInNameRe          = regexp.MustCompile(`(?i) (and) `)
	commaSplitRe         = regexp.MustCompile(`[` + spaceClass + `]*,[` + spaceClass + `]*!?`)
	citeKeyTitleBannedRe = regexp.MustCompile(`(?i)\b(a|an|the|some|from|on|in|to|of|do|with|der|die|das|ein|eine|einer|eines|einem|einen|un|une|la|le|l'|les|el|las|los|al|uno|una|unos|unas|de|des|del|d')([` + spaceClass + `]+|\b)|(</?(i|b|sup|sub|sc|span style="small-caps"|span)>)`)
	citeKeyConversionRe  = regexp.MustCompile(`%([a-zA-Z])`)
	citeKeyLegacyCleanRe = regexp.MustCompile("[^a-z0-9!$&*+\\-./:;<>?\\[\\]^_`|]+")
	citeKeySimpleCleanRe = regexp.MustCompile(`[^a-z0-9_-]`)
	numberRe             = regexp.MustCompile(`^[0-9]+`)
	timePartRe           = regexp.MustCompile(`[` + spaceClass + `]*[0-9]+:[0-9]+:[0-9]+`)
	pagesDashRe          = regexp.MustCompile(`[-\x{2012}-\x{2015}\x{2053}]+`)
	fileNameBraceRe      = regexp.MustCompile(`(?:[` + spaceClass + `]*[{}]+)+[` + spaceClass + `]*`)
)

const citeKeyFormat = "%a_%t_%y"

type exporter struct {
	b                      strings.Builder
	charset                string
	exportNotes            bool
	exportFileData         bool
	useJournalAbbreviation bool
	omitted                bibfields.Filter
}

func optionString(options map[string]any, name string) string {
	if options == nil {
		return ""
	}
	return valueString(options[name])
}

func optionBool(options map[string]any, name string) bool {
	if options == nil {
		return false
	}
	switch v := options[name].(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "1"
	case float64:
		return v != 0
	}
	return false
}

func valueString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", x), "0"), ".")
	case int:
		return fmt.Sprint(x)
	case int64:
		return fmt.Sprint(x)
	}
	return fmt.Sprint(v)
}

func getField(item translate.Item, name string) string {
	if name == "version" {
		return valueString(item["versionNumber"])
	}
	if v, ok := item[name]; ok {
		if s := valueString(v); s != "" {
			return s
		}
	}
	itemType := valueString(item["itemType"])
	if target := native.Schema().FieldForBase(itemType, name); target != "" {
		if target != name {
			if s := valueString(item[target]); s != "" {
				return s
			}
		}
	}
	return ""
}

type Creator struct {
	FirstName   string
	LastName    string
	CreatorType string
	FieldMode   bool
}

func ItemCreators(item map[string]any) []Creator {
	list, _ := item["creators"].([]any)
	out := make([]Creator, 0, len(list))
	for _, raw := range list {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		c := Creator{
			FirstName:   valueString(m["firstName"]),
			LastName:    valueString(m["lastName"]),
			CreatorType: valueString(m["creatorType"]),
		}
		if name := valueString(m["name"]); name != "" {
			c.FirstName = ""
			c.LastName = name
			c.FieldMode = true
		}
		if mode := valueString(m["fieldMode"]); mode == "1" || mode == "true" {
			c.FieldMode = true
		}
		out = append(out, c)
	}
	return out
}

func ItemField(item map[string]any, name string) string {
	return getField(item, name)
}

func ValueString(v any) string {
	return valueString(v)
}

func buildCiteKey(item map[string]any, extra []Extra, citekeys map[string]bool) (string, []Extra) {
	for i, rec := range extra {
		if rec.Field != "" && rec.Value != "" && strings.ToLower(rec.Field) == "citation key" {
			out := append(append([]Extra{}, extra[:i]...), extra[i+1:]...)
			return rec.Value, out
		}
	}
	if key := getField(item, "citationKey"); key != "" {
		return key, extra
	}
	basekey := ""
	counter := 0
	remaining := citeKeyFormat
	for {
		m := citeKeyConversionRe.FindStringSubmatchIndex(remaining)
		if m == nil {
			break
		}
		if counter > 100 {
			break
		}
		if m[0] > 0 {
			basekey += remaining[:m[0]]
		}
		switch remaining[m[2]:m[3]] {
		case "a":
			creators := ItemCreators(item)
			if len(creators) > 0 && creators[0].LastName != "" {
				name := strings.ToLower(creators[0].LastName)
				name = strings.ReplaceAll(name, " ", "_")
				name = strings.ReplaceAll(name, ",", "")
				basekey += name
			} else {
				basekey += "noauthor"
			}
		case "t":
			title := getField(item, "title")
			if title != "" {
				lower := strings.ToLower(title)
				cleaned := citeKeyTitleBannedRe.ReplaceAllString(lower, "")
				if fields := strings.Fields(cleaned); len(fields) > 0 {
					basekey += fields[0]
				}
			} else {
				basekey += "notitle"
			}
		case "y":
			if date := getField(item, "date"); date != "" {
				parsed := strToDate(date)
				if parsed.year != "" && numberRe.MatchString(parsed.year) {
					basekey += parsed.year
				} else {
					basekey += "nodate"
				}
			} else {
				basekey += "nodate"
			}
		}
		remaining = remaining[m[1]:]
		counter++
	}
	basekey += remaining
	basekey = tidyAccents(basekey)
	cleanRe := citeKeyLegacyCleanRe
	if dateAdded := valueString(item["dateAdded"]); len(dateAdded) >= 4 {
		if n, ok := atoi(dateAdded[:4]); ok && n >= 2020 {
			cleanRe = citeKeySimpleCleanRe
		}
	}
	basekey = cleanRe.ReplaceAllString(basekey, "")
	citekey := basekey
	i := 0
	for citekeys[citekey] {
		i++
		citekey = basekey + "-" + itoa(i)
	}
	citekeys[citekey] = true
	return citekey, extra
}

func (e *exporter) writeField(field, value string, isMacro bool) {
	if value == "" || e.omitted.Omits(field) {
		return
	}
	e.b.WriteString(",\n\t" + field + " = ")
	if !isMacro {
		e.b.WriteString("{")
	}
	if !isMacro && field != "url" && field != "doi" && field != "file" && field != "lccn" {
		value = escapeSpecialCharacters(value)
		if caseProtectedFields[field] {
			value = protectCaps(value)
		}
	}
	if e.charset != "" && !strings.HasPrefix(e.charset, "UTF-8") {
		value = mapAccents(value)
	}
	if field != "url" && field != "doi" && field != "file" {
		value = mapHTMLmarkup(value)
	}
	e.b.WriteString(value)
	if !isMacro {
		e.b.WriteString("}")
	}
}

func cleanFilePath(str string) string {
	if str == "" {
		return ""
	}
	return fileNameBraceRe.ReplaceAllString(str, " ")
}

func encodeFilePathComponent(value string) string {
	if value == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range value {
		if r == '\\' || r == ':' || r == ';' || r == '$' {
			b.WriteString("\\")
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (e *exporter) attachmentField(list []any) string {
	var b strings.Builder
	for _, raw := range list {
		att, _ := raw.(map[string]any)
		if att == nil {
			continue
		}
		var path string
		if e.exportFileData {
			path = cleanFilePath(valueString(att["defaultPath"]))
		}
		if path == "" {
			path = cleanFilePath(valueString(att["localPath"]))
		}
		if path == "" {
			continue
		}
		b.WriteString(";" + encodeFilePathComponent(cleanFilePath(valueString(att["title"]))) +
			":" + encodeFilePathComponent(path) +
			":" + encodeFilePathComponent(valueString(att["mimeType"])))
	}
	return strings.TrimPrefix(b.String(), ";")
}

func childList(value any) []any {
	list, _ := value.([]any)
	return list
}

func ExportFormat(in native.ExportInput) (string, error) {
	e := &exporter{
		charset:                optionString(in.Options, "exportCharset"),
		exportNotes:            optionBool(in.Options, "exportNotes"),
		exportFileData:         optionBool(in.Options, "exportFileData"),
		useJournalAbbreviation: optionBool(in.Options, "useJournalAbbreviation"),
	}
	rules := bibfields.Parse(optionString(in.Options, "omitFields"))
	e.b.WriteString("\n")
	citekeys := map[string]bool{}
	first := true
	for _, item := range in.Items {
		itemType := valueString(item["itemType"])
		if itemType == "note" || itemType == "attachment" {
			continue
		}
		e.omitted = rules.For(itemType)
		typ := zotero2bibtexTypeMap[itemType]
		suppressType := false
		if typ == "phdthesis" {
			thesisType := strings.ToLower(getField(item, "type"))
			thesisType = thesisTypeRemovalRe.ReplaceAllString(thesisType, "")
			switch thesisType {
			case "master", "masters", "master's", "ms", "msc", "ma":
				typ = "mastersthesis"
				suppressType = true
			}
		}
		if typ == "" {
			typ = "misc"
		}

		var extra []Extra
		if raw := valueString(item["extra"]); raw != "" {
			extra = parseExtraFields(raw)
		}
		citekey, extra := buildCiteKey(item, extra, citekeys)

		if first {
			e.b.WriteString("@" + typ + "{" + citekey)
			first = false
		} else {
			e.b.WriteString("\n\n@" + typ + "{" + citekey)
		}

		for _, mapping := range fieldMapOrder {
			if suppressType && mapping[0] == "type" {
				continue
			}
			value := getField(item, mapping[1])
			if mapping[0] == "address" && itemType == "conferencePaper" {
				value = firstNonEmpty(jsTrim(getField(item, "eventPlace")), value)
			}
			if value != "" {
				e.writeField(mapping[0], value, false)
			}
		}

		if number := firstNonEmpty(getField(item, "reportNumber"), getField(item, "issue"), getField(item, "seriesNumber"), getField(item, "patentNumber")); number != "" {
			e.writeField("number", number, false)
		}

		if accessDate := getField(item, "accessDate"); accessDate != "" {
			e.writeField("urldate", replaceFirst(timePartRe, accessDate, ""), false)
		}

		if publicationTitle := getField(item, "publicationTitle"); publicationTitle != "" {
			switch itemType {
			case "bookSection", "conferencePaper":
				e.writeField("booktitle", publicationTitle, false)
			default:
				if e.useJournalAbbreviation && getField(item, "journalAbbreviation") != "" {
					e.writeField("journal", getField(item, "journalAbbreviation"), false)
				} else {
					e.writeField("journal", publicationTitle, false)
				}
			}
		}

		if publisher := getField(item, "publisher"); publisher != "" {
			switch itemType {
			case "thesis":
				e.writeField("school", publisher, false)
			case "report":
				e.writeField("institution", publisher, false)
			default:
				e.writeField("publisher", publisher, false)
			}
		}

		if creators := ItemCreators(item); len(creators) > 0 {
			primaryCreatorType := native.Schema().PrimaryCreatorType(itemType)
			groups := map[string]string{}
			order := []string{"author", "editor", "translator", "collaborator"}
			for _, c := range creators {
				creatorString := ""
				if c.FirstName != "" {
					parts := commaSplitRe.Split(c.FirstName, -1)
					if len(parts) > 1 {
						parts = append(parts[1:], parts[0])
					}
					creatorString = c.LastName + ", " + strings.Join(parts, ", ")
				} else {
					creatorString = c.LastName
				}
				creatorString = escapeSpecialCharacters(creatorString)
				if c.FieldMode {
					creatorString = "{" + creatorString + "}"
				} else {
					creatorString = andInNameRe.ReplaceAllString(creatorString, " {$1} ")
				}
				switch {
				case c.CreatorType == "editor" || c.CreatorType == "seriesEditor":
					groups["editor"] += " and " + creatorString
				case c.CreatorType == "translator":
					groups["translator"] += " and " + creatorString
				case c.CreatorType == primaryCreatorType:
					groups["author"] += " and " + creatorString
				default:
					groups["collaborator"] += " and " + creatorString
				}
			}
			for _, name := range order {
				if groups[name] != "" {
					group := groups[name]
					if strings.HasPrefix(group, " and ") {
						group = group[len(" and "):]
					}
					e.writeField(name, "{"+group+"}", true)
				}
			}
		}

		if date := getField(item, "date"); date != "" {
			parsed := strToDate(date)
			if parsed.ok && parsed.month >= 0 && parsed.month < len(shortMonths) {
				e.writeField("month", shortMonths[parsed.month], true)
			}
			if parsed.year != "" {
				e.writeField("year", parsed.year, false)
			}
		}

		if len(extra) > 0 {
			for i := 0; i < len(extra); i++ {
				rec := extra[i]
				if rec.Field == "" {
					continue
				}
				target, ok := revExtraIds[rec.Field]
				if !ok {
					continue
				}
				value := jsTrim(rec.Value)
				if value == "" {
					continue
				}
				e.writeField(target, "{"+value+"}", true)
				extra = append(extra[:i], extra[i+1:]...)
				i--
			}
			if rest := extraFieldsToString(extra); rest != "" {
				e.writeField("note", rest, false)
			}
		}

		if tags, ok := item["tags"].([]any); ok && len(tags) > 0 {
			tagString := ""
			for _, raw := range tags {
				m, _ := raw.(map[string]any)
				tagString += ", " + valueString(m["tag"])
			}
			if len(tagString) >= 2 {
				e.writeField("keywords", tagString[2:], false)
			}
		}

		if pages := getField(item, "pages"); pages != "" {
			e.writeField("pages", pagesDashRe.ReplaceAllString(pages, "--"), false)
		}

		if e.exportNotes {
			for _, raw := range childList(item["notes"]) {
				note, _ := raw.(map[string]any)
				if text := native.UnescapeHTML(valueString(note["note"])); text != "" {
					e.writeField("annote", text, false)
				}
			}
		}

		if file := e.attachmentField(childList(item["attachments"])); file != "" {
			e.writeField("file", file, false)
		}

		e.b.WriteString(",\n}")
	}
	e.b.WriteString("\n")
	return e.b.String(), nil
}

var (
	thesisTypeRemovalRe = regexp.MustCompile(`[\s.]+|thesis|unpublished`)
	fieldMapOrder       = [][2]string{
		{"address", "place"},
		{"chapter", "section"},
		{"edition", "edition"},
		{"type", "type"},
		{"series", "series"},
		{"title", "title"},
		{"volume", "volume"},
		{"copyright", "rights"},
		{"isbn", "ISBN"},
		{"issn", "ISSN"},
		{"shorttitle", "shortTitle"},
		{"url", "url"},
		{"doi", "DOI"},
		{"abstract", "abstractNote"},
		{"nationality", "country"},
		{"language", "language"},
		{"assignee", "assignee"},
	}
)

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
