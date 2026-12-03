package bibo

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/formats/rdfcore"
)

const (
	ID       = "14763d25-8ba0-45df-8f52-b8d1108e7ac9"
	Label    = "Bibliontology RDF"
	Target   = "rdf"
	Priority = 50
)

const (
	nsRDF     = rdfcore.RDFNS
	nsAddress = "http://schemas.talis.com/2005/address/schema#"
	nsBibo    = "http://purl.org/ontology/bibo/"
	nsCtag    = "http://commontag.org/ns#"
	nsDCTerm  = "http://purl.org/dc/terms/"
	nsDoap    = "http://usefulinc.com/ns/doap#"
	nsFoaf    = "http://xmlns.com/foaf/0.1/"
	nsLink    = "http://purl.org/rss/1.0/modules/link/"
	nsPo      = "http://purl.org/ontology/po/"
	nsRel     = "http://www.loc.gov/loc.terms/relators/"
	nsRes     = "http://purl.org/vocab/resourcelist/schema#"
	nsSc      = "http://umbel.org/umbel/sc/"
	nsSioct   = "http://rdfs.org/sioc/types#"
	nsZ       = "http://www.zotero.org/namespaces/export#"
)

const (
	userItem = 1
	itemNode = 2
	subNode  = 3
	contNode = 4
	itemSer  = 5
	subSer   = 6
	contSer  = 7
)

const (
	authorList      = 1
	editorList      = 2
	contributorList = 3
)

var creatorListPredicates = map[int]string{
	authorList:      nsBibo + "authorList",
	editorList:      nsBibo + "editorList",
	contributorList: nsBibo + "contributorList",
}

func init() {
	native.Register(native.Format{
		ID:             ID,
		Label:          Label,
		Target:         Target,
		Priority:       Priority,
		DisplayOptions: map[string]any{"exportNotes": true},
		Detect:         detectImport,
		Import:         importData,
		Export:         exportData,
	})
}

func detectImport(text string) bool {
	store := rdfcore.NewStore()
	if err := store.ParseXML([]byte(text)); err != nil {
		return false
	}
	for _, st := range store.StatementsMatching(nil, nsRDF+"type", nil) {
		if st.Object.Kind() == rdfcore.KindSymbol && strings.HasPrefix(st.Object.Text(), nsBibo) {
			return true
		}
	}
	return false
}

type pair struct {
	pred string
	obj  string
}

type nodeClass struct {
	alwaysAdd bool
	predicate string
	pairs     []pair
}

type typeDef struct {
	zoteroType string
	itemPairs  []pair
	sub        *nodeClass
	cont       *nodeClass
}

var types = map[string]*typeDef{}

func registerType(name string, itemPairs []pair, sub, cont *nodeClass) {
	types[name] = &typeDef{zoteroType: name, itemPairs: itemPairs, sub: sub, cont: cont}
}

var issueSub = &nodeClass{alwaysAdd: true, predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsBibo + "Issue"}}}

func init() {
	registerType("artwork", []pair{{nsRDF + "type", nsBibo + "Image"}}, nil, nil)
	registerType("attachment", []pair{{nsRDF + "type", nsZ + "Attachment"}}, nil, nil)
	registerType("audioRecording", []pair{{nsRDF + "type", nsBibo + "AudioDocument"}}, nil, nil)
	registerType("bill", []pair{{nsRDF + "type", nsBibo + "Bill"}}, nil,
		&nodeClass{predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsBibo + "Code"}}})
	registerType("blogPost", []pair{{nsRDF + "type", nsSioct + "BlogPost"}, {nsRDF + "type", nsBibo + "Article"}}, nil,
		&nodeClass{predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsSioct + "Weblog"}, {nsRDF + "type", nsBibo + "Website"}}})
	registerType("book", []pair{{nsRDF + "type", nsBibo + "Book"}}, nil, nil)
	registerType("bookSection", []pair{{nsRDF + "type", nsBibo + "BookSection"}}, nil,
		&nodeClass{predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsBibo + "EditedBook"}}})
	registerType("case", []pair{{nsRDF + "type", nsBibo + "LegalCaseDocument"}}, nil,
		&nodeClass{predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsBibo + "CourtReporter"}}})
	registerType("computerProgram", []pair{{nsRDF + "type", nsSc + "ComputerProgram_CW"}, {nsRDF + "type", nsBibo + "Document"}}, nil, nil)
	registerType("conferencePaper", []pair{{nsRDF + "type", nsBibo + "Article"}}, nil,
		&nodeClass{alwaysAdd: true, predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsBibo + "Proceedings"}}})
	registerType("dictionaryEntry", []pair{{nsRDF + "type", nsBibo + "Article"}}, nil,
		&nodeClass{alwaysAdd: true, predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsSc + "Dictionary"}, {nsRDF + "type", nsBibo + "ReferenceSource"}}})
	registerType("document", []pair{{nsRDF + "type", nsBibo + "Document"}}, nil, nil)
	registerType("email", []pair{{nsRDF + "type", nsBibo + "Email"}}, nil, nil)
	registerType("encyclopediaArticle", []pair{{nsRDF + "type", nsBibo + "Article"}}, nil,
		&nodeClass{alwaysAdd: true, predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsSc + "Encyclopedia"}, {nsRDF + "type", nsBibo + "ReferenceSource"}}})
	registerType("forumPost", []pair{{nsRDF + "type", nsSioct + "BoardPost"}, {nsRDF + "type", nsBibo + "Article"}}, nil,
		&nodeClass{predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsSioct + "MessageBoard"}, {nsRDF + "type", nsBibo + "Website"}}})
	registerType("film", []pair{{nsRDF + "type", nsBibo + "Film"}}, nil, nil)
	registerType("hearing", []pair{{nsRDF + "type", nsBibo + "Hearing"}}, nil, nil)
	registerType("instantMessage", []pair{{nsRDF + "type", nsSioct + "InstantMessage"}, {nsRDF + "type", nsBibo + "PersonalCommunication"}}, nil, nil)
	registerType("interview", []pair{{nsRDF + "type", nsBibo + "Interview"}}, nil, nil)
	registerType("journalArticle", []pair{{nsRDF + "type", nsBibo + "AcademicArticle"}}, issueSub,
		&nodeClass{alwaysAdd: true, predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsBibo + "Journal"}}})
	registerType("letter", []pair{{nsRDF + "type", nsBibo + "Letter"}}, nil, nil)
	registerType("magazineArticle", []pair{{nsRDF + "type", nsBibo + "Article"}}, issueSub,
		&nodeClass{alwaysAdd: true, predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsBibo + "Magazine"}}})
	registerType("manuscript", []pair{{nsRDF + "type", nsBibo + "Manuscript"}}, nil, nil)
	registerType("map", []pair{{nsRDF + "type", nsBibo + "Map"}}, nil, nil)
	registerType("newspaperArticle", []pair{{nsRDF + "type", nsBibo + "Article"}}, issueSub,
		&nodeClass{alwaysAdd: true, predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsBibo + "Newspaper"}}})
	registerType("note", []pair{{nsRDF + "type", nsBibo + "Note"}}, nil, nil)
	registerType("patent", []pair{{nsRDF + "type", nsBibo + "Patent"}}, nil, nil)
	registerType("podcast", []pair{{nsRDF + "type", nsZ + "Podcast"}, {nsRDF + "type", nsBibo + "AudioDocument"}}, nil, nil)
	registerType("presentation", []pair{{nsRDF + "type", nsBibo + "Slideshow"}}, nil, nil)
	registerType("radioBroadcast", []pair{{nsRDF + "type", nsPo + "AudioDocument"}, {nsRDF + "type", nsPo + "Episode"}, {nsPo + "broadcast_on", nsPo + "Radio"}}, nil,
		&nodeClass{predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsPo + "Programme"}}})
	registerType("report", []pair{{nsRDF + "type", nsBibo + "Report"}}, nil, nil)
	registerType("statute", []pair{{nsRDF + "type", nsBibo + "Statute"}}, nil,
		&nodeClass{predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsBibo + "Code"}}})
	registerType("thesis", []pair{{nsRDF + "type", nsBibo + "Thesis"}}, nil, nil)
	registerType("tvBroadcast", []pair{{nsRDF + "type", nsBibo + "AudioVisualDocument"}, {nsRDF + "type", nsPo + "Episode"}, {nsPo + "broadcast_on", nsPo + "TV"}}, nil,
		&nodeClass{predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsPo + "Programme"}}})
	registerType("videoRecording", []pair{{nsRDF + "type", nsBibo + "AudioVisualDocument"}}, nil, nil)
	registerType("webpage", []pair{{nsRDF + "type", nsBibo + "Webpage"}}, nil,
		&nodeClass{predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsBibo + "Website"}}})
}

var biboTypes = map[string]string{
	"Article":                       "magazineArticle",
	"Brief":                         "case",
	"Chapter":                       "bookSection",
	"CollectedDocument":             "document",
	"DocumentPart":                  "document",
	"EditedBook":                    "book",
	"Excerpt":                       "note",
	"Quote":                         "note",
	"Film":                          "videoRecording",
	"LegalDecision":                 "case",
	"LegalDocument":                 "case",
	"Legislation":                   "bill",
	"Manual":                        "book",
	"Performance":                   "presentation",
	"PersonalCommunication":         "letter",
	"PersonalCommunicationDocument": "letter",
	"Slide":                         "presentation",
	"Standard":                      "report",
	"Website":                       "webpage",
}

var sameItemRelations = []string{
	nsDCTerm + "isPartOf", nsDCTerm + "isVersionOf", nsBibo + "affirmedBy",
	nsBibo + "presentedAt", nsBibo + "presents", nsBibo + "reproducedIn",
	nsBibo + "reviewOf", nsBibo + "translationOf", nsBibo + "transcriptOf",
}

type fieldMapping struct {
	field         string
	domain        int
	predicate     string
	itemPredicate string
	blankPairs    []pair
	complex       bool
	fromItem      func(item map[string]any) [][4]any
	toItem        func(p *importer, nodes map[int]rdfcore.Term) (string, bool)
}

func simpleField(field string, domain int, predicate string) *fieldMapping {
	return &fieldMapping{field: field, domain: domain, predicate: predicate}
}

func complexField(field string, domain int, itemPredicate string, blankPairs []pair, predicate string) *fieldMapping {
	return &fieldMapping{
		field: field, domain: domain, itemPredicate: itemPredicate,
		blankPairs: blankPairs, predicate: predicate, complex: true,
	}
}

var fields = map[string]*fieldMapping{}

func init() {
	fields["url"] = simpleField("url", itemNode, nsBibo+"uri")
	fields["rights"] = simpleField("rights", userItem, nsDCTerm+"rights")
	fields["series"] = simpleField("series", contSer, nsDCTerm+"title")
	fields["volume"] = simpleField("volume", subNode, nsBibo+"volume")
	fields["issue"] = simpleField("issue", subNode, nsBibo+"issue")
	fields["edition"] = simpleField("edition", subNode, nsBibo+"edition")
	fields["place"] = complexField("place", contNode, nsDCTerm+"publisher",
		[]pair{{nsRDF + "type", nsFoaf + "Organization"}}, nsAddress+"localityName")
	fields["country"] = complexField("country", contNode, nsDCTerm+"publisher",
		[]pair{{nsRDF + "type", nsFoaf + "Organization"}}, nsAddress+"countryName")
	fields["publisher"] = complexField("publisher", contNode, nsDCTerm+"publisher",
		[]pair{{nsRDF + "type", nsFoaf + "Organization"}}, nsFoaf+"name")
	fields["pages"] = simpleField("pages", itemNode, nsBibo+"pages")
	fields["firstPage"] = simpleField("firstPage", itemNode, nsBibo+"pageStart")
	fields["ISBN"] = &fieldMapping{field: "ISBN", domain: contNode, fromItem: isbnFromItem, toItem: isbnToItem}
	fields["publicationTitle"] = simpleField("publicationTitle", contNode, nsDCTerm+"title")
	fields["ISSN"] = simpleField("ISSN", contNode, nsBibo+"issn")
	fields["date"] = simpleField("date", subNode, nsDCTerm+"date")
	fields["section"] = simpleField("section", itemNode, nsBibo+"section")
	fields["callNumber"] = simpleField("callNumber", subNode, nsBibo+"lccn")
	fields["archiveLocation"] = simpleField("archiveLocation", itemNode, nsDCTerm+"source")
	fields["distributor"] = simpleField("distributor", subNode, nsBibo+"distributor")
	fields["extra"] = simpleField("extra", itemNode, nsZ+"extra")
	fields["journalAbbreviation"] = simpleField("journalAbbreviation", contNode, nsBibo+"shortTitle")
	fields["DOI"] = simpleField("DOI", itemNode, nsBibo+"doi")
	fields["accessDate"] = simpleField("accessDate", userItem, nsZ+"accessDate")
	fields["seriesTitle"] = simpleField("seriesTitle", itemSer, nsDCTerm+"title")
	fields["seriesText"] = simpleField("seriesText", itemSer, nsDCTerm+"description")
	fields["seriesNumber"] = simpleField("seriesNumber", contSer, nsBibo+"number")
	fields["code"] = simpleField("code", contNode, nsDCTerm+"title")
	fields["session"] = complexField("session", itemNode, nsBibo+"presentedAt",
		[]pair{{nsRDF + "type", nsBibo + "Conference"}}, nsDCTerm+"title")
	fields["legislativeBody"] = complexField("legislativeBody", itemNode, nsBibo+"organizer",
		[]pair{{nsRDF + "type", nsSc + "LegalGovernmentOrganization"}, {nsRDF + "type", nsFoaf + "Organization"}}, nsFoaf+"name")
	fields["history"] = simpleField("history", itemNode, nsZ+"history")
	fields["reporter"] = simpleField("reporter", contNode, nsDCTerm+"title")
	fields["court"] = simpleField("court", contNode, nsBibo+"court")
	fields["numberOfVolumes"] = simpleField("numberOfVolumes", contSer, nsBibo+"numberOfVolumes")
	fields["committee"] = complexField("committee", itemNode, nsBibo+"organizer",
		[]pair{{nsRDF + "type", nsSc + "Committee_Organization"}, {nsRDF + "type", nsFoaf + "Organization"}}, nsFoaf+"name")
	fields["assignee"] = simpleField("assignee", itemNode, nsZ+"assignee")
	fields["priorityNumbers"] = &fieldMapping{field: "priorityNumbers", domain: itemNode, fromItem: priorityFromItem, toItem: priorityToItem}
	fields["references"] = simpleField("references", itemNode, nsZ+"references")
	fields["legalStatus"] = simpleField("legalStatus", itemNode, nsBibo+"status")
	fields["codeNumber"] = simpleField("codeNumber", contNode, nsBibo+"number")
	fields["number"] = simpleField("number", itemNode, nsBibo+"number")
	fields["artworkSize"] = simpleField("artworkSize", itemNode, nsDCTerm+"extent")
	fields["libraryCatalog"] = simpleField("libraryCatalog", userItem, nsZ+"repository")
	fields["archive"] = simpleField("archive", itemNode, nsZ+"repository")
	fields["scale"] = simpleField("scale", itemNode, nsZ+"scale")
	fields["meetingName"] = complexField("meetingName", itemNode, nsBibo+"presentedAt",
		[]pair{{nsRDF + "type", nsBibo + "Conference"}}, nsDCTerm+"title")
	fields["runningTime"] = simpleField("runningTime", itemNode, nsPo+"duration")
	fields["version"] = simpleField("version", itemNode, nsDoap+"revision")
	fields["system"] = simpleField("system", itemNode, nsDoap+"os")
	fields["conferenceName"] = complexField("conferenceName", itemNode, nsBibo+"presentedAt",
		[]pair{{nsRDF + "type", nsBibo + "Conference"}}, nsDCTerm+"title")
	fields["language"] = simpleField("language", itemNode, nsDCTerm+"language")
	fields["programmingLanguage"] = simpleField("programmingLanguage", itemNode, nsDoap+"programming-language")
	fields["abstractNote"] = simpleField("abstractNote", itemNode, nsDCTerm+"abstract")
	fields["type"] = simpleField("type", itemNode, nsDCTerm+"type")
	fields["medium"] = simpleField("medium", itemNode, nsDCTerm+"medium")
	fields["title"] = simpleField("title", itemNode, nsDCTerm+"title")
	fields["shortTitle"] = simpleField("shortTitle", itemNode, nsBibo+"shortTitle")
	fields["numPages"] = simpleField("numPages", itemNode, nsBibo+"numPages")
	fields["applicationNumber"] = simpleField("applicationNumber", itemNode, nsZ+"applicationNumber")
	fields["issuingAuthority"] = complexField("issuingAuthority", itemNode, nsBibo+"issuer",
		[]pair{{nsRDF + "type", nsFoaf + "Organization"}}, nsFoaf+"name")
	fields["filingDate"] = simpleField("filingDate", itemNode, nsDCTerm+"dateSubmitted")
}

type creatorMapping struct {
	field         string
	domain        int
	list          int
	predicate     string
	itemPredicate string
	blankPairs    []pair
	complex       bool
}

var creators = map[string]*creatorMapping{}

func init() {
	creators["author"] = &creatorMapping{field: "author", domain: itemNode, list: authorList, predicate: nsDCTerm + "creator"}
	creators["attorneyAgent"] = &creatorMapping{field: "attorneyAgent", domain: itemNode, list: contributorList, predicate: nsZ + "attorneyAgent"}
	creators["bookAuthor"] = &creatorMapping{field: "bookAuthor", domain: contNode, list: authorList, predicate: nsDCTerm + "creator"}
	creators["castMember"] = &creatorMapping{field: "castMember", domain: itemNode, list: contributorList, predicate: nsRel + "ACT"}
	creators["commenter"] = &creatorMapping{field: "commenter", domain: itemNode, list: contributorList,
		predicate: nsDCTerm + "creator", itemPredicate: nsSioct + "has_reply",
		blankPairs: []pair{{nsRDF + "type", nsSioct + "Comment"}}, complex: true}
	creators["composer"] = &creatorMapping{field: "composer", domain: itemNode, list: contributorList, predicate: nsRel + "CMP"}
	creators["contributor"] = &creatorMapping{field: "contributor", domain: itemNode, list: contributorList, predicate: nsDCTerm + "contributor"}
	creators["cosponsor"] = &creatorMapping{field: "cosponsor", domain: itemNode, list: contributorList, predicate: nsRel + "SPN"}
	creators["counsel"] = &creatorMapping{field: "counsel", domain: itemNode, list: contributorList, predicate: nsZ + "counsel"}
	creators["director"] = &creatorMapping{field: "director", domain: itemNode, list: contributorList, predicate: nsBibo + "director"}
	creators["editor"] = &creatorMapping{field: "editor", domain: subNode, list: editorList, predicate: nsBibo + "editor"}
	creators["guest"] = &creatorMapping{field: "guest", domain: itemNode, list: contributorList, predicate: nsPo + "participant"}
	creators["interviewer"] = &creatorMapping{field: "interviewer", domain: itemNode, list: contributorList, predicate: nsBibo + "interviewer"}
	creators["interviewee"] = &creatorMapping{field: "interviewee", domain: itemNode, list: contributorList, predicate: nsBibo + "interviewee"}
	creators["performer"] = &creatorMapping{field: "performer", domain: itemNode, list: contributorList, predicate: nsBibo + "performer"}
	creators["producer"] = &creatorMapping{field: "producer", domain: itemNode, list: contributorList, predicate: nsBibo + "producer"}
	creators["recipient"] = &creatorMapping{field: "recipient", domain: itemNode, list: contributorList, predicate: nsBibo + "recipient"}
	creators["reviewedAuthor"] = &creatorMapping{field: "reviewedAuthor", domain: itemNode, list: contributorList,
		predicate: nsDCTerm + "creator", itemPredicate: nsBibo + "reviewOf", complex: true}
	creators["scriptwriter"] = &creatorMapping{field: "scriptwriter", domain: itemNode, list: contributorList, predicate: nsRel + "AUS"}
	creators["seriesEditor"] = &creatorMapping{field: "seriesEditor", domain: contSer, list: editorList, predicate: nsBibo + "editor"}
	creators["translator"] = &creatorMapping{field: "translator", domain: subNode, list: contributorList, predicate: nsBibo + "translator"}
	creators["wordsBy"] = &creatorMapping{field: "wordsBy", domain: itemNode, list: contributorList, predicate: nsRel + "LYR"}
}

type propertyMapping struct {
	field *fieldMapping
	creat *creatorMapping
}

func isbnFromItem(item map[string]any) [][4]any {
	var out [][4]any
	for _, isbn := range regexpSplit(itemText(item, "ISBN")) {
		if len(isbn) == 10 {
			out = append(out, [4]any{contNode, nsBibo + "isbn10", isbn, true})
		} else {
			out = append(out, [4]any{contNode, nsBibo + "isbn13", isbn, true})
		}
	}
	return out
}

func priorityFromItem(item map[string]any) [][4]any {
	var out [][4]any
	for _, number := range regexpSplit(itemText(item, "priorityNumbers")) {
		out = append(out, [4]any{itemNode, nsZ + "priorityNumber", number, true})
	}
	return out
}

func isbnToItem(p *importer, nodes map[int]rdfcore.Term) (string, bool) {
	var isbns []string
	for _, prop := range []string{nsBibo + "isbn13", nsBibo + "isbn10"} {
		for _, st := range p.store.StatementsMatching(nodes[contNode], prop, nil) {
			isbns = append(isbns, st.Object.Text())
		}
	}
	if len(isbns) == 0 {
		return "", false
	}
	return strings.Join(isbns, ", "), true
}

func priorityToItem(p *importer, nodes map[int]rdfcore.Term) (string, bool) {
	stmts := p.store.StatementsMatching(nodes[itemNode], nsZ+"priorityNumber", nil)
	if len(stmts) == 0 {
		return "", false
	}
	var out []string
	for _, st := range stmts {
		out = append(out, st.Object.Text())
	}
	return strings.Join(out, ", "), true
}

func regexpSplit(value string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ' '
	}) {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func importData(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	store := rdfcore.NewStore()
	if err := store.ParseXML([]byte(in.Text)); err != nil {
		return nil, err
	}
	p := &importer{store: store}
	out := &native.ImportOutput{Items: []translate.Item{}}

	collapsedTypes := buildCollapsedTypes()
	collapsedProperties := buildCollapsedProperties()
	functionProperties := map[string]*fieldMapping{}
	for name, mapping := range fields {
		if mapping.toItem != nil {
			functionProperties[name] = mapping
		}
	}

	itemOrder := []string{}
	itemNodes := map[string]rdfcore.Term{}
	for _, st := range store.StatementsMatching(nil, nsRDF+"type", nil) {
		if st.Object.Kind() != rdfcore.KindSymbol {
			continue
		}
		uri := rdfcore.ResourceURI(store, st.Subject)
		if uri == "" {
			continue
		}
		if _, ok := itemNodes[uri]; !ok {
			itemOrder = append(itemOrder, uri)
		}
		itemNodes[uri] = st.Subject
	}

	for _, uri := range itemOrder {
		node := itemNodes[uri]
		skip := false
		for _, arc := range store.ArcsIn(node) {
			for _, rel := range sameItemRelations {
				if arc == rel {
					skip = true
					break
				}
			}
			if skip {
				break
			}
		}
		if skip {
			continue
		}

		bestScore := -9999
		var best *typeDef
		var bestNodes map[int]rdfcore.Term
		for _, st := range store.StatementsMatching(node, nsRDF+"type", nil) {
			if st.Object.Kind() != rdfcore.KindSymbol {
				continue
			}
			candidates := collapsedTypes[st.Object.Text()]
			for _, candidate := range candidates {
				score, nodes := p.matchScore(candidate, node)
				if score > bestScore {
					bestScore = score
					best = candidate
					bestNodes = nodes
				}
			}
		}
		if bestScore < 1 || best == nil {
			continue
		}
		nodes := bestNodes
		p.getItemSeriesNodes(nodes)

		zoteroType := best.zoteroType
		newItem := map[string]any{
			"itemType":    zoteroType,
			"creators":    []any{},
			"tags":        []any{},
			"notes":       []any{},
			"attachments": []any{},
		}

		allCreators := map[string]any{}
		allCreatorOrder := []string{}
		for _, i := range []int{userItem, itemNode, subNode, contNode, itemSer, subSer, contSer} {
			nodeValue, ok := nodes[i]
			if !ok || nodeValue == nil {
				continue
			}
			handled := map[string]bool{}
			for _, property := range store.ArcsOut(nodeValue) {
				if handled[property] {
					continue
				}
				handled[property] = true
				for _, mapping := range collapsedProperties[i][property] {
					if mapping.field != nil {
						p.mapFieldToItem(newItem, nodes, mapping.field)
					} else if mapping.creat != nil {
						creatorsOut, creatorNodes := p.mapCreatorsToItem(nodes[i], zoteroType, mapping.creat)
						for idx, creator := range creatorsOut {
							creatorURI := rdfcore.ResourceURI(store, creatorNodes[idx])
							if _, seen := allCreators[creatorURI]; !seen {
								allCreators[creatorURI] = creator
								allCreatorOrder = append(allCreatorOrder, creatorURI)
							}
						}
					}
				}
			}
		}

		for _, name := range sortedFieldNames() {
			mapping := functionProperties[name]
			if mapping == nil {
				continue
			}
			p.mapFieldToItem(newItem, nodes, mapping)
		}

		creatorsAdded := map[string]bool{}
		for _, i := range []int{userItem, itemNode, subNode, contNode, itemSer, subSer, contSer} {
			nodeValue, ok := nodes[i]
			if !ok || nodeValue == nil {
				continue
			}
			for _, st := range store.StatementsMatching(nodeValue, nsDCTerm+"subject", nil) {
				tagType := 1
				if i == userItem {
					tagType = 0
				}
				newItem["tags"] = append(newItem["tags"].([]any), map[string]any{"tag": st.Object.Text(), "type": tagType})
			}
			for _, st := range store.StatementsMatching(nodeValue, nsCtag+"tagged", nil) {
				tag := map[string]any{"type": 0}
				if types := store.StatementsMatching(st.Object, nsRDF+"type", nil); len(types) > 0 {
					uri := rdfcore.ResourceURI(store, types[0].Object)
					if uri == nsCtag+"AutoTag" || uri == nsCtag+"AuthorTag" {
						tag["type"] = 1
					}
				}
				labels := store.StatementsMatching(st.Object, nsCtag+"label", nil)
				if len(labels) > 0 {
					tag["tag"] = labels[0].Object.Text()
					newItem["tags"] = append(newItem["tags"].([]any), tag)
				}
			}

			creatorLists := map[string]bool{}
			for _, listID := range []int{authorList, editorList, contributorList} {
				predicate := creatorListPredicates[listID]
				for _, st := range store.StatementsMatching(nodeValue, predicate, nil) {
					listURI := rdfcore.ResourceURI(store, st.Object)
					if creatorLists[listURI] {
						continue
					}
					creatorLists[listURI] = true
					for _, creatorNode := range store.ContainerElements(st.Object) {
						creatorURI := rdfcore.ResourceURI(store, creatorNode)
						if creatorsAdded[creatorURI] {
							continue
						}
						creatorsAdded[creatorURI] = true
						if creator, ok := allCreators[creatorURI]; ok {
							newItem["creators"] = append(newItem["creators"].([]any), creator)
							continue
						}
						field := "contributor"
						if listID == authorList {
							field = "author"
						} else if listID == editorList {
							field = "editor"
						}
						if creator := p.mapToCreator(creatorNode, zoteroType, field); creator != nil {
							newItem["creators"] = append(newItem["creators"].([]any), creator)
						}
					}
				}
			}
		}

		for _, uri := range allCreatorOrder {
			if !creatorsAdded[uri] {
				newItem["creators"] = append(newItem["creators"].([]any), allCreators[uri])
			}
		}

		out.Items = append(out.Items, native.APIJSON(newItem)...)
	}
	return out, nil
}

type importer struct {
	store *rdfcore.Store
}

func sortedFieldNames() []string {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func buildCollapsedTypes() map[string][]*typeDef {
	out := map[string][]*typeDef{}
	for name, zoteroType := range biboTypes {
		def := &typeDef{zoteroType: zoteroType, itemPairs: []pair{{nsRDF + "type", nsBibo + name}}}
		out[nsBibo+name] = append(out[nsBibo+name], def)
	}
	for _, def := range types {
		for _, pr := range def.itemPairs {
			out[pr.obj] = append(out[pr.obj], def)
		}
	}
	return out
}

func buildCollapsedProperties() map[int]map[string][]propertyMapping {
	out := map[int]map[string][]propertyMapping{
		userItem: {}, itemNode: {}, subNode: {}, contNode: {}, itemSer: {}, subSer: {}, contSer: {},
	}
	for _, name := range sortedFieldNames() {
		mapping := fields[name]
		domain := mapping.domain
		predicate := mapping.predicate
		if mapping.complex {
			predicate = mapping.itemPredicate
		}
		if out[domain] == nil {
			out[domain] = map[string][]propertyMapping{}
		}
		out[domain][predicate] = append(out[domain][predicate], propertyMapping{field: mapping})
	}
	for _, name := range sortedCreatorNames() {
		mapping := creators[name]
		domain := mapping.domain
		predicate := mapping.predicate
		if mapping.complex {
			predicate = mapping.itemPredicate
		}
		if out[domain] == nil {
			out[domain] = map[string][]propertyMapping{}
		}
		out[domain][predicate] = append([]propertyMapping{{creat: mapping}}, out[domain][predicate]...)
	}
	return out
}

func sortedCreatorNames() []string {
	names := make([]string, 0, len(creators))
	for name := range creators {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (p *importer) matchScore(def *typeDef, node rdfcore.Term) (int, map[int]rdfcore.Term) {
	nodes := map[int]rdfcore.Term{itemNode: node}
	score := -len(def.itemPairs)
	for _, pr := range def.itemPairs {
		if len(p.store.StatementsMatching(node, pr.pred, rdfcore.NewSym(pr.obj))) > 0 {
			score += 3
		}
	}
	score, sub := p.scoreNodeRelationship(nodes[itemNode], def.sub, score)
	nodes[subNode] = sub
	base := node
	if sub != nil {
		base = sub
	}
	score, cont := p.scoreNodeRelationship(base, def.cont, score)
	nodes[contNode] = cont
	if nodes[contNode] == nil {
		nodes[contNode] = nodes[itemNode]
	}
	if nodes[subNode] == nil {
		nodes[subNode] = nodes[contNode]
	}
	return score, nodes
}

func (p *importer) scoreNodeRelationship(node rdfcore.Term, def *nodeClass, score int) (int, rdfcore.Term) {
	if def == nil || node == nil {
		return score, nil
	}
	var best rdfcore.Term
	statements := p.store.StatementsMatching(node, def.predicate, nil)
	if len(statements) > 0 {
		bestScore := -9999
		for _, st := range statements {
			testScore := -len(def.pairs)
			for _, pr := range def.pairs {
				if len(p.store.StatementsMatching(st.Object, pr.pred, rdfcore.NewSym(pr.obj))) > 0 {
					testScore += 3
				}
			}
			if testScore > bestScore {
				best = st.Object
				bestScore = testScore
			}
		}
		score += bestScore
	} else if def.alwaysAdd {
		score -= len(def.pairs)
	}
	return score, best
}

func (p *importer) getBlankNode(node rdfcore.Term, itemPredicate string, blankPairs []pair, create bool) rdfcore.Term {
	var blank rdfcore.Term
	for _, st := range p.store.StatementsMatching(node, itemPredicate, nil) {
		testNode := st.Object
		ok := true
		for _, pr := range blankPairs {
			if len(p.store.StatementsMatching(testNode, pr.pred, rdfcore.NewSym(pr.obj))) == 0 {
				ok = false
				break
			}
		}
		if ok {
			blank = testNode
			break
		}
	}
	if blank == nil && create {
		blank = p.store.NewBlank()
		p.store.Add(node, rdfcore.NewSym(itemPredicate), blank)
		for _, pr := range blankPairs {
			p.store.Add(blank, rdfcore.NewSym(pr.pred), rdfcore.NewSym(pr.obj))
		}
	}
	return blank
}

func (p *importer) getStatementsByDefinition(mapping *fieldMapping, node rdfcore.Term) []*rdfcore.Statement {
	if !mapping.complex {
		return p.store.StatementsMatching(node, mapping.predicate, nil)
	}
	blank := p.getBlankNode(node, mapping.itemPredicate, mapping.blankPairs, false)
	if blank == nil {
		return nil
	}
	return p.store.StatementsMatching(blank, mapping.predicate, nil)
}

func (p *importer) mapFieldToItem(newItem map[string]any, nodes map[int]rdfcore.Term, mapping *fieldMapping) bool {
	if mapping.toItem != nil {
		content, ok := mapping.toItem(p, nodes)
		if !ok || content == "" {
			return false
		}
		newItem[mapping.field] = content
		return true
	}
	node, ok := nodes[mapping.domain]
	if !ok || node == nil {
		return false
	}
	statements := p.getStatementsByDefinition(mapping, node)
	if len(statements) == 0 {
		return false
	}
	values := make([]string, 0, len(statements))
	for _, st := range statements {
		values = append(values, st.Object.Text())
	}
	newItem[mapping.field] = strings.Join(values, ",")
	return true
}

func (p *importer) mapCreatorsToItem(node rdfcore.Term, zoteroType string, mapping *creatorMapping) ([]any, []rdfcore.Term) {
	var creatorsOut []any
	var creatorNodes []rdfcore.Term
	var statements []*rdfcore.Statement
	if !mapping.complex {
		statements = p.store.StatementsMatching(node, mapping.predicate, nil)
	} else {
		blank := p.getBlankNode(node, mapping.itemPredicate, mapping.blankPairs, false)
		if blank == nil {
			return nil, nil
		}
		statements = p.store.StatementsMatching(blank, mapping.predicate, nil)
	}
	for _, st := range statements {
		if creator := p.mapToCreator(st.Object, zoteroType, mapping.field); creator != nil {
			creatorsOut = append(creatorsOut, creator)
			creatorNodes = append(creatorNodes, st.Object)
		}
	}
	return creatorsOut, creatorNodes
}

func (p *importer) mapToCreator(creatorNode rdfcore.Term, zoteroType, field string) any {
	creator := map[string]any{}
	if statements := p.store.StatementsMatching(creatorNode, nsFoaf+"surname", nil); len(statements) > 0 {
		creator["lastName"] = statements[0].Object.Text()
		first := p.store.StatementsMatching(creatorNode, nsFoaf+"givenname", nil)
		if len(first) == 0 {
			first = p.store.StatementsMatching(creatorNode, nsFoaf+"givenName", nil)
		}
		if len(first) > 0 {
			creator["firstName"] = first[0].Object.Text()
		}
	} else if statements := p.store.StatementsMatching(creatorNode, nsFoaf+"name", nil); len(statements) > 0 {
		creator["lastName"] = statements[0].Object.Text()
		creator["fieldMode"] = 1
	} else {
		return nil
	}

	if field == "author" {
		creatorTypes := creatorTypesFor(zoteroType)
		if !contains(creatorTypes, "author") && len(creatorTypes) > 0 {
			creator["creatorType"] = creatorTypes[0]
		}
	} else {
		creator["creatorType"] = field
	}
	return creator
}

func (p *importer) getItemSeriesNodes(nodes map[int]rdfcore.Term) {
	seriesDefinition := &nodeClass{alwaysAdd: true, predicate: nsDCTerm + "isPartOf", pairs: []pair{{nsRDF + "type", nsBibo + "Series"}}}
	statement := p.store.StatementsMatching(nil, nsRes+"resource", nodes[itemNode])
	if len(statement) > 0 {
		nodes[userItem] = statement[0].Subject
	} else {
		nodes[userItem] = nodes[itemNode]
	}

	score, sub := p.scoreNodeRelationship(nodes[itemNode], seriesDefinition, 0)
	if score >= 1 && sub != nil {
		nodes[itemSer] = sub
	} else {
		nodes[itemSer] = nil
	}

	subBase := nodes[subNode]
	if subBase == nil {
		subBase = nodes[itemNode]
	}
	score, sub = p.scoreNodeRelationship(subBase, seriesDefinition, 0)
	if score >= 1 && sub != nil {
		nodes[subSer] = sub
	} else {
		nodes[subSer] = nil
	}

	contBase := nodes[contNode]
	if contBase == nil {
		contBase = nodes[itemNode]
	}
	score, sub = p.scoreNodeRelationship(contBase, seriesDefinition, 0)
	if score >= 1 && sub != nil {
		nodes[contSer] = sub
	} else {
		nodes[contSer] = nil
	}
}

func contains(list []string, value string) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}

func creatorTypesFor(itemType string) []string {
	if itemType == "" {
		return nil
	}
	return native.Schema().CreatorTypes(itemType)
}

func itemText(item map[string]any, field string) string {
	switch v := item[field].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}
