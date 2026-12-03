package tei

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	ID       = "032ae9b7-ab90-9205-a479-baf81f49184a"
	Label    = "TEI"
	Target   = "xml"
	Priority = 25
)

const teiNS = "http://www.tei-c.org/ns/1.0"

func init() {
	native.Register(native.Format{
		ID:       ID,
		Label:    Label,
		Target:   Target,
		Priority: Priority,
		DisplayOptions: map[string]any{
			"exportNotes":        false,
			"Export Tags":        false,
			"Generate XML IDs":   true,
			"Full TEI Document":  false,
			"Export Collections": false,
		},
		Export: exportData,
	})
}

func optionBool(options map[string]any, name string) bool {
	if options == nil {
		return false
	}
	if v, ok := options[name].(bool); ok {
		return v
	}
	return false
}

func str(item translate.Item, field string) string {
	v, _ := item[field].(string)
	return v
}

var (
	italicsRe        = regexp.MustCompile(`<i>`)
	italicsEndRe     = regexp.MustCompile(`</i>`)
	boldRe           = regexp.MustCompile(`<b>`)
	boldEndRe        = regexp.MustCompile(`</b>`)
	subscriptRe      = regexp.MustCompile(`<sub>`)
	subscriptEndRe   = regexp.MustCompile(`</sub>`)
	superscriptRe    = regexp.MustCompile(`<sup>`)
	superscriptEndRe = regexp.MustCompile(`</sup>`)
	smallCapsSpanRe  = regexp.MustCompile(`<span style="font-variant:\s*small-caps;">(.*?)</span>`)
	smallCapsRe      = regexp.MustCompile(`<sc>`)
	smallCapsEndRe   = regexp.MustCompile(`</sc>`)
	nocaseSpanRe     = regexp.MustCompile(`<span class="nocase">(.*?)</span>`)
	citationKeyRe    = regexp.MustCompile(`(?i)(?:^|\n)citation key\s*:\s*([^\s]+)(?:\n|$)`)
	xmlIDCharsRe     = regexp.MustCompile(`([ \t[\]:\x{00AD}\x{0021}-\x{002C}\x{2010}-\x{2021}])+`)
	xmlIDStartRe     = regexp.MustCompile(`^[^A-Z_a-z\x{00C0}-\x{00D6}\x{00D8}-\x{00F6}\x{00F8}-\x{02FF}\x{0370}-\x{037D}\x{037F}-\x{1FFF}\x{200C}-\x{200D}\x{2070}-\x{218F}\x{2C00}-\x{2FEF}\x{3001}-\x{D7FF}\x{F900}-\x{FDCF}\x{FDF0}-\x{FFFD}\x{10000}-\x{EFFFF}]`)
	xmlIDRestRe      = regexp.MustCompile(`[^-A-Z_a-z\x{00C0}-\x{00D6}\x{00D8}-\x{00F6}\x{00F8}-\x{02FF}\x{0370}-\x{037D}\x{037F}-\x{1FFF}\x{200C}-\x{200D}\x{2070}-\x{218F}\x{2C00}-\x{2FEF}\x{3001}-\x{D7FF}\x{F900}-\x{FDCF}\x{FDF0}-\x{FFFD}\x{10000}-\x{EFFFF}.0-9\x{00B7}\x{0300}-\x{036F}\x{203F}-\x{2040}]`)
	slashDateRe      = regexp.MustCompile(`^(.*?)\b([0-9]{1,4})(?:([\-\/\.\x{5e74}])([0-9]{1,2}))?(?:([\-\/\.\x{6708}])([0-9]{1,4}))?((?:\b|[^0-9]).*?)$`)
	yearOnlyRe       = regexp.MustCompile(`(?i)^(.*?)\b((?:circa |around |about |c\.? ?)?[0-9]{1,4}(?: ?B\.? ?C\.?(?: ?E\.?)?| ?C\.? ?E\.?| ?A\.? ?D\.?)|[0-9]{3,4})\b(.*?)$`)
	tagStripRe       = regexp.MustCompile(`<[^>]*>`)
)

func replaceFormatting(title string) string {
	title = italicsRe.ReplaceAllString(title, `<hi rend="italics">`)
	title = italicsEndRe.ReplaceAllString(title, `</hi>`)
	title = boldRe.ReplaceAllString(title, `<hi rend="bold">`)
	title = boldEndRe.ReplaceAllString(title, `</hi>`)
	title = subscriptRe.ReplaceAllString(title, `<hi rend="sub">`)
	title = subscriptEndRe.ReplaceAllString(title, `</hi>`)
	title = superscriptRe.ReplaceAllString(title, `<hi rend="sup">`)
	title = superscriptEndRe.ReplaceAllString(title, `</hi>`)
	title = smallCapsSpanRe.ReplaceAllString(title, `<hi rend="smallcaps">$1</hi>`)
	title = smallCapsRe.ReplaceAllString(title, `<hi rend="smallcaps">`)
	title = smallCapsEndRe.ReplaceAllString(title, `</hi>`)
	title = nocaseSpanRe.ReplaceAllString(title, `<hi rend="nocase">$1</hi>`)
	return title
}

type exporter struct {
	exportNotes bool
	exportTags  bool
	generateIDs bool
	ids         map[string]*elem
	generated   map[string]*elem
}

func (e *exporter) genXMLID(item translate.Item) string {
	citationKey := str(item, "citationKey")
	if extra := str(item, "extra"); extra != "" {
		if m := citationKeyRe.FindStringSubmatch(extra); m != nil {
			citationKey = m[1]
		}
	}
	if citationKey != "" {
		return citationKey
	}
	xmlid := ""
	creators, _ := item["creators"].([]any)
	var first map[string]any
	if len(creators) > 0 {
		first, _ = creators[0].(map[string]any)
	}
	lastName, _ := first["lastName"].(string)
	name, _ := first["name"].(string)
	if first != nil && (lastName != "" || name != "") {
		if lastName != "" {
			xmlid = lastName
		}
		if name != "" {
			xmlid = name
		}
		if date := str(item, "date"); date != "" {
			if year := dateYear(date); year != "" {
				xmlid += year
			}
		}
		xmlid = xmlIDCharsRe.ReplaceAllString(xmlid, "_")
		xmlid = xmlIDStartRe.ReplaceAllString(xmlid, "")
		xmlid = xmlIDRestRe.ReplaceAllString(xmlid, "")
	} else {
		uri := str(item, "uri")
		n := strings.LastIndex(uri, "/")
		xmlid += "zoteroItem_" + uri[n+1:]
	}
	cur := xmlid
	if _, exists := e.ids[cur]; exists {
		firstID := xmlid + "a"
		if _, ok := e.ids[firstID]; !ok {
			if prev, ok := e.ids[cur]; ok {
				for i := range prev.attrs {
					if prev.attrs[i].name == "xml:id" {
						prev.attrs[i].value = firstID
					}
				}
				e.ids[firstID] = prev
			}
		}
		for i := 98; ; i++ {
			if _, exists := e.ids[cur]; !exists {
				break
			}
			cur = xmlid + string(rune(i))
			if i == 122 {
				i = 97
				xmlid += "a"
			}
		}
		xmlid = cur
	}
	return xmlid
}

type creatorInfo struct {
	firstName   string
	lastName    string
	name        string
	creatorType string
}

func parseCreators(item translate.Item) []creatorInfo {
	raw, _ := item["creators"].([]any)
	out := make([]creatorInfo, 0, len(raw))
	for _, entry := range raw {
		creator, _ := entry.(map[string]any)
		info := creatorInfo{}
		info.firstName, _ = creator["firstName"].(string)
		info.lastName, _ = creator["lastName"].(string)
		info.name, _ = creator["name"].(string)
		info.creatorType, _ = creator["creatorType"].(string)
		out = append(out, info)
	}
	return out
}

var analyticItemTypes = map[string]bool{
	"journalArticle":      true,
	"bookSection":         true,
	"magazineArticle":     true,
	"newspaperArticle":    true,
	"conferencePaper":     true,
	"encyclopediaArticle": true,
	"dictionaryEntry":     true,
	"webpage":             true,
}

func (e *exporter) generateItem(item translate.Item, uri string) *elem {
	itemType := str(item, "itemType")
	isAnalytic := analyticItemTypes[itemType]

	bibl := newElem("biblStruct")
	bibl.set("type", itemType)

	if e.generateIDs {
		xmlid := ""
		if _, done := e.generated[uri]; !done {
			xmlid = e.genXMLID(item)
			bibl.set("xml:id", xmlid)
			e.ids[xmlid] = bibl
		} else {
			parent := e.generated[uri]
			parentID := ""
			for _, a := range parent.attrs {
				if a.name == "xml:id" {
					parentID = a.value
				}
			}
			bibl.set("sameAs", "#"+parentID)
			myXmlID := "zoteroItem_" + uri
			bibl.set("xml:id", myXmlID)
			e.ids[myXmlID] = bibl
		}
		bibl.set("corresp", uri)
	}
	e.generated[uri] = bibl

	monogr := newElem("monogr")
	var analytic *elem
	var series *elem
	if isAnalytic {
		analytic = newElem("analytic")
		bibl.add(analytic)
		bibl.add(monogr)
		analyticTitle := newElem("title")
		analyticTitle.set("level", "a")
		analytic.add(analyticTitle)
		if title := str(item, "title"); title != "" {
			analyticTitle.addText(replaceFormatting(title))
		}
		if doi := str(item, "DOI"); doi != "" {
			idno := newElem("idno")
			idno.set("type", "DOI")
			idno.addText(doi)
			analytic.add(idno)
		}
		publicationTitle := firstNonEmpty(str(item, "bookTitle"), str(item, "proceedingsTitle"),
			str(item, "encyclopediaTitle"), str(item, "dictionaryTitle"),
			str(item, "publicationTitle"), str(item, "websiteTitle"))
		if publicationTitle != "" {
			pubTitle := newElem("title")
			if itemType == "journalArticle" {
				pubTitle.set("level", "j")
			} else {
				pubTitle.set("level", "m")
			}
			pubTitle.addText(replaceFormatting(publicationTitle))
			monogr.add(pubTitle)
		}
		if shortTitle := str(item, "shortTitle"); shortTitle != "" {
			title := newElem("title")
			title.set("type", "short")
			title.addText(shortTitle)
			analytic.add(title)
		}
	} else {
		bibl.add(monogr)
		if title := str(item, "title"); title != "" {
			titleEl := newElem("title")
			titleEl.set("level", "m")
			titleEl.addText(replaceFormatting(title))
			monogr.add(titleEl)
		} else if str(item, "conferenceName") == "" {
			monogr.add(newElem("title"))
		}
		if shortTitle := str(item, "shortTitle"); shortTitle != "" {
			titleEl := newElem("title")
			titleEl.set("type", "short")
			titleEl.addText(shortTitle)
			monogr.add(titleEl)
		}
		if doi := str(item, "DOI"); doi != "" {
			idno := newElem("idno")
			idno.set("type", "DOI")
			idno.addText(doi)
			monogr.add(idno)
		}
	}

	if conferenceName := str(item, "conferenceName"); conferenceName != "" {
		titleEl := newElem("title")
		titleEl.set("type", "conferenceName")
		titleEl.addText(replaceFormatting(conferenceName))
		monogr.add(titleEl)
	}

	if str(item, "series") != "" || str(item, "seriesTitle") != "" {
		series = newElem("series")
		bibl.add(series)
		if value := str(item, "series"); value != "" {
			titleEl := newElem("title")
			titleEl.set("level", "s")
			titleEl.addText(replaceFormatting(value))
			series.add(titleEl)
		}
		if value := str(item, "seriesTitle"); value != "" {
			titleEl := newElem("title")
			titleEl.set("level", "s")
			titleEl.set("type", "alternative")
			titleEl.addText(replaceFormatting(value))
			series.add(titleEl)
		}
		if value := str(item, "seriesText"); value != "" {
			note := newElem("note")
			note.set("type", "description")
			note.addText(value)
			series.add(note)
		}
		if value := str(item, "seriesNumber"); value != "" {
			scope := newElem("biblScope")
			scope.set("unit", "volume")
			scope.addText(value)
			series.add(scope)
		}
	}

	if value := str(item, "ISBN"); value != "" {
		idno := newElem("idno")
		idno.set("type", "ISBN")
		idno.addText(value)
		monogr.add(idno)
	}
	if value := str(item, "ISSN"); value != "" {
		idno := newElem("idno")
		idno.set("type", "ISSN")
		idno.addText(value)
		monogr.add(idno)
	}
	if value := str(item, "callNumber"); value != "" {
		idno := newElem("idno")
		idno.set("type", "callNumber")
		idno.addText(value)
		monogr.add(idno)
	}
	if value := str(item, "numberOfVolumes"); value != "" {
		extent := newElem("extent")
		extent.addText(value)
		monogr.add(extent)
	}

	for _, creator := range parseCreators(item) {
		var curCreator *elem
		var curRespStmt *elem
		creatorType := creator.creatorType
		switch {
		case creatorType == "author":
			curCreator = newElem("author")
		case creatorType == "editor":
			curCreator = newElem("editor")
		case creatorType == "seriesEditor":
			curCreator = newElem("editor")
		case creatorType == "bookAuthor":
			curCreator = newElem("author")
		default:
			curRespStmt = newElem("respStmt")
			resp := newElem("resp")
			resp.addText(creatorType)
			curRespStmt.add(resp)
			curCreator = newElem("persName")
			curRespStmt.add(curCreator)
		}
		if creator.firstName != "" {
			forename := newElem("forename")
			forename.addText(creator.firstName)
			curCreator.add(forename)
		}
		if creator.lastName != "" {
			var surname *elem
			if creator.firstName != "" {
				surname = newElem("surname")
			} else {
				surname = newElem("name")
			}
			surname.addText(creator.lastName)
			curCreator.add(surname)
		}
		if creator.name != "" {
			name := newElem("name")
			name.addText(creator.name)
			curCreator.add(name)
		}
		if curRespStmt != nil {
			curCreator = curRespStmt
		}

		switch {
		case creatorType == "seriesEditor" && series != nil:
			series.add(curCreator)
		case isAnalytic && creatorType != "editor" && creatorType != "bookAuthor":
			analytic.add(curCreator)
		default:
			monogr.add(curCreator)
		}
	}

	if edition := str(item, "edition"); edition != "" {
		editionEl := newElem("edition")
		editionEl.addText(edition)
		monogr.add(editionEl)
	} else if version := str(item, "versionNumber"); version != "" {
		editionEl := newElem("edition")
		editionEl.addText(version)
		monogr.add(editionEl)
	}

	imprint := newElem("imprint")
	monogr.add(imprint)

	if value := str(item, "place"); value != "" {
		pubPlace := newElem("pubPlace")
		pubPlace.addText(value)
		imprint.add(pubPlace)
	}
	if value := str(item, "volume"); value != "" {
		scope := newElem("biblScope")
		scope.set("unit", "volume")
		scope.addText(value)
		imprint.add(scope)
	}
	if value := str(item, "issue"); value != "" {
		scope := newElem("biblScope")
		scope.set("unit", "issue")
		scope.addText(value)
		imprint.add(scope)
	}
	if value := str(item, "section"); value != "" {
		scope := newElem("biblScope")
		scope.set("unit", "chapter")
		scope.addText(value)
		imprint.add(scope)
	}
	if value := str(item, "pages"); value != "" {
		scope := newElem("biblScope")
		scope.set("unit", "page")
		scope.addText(value)
		imprint.add(scope)
	}
	if value := str(item, "publisher"); value != "" {
		publisher := newElem("publisher")
		publisher.addText(value)
		imprint.add(publisher)
	}
	if date := str(item, "date"); date != "" {
		imprintDate := newElem("date")
		if year := dateYear(date); year != "" {
			imprintDate.addText(year)
		} else {
			imprintDate.addText(date)
		}
		imprint.add(imprintDate)
	} else {
		imprint.add(newElem("date"))
	}

	if value := str(item, "accessDate"); value != "" {
		note := newElem("note")
		note.set("type", "accessed")
		note.addText(value)
		imprint.add(note)
	}
	if value := str(item, "url"); value != "" {
		note := newElem("note")
		note.set("type", "url")
		note.addText(value)
		imprint.add(note)
	}
	if value := str(item, "thesisType"); value != "" {
		note := newElem("note")
		note.set("type", "thesisType")
		note.addText(value)
		imprint.add(note)
	}

	if e.exportNotes {
		notes, _ := item["notes"].([]any)
		for _, raw := range notes {
			noteText := ""
			switch n := raw.(type) {
			case string:
				noteText = n
			case map[string]any:
				noteText, _ = n["note"].(string)
			}
			noteText = unescapeHTML(tagStripRe.ReplaceAllString(noteText, ""))
			note := newElem("note")
			note.addText(noteText)
			bibl.add(note)
		}
	}

	if e.exportTags {
		tags, _ := item["tags"].([]any)
		if len(tags) > 0 {
			tagsEl := newElem("note")
			tagsEl.set("type", "tags")
			for _, raw := range tags {
				tag := ""
				switch t := raw.(type) {
				case string:
					tag = t
				case map[string]any:
					tag, _ = t["tag"].(string)
				}
				tagEl := newElem("note")
				tagEl.set("type", "tag")
				tagEl.addText(tag)
				tagsEl.add(tagEl)
			}
			bibl.add(tagsEl)
		}
	}

	return bibl
}

var htmlUnescaper = strings.NewReplacer(
	"&amp;", "&",
	"&lt;", "<",
	"&gt;", ">",
	"&quot;", "\"",
	"&#39;", "'",
	"&nbsp;", "\u00a0",
)

func unescapeHTML(value string) string {
	return htmlUnescaper.Replace(value)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	options := in.Options
	e := &exporter{
		exportNotes: optionBool(options, "exportNotes"),
		exportTags:  optionBool(options, "Export Tags"),
		generateIDs: optionBool(options, "Generate XML IDs"),
		ids:         map[string]*elem{},
		generated:   map[string]*elem{},
	}

	var listBibls []*elem
	if optionBool(options, "Export Collections") && len(in.Collections) > 0 {
		for _, collection := range in.Collections {
			if list := e.generateCollection(collection, in.Items); list != nil {
				listBibls = append(listBibls, list)
			}
		}
	} else {
		listBibl := newElem("listBibl")
		for _, item := range in.Items {
			itemType := str(item, "itemType")
			if itemType == "attachment" {
				continue
			}
			listBibl.add(e.generateItem(item, itemURI(item)))
		}
		listBibls = append(listBibls, listBibl)
	}

	var output *elem
	switch {
	case optionBool(options, "Full TEI Document"):
		output = e.generateTEIDocument(listBibls)
	case len(listBibls) > 1:
		output = newElem("listBibl")
		for _, list := range listBibls {
			output.add(list)
		}
	case len(listBibls) == 1:
		output = listBibls[0]
	default:
		output = newElem("empty")
	}
	output.set("xmlns", teiNS)

	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	sb.WriteString("\n")
	output.write(&sb)
	return sb.String(), nil
}

func (e *exporter) generateTEIDocument(listBibls []*elem) *elem {
	doc := newElem("TEI")
	header := newElem("teiHeader")
	fileDesc := newElem("fileDesc")
	titleStmt := newElem("titleStmt")
	titleStmt.add(newElem("title").addText("Exported from Zotero"))
	fileDesc.add(titleStmt)
	publicationStmt := newElem("publicationStmt")
	publicationStmt.add(newElem("p").addText("unpublished"))
	fileDesc.add(publicationStmt)
	sourceDesc := newElem("sourceDesc")
	sourceDesc.add(newElem("p").addText("Generated from Zotero database"))
	fileDesc.add(sourceDesc)
	header.add(fileDesc)
	doc.add(header)
	text := newElem("text")
	body := newElem("body")
	text.add(body)
	doc.add(text)
	for _, list := range listBibls {
		body.add(list)
	}
	return doc
}

func (e *exporter) generateCollection(collection translate.Collection, items []translate.Item) *elem {
	if len(collection.Items) == 0 && len(collection.Children) == 0 {
		return nil
	}
	listBibl := newElem("listBibl")
	head := newElem("head")
	head.addText(collection.Name)
	listBibl.add(head)
	for _, key := range collection.Items {
		for _, item := range items {
			if str(item, "key") == key {
				listBibl.add(e.generateItem(item, itemURI(item)))
				break
			}
		}
	}
	for _, child := range collection.Children {
		if list := e.generateCollection(child, items); list != nil {
			listBibl.add(list)
		}
	}
	return listBibl
}

func itemURI(item translate.Item) string {
	if uri := str(item, "uri"); uri != "" {
		return uri
	}
	return "undefined"
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return n
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := []byte{}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func dateYear(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	if value == "" {
		return ""
	}
	if m := slashDateRe.FindStringSubmatch(value); m != nil {
		sane := m[5] == "" || m[3] == "" || m[3] == m[5] || (m[3] == "年" && m[5] == "月")
		allParts := m[2] != "" && m[4] != "" && m[6] != ""
		whole := m[1] == "" && m[7] == ""
		if sane && (allParts || whole) {
			year := m[2]
			month := m[4]
			day := m[6]
			longYear := len(year) > 2
			if year != "" {
				y := atoi(year)
				if y > 0 && y < 100 && !longYear {
					y += 2000
				}
				monthNum := atoi(month)
				dayNum := atoi(day)
				if monthNum > 12 {
					monthNum, dayNum = dayNum, monthNum
				}
				if (monthNum == 0 || monthNum <= 12) && (dayNum == 0 || dayNum <= 31) {
					return itoa(y)
				}
			}
		}
	}
	if m := yearOnlyRe.FindStringSubmatch(value); m != nil {
		return m[2]
	}
	return ""
}
