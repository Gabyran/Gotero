package refworks

import (
	"regexp"
	"strings"

	"gotero/internal/translate/native"
)

const (
	translatorID = "1a3506da-a303-4b0a-a1cd-f216e6138d86"
	label        = "RefWorks Tagged"
	target       = "txt"
	priority     = 100
)

func init() {
	native.Register(native.Format{
		ID:       translatorID,
		Label:    label,
		Target:   target,
		Priority: priority,
		DisplayOptions: map[string]any{
			"exportCharset":  "UTF-8",
			"exportNotes":    true,
			"exportFileData": true,
		},
		Detect: detect,
		Import: importAll,
		Export: exportAll,
	})
}

type rwType struct {
	itemType string
	label    string
}

var rwExportTypes = []rwType{
	{"artwork", "Artwork"},
	{"audioRecording", "Sound Recording"},
	{"bill", "Bills"},
	{"blogPost", "Web Page"},
	{"book", "Book, Whole"},
	{"bookSection", "Book, Section"},
	{"case", "Case"},
	{"computerProgram", "Computer Program"},
	{"conferencePaper", "Conference Proceedings"},
	{"email", "Personal Communication"},
	{"film", "Motion Picture"},
	{"forumPost", "Online Discussion Forum"},
	{"hearing", "Hearing"},
	{"journalArticle", "Journal Article"},
	{"letter", "Personal Communication"},
	{"magazineArticle", "Magazine Article"},
	{"manuscript", "Unpublished Material"},
	{"map", "Map"},
	{"newspaperArticle", "Newspaper Article"},
	{"patent", "Patent"},
	{"report", "Report"},
	{"statute", "Statutes"},
	{"thesis", "Dissertation"},
	{"videoRecording", "Video"},
	{"webpage", "Web Page"},
}

var rwDegenerateExportTypes = []rwType{
	{"interview", "Personal Communication"},
	{"instantMessage", "Personal Communication"},
	{"tvBroadcast", "Motion Picture"},
	{"radioBroadcast", "Sound Recording"},
	{"presentation", "Report"},
	{"podcast", "Sound Recording"},
	{"dictionaryEntry", "Book, Section"},
	{"encyclopediaArticle", "Book, Section"},
	{"document", "Generic"},
}

var rwImportTypes = []rwType{
	{"journalArticle", "Abstract"},
	{"book", "Book, Edited"},
	{"case", "Court Decisions"},
	{"videoRecording", "DVD"},
	{"report", "Grant"},
	{"journalArticle", "Journal, Electronic"},
	{"statute", "Laws"},
	{"book", "Monograph"},
	{"audioRecording", "Music Score"},
	{"bill", "Resolutions"},
	{"thesis", "Thesis, Unpublished"},
	{"thesis", "Thesis"},
}

var (
	rwExportTypeMap = map[string]string{}
	rwImportTypeMap = map[string]string{}
)

func init() {
	for _, t := range rwImportTypes {
		rwImportTypeMap[t.label] = t.itemType
	}
	for _, t := range rwExportTypes {
		rwImportTypeMap[t.label] = t.itemType
	}
	for _, t := range rwExportTypes {
		rwExportTypeMap[t.itemType] = t.label
	}
	for _, t := range rwDegenerateExportTypes {
		rwExportTypeMap[t.itemType] = t.label
	}
}

type tagTypes struct {
	name  string
	types []string
}

type tagSpec struct {
	plain   string
	entries []tagTypes
}

func lit(field string) tagSpec { return tagSpec{plain: field} }

func ent(name string, types ...string) tagTypes { return tagTypes{name: name, types: types} }

func spec(entries ...tagTypes) tagSpec { return tagSpec{entries: entries} }

type tagMap struct {
	names []string
	specs map[string]tagSpec
}

func newTagMap() *tagMap { return &tagMap{specs: map[string]tagSpec{}} }

func (m *tagMap) add(tag string, s tagSpec) *tagMap {
	if _, ok := m.specs[tag]; !ok {
		m.names = append(m.names, tag)
	}
	m.specs[tag] = s
	return m
}

func (m *tagMap) str(tag, field string) *tagMap { return m.add(tag, lit(field)) }

var rwFieldMap = newTagMap().
	str("AB", "abstractNote").
	str("CN", "callNumber").
	str("DO", "DOI").
	str("SL", "archive").
	str("LL", "archiveLocation").
	str("IS", "issue").
	str("JO", "journalAbbreviation").
	str("K1", "tags").
	str("LK", "attachments/other").
	str("NO", "notes").
	str("ST", "shortTitle").
	str("RD", "accessDate").
	str("UL", "url").
	add("T1", spec(
		ent("__default", "title"),
		ent("subject", "email"),
		ent("caseName", "case"),
		ent("nameOfAct", "statute"),
	)).
	add("T2", spec(
		ent("code", "bill", "statute"),
		ent("bookTitle", "bookSection"),
		ent("blogTitle", "blogPost"),
		ent("conferenceName", "conferencePaper"),
		ent("dictionaryTitle", "dictionaryEntry"),
		ent("encyclopediaTitle", "encyclopediaArticle"),
		ent("committee", "hearing"),
		ent("forumTitle", "forumPost"),
		ent("websiteTitle", "webpage"),
		ent("programTitle", "radioBroadcast", "tvBroadcast"),
		ent("meetingName", "presentation"),
		ent("seriesTitle", "computerProgram", "map", "report"),
		ent("series", "book"),
		ent("publicationTitle", "journalArticle", "magazineArticle", "newspaperArticle"),
	)).
	add("T3", spec(
		ent("legislativeBody", "hearing", "bill"),
		ent("series", "bookSection", "conferencePaper"),
		ent("seriesTitle", "audioRecording"),
	)).
	add("A1", spec(
		ent("__default", "creators/author"),
		ent("creators/artist", "artwork"),
		ent("creators/cartographer", "map"),
		ent("creators/composer", "audioRecording"),
		ent("creators/director", "film", "radioBroadcast", "tvBroadcast", "videoRecording"),
		ent("creators/interviewee", "interview"),
		ent("creators/inventor", "patent"),
		ent("creators/podcaster", "podcast"),
		ent("creators/programmer", "computerProgram"),
	)).
	add("A2", spec(
		ent("creators/sponsor", "bill"),
		ent("creators/performer", "audioRecording"),
		ent("creators/presenter", "presentation"),
		ent("creators/interviewer", "interview"),
		ent("creators/editor", "journalArticle", "bookSection", "conferencePaper", "dictionaryEntry", "document", "encyclopediaArticle"),
		ent("creators/seriesEditor", "book"),
		ent("creators/recipient", "email", "instantMessage", "letter"),
		ent("reporter", "case"),
		ent("issuingAuthority", "patent"),
	)).
	add("A3", spec(
		ent("creators/cosponsor", "bill"),
		ent("creators/producer", "film", "tvBroadcast", "videoRecording", "radioBroadcast"),
		ent("creators/editor", "book"),
		ent("creators/seriesEditor", "bookSection", "conferencePaper", "dictionaryEntry", "encyclopediaArticle", "map", "report"),
	)).
	add("A4", spec(
		ent("__default", "creators/translator"),
		ent("creators/counsel", "case"),
		ent("creators/contributor", "conferencePaper", "film"),
	)).
	add("U1", spec(
		ent("filingDate", "patent"),
		ent("creators/castMember", "radioBroadcast", "tvBroadcast", "videoRecording"),
		ent("scale", "map"),
		ent("place", "conferencePaper"),
	)).
	add("U2", spec(
		ent("issueDate", "patent"),
		ent("creators/bookAuthor", "bookSection"),
		ent("creators/commenter", "blogPost"),
	)).
	add("U3", spec(
		ent("artworkSize", "artwork"),
		ent("proceedingsTitle", "conferencePaper"),
		ent("country", "patent"),
	)).
	add("U4", spec(
		ent("creators/wordsBy", "audioRecording"),
		ent("creators/attorneyAgent", "patent"),
		ent("genre", "film"),
	)).
	add("U5", spec(
		ent("references", "patent"),
		ent("audioRecordingFormat", "audioRecording", "radioBroadcast"),
		ent("videoRecordingFormat", "film", "tvBroadcast", "videoRecording"),
	)).
	add("U6", spec(
		ent("legalStatus", "patent"),
	)).
	add("PP", spec(
		ent("__default", "place"),
		ent("__exclude", "conferencePaper"),
	)).
	add("FD", spec(
		ent("__default", "date"),
		ent("dateEnacted", "statute"),
		ent("dateDecided", "case"),
		ent("issueDate", "patent"),
	)).
	add("ED", spec(
		ent("__default", "edition"),
		ent("session", "bill", "hearing", "statute"),
		ent("version", "computerProgram"),
	)).
	add("LA", spec(
		ent("__default", "language"),
		ent("programmingLanguage", "computerProgram"),
	)).
	add("CL", spec(
		ent("billNumber", "bill"),
		ent("system", "computerProgram"),
		ent("documentNumber", "hearing"),
		ent("applicationNumber", "patent"),
		ent("publicLawNumber", "statute"),
		ent("episodeNumber", "podcast", "radioBroadcast", "tvBroadcast"),
		ent("manuscriptType", "manuscript"),
		ent("mapType", "map"),
		ent("reportType", "report"),
		ent("thesisType", "thesis"),
		ent("websiteType", "blogPost", "webpage"),
		ent("postType", "forumPost"),
		ent("letterType", "letter"),
		ent("interviewMedium", "interview"),
		ent("presentationType", "presentation"),
		ent("artworkMedium", "artwork"),
		ent("audioFileType", "podcast"),
	)).
	add("PB", spec(
		ent("__default", "publisher"),
		ent("label", "audioRecording"),
		ent("court", "case"),
		ent("distributor", "film"),
		ent("assignee", "patent"),
		ent("institution", "report"),
		ent("university", "thesis"),
		ent("company", "computerProgram"),
		ent("studio", "videoRecording"),
		ent("network", "radioBroadcast", "tvBroadcast"),
	)).
	add("YR", spec(
		ent("__default", "date"),
		ent("dateEnacted", "statute"),
		ent("dateDecided", "case"),
		ent("issueDate", "patent"),
	)).
	add("SN", spec(
		ent("__default", "ISBN"),
		ent("ISSN", "journalArticle", "magazineArticle", "newspaperArticle"),
		ent("patentNumber", "patent"),
		ent("reportNumber", "report"),
	)).
	add("SP", spec(
		ent("__default", "pages"),
		ent("codePages", "bill"),
		ent("numPages", "book", "thesis", "manuscript"),
		ent("firstPage", "case"),
		ent("runningTime", "film"),
	)).
	add("VO", spec(
		ent("__default", "volume"),
		ent("codeNumber", "statute"),
		ent("codeVolume", "bill"),
		ent("reporterVolume", "case"),
		ent("__exclude", "patent"),
	))

var rwDegenerateFieldMap = newTagMap().
	str("OP", "pages").
	str("JF", "publicationTitle").
	add("JO", spec(
		ent("__default", "journalAbbreviation"),
		ent("conferenceName", "conferencePaper"),
	)).
	str("T2", "backupPublicationTitle").
	add("T3", spec(
		ent("series", "book"),
	))

type tagMapper struct {
	lists []*tagMap
}

var importFields = &tagMapper{lists: []*tagMap{rwFieldMap, rwDegenerateFieldMap}}
var exportFields = &tagMapper{lists: []*tagMap{rwFieldMap}}

func hasType(types []string, itemType string) bool {
	for _, t := range types {
		if t == itemType {
			return true
		}
	}
	return false
}

func (m *tagMapper) getFields(itemType, tag string) []string {
	var fields []string
	for _, list := range m.lists {
		s, ok := list.specs[tag]
		if !ok {
			continue
		}
		field := ""
		if s.plain != "" {
			field = s.plain
		} else {
			def := ""
			exclude := false
			for _, e := range s.entries {
				switch e.name {
				case "__default":
					def = e.types[0]
					continue
				case "__exclude":
					if hasType(e.types, itemType) {
						exclude = true
					}
					continue
				}
				if hasType(e.types, itemType) {
					field = e.name
				}
			}
			if field == "" && def != "" && !exclude {
				field = def
			}
		}
		if field != "" {
			fields = append(fields, field)
		}
	}
	return fields
}

func (m *tagMapper) first(itemType, tag string) string {
	fields := m.getFields(itemType, tag)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

var rwFormatRe = regexp.MustCompile(`^([A-Z][A-Z0-9]) (?:(.*))?$`)

func detect(text string) bool {
	i := 0
	for _, line := range splitLines(text) {
		line = strings.TrimLeftFunc(line, isJSSpace)
		if line == "" {
			continue
		}
		if rtLineRe.MatchString(line) {
			return true
		}
		if i > 150 {
			return false
		}
		i++
	}
	return false
}

var rtLineRe = regexp.MustCompile(`^RT\s+.`)

func splitLines(text string) []string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x00A0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

func trimJS(s string) string {
	return strings.TrimFunc(s, isJSSpace)
}
