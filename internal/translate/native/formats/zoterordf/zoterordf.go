package zoterordf

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/formats/rdfcore"
)

const (
	ID   = "14763d24-8ba0-45df-8f52-b8d1108e7ac9"
	Name = "Zotero RDF"

	nsBib    = "http://purl.org/net/biblio#"
	nsDC     = "http://purl.org/dc/elements/1.1/"
	nsDCTerm = "http://purl.org/dc/terms/"
	nsPrism  = "http://prismstandard.org/namespaces/1.2/basic/"
	nsFoaf   = "http://xmlns.com/foaf/0.1/"
	nsVcard  = "http://nwalsh.com/rdf/vCard#"
	nsVcard2 = "http://www.w3.org/2006/vcard/ns#"
	nsLink   = "http://purl.org/rss/1.0/modules/link/"
	nsZ      = "http://www.zotero.org/namespaces/export#"

	nsRDF = rdfcore.RDFNS
)

func init() {
	native.Register(native.Format{
		ID:             ID,
		Label:          Name,
		Target:         "rdf",
		Priority:       25,
		DisplayOptions: map[string]any{"exportNotes": true, "exportFileData": false},
		ConfigOptions:  map[string]any{"getCollections": true, "dataMode": "rdf/xml"},
		Export:         export,
	})
}

func export(ctx context.Context, in native.ExportInput) (string, error) {
	e := &exporter{
		store:     rdfcore.NewStore(),
		resources: map[string]rdfcore.Term{},
		used:      map[string]bool{},
		notes:     boolOption(in.Options, "exportNotes"),
	}
	e.store.AddNamespace("bib", nsBib)
	e.store.AddNamespace("dc", nsDC)
	e.store.AddNamespace("dcterms", nsDCTerm)
	e.store.AddNamespace("prism", nsPrism)
	e.store.AddNamespace("foaf", nsFoaf)
	e.store.AddNamespace("vcard", nsVcard)
	e.store.AddNamespace("vcard2", nsVcard2)
	e.store.AddNamespace("link", nsLink)
	e.store.AddNamespace("z", nsZ)

	ids := make([]string, len(in.Items))
	for i, item := range in.Items {
		if id := text(item["itemID"]); id != "" {
			ids[i] = id
		} else {
			ids[i] = strconv.Itoa(i + 1)
		}
	}

	for i, item := range in.Items {
		isbn := text(item["ISBN"])
		testISBN := "urn:isbn:" + encodeURI(isbn)
		url := text(item["url"])
		if isbn != "" && !e.used[testISBN] {
			e.resources[ids[i]] = rdfcore.NewSym(testISBN)
			e.used[testISBN] = true
		} else if text(item["itemType"]) != "attachment" && url != "" && !e.used[url] {
			e.resources[ids[i]] = rdfcore.NewSym(url)
			e.used[url] = true
		} else {
			e.resources[ids[i]] = rdfcore.NewSym("#item_" + ids[i])
		}
		for _, raw := range asList(item["notes"]) {
			note, _ := raw.(map[string]any)
			if note == nil {
				continue
			}
			nid := text(note["itemID"])
			e.resources[nid] = rdfcore.NewSym("#item_" + nid)
		}
		for _, raw := range asList(item["attachments"]) {
			att, _ := raw.(map[string]any)
			if att == nil {
				continue
			}
			aid := text(att["itemID"])
			e.resources[aid] = rdfcore.NewSym("#item_" + aid)
		}
	}

	for i, item := range in.Items {
		if uri := text(item["uri"]); uri != "" {
			e.resources[uri] = e.resources[ids[i]]
		}
	}
	for i, item := range in.Items {
		itemType := text(item["itemType"])
		e.generateItem(item, itemType, e.resources[ids[i]])
	}

	byKey := map[string]rdfcore.Term{}
	for i, item := range in.Items {
		if key := text(item["key"]); key != "" {
			byKey[key] = e.resources[ids[i]]
		}
	}
	for _, c := range in.Collections {
		e.generateCollection(c, byKey)
	}
	return e.store.SerializeXML(), nil
}

type exporter struct {
	store     *rdfcore.Store
	resources map[string]rdfcore.Term
	used      map[string]bool
	notes     bool
}

func (e *exporter) blank() rdfcore.Term {
	return e.store.NewBlank()
}

func (e *exporter) addResource(subject rdfcore.Term, predicate, uri string) {
	e.store.Add(subject, rdfcore.NewSym(predicate), rdfcore.NewSym(uri))
}

func (e *exporter) addTerm(subject rdfcore.Term, predicate string, object rdfcore.Term) {
	e.store.Add(subject, rdfcore.NewSym(predicate), object)
}

func (e *exporter) addLiteral(subject rdfcore.Term, predicate, value string) {
	e.store.Add(subject, rdfcore.NewSym(predicate), rdfcore.NewLit(value))
}

func (e *exporter) generateCollection(c translate.Collection, byKey map[string]rdfcore.Term) {
	res := rdfcore.NewSym("#collection_" + strconv.FormatInt(c.ID, 10))
	e.addResource(res, nsRDF+"type", nsZ+"Collection")
	e.addLiteral(res, nsDC+"title", c.Name)
	for _, key := range c.Items {
		if r, ok := byKey[key]; ok {
			e.addTerm(res, nsDCTerm+"hasPart", r)
		}
	}
	for _, child := range c.Children {
		e.addResource(res, nsDCTerm+"hasPart", "#collection_"+strconv.FormatInt(child.ID, 10))
		e.generateCollection(child, byKey)
	}
}

func (e *exporter) generateTags(resource rdfcore.Term, tags []any) {
	for _, raw := range tags {
		tag := ""
		tagType := 0
		switch t := raw.(type) {
		case string:
			tag = t
		case map[string]any:
			tag = text(t["tag"])
			if tag == "" {
				tag = text(t["name"])
			}
			tagType = intValue(t["type"])
		case translate.Item:
			tag = text(t["tag"])
			tagType = intValue(t["type"])
		}
		if tag == "" {
			continue
		}
		if tagType == 1 {
			tagResource := e.blank()
			e.addResource(tagResource, nsRDF+"type", nsZ+"AutomaticTag")
			e.addLiteral(tagResource, nsRDF+"value", tag)
			e.addTerm(resource, nsDC+"subject", tagResource)
		} else {
			e.addLiteral(resource, nsDC+"subject", tag)
		}
	}
}

func (e *exporter) generateRelations(resource rdfcore.Term, relations any) {
	m, ok := relations.(map[string]any)
	if !ok {
		return
	}
	for predicate, value := range m {
		if predicate != "dc:relation" {
			continue
		}
		for _, uri := range asList(value) {
			key := text(uri)
			if r, ok := e.resources[key]; ok {
				e.addTerm(resource, nsDC+"relation", r)
			}
		}
	}
}

func (e *exporter) generateItem(raw map[string]any, zoteroType string, resource rdfcore.Term) {
	item := applyBases(raw)
	fields := legacyFields(raw)
	var container string
	typeURI := ""
	switch zoteroType {
	case "book":
		typeURI = nsBib + "Book"
	case "bookSection":
		typeURI = nsBib + "BookSection"
		container = nsBib + "Book"
	case "journalArticle":
		typeURI = nsBib + "Article"
		container = nsBib + "Journal"
	case "magazineArticle":
		typeURI = nsBib + "Article"
		container = nsBib + "Periodical"
	case "newspaperArticle":
		typeURI = nsBib + "Article"
		container = nsBib + "Newspaper"
	case "thesis":
		typeURI = nsBib + "Thesis"
	case "letter":
		typeURI = nsBib + "Letter"
	case "manuscript":
		typeURI = nsBib + "Manuscript"
	case "interview":
		typeURI = nsBib + "Interview"
	case "film":
		typeURI = nsBib + "MotionPicture"
	case "artwork":
		typeURI = nsBib + "Illustration"
	case "webpage":
		typeURI = nsBib + "Document"
		container = nsZ + "Website"
	case "note":
		typeURI = nsBib + "Memo"
		if !e.notes {
			return
		}
	case "attachment":
		typeURI = nsZ + "Attachment"
	case "report":
		typeURI = nsBib + "Report"
	case "bill":
		typeURI = nsBib + "Legislation"
	case "case":
		typeURI = nsBib + "Document"
		container = nsBib + "CourtReporter"
	case "hearing":
		typeURI = nsBib + "Report"
	case "patent":
		typeURI = nsBib + "Patent"
	case "statute":
		typeURI = nsBib + "Legislation"
	case "email":
		typeURI = nsBib + "Letter"
	case "map":
		typeURI = nsBib + "Image"
	case "blogPost":
		typeURI = nsBib + "Document"
		container = nsZ + "Blog"
	case "instantMessage":
		typeURI = nsBib + "Letter"
	case "forumPost":
		typeURI = nsBib + "Document"
		container = nsZ + "Forum"
	case "audioRecording":
		typeURI = nsBib + "Recording"
	case "presentation":
		typeURI = nsBib + "ConferenceProceedings"
	case "videoRecording":
		typeURI = nsBib + "Recording"
	case "tvBroadcast":
		typeURI = nsBib + "Recording"
	case "radioBroadcast":
		typeURI = nsBib + "Recording"
	case "podcast":
		typeURI = nsBib + "Recording"
	case "computerProgram":
		typeURI = nsBib + "Data"
	case "encyclopediaArticle", "dictionaryEntry":
		container = nsBib + "Book"
	case "conferencePaper":
		container = nsBib + "Journal"
	}

	if typeURI != "" {
		e.addResource(resource, nsRDF+"type", typeURI)
	}
	e.addLiteral(resource, nsZ+"itemType", zoteroType)

	var section rdfcore.Term
	if value := text(item["section"]); value != "" {
		section = e.blank()
		e.addResource(section, nsRDF+"type", nsBib+"Part")
		e.addLiteral(section, nsDC+"title", value)
		e.addTerm(resource, nsDCTerm+"isPartOf", section)
	}

	var containerElement rdfcore.Term
	if container != "" {
		issn := text(item["ISSN"])
		testISSN := "urn:issn:" + encodeURI(issn)
		if issn != "" && !e.store.HasArcsIn(rdfcore.NewSym(testISSN)) {
			containerElement = rdfcore.NewSym(testISSN)
		} else {
			containerElement = e.blank()
		}
		from := resource
		if section != nil {
			from = section
		}
		e.addTerm(from, nsDCTerm+"isPartOf", containerElement)
		e.addResource(containerElement, nsRDF+"type", container)
	}

	var series rdfcore.Term
	if text(item["series"]) != "" || text(item["seriesTitle"]) != "" ||
		text(item["seriesText"]) != "" || text(item["seriesNumber"]) != "" {
		series = e.blank()
		e.addResource(series, nsRDF+"type", nsBib+"Series")
		from := resource
		if containerElement != nil {
			from = containerElement
		}
		e.addTerm(from, nsDCTerm+"isPartOf", series)
	}

	var organization rdfcore.Term
	if zoteroType == "nsfReviewer" {
		organization = e.blank()
		e.addResource(organization, nsRDF+"type", nsVcard2+"Organization")
		e.addTerm(resource, nsVcard2+"org", organization)
	} else if text(item["publisher"]) != "" || text(item["distributor"]) != "" ||
		text(item["label"]) != "" || text(item["company"]) != "" ||
		text(item["institution"]) != "" || text(item["place"]) != "" {
		organization = e.blank()
		e.addResource(organization, nsRDF+"type", nsFoaf+"Organization")
		e.addTerm(resource, nsDC+"publisher", organization)
	}

	creators := asList(item["creators"])
	containers := map[string]rdfcore.Term{}
	for _, raw := range creators {
		creator, _ := raw.(map[string]any)
		if creator == nil {
			continue
		}
		last := text(creator["lastName"])
		first := text(creator["firstName"])
		if name := text(creator["name"]); name != "" {
			last = name
			first = ""
		}
		node := e.blank()
		e.addResource(node, nsRDF+"type", nsFoaf+"Person")
		if last != "" {
			e.addLiteral(node, nsFoaf+"surname", last)
		}
		if first != "" {
			e.addLiteral(node, nsFoaf+"givenName", first)
		}
		role := text(creator["creatorType"])
		if role == "" {
			role = "author"
		}
		var tag string
		switch role {
		case "author", "editor", "contributor":
			tag = nsBib + role + "s"
		default:
			tag = nsZ + role + "s"
		}
		list, ok := containers[tag]
		if !ok {
			list = e.blank()
			e.store.NewContainerSeq(list)
			e.addTerm(resource, tag, list)
			containers[tag] = list
		}
		e.store.AddContainerElement(list, node)
	}

	if e.notes {
		for _, raw := range asList(item["notes"]) {
			note, _ := raw.(map[string]any)
			if note == nil {
				continue
			}
			noteResource := e.resources[text(note["itemID"])]
			if noteResource == nil {
				continue
			}
			e.addResource(noteResource, nsRDF+"type", nsBib+"Memo")
			e.addLiteral(noteResource, nsRDF+"value", text(note["note"]))
			e.addTerm(resource, nsDCTerm+"isReferencedBy", noteResource)
			e.generateRelations(noteResource, note["relations"])
			e.generateTags(noteResource, asList(note["tags"]))
		}
	}

	for _, raw := range asList(item["attachments"]) {
		att, _ := raw.(map[string]any)
		if att == nil {
			continue
		}
		attResource := e.resources[text(att["itemID"])]
		if attResource == nil {
			continue
		}
		e.addTerm(resource, nsLink+"link", attResource)
		e.generateItem(att, "attachment", attResource)
	}

	if path := text(item["defaultPath"]); path != "" {
		e.addResource(resource, nsZ+"path", path)
	} else if path := text(item["path"]); path != "" {
		e.addResource(resource, nsZ+"path", path)
	}

	e.generateRelations(resource, item["relations"])
	e.generateTags(resource, asList(item["tags"]))

	for _, f := range fields {
		e.generateField(item, zoteroType, resource, section, series, containerElement, organization, f)
	}

	if title := displayTitle(item); title != "" {
		e.addLiteral(resource, nsZ+"displayTitle", title)
	}
}

var typeProperties = map[string]bool{
	"reportType": true, "videoRecordingType": true, "letterType": true,
	"manuscriptType": true, "mapType": true, "thesisType": true, "websiteType": true,
	"audioRecordingType": true, "presentationType": true, "postType": true,
	"audioFileType": true,
}

var ignoreProperties = map[string]bool{
	"itemID": true, "itemType": true, "firstCreator": true, "dateAdded": true,
	"dateModified": true, "section": true, "sourceItemID": true,
}

func (e *exporter) generateField(item map[string]any, zoteroType string, resource, section, series, containerElement, organization rdfcore.Term, f fieldPair) {
	value := f.value
	property := f.name
	target := resource
	if containerElement != nil {
		target = containerElement
	}
	seriesTarget := resource
	if series != nil {
		seriesTarget = series
	}

	switch property {
	case "title":
		if zoteroType == "nsfReviewer" {
			e.addLiteral(resource, nsVcard2+"fn", value)
		} else {
			e.addLiteral(resource, nsDC+"title", value)
		}
	case "source":
		e.addLiteral(resource, nsDC+"source", value)
	case "url":
		if text(item["homepage"]) != "" {
			e.addLiteral(resource, nsVcard2+"url", value)
		} else {
			term := e.blank()
			e.addResource(term, nsRDF+"type", nsDCTerm+"URI")
			e.addLiteral(term, nsRDF+"value", value)
			e.addTerm(resource, nsDC+"identifier", term)
		}
	case "accessionNumber":
		e.addLiteral(resource, nsDC+"identifier", value)
	case "rights":
		e.addLiteral(resource, nsDC+"rights", value)
	case "edition", "version":
		e.addLiteral(resource, nsPrism+"edition", value)
	case "date":
		if text(item["dateSent"]) != "" {
			e.addLiteral(resource, nsDCTerm+"dateSubmitted", value)
		} else {
			e.addLiteral(resource, nsDC+"date", value)
		}
	case "accessDate":
		e.addLiteral(resource, nsDCTerm+"dateSubmitted", value)
	case "issueDate":
		e.addLiteral(resource, nsDCTerm+"issued", value)
	case "pages":
		e.addLiteral(resource, nsBib+"pages", value)
	case "extra":
		e.addLiteral(resource, nsDC+"description", value)
	case "mimeType":
		e.addLiteral(resource, nsLink+"type", value)
	case "charset":
		e.addLiteral(resource, nsLink+"charset", value)
	case "ISSN":
		e.addLiteral(target, nsDC+"identifier", "ISSN "+value)
	case "ISBN":
		e.addLiteral(target, nsDC+"identifier", "ISBN "+value)
	case "DOI":
		e.addLiteral(target, nsDC+"identifier", "DOI "+value)
	case "publicationTitle", "reporter":
		e.addLiteral(target, nsDC+"title", value)
	case "journalAbbreviation":
		e.addLiteral(target, nsDCTerm+"alternative", value)
	case "volume":
		e.addLiteral(target, nsPrism+"volume", value)
	case "issue", "number", "patentNumber":
		e.addLiteral(target, nsPrism+"number", value)
	case "callNumber":
		term := e.blank()
		e.addResource(term, nsRDF+"type", nsDCTerm+"LCC")
		e.addLiteral(term, nsRDF+"value", value)
		e.addTerm(resource, nsDC+"subject", term)
	case "abstractNote":
		e.addLiteral(resource, nsDCTerm+"abstract", value)
	case "series":
		e.addLiteral(seriesTarget, nsDC+"title", value)
	case "seriesTitle":
		e.addLiteral(seriesTarget, nsDCTerm+"alternative", value)
	case "seriesText":
		e.addLiteral(seriesTarget, nsDC+"description", value)
	case "seriesNumber":
		e.addLiteral(seriesTarget, nsDC+"identifier", value)
	case "publisher", "distributor", "label", "company", "institution":
		if zoteroType == "nsfReviewer" {
			e.addLiteral(organization, nsVcard2+"organization-name", value)
		} else if organization != nil {
			e.addLiteral(organization, nsFoaf+"name", value)
		}
	case "place":
		address := e.blank()
		e.addResource(address, nsRDF+"type", nsVcard+"Address")
		e.addLiteral(address, nsVcard+"locality", value)
		if organization != nil {
			e.addTerm(organization, nsVcard+"adr", address)
		}
	case "archiveLocation":
		e.addLiteral(resource, nsDC+"coverage", value)
	case "interviewMedium", "artworkMedium":
		e.addLiteral(resource, nsDCTerm+"medium", value)
	case "conferenceName":
		conference := e.blank()
		e.addResource(conference, nsRDF+"type", nsBib+"Conference")
		e.addLiteral(conference, nsDC+"title", value)
		e.addTerm(resource, nsBib+"presentedAt", conference)
	case "note":
		if e.notes {
			if text(item["itemType"]) == "attachment" {
				e.addLiteral(resource, nsDC+"description", value)
			} else if text(item["itemType"]) == "note" {
				e.addLiteral(resource, nsRDF+"value", value)
			}
		}
	case "address":
		address := e.blank()
		e.addResource(address, nsRDF+"type", nsVcard2+"Address")
		e.addLiteral(address, nsVcard2+"label", value)
		e.addTerm(resource, nsVcard2+"adr", address)
	case "telephone":
		e.addLiteral(resource, nsVcard2+"tel", value)
	case "email":
		e.addLiteral(resource, nsVcard2+"email", value)
	case "accepted":
		e.addLiteral(resource, nsDCTerm+"dateAccepted", value)
	default:
		if typeProperties[property] {
			e.addLiteral(resource, nsDC+"type", value)
			return
		}
		if ignoreProperties[property] {
			return
		}
		e.addLiteral(resource, nsZ+property, value)
	}
}

func applyBases(item map[string]any) map[string]any {
	schema := native.Schema()
	itemType := text(item["itemType"])
	out := make(map[string]any, len(item)+4)
	for k, v := range item {
		out[k] = v
	}
	for _, name := range schema.Fields(itemType) {
		value, ok := item[name]
		if !ok {
			continue
		}
		if base := schema.BaseField(itemType, name); base != "" && base != name {
			out[base] = value
		}
	}
	for _, name := range extraFieldNames(item, itemType) {
		if base := schema.BaseField(itemType, name); base != "" && base != name {
			out[base] = item[name]
		}
	}
	if version, ok := item["versionNumber"]; ok {
		out["version"] = version
	}
	return out
}

func extraFieldNames(item map[string]any, itemType string) []string {
	schema := native.Schema()
	known := map[string]bool{}
	for _, name := range schema.Fields(itemType) {
		known[name] = true
	}
	var out []string
	for name := range item {
		if known[name] || !schema.IsField(name) {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func displayTitle(item map[string]any) string {
	itemType := text(item["itemType"])
	title := text(item["title"])
	if title == "" && (itemType == "interview" || itemType == "letter") {
		var names []string
		for _, raw := range asList(item["creators"]) {
			c, _ := raw.(map[string]any)
			if c == nil {
				continue
			}
			role := text(c["creatorType"])
			if (itemType == "letter" && role == "recipient") || (itemType == "interview" && role == "interviewer") {
				names = append(names, text(c["lastName"]))
			}
		}
		out := "["
		if itemType == "letter" {
			out += "Letter"
		} else {
			out += "Interview"
		}
		if len(names) > 0 {
			if itemType == "letter" {
				out += " to " + names[0]
			} else {
				out += " of " + names[0]
			}
			switch {
			case len(names) == 2:
				out += " and " + names[1]
			case len(names) == 3:
				out += ", " + names[1] + ", and " + names[2]
			case len(names) > 3:
				out += " et al."
			}
		}
		return out + "]"
	}
	if itemType == "case" && title != "" && text(item["reporter"]) != "" {
		return title + " (" + text(item["reporter"]) + ")"
	}
	return ""
}

type fieldPair struct {
	name  string
	value string
}

func legacyFields(item map[string]any) []fieldPair {
	schema := native.Schema()
	itemType := text(item["itemType"])
	var out []fieldPair
	seen := map[string]bool{}
	for _, name := range schema.Fields(itemType) {
		raw, ok := item[name]
		if !ok {
			continue
		}
		seen[name] = true
		value := text(raw)
		if value == "" {
			continue
		}
		target := name
		if base := schema.BaseField(itemType, name); base != "" {
			target = base
		}
		if name == "versionNumber" {
			target = "version"
		}
		out = append(out, fieldPair{target, value})
	}
	var rest []string
	for name, raw := range item {
		if seen[name] {
			continue
		}
		if !schema.IsField(name) {
			continue
		}
		if text(raw) == "" {
			continue
		}
		rest = append(rest, name)
	}
	sort.Strings(rest)
	for _, name := range rest {
		target := name
		if base := schema.BaseField(itemType, name); base != "" {
			target = base
		}
		out = append(out, fieldPair{target, text(item[name])})
	}
	if note := text(item["note"]); note != "" {
		out = append(out, fieldPair{"note", note})
	}
	if ct := text(item["contentType"]); ct != "" {
		out = append(out, fieldPair{"mimeType", ct})
	}
	return out
}

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return ""
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case json.Number:
		return x.String()
	}
	return ""
}

func intValue(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}

func asList(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []map[string]any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = x[i]
		}
		return out
	}
	return nil
}

func boolOption(options map[string]any, name string) bool {
	switch v := options[name].(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "1"
	}
	return false
}

func encodeURI(s string) string {
	const keep = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.!~*'();/?:@&=+$,#"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if strings.IndexByte(keep, c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteString("%")
		b.WriteString(strings.ToUpper(strconv.FormatInt(int64(c)>>4, 16)))
		b.WriteString(strings.ToUpper(strconv.FormatInt(int64(c)&0xF, 16)))
	}
	return b.String()
}
