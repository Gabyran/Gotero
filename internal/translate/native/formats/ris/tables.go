package ris

type tagTypes struct {
	name  string
	types []string
}

type tagSpec struct {
	plain   string
	entries []tagTypes
}

func lit(field string) tagSpec {
	return tagSpec{plain: field}
}

func ent(name string, types ...string) tagTypes {
	return tagTypes{name: name, types: types}
}

func spec(entries ...tagTypes) tagSpec {
	return tagSpec{entries: entries}
}

type tagMap struct {
	names []string
	specs map[string]tagSpec
}

func newTagMap() *tagMap {
	return &tagMap{specs: map[string]tagSpec{}}
}

func (m *tagMap) add(tag string, s tagSpec) *tagMap {
	if _, ok := m.specs[tag]; !ok {
		m.names = append(m.names, tag)
	}
	m.specs[tag] = s
	return m
}

func (m *tagMap) str(tag, field string) *tagMap {
	return m.add(tag, lit(field))
}

func creatorsDefault(name string) tagSpec {
	return spec(
		ent("__default", name),
		ent("creators/artist", "artwork"),
		ent("creators/cartographer", "map"),
		ent("creators/composer", "audioRecording"),
		ent("creators/director", "film", "radioBroadcast", "tvBroadcast", "videoRecording"),
		ent("creators/interviewee", "interview"),
		ent("creators/inventor", "patent"),
		ent("creators/podcaster", "podcast"),
		ent("creators/programmer", "computerProgram"),
	)
}

var risFieldMap = newTagMap().
	str("AB", "abstractNote").
	str("AN", "archiveLocation").
	str("CN", "callNumber").
	str("DB", "archive").
	str("DO", "DOI").
	str("DP", "libraryCatalog").
	str("J2", "journalAbbreviation").
	str("KW", "tags").
	str("L1", "attachments/PDF").
	str("L2", "attachments/HTML").
	str("L4", "attachments/other").
	str("N1", "notes").
	str("ST", "shortTitle").
	str("UR", "url").
	str("Y2", "accessDate").
	add("TI", spec(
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
		ent("series", "bookSection", "conferencePaper", "journalArticle"),
		ent("seriesTitle", "audioRecording"),
	)).
	add("AU", creatorsDefault("creators/author")).
	add("A1", creatorsDefault("creators/author")).
	add("A2", spec(
		ent("creators/sponsor", "bill"),
		ent("creators/performer", "audioRecording"),
		ent("creators/presenter", "presentation"),
		ent("creators/interviewer", "interview"),
		ent("creators/editor", "journalArticle", "bookSection", "conferencePaper", "dictionaryEntry", "document", "encyclopediaArticle"),
		ent("creators/seriesEditor", "book", "report"),
		ent("creators/recipient", "email", "instantMessage", "letter"),
		ent("reporter", "case"),
		ent("issuingAuthority", "patent"),
	)).
	add("A3", spec(
		ent("creators/contributor", "thesis"),
		ent("creators/cosponsor", "bill"),
		ent("creators/producer", "film", "tvBroadcast", "videoRecording", "radioBroadcast"),
		ent("creators/editor", "book"),
		ent("creators/seriesEditor", "bookSection", "conferencePaper", "dictionaryEntry", "encyclopediaArticle", "map"),
	)).
	add("A4", spec(
		ent("__default", "creators/translator"),
		ent("creators/counsel", "case"),
		ent("creators/contributor", "conferencePaper", "film", "dataset"),
	)).
	add("C1", spec(
		ent("filingDate", "patent"),
		ent("creators/castMember", "radioBroadcast", "tvBroadcast", "videoRecording"),
		ent("scale", "map"),
		ent("place", "conferencePaper"),
	)).
	add("C2", spec(
		ent("issueDate", "patent"),
		ent("creators/bookAuthor", "bookSection"),
		ent("creators/commenter", "blogPost"),
	)).
	add("C3", spec(
		ent("artworkSize", "artwork"),
		ent("proceedingsTitle", "conferencePaper"),
		ent("country", "patent"),
	)).
	add("C4", spec(
		ent("creators/wordsBy", "audioRecording"),
		ent("creators/attorneyAgent", "patent"),
		ent("genre", "film"),
	)).
	add("C5", spec(
		ent("references", "patent"),
		ent("audioRecordingFormat", "audioRecording", "radioBroadcast"),
		ent("videoRecordingFormat", "film", "tvBroadcast", "videoRecording"),
	)).
	add("C6", spec(
		ent("legalStatus", "patent"),
	)).
	add("CY", spec(
		ent("__default", "place"),
		ent("repositoryLocation", "dataset"),
		ent("__exclude", "conferencePaper"),
	)).
	add("DA", spec(
		ent("__default", "date"),
		ent("dateEnacted", "statute"),
		ent("dateDecided", "case"),
		ent("issueDate", "patent"),
	)).
	add("ET", spec(
		ent("__default", "edition"),
		ent("session", "bill", "hearing", "statute"),
		ent("versionNumber", "computerProgram", "dataset"),
	)).
	add("IS", spec(
		ent("__default", "issue"),
		ent("numberOfVolumes", "bookSection"),
		ent("__exclude", "dataset"),
	)).
	add("LA", spec(
		ent("__default", "language"),
		ent("programmingLanguage", "computerProgram"),
	)).
	add("M1", spec(
		ent("seriesNumber", "book"),
		ent("billNumber", "bill"),
		ent("system", "computerProgram"),
		ent("documentNumber", "hearing"),
		ent("applicationNumber", "patent"),
		ent("publicLawNumber", "statute"),
		ent("episodeNumber", "podcast", "radioBroadcast", "tvBroadcast"),
	)).
	add("M3", spec(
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
	add("NV", spec(
		ent("__default", "numberOfVolumes"),
		ent("identifier", "dataset"),
		ent("__exclude", "bookSection"),
	)).
	add("OP", spec(
		ent("history", "hearing", "statute", "bill", "case"),
		ent("priorityNumbers", "patent"),
	)).
	add("PB", spec(
		ent("__default", "publisher"),
		ent("label", "audioRecording"),
		ent("court", "case"),
		ent("distributor", "film"),
		ent("assignee", "patent"),
		ent("institution", "report"),
		ent("repository", "dataset"),
		ent("university", "thesis"),
		ent("company", "computerProgram"),
		ent("studio", "videoRecording"),
		ent("network", "radioBroadcast", "tvBroadcast"),
	)).
	add("PY", spec(
		ent("__default", "date"),
		ent("dateEnacted", "statute"),
		ent("dateDecided", "case"),
		ent("issueDate", "patent"),
	)).
	add("SE", spec(
		ent("__default", "section"),
		ent("__exclude", "case"),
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
	add("SV", spec(
		ent("seriesNumber", "bookSection"),
		ent("docketNumber", "case"),
	)).
	add("VL", spec(
		ent("__default", "volume"),
		ent("codeNumber", "statute"),
		ent("codeVolume", "bill"),
		ent("reporterVolume", "case"),
		ent("__exclude", "patent", "webpage"),
	))

var risDegenerateFieldMap = newTagMap().
	add("AD", spec(
		ent("__default", "unsupported/Author Address"),
		ent("unsupported/Inventor Address", "patent"),
	)).
	str("AV", "archiveLocation").
	add("BT", spec(
		ent("title", "book", "manuscript"),
		ent("bookTitle", "bookSection"),
		ent("__default", "backupPublicationTitle"),
	)).
	str("CA", "unsupported/Caption").
	str("CR", "rights").
	str("CT", "title").
	str("CY", "place").
	str("ED", "creators/editor").
	str("EP", "pages").
	add("H1", spec(
		ent("__default", "unsupported/Library Catalog"),
	)).
	str("H2", "unsupported/Call Number").
	str("ID", "__ignore").
	add("IS", spec(
		ent("versionNumber", "dataset"),
	)).
	str("JA", "journalAbbreviation").
	str("JF", "publicationTitle").
	add("JO", spec(
		ent("__default", "journalAbbreviation"),
		ent("conferenceName", "conferencePaper"),
	)).
	str("LB", "unsupported/Label").
	add("M1", spec(
		ent("__default", "extra"),
		ent("issue", "journalArticle"),
		ent("numberOfVolumes", "bookSection"),
		ent("accessDate", "webpage"),
	)).
	str("M2", "extra").
	str("M3", "DOI").
	str("N2", "abstractNote").
	str("NV", "numberOfVolumes").
	add("OP", spec(
		ent("__default", "unsupported/Original Publication"),
		ent("unsupported/Content", "blogPost", "computerProgram", "film", "presentation", "report", "videoRecording", "webpage"),
	)).
	add("RI", spec(
		ent("__default", "unsupported/Reviewed Item"),
		ent("unsupported/Article Number", "statute"),
	)).
	str("RN", "notes").
	add("SE", spec(
		ent("unsupported/File Date", "case"),
	)).
	str("TA", "unsupported/Translated Author").
	str("TT", "unsupported/Translated Title").
	add("T1", risFieldMap.specs["TI"]).
	str("T2", "backupPublicationTitle").
	add("T3", spec(ent("series", "book"))).
	add("VL", spec(
		ent("unsupported/Patent Version Number", "patent"),
		ent("accessDate", "webpage"),
	)).
	add("Y1", risFieldMap.specs["DA"])

var exportOrderDefault = []string{
	"TI", "AU", "T2", "A2", "T3", "A3", "A4", "AB", "C1", "C2", "C3", "C4", "C5", "C6",
	"CN", "CY", "DA", "PY", "DO", "DP", "ET", "VL", "IS", "SP", "J2", "LA", "M1", "M3",
	"NV", "OP", "PB", "SE", "SN", "ST", "SV", "UR", "AN", "DB", "Y2", "L1", "L2", "L4",
	"N1", "KW",
}

var exportOrderBill = []string{
	"TI", "AU", "T2", "A2", "A3", "T3", "A4", "AB", "C1", "C2", "C3", "C4", "C5", "C6",
	"CN", "CY", "DA", "PY", "DO", "DP", "ET", "VL", "IS", "SP", "J2", "LA", "M1", "M3",
	"NV", "OP", "PB", "SE", "SN", "ST", "SV", "UR", "AN", "DB", "Y2", "L1", "L2", "L4",
	"N1", "KW",
}

var risExportTypeMap = map[string]string{
	"artwork":             "ART",
	"audioRecording":      "SOUND",
	"bill":                "BILL",
	"blogPost":            "BLOG",
	"book":                "BOOK",
	"bookSection":         "CHAP",
	"case":                "CASE",
	"computerProgram":     "COMP",
	"conferencePaper":     "CONF",
	"dictionaryEntry":     "DICT",
	"encyclopediaArticle": "ENCYC",
	"email":               "ICOMM",
	"dataset":             "DATA",
	"film":                "MPCT",
	"hearing":             "HEAR",
	"journalArticle":      "JOUR",
	"letter":              "PCOMM",
	"magazineArticle":     "MGZN",
	"manuscript":          "MANSCPT",
	"map":                 "MAP",
	"newspaperArticle":    "NEWS",
	"patent":              "PAT",
	"presentation":        "SLIDE",
	"report":              "RPRT",
	"statute":             "STAT",
	"thesis":              "THES",
	"videoRecording":      "VIDEO",
	"webpage":             "ELEC",
}

var risDegenerateExportTypeMap = map[string]string{
	"interview":      "PCOMM",
	"instantMessage": "ICOMM",
	"forumPost":      "ICOMM",
	"tvBroadcast":    "MPCT",
	"radioBroadcast": "SOUND",
	"podcast":        "SOUND",
	"document":       "GEN",
}

var risImportTypeMap = map[string]string{
	"ABST":    "journalArticle",
	"ADVS":    "film",
	"AGGR":    "document",
	"ANCIENT": "document",
	"CHART":   "artwork",
	"CLSWK":   "book",
	"CPAPER":  "conferencePaper",
	"CTLG":    "magazineArticle",
	"DBASE":   "dataset",
	"EBOOK":   "book",
	"ECHAP":   "bookSection",
	"EDBOOK":  "book",
	"EJOUR":   "journalArticle",
	"EQUA":    "document",
	"FIGURE":  "artwork",
	"GEN":     "journalArticle",
	"GOVDOC":  "report",
	"GRNT":    "document",
	"INPR":    "manuscript",
	"JFULL":   "journalArticle",
	"LEGAL":   "case",
	"MULTI":   "videoRecording",
	"MUSIC":   "audioRecording",
	"PAMP":    "manuscript",
	"SER":     "book",
	"STAND":   "report",
	"UNBILL":  "manuscript",
	"UNPD":    "manuscript",
	"WEB":     "webpage",
}

var proCiteAuthorRole = map[string]string{
	"actor":           "cast-member",
	"author":          "author",
	"cartographer":    "cartographer",
	"composer":        "composer",
	"composed":        "composer",
	"director":        "director",
	"directed":        "director",
	"performer":       "performer",
	"performed":       "performer",
	"producer":        "producer",
	"produced":        "producer",
	"editor":          "editor",
	"ed":              "editor",
	"edited":          "editor",
	"editor-in-chief": "editor",
	"compiler":        "editor",
	"compiled":        "editor",
	"collected":       "editor",
	"assembled":       "editor",
	"presenter":       "presenter",
	"presented":       "presenter",
	"translator":      "translator",
	"translated":      "translator",
	"introduction":    "contributor",
}

var proCiteFieldMap = map[string]string{
	"Call Number":          "callNumber",
	"Edition":              "edition",
	"ISBN":                 "ISBN",
	"Language":             "language",
	"Publisher Name":       "publisher",
	"Series Title":         "series",
	"Proceedings Title":    "proceedingsTitle",
	"Page(s)":              "pages",
	"Volume ID":            "volume",
	"Issue ID":             "issue",
	"Issue Identification": "issue",
	"Series Volume ID":     "seriesNumber",
	"Scale":                "scale",
	"Place of Publication": "place",
	"Histroy":              "history",
	"Size":                 "artworkSize",
}

func init() {
	for ty, tag := range risExportTypeMap {
		risImportTypeMap[tag] = ty
	}
	for ty, tag := range risDegenerateExportTypeMap {
		risExportTypeMap[ty] = tag
	}
}
