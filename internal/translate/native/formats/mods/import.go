package mods

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate/native"
)

var (
	nonLettersRe   = regexp.MustCompile(`[^a-zA-Z]+`)
	leadingPunctRe = regexp.MustCompile(`^['"¡¿“‘„«\s]+`)
)

var fromMarcGenre = map[string]string{
	"art reproduction":          "artwork",
	"article":                   "journalArticle",
	"autobiography":             "book",
	"bibliography":              "book",
	"biography":                 "book",
	"book":                      "book",
	"chart":                     "artwork",
	"comic or graphic novel":    "book",
	"comic":                     "book",
	"graphic novel":             "book",
	"comic strip":               "artwork",
	"conference publication":    "conferencePaper",
	"dictionary":                "dictionaryEntry",
	"diorama":                   "artwork",
	"drama":                     "book",
	"encyclopedia":              "encyclopediaArticle",
	"festschrift":               "book",
	"fiction":                   "book",
	"filmstrip":                 "videoRecording",
	"folktale":                  "book",
	"graphic":                   "artwork",
	"globe":                     "map",
	"handbook":                  "book",
	"history":                   "book",
	"hymnal":                    "book",
	"humor,satire":              "book",
	"humor":                     "book",
	"satire":                    "book",
	"journal":                   "journalArticle",
	"kit":                       "artwork",
	"law report or digest":      "journalArticle",
	"law report":                "journalArticle",
	"digest":                    "journalArticle",
	"law digest":                "journalArticle",
	"legal article":             "journalArticle",
	"legal case and case notes": "case",
	"legal case":                "case",
	"case notes":                "case",
	"legislation":               "statute",
	"loose-leaf":                "manuscript",
	"map":                       "map",
	"memoir":                    "book",
	"microscope slide":          "artwork",
	"model":                     "artwork",
	"novel":                     "book",
	"online system or service":  "webpage",
	"online system":             "webpage",
	"service":                   "webpage",
	"online service":            "webpage",
	"patent":                    "patent",
	"periodical":                "journalArticle",
	"picture":                   "artwork",
	"realia":                    "artwork",
	"script":                    "book",
	"slide":                     "artwork",
	"sound":                     "audioRecording",
	"speech":                    "audioRecording",
	"standard or specification": "report",
	"standard":                  "report",
	"technical report":          "report",
	"newspaper":                 "newspaperArticle",
	"theses":                    "thesis",
	"thesis":                    "thesis",
	"transparency":              "artwork",
	"videorecording":            "videoRecording",
	"letter":                    "letter",
	"motion picture":            "film",
	"art original":              "artwork",
	"web site":                  "webpage",
	"yearbook":                  "book",
}

var dctGenres = map[string]string{
	"image":               "artwork",
	"interactiveresource": "webpage",
	"movingimage":         "videoRecording",
	"software":            "computerProgram",
	"sound":               "audioRecording",
	"stillimage":          "artwork",
}

var fromTypeOfResource = map[string]string{
	"cartographic":               "map",
	"sound recording-musical":    "audioRecording",
	"sound recording-nonmusical": "audioRecording",
	"sound recording":            "audioRecording",
	"still image":                "artwork",
	"moving image":               "videoRecording",
	"software, multimedia":       "computerProgram",
}

var marcRelators = map[string]string{
	"aut": "author",
	"edt": "editor",
	"ctb": "contributor",
	"pbd": "seriesEditor",
	"trl": "translator",
	"cmp": "composer",
	"lyr": "wordsBy",
	"prf": "performer",
	"cre": "author",
	"rcp": "recipient",
}

var modsTypeRegexes = []struct {
	itemType string
	re       *regexp.Regexp
}{
	{"blogPost", regexp.MustCompile(`(?i)\bblog`)},
	{"journalArticle", regexp.MustCompile(`(?i)journal\s*article`)},
	{"magazineArticle", regexp.MustCompile(`(?i)magazine\s*article`)},
	{"newspaperArticle", regexp.MustCompile(`(?i)newspaper\*article`)},
}

var modsInternetMediaTypes = map[string]string{
	"text/html": "webpage",
}

func itemTypeExists(name string) bool {
	return native.Schema().Type(name) != nil
}

func trimInternal(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func xpathText(d *doc, nodes []*xnode, path string, delimiter string) (string, bool) {
	found := d.xpath(nodes, path)
	if len(found) == 0 {
		return "", false
	}
	parts := make([]string, 0, len(found))
	for _, n := range found {
		parts = append(parts, n.text())
	}
	return strings.Join(parts, delimiter), true
}

func xpathOne(d *doc, nodes []*xnode, path string) string {
	value, _ := xpathText(d, nodes, path, ", ")
	return value
}

func getFirstResult(d *doc, nodes []*xnode, paths []string) (string, bool) {
	for _, path := range paths {
		found := d.xpath(nodes, path)
		if len(found) > 0 {
			return found[0].text(), true
		}
	}
	return "", false
}

func processTitleInfo(d *doc, titleInfo *xnode) string {
	title := strings.TrimSpace(xpathOne(d, []*xnode{titleInfo}, "m:title[1]"))
	subtitle := xpathOne(d, []*xnode{titleInfo}, "m:subTitle[1]")
	if subtitle != "" {
		title = regexp.MustCompile(`:$`).ReplaceAllString(title, "") + ": " + strings.TrimSpace(subtitle)
	}
	nonSort := xpathOne(d, []*xnode{titleInfo}, "m:nonSort[1]")
	if nonSort != "" {
		title = strings.TrimSpace(nonSort) + " " + title
	}
	partNumber := xpathOne(d, []*xnode{titleInfo}, "m:partNumber[1]")
	partName := xpathOne(d, []*xnode{titleInfo}, "m:partName[1]")
	switch {
	case partNumber != "" && partName != "":
		title = regexp.MustCompile(`\.$`).ReplaceAllString(title, "") + ". " + strings.TrimSpace(partNumber) + ": " + strings.TrimSpace(partName)
	case partNumber != "":
		title = regexp.MustCompile(`\.$`).ReplaceAllString(title, "") + ". " + strings.TrimSpace(partNumber)
	case partName != "":
		title = regexp.MustCompile(`\.$`).ReplaceAllString(title, "") + ". " + strings.TrimSpace(partName)
	}
	return title
}

func processTitle(d *doc, context *xnode) string {
	titleElements := d.xpath([]*xnode{context}, "m:titleInfo[not(@type)][m:title][1]")
	if len(titleElements) > 0 {
		return processTitleInfo(d, titleElements[0])
	}
	if title := xpathOne(d, []*xnode{context}, "m:titleInfo[not(@type)][1]"); title != "" {
		return title
	}
	return xpathOne(d, []*xnode{context}, "m:titleInfo[1]")
}

func processGenre(d *doc, context *xnode) string {
	genres := d.xpath([]*xnode{context}, `m:genre[@authority="local"]`)
	for _, genre := range genres {
		if itemTypeExists(genre.text()) {
			return genre.text()
		}
	}
	genres = d.xpath([]*xnode{context}, `m:genre[@authority="marcgt"] | m:genre[@authority="marc"]`)
	for _, genre := range genres {
		if mapped, ok := fromMarcGenre[genre.text()]; ok {
			return mapped
		}
	}
	genres = d.xpath([]*xnode{context}, `m:genre[@authority="dct"]`)
	for _, genre := range genres {
		if mapped, ok := dctGenres[strings.Join(strings.Fields(genre.text()), "")]; ok {
			return mapped
		}
	}
	genres = d.xpath([]*xnode{context}, `m:genre`)
	for _, genre := range genres {
		if itemTypeExists(genre.text()) {
			return genre.text()
		}
		if mapped, ok := fromMarcGenre[genre.text()]; ok {
			return mapped
		}
		compact := strings.Join(strings.Fields(genre.text()), "")
		if mapped, ok := dctGenres[compact]; ok {
			return mapped
		}
		for _, entry := range modsTypeRegexes {
			if entry.re.MatchString(genre.text()) {
				return entry.itemType
			}
		}
	}
	return ""
}

func processItemType(d *doc, context *xnode) string {
	if itemType := processGenre(d, context); itemType != "" {
		return itemType
	}
	for _, typeOfResource := range d.xpath([]*xnode{context}, "m:typeOfResource") {
		value := strings.TrimSpace(typeOfResource.text())
		if mapped, ok := fromTypeOfResource[value]; ok {
			return mapped
		}
		for _, entry := range modsTypeRegexes {
			if entry.re.MatchString(value) {
				return entry.itemType
			}
		}
	}
	hosts := d.xpath([]*xnode{context}, `m:relatedItem[@type="host"]`)
	for _, host := range hosts {
		if itemType := processGenre(d, host); itemType != "" {
			return itemType
		}
	}
	periodical := len(d.xpath([]*xnode{context},
		`m:relatedItem[@type="host"]/m:originInfo/m:issuance[text()="continuing" or text()="serial"]`))
	for _, mediaType := range d.xpath([]*xnode{context}, "m:physicalDescription/m:internetMediaType") {
		if mapped, ok := modsInternetMediaTypes[strings.TrimSpace(mediaType.text())]; ok {
			return mapped
		}
	}
	isLetter := len(d.xpath([]*xnode{context},
		`m:name/m:role/m:roleTerm[@type="code"][contains(@authority, "marc") or contains(@authority, "MARC")][text()="rcp"]`)) > 0
	if isLetter {
		return "letter"
	}
	if len(d.xpath([]*xnode{context}, "//m:billNumber")) > 0 {
		return "bill"
	}
	if len(d.xpath([]*xnode{context}, "//m:congCommittee")) > 0 {
		return "hearing"
	}
	if len(hosts) > 0 {
		if periodical > 0 {
			return "journalArticle"
		}
		return "bookSection"
	}
	return "document"
}

func processCreator(d *doc, name *xnode, itemType, defaultCreatorType string) map[string]any {
	creator := map[string]any{}
	firstName := xpathOne(d, []*xnode{name}, `m:namePart[@type="given"]`)
	lastName := xpathOne(d, []*xnode{name}, `m:namePart[@type="family"]`)
	if firstName != "" {
		creator["firstName"] = firstName
	}
	if lastName != "" {
		creator["lastName"] = lastName
	}

	if lastName == "" {
		nameType, _ := name.attr("type")
		isPersonalName := nameType == "personal"
		delimiter := ": "
		if isPersonalName {
			delimiter = " "
		}
		backupName, _ := xpathText(d, []*xnode{name}, `m:namePart[not(@type="date")][not(@type="termsOfAddress")]`, delimiter)
		if backupName == "" {
			return nil
		}
		if isPersonalName {
			cleaned := regexp.MustCompile(`[[(][^A-Za-z]*[\])]`).ReplaceAllString(backupName, "")
			author := cleanAuthor(cleaned, "author", strings.Contains(cleaned, ","))
			delete(author, "creatorType")
			creator = author
		} else {
			creator["lastName"] = trimInternal(backupName)
			creator["fieldMode"] = 1
		}
	}

	if lastName, _ := creator["lastName"].(string); lastName == "" {
		return nil
	}

	validCreators := native.Schema().CreatorTypes(itemType)
	hasCreator := func(name string) bool {
		for _, c := range validCreators {
			if c == name {
				return true
			}
		}
		return false
	}

	for _, role := range d.xpath([]*xnode{name}, `m:role/m:roleTerm[@type="text" or not(@type)]`) {
		roleStr := strings.ToLower(role.text())
		if hasCreator(roleStr) {
			creator["creatorType"] = roleStr
		}
	}

	if nameType, _ := name.attr("type"); itemType == "bill" && nameType == "corporate" {
		creator["creatorType"] = "contributor"
	}

	onlyPublisher := false
	onlyPublisherSet := false
	if _, ok := creator["creatorType"]; !ok {
		for _, role := range d.xpath([]*xnode{name}, `m:role/m:roleTerm[@type="code"][contains(@authority, "marc") or contains(@authority, "MARC")]`) {
			roleStr := strings.ToLower(role.text())
			if roleStr == "pbl" || roleStr == "dst" {
				if !onlyPublisherSet {
					onlyPublisher = true
					onlyPublisherSet = true
				}
			} else {
				onlyPublisher = false
				onlyPublisherSet = true
			}
			if marcType, ok := marcRelators[roleStr]; ok && hasCreator(marcType) {
				creator["creatorType"] = marcType
			}
		}
		if _, ok := creator["creatorType"]; !ok && defaultCreatorType != "" {
			creator["creatorType"] = defaultCreatorType
		}
	}
	if onlyPublisher {
		return nil
	}
	return creator
}

func processCreators(d *doc, context []*xnode, item map[string]any, defaultCreatorType string) {
	itemType, _ := item["itemType"].(string)
	creators, _ := item["creators"].([]any)
	for _, name := range d.xpath(context, "m:name") {
		creator := processCreator(d, name, itemType, defaultCreatorType)
		if creator != nil {
			creators = append(creators, creator)
		}
	}
	item["creators"] = creators
}

var (
	extentPagesRe    = regexp.MustCompile(`(?i)\bp(?:ages?)?\.?\s+([a-z]?\d+(?:\s*-\s*[a-z]?\d+))`)
	extentVolumeRe   = regexp.MustCompile(`(?i)\bv(?:ol(?:ume)?)?\.?\s+(\d+)`)
	extentIssueRe    = regexp.MustCompile(`(?i)\b(?:no?|iss(?:ue)?)\.?\s+(\d+)`)
	extentNumPagesRe = regexp.MustCompile(`(?i)(\d+)\s*p(?:ages?)?\b`)
	extentVolumesRe  = regexp.MustCompile(`(?i)(\d+)\s+(?:v(?:olumes?)?|scores?|sound|video)\b`)
	extentClockRe    = regexp.MustCompile(`\b(\d{2,3})(\d{2})(\d{2})\b`)
	extentTimeRe     = regexp.MustCompile(`\b(\d{0,3}:\d{1,2}:\d{2})\b`)
	extentDimRe      = regexp.MustCompile(`(?i)(?:(?:(?:\d+\s+)?\d+\/)?\d+\s*x\s*)?(?:(?:\d+\s+)?\d+\/)?\d+\s*(?:cm|mm|m|in|ft)\.`)
)

func validField(itemType, field string) bool {
	return native.Schema().ValidField(itemType, field)
}

func processExtent(d *doc, extent string, item map[string]any) {
	itemType, _ := item["itemType"].(string)
	start := extent
	if i := strings.IndexAny(start, ":;"); i >= 0 {
		start = start[:i]
	}
	dimensions := ""
	if i := strings.Index(extent, ";"); i >= 0 {
		dimensions = extent[i+1:]
	}

	if start != "" {
		if strings.Contains(start, "+") {
			start = start[:strings.Index(start, "+")]
		}
		if pagesField := getStr(item, "pages"); pagesField == "" && validField(itemType, "pages") {
			if m := extentPagesRe.FindStringSubmatch(start); m != nil {
				item["pages"] = regexp.MustCompile(`\s+`).ReplaceAllString(m[1], "")
			}
		}
		if getStr(item, "volume") == "" && validField(itemType, "volume") {
			if m := extentVolumeRe.FindStringSubmatch(start); m != nil {
				item["volume"] = m[1]
			}
		}
		if getStr(item, "issue") == "" && validField(itemType, "issue") {
			if m := extentIssueRe.FindStringSubmatch(start); m != nil {
				item["issue"] = m[1]
			}
		}
		if getStr(item, "numPages") == "" && validField(itemType, "numPages") {
			if m := extentNumPagesRe.FindStringSubmatch(start); m != nil {
				item["numPages"] = m[1]
			}
		}
		if getStr(item, "numberOfVolumes") == "" && validField(itemType, "numberOfVolumes") {
			if m := extentVolumesRe.FindStringSubmatch(start); m != nil {
				item["numberOfVolumes"] = m[1]
			}
		}
		if getStr(item, "runningTime") == "" && validField(itemType, "runningTime") {
			if m := extentClockRe.FindStringSubmatch(start); m != nil {
				item["runningTime"] = m[1] + ":" + m[2] + ":" + m[3]
			} else if m := extentTimeRe.FindStringSubmatch(start); m != nil {
				item["runningTime"] = m[1]
			}
		}
	}

	if getStr(item, "artworkSize") == "" && dimensions != "" && validField(itemType, "artworkSize") {
		dimensions = strings.TrimSpace(dimensions)
		if strings.Contains(dimensions, "+") {
			dimensions = dimensions[:strings.Index(dimensions, "+")]
		}
		if m := extentDimRe.FindString(dimensions); m != "" {
			item["artworkSize"] = m
		}
	}
}

func getStr(item map[string]any, field string) string {
	v, _ := item[field].(string)
	return v
}

func processIdentifiers(d *doc, context []*xnode, item map[string]any) {
	var isbns []string
	for _, node := range d.xpath(context, `.//m:identifier[@type="isbn"]`) {
		text := regexp.MustCompile(`\s*-\s*`).ReplaceAllString(node.text(), "")
		if m := regexp.MustCompile(`(?i)(?:[\dX]{10}|\d{13})`).FindString(text); m != "" {
			isbns = append(isbns, m)
		}
	}
	if len(isbns) > 0 {
		item["ISBN"] = strings.Join(isbns, ", ")
	}
	var issns []string
	for _, node := range d.xpath(context, `.//m:identifier[@type="issn"]`) {
		if m := regexp.MustCompile(`(?i)\b\d{4}\s*-?\s*\d{4}\b`).FindString(node.text()); m != "" {
			issns = append(issns, m)
		}
	}
	if len(issns) > 0 {
		item["ISSN"] = strings.Join(issns, ", ")
	}
	if doi := xpathOne(d, context, `m:identifier[@type="doi"]`); doi != "" {
		item["DOI"] = doi
	}
}

var capitalizeSkipWords = []string{"but", "or", "yet", "so", "for", "and", "nor", "a", "an",
	"the", "at", "by", "from", "in", "into", "of", "on", "to", "with", "up",
	"down", "as"}

func isTitleDelimiter(r rune) bool {
	switch r {
	case ' ', '/', '\u002D', '\u00AD', '\u2212', '\u2E3A', '\u2E3B':
		return true
	}
	return r >= '\u2010' && r <= '\u2015'
}

func splitTitleWords(s string) []string {
	var out []string
	var cur strings.Builder
	for _, r := range s {
		if isTitleDelimiter(r) {
			out = append(out, cur.String())
			cur.Reset()
			out = append(out, string(r))
			continue
		}
		cur.WriteRune(r)
	}
	out = append(out, cur.String())
	return out
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func capitalizeTitle(value string) string {
	value = trimInternal(value)
	value = strings.ReplaceAll(value, " : ", ": ")
	if value == "" {
		return ""
	}
	words := splitTitleWords(value)
	isUpperCase := strings.ToUpper(value) == value
	last := len(words) - 1
	previous := -1
	for i := 0; i <= last; i++ {
		if len(words[i]) != 0 && !(len(words[i]) == 1 && isTitleDelimiter(rune(words[i][0]))) {
			lower := strings.ToLower(words[i])
			if isUpperCase || words[i] == lower {
				skipWord := nonLettersRe.ReplaceAllString(lower, "")
				afterColon := previous != -1 && strings.ContainsAny(words[previous][len(words[previous])-1:], ":?!")
				if containsString(capitalizeSkipWords, skipWord) && i != 0 && i != last && !afterColon {
					words[i] = lower
				} else {
					prefix := len(leadingPunctRe.FindString(words[i])) + 1
					if prefix > len(words[i]) {
						prefix = len(words[i])
					}
					words[i] = strings.ToUpper(words[i][:prefix]) + strings.ToLower(words[i][prefix:])
				}
			}
			previous = i
		}
	}
	return strings.Join(words, "")
}

func Parse(text string) ([]map[string]any, error) {
	root, err := parseXML(text)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, nil
	}
	d := &doc{root: root}
	var items []map[string]any
	for _, modsEl := range d.xpath(nil, "/m:mods | /m:modsCollection/m:mods") {
		items = append(items, parseMods(d, modsEl))
	}
	return items, nil
}

func parseMods(d *doc, modsEl *xnode) map[string]any {
	{
		item := map[string]any{}
		item["title"] = processTitle(d, modsEl)

		if abbreviated := d.xpath([]*xnode{modsEl}, `m:titleInfo[@type="abbreviated"]`); len(abbreviated) > 0 {
			item["shortTitle"] = processTitleInfo(d, abbreviated[0])
		}

		itemType := processItemType(d, modsEl)
		item["itemType"] = itemType

		creatorsForType := native.Schema().CreatorTypes(itemType)
		defaultCreatorType := ""
		if len(creatorsForType) > 0 {
			defaultCreatorType = creatorsForType[0]
		}
		item["creators"] = []any{}
		processCreators(d, []*xnode{modsEl}, item, defaultCreatorType)

		item["accessionNumber"] = xpathOne(d, []*xnode{modsEl}, "m:recordInfo/m:recordIdentifier")
		item["rights"] = xpathOne(d, []*xnode{modsEl}, "m:accessCondition")

		if itemType == "hearing" || itemType == "bill" {
			item["committee"] = xpathOne(d, []*xnode{modsEl}, `m:extension/m:congCommittee/m:name[@type="authority-standard"]`)
			chamber := xpathOne(d, []*xnode{modsEl}, "m:extension/m:chamber|m:extension/m:originChamber")
			if chamber != "" {
				item["legislativeBody"] = capitalizeTitle(chamber)
			}
			item["session"] = xpathOne(d, []*xnode{modsEl}, "m:extension/m:congress")
			item["documentNumber"] = xpathOne(d, []*xnode{modsEl}, "m:extension/m:number")

			if itemType == "bill" {
				item["creators"] = []any{}
				if shortTitle := xpathOne(d, []*xnode{modsEl}, "m:extension/m:chamber|m:extension/m:shortTitle[1]"); shortTitle != "" {
					item["shortTitle"] = shortTitle
					item["abstractNote"] = item["title"]
					item["title"] = shortTitle
				}
				billNumber := xpathOne(d, []*xnode{modsEl}, "m:extension/m:chamber|m:extension/m:billNumber")
				billType := xpathOne(d, []*xnode{modsEl}, "m:extension/m:chamber|m:extension/m:docClass")
				billTypeMap := map[string]string{
					"hr":      "H.R.",
					"s":       "S.",
					"hjres":   "H.R.J. Res.",
					"sjres":   "S.J. Res.",
					"hconres": "H.R. Con. R.",
					"sconres": "S. Con. R.",
					"hres":    "H.R. Res.",
					"sres":    "S. Res.",
				}
				if mapped, ok := billTypeMap[billType]; ok {
					item["billNumber"] = mapped + " " + billNumber
				} else {
					item["billNumber"] = billNumber
				}
				if usc := d.xpath([]*xnode{modsEl}, "m:extension/m:USCode"); len(usc) > 0 {
					item["code"] = "U.S.C."
					if title, ok := usc[0].attr("title"); ok {
						item["codeVolume"] = title
					}
					var sections []string
					for _, section := range usc[0].descendants() {
						if section.name == "section" {
							if number, ok := section.attr("number"); ok {
								sections = append(sections, number)
							}
						}
					}
					item["codePages"] = strings.Join(sections, ", ")
				}
				delete(item, "accessionNumber")
			}
		}

		var part []*xnode
		var originInfo []*xnode
		hostNodes := d.xpath([]*xnode{modsEl}, `m:relatedItem[@type="host"]`)
		for _, host := range hostNodes {
			if getStr(item, "publicationTitle") == "" {
				item["publicationTitle"] = processTitle(d, host)
			}
			if getStr(item, "journalAbbreviation") == "" {
				if titleInfo := d.xpath([]*xnode{host}, `m:titleInfo[@type="abbreviated"]`); len(titleInfo) > 0 {
					item["journalAbbreviation"] = processTitleInfo(d, titleInfo[0])
				}
			}
			processCreators(d, []*xnode{host}, item, "contributor")
			processIdentifiers(d, []*xnode{host}, item)
			part = append(part, d.xpath([]*xnode{host}, "m:part")...)
			originInfo = append(originInfo, d.xpath([]*xnode{host}, "m:originInfo")...)
		}

		if getStr(item, "publicationTitle") == "" {
			item["publicationTitle"] = item["journalAbbreviation"]
		}

		for _, seriesNode := range d.xpath([]*xnode{modsEl}, `.//m:relatedItem[@type="series"]`) {
			series := xpathOne(d, []*xnode{seriesNode}, "m:titleInfo/m:title")
			if validField(itemType, "series") {
				item["series"] = series
			} else if validField(itemType, "seriesTitle") {
				item["seriesTitle"] = series
			}
			if getStr(item, "seriesText") == "" {
				if text := xpathOne(d, []*xnode{seriesNode}, "m:titleInfo/m:subTitle"); text != "" {
					item["seriesText"] = text
				}
			}
			if getStr(item, "seriesNumber") == "" {
				if number, ok := getFirstResult(d, []*xnode{seriesNode},
					[]string{`m:part/m:detail[@type="volume"]/m:number`, "m:titleInfo/m:partNumber"}); ok {
					item["seriesNumber"] = number
				}
			}
			processCreators(d, []*xnode{seriesNode}, item, "seriesEditor")
		}

		part = append(part, d.xpath([]*xnode{modsEl}, "m:part")...)
		originInfo = append(originInfo, d.xpath([]*xnode{modsEl}, "m:originInfo")...)

		if len(part) > 0 {
			for _, detail := range []string{"volume", "issue", "section"} {
				if value, ok := getFirstResult(d, part,
					[]string{`m:detail[@type="` + detail + `"]/m:number`, `m:detail[@type="` + detail + `"]`}); ok {
					item[detail] = value
				}
			}
			for _, extent := range d.xpath(part, "m:extent") {
				unit, _ := extent.attr("unit")
				if unit == "pages" || unit == "page" {
					if getStr(item, "pages") != "" {
						continue
					}
					pagesStart := xpathOne(d, []*xnode{extent}, "m:start[1]")
					pagesEnd := xpathOne(d, []*xnode{extent}, "m:end[1]")
					if pagesStart != "" || pagesEnd != "" {
						switch {
						case pagesStart == pagesEnd:
							item["pages"] = pagesStart
						case pagesStart != "" && pagesEnd != "":
							item["pages"] = pagesStart + "-" + pagesEnd
						default:
							item["pages"] = pagesStart + pagesEnd
						}
					}
				} else {
					processExtent(d, extent.text(), item)
				}
			}
			if value, ok := getFirstResult(d, part, []string{
				`m:date[not(@point="end")][@encoding]`,
				`m:date[not(@point="end")]`,
				"m:date",
			}); ok {
				item["date"] = value
			}
		}

		for _, extent := range d.xpath([]*xnode{modsEl}, "m:physicalDescription/m:extent") {
			processExtent(d, extent.text(), item)
		}

		processIdentifiers(d, []*xnode{modsEl}, item)

		if len(originInfo) > 0 {
			if editions := d.xpath(originInfo, "m:edition"); len(editions) > 0 {
				item["edition"] = editions[0].text()
			}
			if places := d.xpath(originInfo, `m:place/m:placeTerm[@type="text"]`); len(places) > 0 {
				item["place"] = places[0].text()
			}
			if publishers := d.xpath(originInfo, "m:publisher"); len(publishers) > 0 {
				item["publisher"] = publishers[0].text()
				if itemType == "webpage" && getStr(item, "publicationTitle") == "" {
					item["publicationTitle"] = item["publisher"]
				}
			}
			if value, ok := getFirstResult(d, originInfo, []string{
				`m:copyrightDate[@encoding]`,
				"m:copyrightDate",
				`m:dateIssued[not(@point="end")][@encoding]`,
				`m:dateIssued[not(@point="end")]`,
				"m:dateIssued",
				`m:dateCreated[@encoding]`,
				"m:dateCreated",
			}); ok {
				item["date"] = value
			}
			if value, ok := getFirstResult(d, originInfo, []string{`m:dateModified[@encoding]`, "m:dateModified"}); ok {
				item["lastModified"] = value
			}
			if value, ok := getFirstResult(d, originInfo, []string{`m:dateCaptured[@encoding]`, "m:dateCaptured[not(@encoding)]"}); ok {
				item["accessDate"] = value
			}
		}

		item["callNumber"] = xpathOne(d, []*xnode{modsEl}, "m:classification")
		archiveLocation, _ := xpathText(d, []*xnode{modsEl}, `.//m:location/m:physicalLocation`, "; ")
		item["archiveLocation"] = archiveLocation

		var attachments []any
		for _, urlNode := range d.xpath([]*xnode{modsEl}, "m:location/m:url") {
			access, _ := urlNode.attr("access")
			usage, _ := urlNode.attr("usage")
			if access == "raw object" {
				title := "Attachment"
				if label, ok := urlNode.attr("displayLabel"); ok {
					title = label
				}
				attachment := map[string]any{"title": title, "url": urlNode.text()}
				url := urlNode.text()
				switch {
				case strings.HasSuffix(url, ".pdf"):
					attachment["mimeType"] = "application/pdf"
				case regexp.MustCompile(`(?i)\.html?$`).MatchString(url):
					attachment["mimeType"] = "text/html"
				case regexp.MustCompile(`(?i)\.jpe?g$`).MatchString(url):
					attachment["mimeType"] = "image/jpeg"
				case regexp.MustCompile(`(?i)\.png$`).MatchString(url):
					attachment["mimeType"] = "image/png"
				}
				attachments = append(attachments, attachment)
			}
			if (getStr(item, "url") == "" || usage == "primary" || usage == "primary display") && access != "preview" {
				item["url"] = urlNode.text()
			}
			if getStr(item, "accessDate") == "" {
				if date, ok := urlNode.attr("dateLastAccessed"); ok {
					item["accessDate"] = date
				}
			}
		}
		if len(attachments) > 0 {
			item["attachments"] = attachments
		}

		abstract, _ := xpathText(d, []*xnode{modsEl}, "m:abstract", "\n\n")
		item["abstractNote"] = abstract

		var notes []any
		for _, note := range d.xpath([]*xnode{modsEl}, "m:note") {
			prefix := ""
			if noteType, ok := note.attr("type"); ok {
				prefix = noteType + ": "
			}
			notes = append(notes, map[string]any{"note": prefix + note.text()})
		}
		for _, toc := range d.xpath([]*xnode{modsEl}, "m:tableOfContents") {
			notes = append(notes, map[string]any{"note": "Table of Contents: " + toc.text()})
		}
		if len(notes) > 0 {
			item["notes"] = notes
		}

		var tags []any
		for _, topic := range d.xpath([]*xnode{modsEl}, "m:subject/m:topic") {
			tags = append(tags, trimInternal(topic.text()))
		}
		if tags == nil {
			tags = []any{}
		}
		item["tags"] = tags

		if validField(itemType, "scale") {
			if scale := xpathOne(d, []*xnode{modsEl}, "m:subject/m:cartographics/m:scale"); scale != "" {
				if m := regexp.MustCompile(`1\s*:\s*\d+(?:,\d+)`).FindString(scale); m != "" {
					item["scale"] = m
				}
			}
		}

		var languageNames []string
		var languageCodes []string
		for _, languageNode := range d.xpath([]*xnode{modsEl}, "m:language") {
			terms := d.xpath([]*xnode{languageNode}, "m:languageTerm")
			if len(terms) == 0 && len(languageNode.childs) == 1 && languageNode.childs[0].el == nil {
				languageCodes = append(languageCodes, languageNode.childs[0].text)
				continue
			}
			for _, term := range terms {
				termType, _ := term.attr("type")
				_, hasAuthority := term.attr("authority")
				if termType == "text" {
					languageNames = append(languageNames, term.text())
				} else if termType == "code" || hasAuthority {
					languageCodes = append(languageCodes, term.text())
				}
			}
		}
		languages := languageCodes
		if len(languages) == 0 {
			languages = languageNames
		}
		item["language"] = strings.Join(languages, "; ")

		for key, value := range item {
			if key == "itemType" || key == "attachments" {
				continue
			}
			if s, ok := value.(string); ok {
				s = strings.TrimSpace(s)
				if s == "" {
					delete(item, key)
					continue
				}
				item[key] = s
			}
		}
		if creators, ok := item["creators"].([]any); ok {
			for _, raw := range creators {
				creator, _ := raw.(map[string]any)
				for _, key := range []string{"firstName", "lastName", "name"} {
					if s, ok := creator[key].(string); ok {
						creator[key] = strings.TrimSpace(s)
					}
				}
			}
		}
		return item
	}
}

func importData(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	items, err := Parse(in.Text)
	if err != nil {
		return nil, err
	}
	out := &native.ImportOutput{}
	if len(items) > 0 {
		out.Items, out.Attachments = native.APIJSONAllWithAttachments(items)
	}
	return out, nil
}
