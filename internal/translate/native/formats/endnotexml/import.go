package endnotexml

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	ID       = "eb7059a4-35ec-4961-a915-3cf58eb9784b"
	Label    = "Endnote XML"
	Target   = "xml"
	Priority = 100
)

func init() {
	native.Register(native.Format{
		ID:       ID,
		Label:    Label,
		Target:   Target,
		Priority: Priority,
		DisplayOptions: map[string]any{
			"exportNotes":    true,
			"exportFileData": false,
		},
		Detect: detect,
		Import: importData,
		Export: exportData,
	})
}

var (
	pmcIDRe   = regexp.MustCompile(`(?i)PMC\d+`)
	yearTagRe = regexp.MustCompile(`\d{4}`)
	customRe  = regexp.MustCompile(`custom[237]`)
)

func detect(text string) bool {
	root, err := parseXML(text)
	if err != nil || root == nil {
		return false
	}
	for _, rec := range root.descendants("record") {
		for _, child := range rec.elements() {
			if child.name == "ref-type" {
				return child.text() != ""
			}
		}
	}
	return false
}

func trimInternal(s string) string {
	s = strings.NewReplacer("\u00a0", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func cleanAuthor(author, creatorType string, useComma bool) map[string]any {
	author = trimPunctPrefix(author)
	author = trimPunctSuffix(author)
	author = regexp.MustCompile(`[\s\x{00a0}]+`).ReplaceAllString(author, " ")

	var firstName, lastName string
	if useComma {
		author = regexp.MustCompile(`\.([^ ])`).ReplaceAllString(author, ". $1")
		parts := regexp.MustCompile(`[,،] ?`).Split(author, -1)
		if len(parts) > 1 {
			lastName = parts[0]
			firstName = parts[1]
		} else {
			lastName = author
		}
	} else {
		spaceIndex := len(author)
		for {
			idx := strings.LastIndex(author[:spaceIndex], " ")
			spaceIndex = idx
			if spaceIndex < 0 {
				lastName = author
				firstName = ""
				break
			}
			lastName = author[spaceIndex+1:]
			firstName = author[:spaceIndex]
			if lastRuneOK(lastName) || spaceIndex <= 0 {
				break
			}
		}
	}

	allCaps := regexp.MustCompile(`^[A-Z\x{0400}-\x{042F}]+$`)
	initial := regexp.MustCompile(`^-?[A-Z\x{0400}-\x{042F}]$`)

	if firstName != "" && allCaps.MatchString(firstName) && len([]rune(firstName)) < 4 &&
		(len([]rune(firstName)) == 1 || strings.ToUpper(lastName) != lastName) {
		var sb strings.Builder
		for _, r := range firstName {
			sb.WriteString(" ")
			sb.WriteRune(r)
			sb.WriteString(".")
		}
		firstName = sb.String()[1:]
	}

	if firstName != "" {
		s := regexp.MustCompile(`^[\s.]+`).ReplaceAllString(firstName, "")
		s = regexp.MustCompile(`[\s,]+$`).ReplaceAllString(s, "")
		s = regexp.MustCompile(`\s*([\x{002D}\x{00AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}])\s*`).ReplaceAllString(s, "-")
		names := splitNames(s)
		var sb strings.Builder
		for _, name := range names {
			sb.WriteString(name)
			if initial.MatchString(name) {
				sb.WriteString(".")
			}
			sb.WriteString(" ")
		}
		firstName = strings.TrimSpace(strings.ReplaceAll(sb.String(), " -", "-"))
	}

	return map[string]any{"firstName": firstName, "lastName": lastName, "creatorType": creatorType}
}

func trimPunctPrefix(s string) string {
	return strings.TrimLeft(s, " \u00a0.,/[]:")
}

func trimPunctSuffix(s string) string {
	return strings.TrimRight(s, " \u00a0.,/[]:")
}

func lastRuneOK(s string) bool {
	for _, r := range s {
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r > 127
	}
	return false
}

func splitNames(s string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case r == ' ' || r == '.' || r == '\t' || r == '\n' || r == '\r':
			flush()
		case r == '-':
			flush()
			cur.WriteRune(r)
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

var markupTagRe = regexp.MustCompile(`(?i)<(/)?(\w+)(\s[^>]*)?>`)

var en2zMap = map[string]string{
	"italic":      "i",
	"bold":        "b",
	"superscript": "sup",
	"subscript":   "sub",
}

var en2zNoteMap = map[string]string{
	"italic":      "i",
	"bold":        "b",
	"superscript": "sup",
	"subscript":   "sub",
	"underline":   "u",
}

func htmlify(n *xnode, field string) string {
	if len(n.childs) == 1 && n.childs[0].el == nil {
		return n.text()
	}
	mapping := en2zMap
	if field == "note" {
		mapping = en2zNoteMap
	}
	var sb strings.Builder
	var formatting []string
	for _, child := range n.elements() {
		var face []string
		if v, ok := child.attr("face"); ok {
			for _, f := range strings.Fields(v) {
				if _, ok := mapping[f]; ok {
					face = append(face, f)
				}
			}
		}
		var closing []string
		for j := 0; j < len(formatting); j++ {
			found := false
			for _, f := range face {
				if f == formatting[j] {
					found = true
					break
				}
			}
			if !found {
				closing = append(closing, mapping[formatting[j]])
				formatting = append(formatting[:j], formatting[j+1:]...)
				j--
			}
		}
		if len(closing) > 0 {
			reverse(closing)
			sb.WriteString("</" + strings.Join(closing, "></") + ">")
		}
		var opening []string
		for _, f := range face {
			if _, ok := mapping[f]; !ok {
				continue
			}
			present := false
			for _, existing := range formatting {
				if existing == f {
					present = true
					break
				}
			}
			if !present {
				opening = append(opening, mapping[f])
				formatting = append(formatting, f)
			}
		}
		if len(opening) > 0 {
			sb.WriteString("<" + strings.Join(opening, "><") + ">")
		}
		sb.WriteString(child.text())
	}
	if len(formatting) > 0 {
		closing := make([]string, 0, len(formatting))
		for _, f := range formatting {
			closing = append(closing, mapping[f])
		}
		reverse(closing)
		sb.WriteString("</" + strings.Join(closing, "></") + ">")
	}
	return sb.String()
}

func reverse(list []string) {
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
}

func processField(n *xnode, keepNewlines bool, field string) string {
	if n.text() == "" {
		return ""
	}
	content := htmlify(n, field)
	if keepNewlines {
		return content
	}
	return trimInternal(content)
}

type fieldRule struct {
	plain   string
	entries []ruleEntry
}

type ruleEntry struct {
	key   string
	field string
	types []string
}

func entry(key, field string, types ...string) ruleEntry {
	return ruleEntry{key: key, field: field, types: types}
}

var fieldMap = map[string]fieldRule{
	"abstract":                {plain: "abstractNote"},
	"call-num":                {plain: "callNumber"},
	"electronic-resource-num": {plain: "DOI"},
	"remote-database-name":    {plain: "libraryCatalog"},
	"abbr-1":                  {plain: "journalAbbreviation"},
	"short-title":             {plain: "shortTitle"},
	"full-title":              {plain: "publicationTitle"},
	"language":                {plain: "language"},
	"access-date":             {plain: "accessDate"},
	"title": {entries: []ruleEntry{
		entry("__default", "title"),
		entry("subject", "subject", "email"),
		entry("caseName", "caseName", "case"),
		entry("nameOfAct", "nameOfAct", "statute"),
	}},
	"secondary-title": {entries: []ruleEntry{
		entry("code", "code", "bill", "statute"),
		entry("bookTitle", "bookTitle", "bookSection"),
		entry("blogTitle", "blogTitle", "blogPost"),
		entry("conferenceName", "conferenceName", "conferencePaper"),
		entry("dictionaryTitle", "dictionaryTitle", "dictionaryEntry"),
		entry("encyclopediaTitle", "encyclopediaTitle", "encyclopediaArticle"),
		entry("committee", "committee", "hearing"),
		entry("forumTitle", "forumTitle", "forumPost"),
		entry("websiteTitle", "websiteTitle", "webpage"),
		entry("programTitle", "programTitle", "radioBroadcast", "tvBroadcast"),
		entry("meetingName", "meetingName", "presentation"),
		entry("seriesTitle", "seriesTitle", "computerProgram", "map", "report"),
		entry("series", "series", "book"),
		entry("reporter", "reporter", "case"),
		entry("publicationTitle", "publicationTitle", "journalArticle", "magazineArticle", "newspaperArticle"),
	}},
	"tertiary-title": {entries: []ruleEntry{
		entry("legislativeBody", "legislativeBody", "hearing", "bill"),
		entry("series", "series", "bookSection", "conferencePaper"),
		entry("seriesTitle", "seriesTitle", "audioRecording"),
	}},
	"authors": {entries: []ruleEntry{
		entry("__default", "author"),
		entry("artist", "artist", "artwork"),
		entry("cartographer", "cartographer", "map"),
		entry("composer", "composer", "audioRecording"),
		entry("director", "director", "film", "radioBroadcast", "tvBroadcast", "videoRecording"),
		entry("interviewee", "interviewee", "interview"),
		entry("inventor", "inventor", "patent"),
		entry("podcaster", "podcaster", "podcast"),
		entry("programmer", "programmer", "computerProgram"),
	}},
	"secondary-authors": {entries: []ruleEntry{
		entry("sponsor", "sponsor", "bill"),
		entry("performer", "performer", "audioRecording"),
		entry("presenter", "presenter", "presentation"),
		entry("interviewer", "interviewer", "interview"),
		entry("editor", "editor", "journalArticle", "bookSection", "conferencePaper", "dictionaryEntry", "document", "encyclopediaArticle"),
		entry("seriesEditor", "seriesEditor", "book", "report"),
		entry("recipient", "recipient", "email", "instantMessage", "letter"),
		entry("issuingAuthority", "issuingAuthority", "patent"),
	}},
	"tertiary-authors": {entries: []ruleEntry{
		entry("cosponsor", "cosponsor", "bill"),
		entry("producer", "producer", "film", "tvBroadcast", "videoRecording", "radioBroadcast"),
		entry("editor", "editor", "book"),
		entry("seriesEditor", "seriesEditor", "bookSection", "conferencePaper", "dictionaryEntry", "encyclopediaArticle", "map"),
	}},
	"subsidiary-authors": {entries: []ruleEntry{
		entry("__default", "translator"),
		entry("counsel", "counsel", "case"),
		entry("castMember", "castMember", "radioBroadcast", "tvBroadcast", "videoRecording"),
		entry("contributor", "contributor", "conferencePaper", "film"),
	}},
	"work-type": {entries: []ruleEntry{
		entry("manuscriptType", "manuscriptType", "manuscript"),
		entry("websiteType", "websiteType", "webpage"),
		entry("genre", "genre", "film"),
		entry("postType", "postType", "forumPost"),
		entry("letterType", "letterType", "letter"),
		entry("mapType", "mapType", "map"),
		entry("presentationType", "presentationType", "presentation"),
		entry("reportType", "reportType", "report"),
		entry("thesisType", "thesisType", "thesis"),
	}},
	"custom1": {entries: []ruleEntry{
		entry("filingDate", "filingDate", "patent"),
		entry("scale", "scale", "map"),
		entry("place", "place", "conferencePaper"),
	}},
	"custom2": {entries: []ruleEntry{
		entry("issueDate", "issueDate", "patent"),
	}},
	"custom3": {entries: []ruleEntry{
		entry("artworkSize", "artworkSize", "artwork"),
		entry("proceedingsTitle", "proceedingsTitle", "conferencePaper"),
		entry("runningTime", "runningTime", "videoRecording"),
		entry("country", "country", "patent"),
	}},
	"custom4": {entries: []ruleEntry{
		entry("creators/attorneyAgent", "creators/attorneyAgent", "patent"),
		entry("genre", "genre", "film"),
	}},
	"custom5": {entries: []ruleEntry{
		entry("references", "references", "patent"),
		entry("audioRecordingFormat", "audioRecordingFormat", "audioRecording", "radioBroadcast"),
		entry("videoRecordingFormat", "videoRecordingFormat", "film", "tvBroadcast", "videoRecording"),
	}},
	"custom6": {entries: []ruleEntry{
		entry("legalStatus", "legalStatus", "patent"),
	}},
	"pub-location": {entries: []ruleEntry{
		entry("__default", "place"),
		entry("__exclude", "", "conferencePaper"),
	}},
	"pub-dates": {entries: []ruleEntry{
		entry("__default", "date"),
		entry("dateEnacted", "dateEnacted", "statute"),
		entry("dateDecided", "dateDecided", "case"),
		entry("issueDate", "issueDate", "patent"),
	}},
	"edition": {entries: []ruleEntry{
		entry("__default", "edition"),
		entry("session", "session", "bill", "hearing", "statute"),
		entry("version", "version", "computerProgram"),
	}},
	"issue": {entries: []ruleEntry{
		entry("__default", "issue"),
		entry("numberOfVolumes", "numberOfVolumes", "bookSection"),
	}},
	"misc1": {entries: []ruleEntry{
		entry("seriesNumber", "seriesNumber", "book"),
		entry("billNumber", "billNumber", "bill"),
		entry("system", "system", "computerProgram"),
		entry("documentNumber", "documentNumber", "hearing"),
		entry("applicationNumber", "applicationNumber", "patent"),
		entry("publicLawNumber", "publicLawNumber", "statute"),
		entry("episodeNumber", "episodeNumber", "podcast", "radioBroadcast", "tvBroadcast"),
	}},
	"misc2": {entries: []ruleEntry{
		entry("manuscriptType", "manuscriptType", "manuscript"),
		entry("mapType", "mapType", "map"),
		entry("reportType", "reportType", "report"),
		entry("thesisType", "thesisType", "thesis"),
		entry("websiteType", "websiteType", "blogPost", "webpage"),
		entry("postType", "postType", "forumPost"),
		entry("letterType", "letterType", "letter"),
		entry("interviewMedium", "interviewMedium", "interview"),
		entry("presentationType", "presentationType", "presentation"),
		entry("artworkMedium", "artworkMedium", "artwork"),
		entry("audioFileType", "audioFileType", "podcast"),
	}},
	"num-vols": {entries: []ruleEntry{
		entry("__default", "numberOfVolumes"),
		entry("__exclude", "", "bookSection"),
	}},
	"orig-pub": {entries: []ruleEntry{
		entry("history", "history", "hearing", "statute", "bill", "case"),
		entry("priorityNumbers", "priorityNumbers", "patent"),
	}},
	"publisher": {entries: []ruleEntry{
		entry("__default", "publisher"),
		entry("label", "label", "audioRecording"),
		entry("court", "court", "case"),
		entry("distributor", "distributor", "film"),
		entry("assignee", "assignee", "patent"),
		entry("institution", "institution", "report"),
		entry("university", "university", "thesis"),
		entry("company", "company", "computerProgram"),
		entry("studio", "studio", "videoRecording"),
		entry("network", "network", "radioBroadcast", "tvBroadcast"),
	}},
	"year": {entries: []ruleEntry{
		entry("__default", "date"),
		entry("dateEnacted", "dateEnacted", "statute"),
		entry("dateDecided", "dateDecided", "case"),
		entry("issueDate", "issueDate", "patent"),
	}},
	"section": {entries: []ruleEntry{
		entry("__default", "section"),
		entry("__exclude", "", "case"),
	}},
	"isbn": {entries: []ruleEntry{
		entry("__default", "ISBN"),
		entry("ISSN", "ISSN", "journalArticle", "magazineArticle", "newspaperArticle"),
		entry("patentNumber", "patentNumber", "patent"),
		entry("reportNumber", "reportNumber", "report"),
	}},
	"pages": {entries: []ruleEntry{
		entry("__default", "pages"),
		entry("codePages", "codePages", "bill"),
		entry("numPages", "numPages", "book", "thesis", "manuscript"),
		entry("firstPage", "firstPage", "case"),
		entry("runningTime", "runningTime", "film"),
	}},
	"number": {entries: []ruleEntry{
		entry("seriesNumber", "seriesNumber", "bookSection", "book"),
		entry("issue", "issue", "journalArticle", "magazineArticle"),
		entry("docketNumber", "docketNumber", "case"),
		entry("artworkSize", "artworkSize", "artwork"),
	}},
	"volume": {entries: []ruleEntry{
		entry("__default", "volume"),
		entry("codeNumber", "codeNumber", "statute"),
		entry("codeVolume", "codeVolume", "bill"),
		entry("reporterVolume", "reporterVolume", "case"),
		entry("__exclude", "", "patent", "webpage"),
	}},
}

var fieldCache = map[string]map[string]string{}

func getField(field, itemType string) string {
	if cache, ok := fieldCache[itemType]; ok {
		if v, ok := cache[field]; ok {
			return v
		}
	} else {
		fieldCache[itemType] = map[string]string{}
	}
	zfield := ""
	if rule, ok := fieldMap[field]; ok {
		if rule.plain != "" {
			zfield = rule.plain
		} else {
			def := ""
			excluded := false
			for _, e := range rule.entries {
				if e.key == "__default" {
					def = e.field
					continue
				}
				if e.key == "__exclude" {
					for _, t := range e.types {
						if t == itemType {
							excluded = true
						}
					}
					continue
				}
				for _, t := range e.types {
					if t == itemType {
						zfield = e.key
						break
					}
				}
				if zfield != "" {
					break
				}
			}
			if zfield == "" && def != "" && !excluded {
				zfield = def
			}
		}
	}
	if fieldCache[itemType] == nil {
		fieldCache[itemType] = map[string]string{}
	}
	fieldCache[itemType][field] = zfield
	return zfield
}

var itemTypeByName = map[string]string{
	"Artwork":                  "artwork",
	"Audiovisual Material":     "videoRecording",
	"Bill":                     "bill",
	"Book Section":             "bookSection",
	"Book":                     "book",
	"Case":                     "case",
	"Catalog":                  "book",
	"Computer Program":         "computerProgram",
	"Conference Proceedings":   "conferencePaper",
	"Web Page":                 "webpage",
	"Generic":                  "document",
	"Hearing":                  "hearing",
	"Journal Article":          "journalArticle",
	"Magazine Article":         "magazineArticle",
	"Map":                      "map",
	"Film or Broadcast":        "film",
	"Newspaper Article":        "newspaperArticle",
	"Pamphlet":                 "manuscript",
	"Patent":                   "patent",
	"Personal Communication":   "letter",
	"Report":                   "report",
	"Edited Book":              "book",
	"Statute":                  "statute",
	"Thesis":                   "thesis",
	"Unpublished Work":         "manuscript",
	"Manuscript":               "manuscript",
	"Figure":                   "artwork",
	"Chart or Table":           "artwork",
	"Equation":                 "artwork",
	"Electronic Article":       "journalArticle",
	"Electronic Book":          "book",
	"Online Database":          "webpage",
	"Government Document":      "bill",
	"Conference Paper":         "presentation",
	"Online Multimedia":        "webpage",
	"Classical Work":           "book",
	"Legal Rule or Regulation": "report",
	"Ancient Text":             "book",
	"Dictionary":               "dictionaryEntry",
	"Encyclopedia":             "encyclopediaArticle",
	"Grant":                    "report",
	"Aggregated Database":      "webpage",
	"Blog":                     "blogPost",
	"Serial":                   "book",
	"Standard":                 "report",
	"Dataset":                  "report",
	"Electronic Book Section":  "bookSection",
	"Music":                    "audioRecording",
}

var itemTypeByNumber = map[string]string{
	"2":  "artwork",
	"3":  "videoRecording",
	"4":  "bill",
	"5":  "bookSection",
	"6":  "book",
	"7":  "case",
	"8":  "book",
	"9":  "computerProgram",
	"10": "conferencePaper",
	"12": "webpage",
	"13": "document",
	"14": "hearing",
	"17": "journalArticle",
	"19": "magazineArticle",
	"20": "map",
	"21": "film",
	"23": "newspaperArticle",
	"24": "manuscript",
	"25": "patent",
	"26": "letter",
	"27": "report",
	"28": "book",
	"31": "statute",
	"32": "thesis",
	"34": "manuscript",
	"36": "manuscript",
	"37": "artwork",
	"38": "artwork",
	"39": "artwork",
	"43": "journalArticle",
	"44": "book",
	"45": "wepage",
	"46": "bill",
	"47": "conferencePaper",
	"48": "webpage",
	"49": "book",
	"50": "report",
	"51": "book",
	"52": "dictionaryEntry",
	"53": "encyclopediaArticle",
	"54": "report",
	"55": "webpage",
	"56": "blogPost",
	"57": "book",
	"58": "report",
	"59": "report",
	"60": "bookSection",
	"61": "audioRecording",
}

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func firstChildText(n *xnode) (string, bool) {
	if len(n.childs) == 0 {
		return "", false
	}
	if n.childs[0].el != nil {
		return n.childs[0].el.text(), true
	}
	return n.childs[0].text, true
}

var endnoteInternalPdfRe = regexp.MustCompile(`(?i)^internal-pdf://`)

func endnoteDataDir(filename string) string {
	name := filename
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.LastIndex(name, "."); i > 0 {
		name = name[:i]
	}
	if name == "" {
		return ""
	}
	return name + ".Data/PDF/"
}

func endnoteRelativePath(raw, dataDir string) string {
	if !endnoteInternalPdfRe.MatchString(raw) {
		return raw
	}
	return dataDir + endnoteInternalPdfRe.ReplaceAllString(raw, "")
}

func attachmentTitle(raw string) string {
	name := raw
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.LastIndex(name, "."); i > 0 {
		name = name[:i]
	}
	if name == "" {
		return "Attachment"
	}
	return name
}

func importData(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	root, err := parseXML(in.Text)
	if err != nil {
		return nil, err
	}
	out := &native.ImportOutput{}
	if root == nil {
		return out, nil
	}
	dataDir := endnoteDataDir(in.Filename)
	for _, record := range root.descendants("record") {
		itemType := ""
		var refType *xnode
		for _, child := range record.elements() {
			if child.name == "ref-type" {
				refType = child
				break
			}
		}
		if refType != nil {
			if name, ok := refType.attr("name"); ok {
				itemType = itemTypeByName[name]
			}
			if itemType == "" {
				itemType = itemTypeByNumber[strings.TrimSpace(refType.text())]
			}
		}
		if itemType == "" {
			itemType = "journalArticle"
		}
		item := map[string]any{"itemType": itemType}
		var creators []any
		var tags []any
		var notes []any
		var attachments []any
		var notecache []string
		extra := ""
		for _, node := range record.elements() {
			field := node.name
			zfield := getField(field, itemType)
			switch {
			case zfield != "" && strings.Contains(zfield, "creators"):
				creatorType := strings.Replace(zfield, "creators/", "", 1)
				creators = append(creators, cleanAuthor(node.text(), creatorType, false))
			case zfield != "":
				if native.Schema().ValidField(itemType, zfield) {
					if zfield == "abstractNote" {
						value := processField(node, true, "")
						value = strings.ReplaceAll(value, "\r\n", "\n")
						value = strings.ReplaceAll(value, "\r", "\n")
						if value != "" {
							item[zfield] = value
						}
					} else {
						if value := processField(node, false, ""); value != "" {
							item[zfield] = value
						}
					}
				} else {
					notecache = append(notecache, field+": "+processField(node, false, ""))
				}
			case field == "titles" || field == "periodical" || field == "alt-periodical":
				for _, sub := range node.elements() {
					subfield := sub.name
					zf := getField(subfield, itemType)
					if zf != "" {
						if native.Schema().ValidField(itemType, zf) {
							if value := processField(sub, false, ""); value != "" {
								item[zf] = value
							}
						} else {
							notecache = append(notecache, field+": "+processField(sub, false, ""))
						}
					} else {
						notecache = append(notecache, subfield+": "+processField(sub, false, ""))
					}
				}
			case field == "contributors":
				for _, sub := range node.elements() {
					subfield := sub.name
					authortype := getField(subfield, itemType)
					if authortype != "" {
						for _, author := range sub.descendants("author") {
							creators = append(creators, cleanAuthor(author.text(), authortype, true))
						}
					} else {
						notecache = append(notecache, subfield+": "+processField(sub, false, ""))
					}
				}
			case field == "dates":
				dates := node.descendants("pub-dates")
				years := node.descendants("year")
				switch {
				case len(dates) > 0 && len(years) > 0:
					dateText := ""
					if inner := dates[0].descendants("date"); len(inner) > 0 {
						dateText = strings.TrimSpace(inner[0].text())
					}
					yearText := strings.TrimSpace(years[0].text())
					if yearTagRe.MatchString(dateText) {
						item["date"] = dateText
					} else {
						item["date"] = strings.TrimSpace(dateText + " " + yearText)
					}
				case len(dates) > 0:
					if text, ok := firstChildText(dates[0]); ok {
						item["date"] = text
					}
				case len(years) > 0:
					item["date"] = years[0].text()
				case strings.TrimSpace(node.text()) != "":
					notecache = append(notecache, "copyright-dates: "+node.text())
				}
			case field == "notes" || field == "research-notes":
				text := processField(node, true, "note")
				text = normalizeNewlines(text)
				text = regexp.MustCompile(`\n{2,}`).ReplaceAllString(text, "</p><p>")
				text = regexp.MustCompile(`\n+`).ReplaceAllString(text, "<br/>")
				notes = append(notes, map[string]any{"note": "<p>" + text + "</p>"})
			case field == "keywords":
				for _, sub := range node.elements() {
					tag := strings.TrimSpace(sub.text())
					if tag != "" {
						tags = append(tags, tag)
					}
				}
			case field == "urls":
				for _, sub := range node.elements() {
					attachmentType := ""
					switch sub.name {
					case "text-urls", "related-urls":
						attachmentType = "text/html"
					case "web-urls":
						attachmentType = "url"
					case "pdf-urls":
						attachmentType = "application/pdf"
					}
					for _, url := range sub.elements() {
						rawPath := strings.TrimSpace(url.text())
						if rawPath == "" {
							continue
						}
						if attachmentType == "url" {
							item["url"] = strings.TrimSpace(sub.text())
							continue
						}
						attachments = append(attachments, map[string]any{
							"title":    attachmentTitle(rawPath),
							"path":     endnoteRelativePath(rawPath, dataDir),
							"mimeType": attachmentType,
						})
					}
				}
			case customRe.MatchString(field) &&
				(itemType == "book" || itemType == "bookSection" || itemType == "journalArticle"):
				if match := pmcIDRe.FindString(node.text()); match != "" {
					extra += "PMCID: " + match + "\n"
				}
			case field == "label":
				extra += "Citation Key: " + node.text() + "\n"
			case field == "database" || field == "source-app" || field == "rec-number" ||
				field == "ref-type" || field == "foreign-keys":
			default:
				notecache = append(notecache, node.name+": "+processField(node, false, ""))
			}
		}
		if len(notecache) > 0 {
			notes = append(notes, map[string]any{
				"note": "The following values have no corresponding Zotero field:<br/>" + strings.Join(notecache, "<br/>"),
				"tags": []any{"_EndnoteXML import"},
			})
		}
		item["creators"] = creators
		item["tags"] = tags
		if creators == nil {
			item["creators"] = []any{}
		}
		if tags == nil {
			item["tags"] = []any{}
		}
		if len(notes) > 0 {
			item["notes"] = notes
		}
		if len(attachments) > 0 {
			item["attachments"] = attachments
		}
		if extra != "" {
			item["extra"] = strings.TrimSpace(extra)
		}
		for key, value := range item {
			if key == "itemType" || key == "creators" || key == "tags" || key == "notes" || key == "attachments" {
				continue
			}
			if text, ok := value.(string); ok {
				item[key] = strings.TrimSpace(text)
			}
		}
		its, atts := native.APIJSONWithAttachments(item)
		out.Items = append(out.Items, its...)
		out.Attachments = append(out.Attachments, atts...)
	}
	if out.Items == nil {
		out.Items = []translate.Item{}
	}
	return out, nil
}
