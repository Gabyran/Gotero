package mods

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	ID       = "0e2235e7-babf-413c-9acf-f27cce5f059c"
	Label    = "MODS"
	Target   = "xml"
	Priority = 50
)

const modsNS = "http://www.loc.gov/mods/v3"

func init() {
	native.Register(native.Format{
		ID:       ID,
		Label:    Label,
		Target:   Target,
		Priority: Priority,
		DisplayOptions: map[string]any{
			"exportNotes": true,
		},
		Detect: detect,
		Import: importData,
		Export: exportData,
	})
}

func detect(text string) bool {
	root, err := parseXML(text)
	if err != nil || root == nil {
		return false
	}
	if root.space != modsNS {
		return false
	}
	return strings.HasSuffix(root.name, "modsCollection") || strings.HasSuffix(root.name, "mods")
}

var partialItemTypes = map[string]bool{
	"blogPost":            true,
	"bookSection":         true,
	"conferencePaper":     true,
	"dictionaryEntry":     true,
	"encyclopediaArticle": true,
	"forumPost":           true,
	"journalArticle":      true,
	"magazineArticle":     true,
	"newspaperArticle":    true,
	"webpage":             true,
}

var toTypeOfResource = map[string]string{
	"artwork":             "still image",
	"audioRecording":      "sound recording",
	"bill":                "text",
	"blogPost":            "software, multimedia",
	"book":                "text",
	"bookSection":         "text",
	"case":                "text",
	"computerProgram":     "software, multimedia",
	"conferencePaper":     "text",
	"dictionaryEntry":     "text",
	"document":            "text",
	"email":               "text",
	"encyclopediaArticle": "text",
	"film":                "moving image",
	"forumPost":           "text",
	"hearing":             "text",
	"instantMessage":      "text",
	"interview":           "text",
	"journalArticle":      "text",
	"letter":              "text",
	"magazineArticle":     "text",
	"manuscript":          "text",
	"map":                 "cartographic",
	"newspaperArticle":    "text",
	"patent":              "text",
	"podcast":             "sound recording-nonmusical",
	"presentation":        "mixed material",
	"radioBroadcast":      "sound recording-nonmusical",
	"report":              "text",
	"statute":             "text",
	"thesis":              "text",
	"tvBroadcast":         "moving image",
	"videoRecording":      "moving image",
	"webpage":             "software, multimedia",
}

var toMarcGenre = map[string]string{
	"artwork":             "art original",
	"audioRecording":      "sound",
	"bill":                "legislation",
	"blogPost":            "web site",
	"book":                "book",
	"bookSection":         "book",
	"case":                "legal case and case notes",
	"conferencePaper":     "conference publication",
	"dictionaryEntry":     "dictionary",
	"email":               "letter",
	"encyclopediaArticle": "encyclopedia",
	"film":                "motion picture",
	"forumPost":           "web site",
	"hearing":             "government publication",
	"instantMessage":      "letter",
	"interview":           "interview",
	"journalArticle":      "journal",
	"letter":              "letter",
	"magazineArticle":     "periodical",
	"map":                 "map",
	"newspaperArticle":    "newspaper",
	"patent":              "patent",
	"podcast":             "speech",
	"radioBroadcast":      "sound",
	"report":              "technical report",
	"statute":             "legislation",
	"thesis":              "thesis",
	"videoRecording":      "videorecording",
	"webpage":             "web site",
}

var creatorRoles = map[string]string{
	"author":       "aut",
	"editor":       "edt",
	"translator":   "trl",
	"seriesEditor": "pbd",
	"composer":     "cmp",
	"wordsBy":      "lyr",
	"performer":    "prf",
	"recipient":    "rcp",
}

func itemStr(item translate.Item, field string) string {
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
	if target == "" || target == field {
		return ""
	}
	value, _ := item[target].(string)
	return value
}

func mapProperty(parent *elem, name, value string) *elem {
	if value == "" {
		return nil
	}
	el := newElem(name)
	el.addText(value)
	parent.add(el)
	return el
}

func mapPropertyWith(parent *elem, name, value string, attrs ...[2]string) *elem {
	el := mapProperty(parent, name, value)
	if el != nil {
		for _, a := range attrs {
			el.set(a[0], a[1])
		}
	}
	return el
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	root := newElem("modsCollection")
	root.set("xmlns", modsNS)
	root.set("xmlns:xsi", "http://www.w3.org/2001/XMLSchema-instance")
	root.set("xsi:schemaLocation", modsNS+" http://www.loc.gov/standards/mods/v3/mods-3-2.xsd")
	exportNotes := false
	if v, ok := in.Options["exportNotes"].(bool); ok {
		exportNotes = v
	}
	for _, item := range in.Items {
		itemType, _ := item["itemType"].(string)
		if itemType == "note" || itemType == "attachment" {
			continue
		}
		root.add(exportItem(item, exportNotes))
	}
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0"?>`)
	sb.WriteString("\n")
	root.write(&sb)
	return sb.String(), nil
}

func exportItem(item translate.Item, exportNotes bool) *elem {
	itemType, _ := item["itemType"].(string)
	modsEl := newElem("mods")
	isPartial := partialItemTypes[itemType]
	recordInfo := newElem("recordInfo")
	host := newElem("relatedItem")
	series := newElem("relatedItem")
	topOrHost := modsEl
	if isPartial {
		topOrHost = host
	}

	if title := itemStr(item, "title"); title != "" {
		titleInfo := newElem("titleInfo")
		mapProperty(titleInfo, "title", title)
		modsEl.add(titleInfo)
	}

	if shortTitle := itemStr(item, "shortTitle"); shortTitle != "" {
		titleInfo := newElem("titleInfo")
		titleInfo.set("type", "abbreviated")
		mapProperty(titleInfo, "title", shortTitle)
		modsEl.add(titleInfo)
	}

	mapProperty(modsEl, "typeOfResource", toTypeOfResource[itemType])
	mapPropertyWith(modsEl, "genre", itemType, [2]string{"authority", "local"})
	mapPropertyWith(topOrHost, "genre", toMarcGenre[itemType], [2]string{"authority", "marcgt"})

	if thesisType := itemStr(item, "thesisType"); thesisType != "" {
		mapProperty(modsEl, "genre", thesisType)
	} else if itemTypeField := itemStr(item, "type"); itemTypeField != "" {
		mapProperty(modsEl, "genre", itemTypeField)
	}

	creators, _ := item["creators"].([]any)
	for _, raw := range creators {
		creator, _ := raw.(map[string]any)
		creatorType, _ := creator["creatorType"].(string)
		roleTerm := "ctb"
		if creatorType == "author" {
			if itemType == "letter" {
				roleTerm = "cre"
			} else {
				roleTerm = "aut"
			}
		} else if role, ok := creatorRoles[creatorType]; ok {
			roleTerm = role
		}

		name := newElem("name")
		lastName, _ := creator["lastName"].(string)
		firstName, _ := creator["firstName"].(string)
		fieldMode, _ := creator["fieldMode"]
		nameValue, hasName := creator["name"].(string)
		if hasName && firstName == "" && lastName == "" {
			fieldMode = 1
			lastName = nameValue
		}
		if isCorporate(fieldMode) {
			name.set("type", "corporate")
			mapProperty(name, "namePart", lastName)
		} else {
			name.set("type", "personal")
			mapPropertyWith(name, "namePart", lastName, [2]string{"type", "family"})
			mapPropertyWith(name, "namePart", firstName, [2]string{"type", "given"})
		}

		role := newElem("role")
		mapPropertyWith(role, "roleTerm", roleTerm, [2]string{"type", "code"}, [2]string{"authority", "marcrelator"})
		name.add(role)

		switch {
		case creatorType == "seriesEditor":
			series.add(name)
		case creatorType == "editor":
			topOrHost.add(name)
		default:
			modsEl.add(name)
		}
	}

	mapProperty(recordInfo, "recordContentSource", itemStr(item, "libraryCatalog"))
	mapProperty(modsEl, "accessCondition", itemStr(item, "rights"))

	part := newElem("part")
	for _, detailName := range []string{"volume", "issue", "section"} {
		if value := itemStr(item, detailName); value != "" {
			detail := newElem("detail")
			detail.set("type", detailName)
			number := newElem("number")
			number.addText(value)
			detail.add(number)
			part.add(detail)
		}
	}

	if pages := itemStr(item, "pages"); pages != "" {
		extent := newElem("extent")
		extent.set("unit", "pages")
		if pageRangeRe.MatchString(pages) {
			start, end := pageRange(pages)
			mapProperty(extent, "start", start)
			mapProperty(extent, "end", end)
		} else {
			mapProperty(extent, "list", pages)
		}
		part.add(extent)
	}

	if len(part.kids) > 0 {
		topOrHost.add(part)
	}

	originInfo := newElem("originInfo")
	mapProperty(originInfo, "edition", itemStr(item, "edition"))
	if place := itemStr(item, "place"); place != "" {
		placeEl := newElem("place")
		placeTerm := newElem("placeTerm")
		placeTerm.set("type", "text")
		placeTerm.addText(place)
		placeEl.add(placeTerm)
		originInfo.add(placeEl)
	}
	if publisher := itemStr(item, "publisher"); publisher != "" {
		mapProperty(originInfo, "publisher", publisher)
	} else if distributor := itemStr(item, "distributor"); distributor != "" {
		mapProperty(originInfo, "distributor", distributor)
	}
	if date := itemStr(item, "date"); date != "" {
		dateType := "dateCreated"
		switch itemType {
		case "book", "bookSection":
			dateType = "copyrightDate"
		case "journalArticle", "magazineArticle", "newspaperArticle":
			dateType = "dateIssued"
		}
		mapProperty(originInfo, dateType, date)
	}

	if numPages := itemStr(item, "numPages"); numPages != "" {
		physicalDescription := newElem("physicalDescription")
		mapProperty(physicalDescription, "extent", numPages+" p.")
		modsEl.add(physicalDescription)
	}

	if isPartial {
		switch itemType {
		case "journalArticle", "magazineArticle", "newspaperArticle":
			mapProperty(originInfo, "issuance", "continuing")
		case "bookSection", "conferencePaper", "dictionaryEntry", "encyclopediaArticle":
			mapProperty(originInfo, "issuance", "monographic")
		}
	} else {
		mapProperty(originInfo, "issuance", "monographic")
	}

	if len(originInfo.kids) > 0 {
		topOrHost.add(originInfo)
	}

	mapPropertyWith(topOrHost, "identifier", itemStr(item, "ISBN"), [2]string{"type", "isbn"})
	mapPropertyWith(topOrHost, "identifier", itemStr(item, "ISSN"), [2]string{"type", "issn"})
	mapPropertyWith(modsEl, "identifier", itemStr(item, "DOI"), [2]string{"type", "doi"})

	if conferenceName := itemStr(item, "conferenceName"); conferenceName != "" {
		name := newElem("name")
		name.set("type", "conference")
		mapProperty(name, "namePart", conferenceName)
	}

	if publicationTitle := itemStr(item, "publicationTitle"); publicationTitle != "" {
		titleInfo := newElem("titleInfo")
		mapProperty(titleInfo, "title", publicationTitle)
		host.add(titleInfo)
	}

	if journalAbbreviation := itemStr(item, "journalAbbreviation"); journalAbbreviation != "" {
		titleInfo := newElem("titleInfo")
		titleInfo.set("type", "abbreviated")
		mapProperty(titleInfo, "title", journalAbbreviation)
		host.add(titleInfo)
	}

	mapProperty(topOrHost, "classification", itemStr(item, "callNumber"))

	if url := itemStr(item, "url"); url != "" {
		location := newElem("location")
		urlEl := mapPropertyWith(location, "url", url, [2]string{"usage", "primary display"})
		if accessDate := itemStr(item, "accessDate"); accessDate != "" && urlEl != nil {
			urlEl.set("dateLastAccessed", accessDate)
		}
		modsEl.add(location)
	}

	if archiveLocation := itemStr(item, "archiveLocation"); archiveLocation != "" {
		location := newElem("location")
		mapProperty(location, "physicalLocation", archiveLocation)
		topOrHost.add(location)
	}

	mapProperty(modsEl, "abstract", itemStr(item, "abstractNote"))

	titleInfo := newElem("titleInfo")
	mapProperty(titleInfo, "title", itemStr(item, "series"))
	mapProperty(titleInfo, "title", itemStr(item, "seriesTitle"))
	mapProperty(titleInfo, "subTitle", itemStr(item, "seriesText"))
	if len(titleInfo.kids) > 0 {
		series.add(titleInfo)
	}

	if seriesNumber := itemStr(item, "seriesNumber"); seriesNumber != "" {
		seriesPart := newElem("part")
		detail := newElem("detail")
		detail.set("type", "volume")
		number := newElem("number")
		number.addText(seriesNumber)
		detail.add(number)
		seriesPart.add(detail)
		series.add(seriesPart)
	}

	if exportNotes {
		notes, _ := item["notes"].([]any)
		for _, raw := range notes {
			note := ""
			switch n := raw.(type) {
			case string:
				note = n
			case map[string]any:
				note, _ = n["note"].(string)
			}
			mapProperty(modsEl, "note", note)
		}
	}

	tags, _ := item["tags"].([]any)
	for _, raw := range tags {
		tag := ""
		switch t := raw.(type) {
		case string:
			tag = t
		case map[string]any:
			tag, _ = t["tag"].(string)
		}
		subject := newElem("subject")
		topic := newElem("topic")
		topic.addText(tag)
		subject.add(topic)
		modsEl.add(subject)
	}

	if language := itemStr(item, "language"); language != "" {
		languageEl := newElem("language")
		mapPropertyWith(languageEl, "languageTerm", language, [2]string{"type", "text"})
		modsEl.add(languageEl)
	}

	mapProperty(modsEl, "note", itemStr(item, "extra"))

	if len(recordInfo.kids) > 0 {
		modsEl.add(recordInfo)
	}
	if len(host.kids) > 0 {
		host.set("type", "host")
		modsEl.add(host)
	}
	if len(series.kids) > 0 {
		series.set("type", "series")
		topOrHost.add(series)
	}
	return modsEl
}

func isCorporate(fieldMode any) bool {
	switch v := fieldMode.(type) {
	case bool:
		return v
	case float64:
		return v == 1
	case int:
		return v == 1
	case string:
		return v == "1"
	}
	return false
}

var pageRangeRe = regexp.MustCompile(`^\s*([0-9]+) ?[-\x{2013}] ?([0-9]+)\s*$`)

func pageRange(pages string) (string, string) {
	m := pageRangeRe.FindStringSubmatch(pages)
	if m != nil {
		return m[1], m[2]
	}
	return pages, pages
}
