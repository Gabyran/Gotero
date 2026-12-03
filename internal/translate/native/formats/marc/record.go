package marc

import (
	"strconv"
	"strings"
)

const (
	fieldTerminator  = "\x1E"
	recordTerminator = "\x1D"
	subfieldDelim    = "\x1F"
)

type field struct {
	indicators string
	value      string
}

type record struct {
	leader             string
	indicatorLength    int
	subfieldCodeLength int
	fields             map[int][]field
}

func newRecord() *record {
	return &record{
		indicatorLength:    2,
		subfieldCodeLength: 2,
		fields:             map[int][]field{},
	}
}

func atoi(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

func (r *record) importBinary(text string) {
	directory := text
	if i := strings.Index(text, fieldTerminator); i >= 0 {
		directory = text[:i]
	}
	if len(directory) > 24 {
		r.leader = directory[:24]
		directory = directory[24:]
	} else {
		r.leader = directory
		directory = ""
	}
	if len(r.leader) >= 12 {
		if n := atoi(r.leader[10:11]); n > 0 {
			r.indicatorLength = n
		}
		if n := atoi(r.leader[11:12]); n > 0 {
			r.subfieldCodeLength = n
		}
	}
	baseAddress := 0
	if len(r.leader) >= 17 {
		baseAddress = atoi(r.leader[12:17])
	}
	content := ""
	if baseAddress > 0 && baseAddress < len(text) {
		content = text[baseAddress:]
	} else if baseAddress == 0 {
		content = text
	}
	for i := 0; i+12 <= len(directory); i += 12 {
		tag := atoi(directory[i : i+3])
		length := atoi(directory[i+3 : i+7])
		position := atoi(directory[i+7 : i+12])
		if position < 0 || position > len(content) || length <= 0 {
			continue
		}
		end := position + length
		if end > len(content) {
			end = len(content)
		}
		chunk := content[position:end]
		indicatorEnd := r.indicatorLength
		if indicatorEnd > len(chunk) {
			indicatorEnd = len(chunk)
		}
		indicators := chunk[:indicatorEnd]
		value := ""
		if len(chunk) > r.indicatorLength {
			value = chunk[r.indicatorLength:]
			if value != "" {
				value = value[:len(value)-1]
			}
			value = strings.ReplaceAll(value, "\x00", "")
		}
		r.fields[tag] = append(r.fields[tag], field{indicators: indicators, value: value})
	}
}

func (r *record) addField(tag string, indicator, value string) {
	fieldNo := atoi(tag)
	if len(indicator) > r.indicatorLength {
		indicator = indicator[:r.indicatorLength]
	} else if len(indicator) != r.indicatorLength {
		indicator = lpad(indicator, " ", r.indicatorLength)
	}
	r.fields[fieldNo] = append(r.fields[fieldNo], field{indicators: indicator, value: value})
}

func lpad(s, pad string, length int) string {
	for len(s) < length {
		s = pad + s
	}
	return s
}

func (r *record) getField(tag int) []field {
	return r.fields[tag]
}

func (r *record) extractSubfields(value string) map[string]string {
	out := map[string]string{}
	parts := strings.Split(value, subfieldDelim)
	if len(parts) == 1 {
		out["?"] = value
		return out
	}
	codeLen := r.subfieldCodeLength - 1
	if codeLen < 1 {
		codeLen = 1
	}
	for _, part := range parts {
		if part == "" {
			continue
		}
		if len(part) < codeLen {
			continue
		}
		code := part[:codeLen]
		text := part[codeLen:]
		if existing, ok := out[code]; ok {
			out[code] = existing + " " + text
		} else {
			out[code] = text
		}
	}
	return out
}

func (r *record) getFieldSubfields(tag int) []map[string]string {
	fields := r.getField(tag)
	out := make([]map[string]string, 0, len(fields))
	for _, f := range fields {
		out = append(out, r.extractSubfields(f.value))
	}
	return out
}

func subfieldValue(f map[string]string, code string) string {
	return f[code]
}

func (r *record) combine(f map[string]string, part string) string {
	value := ""
	for i := 0; i < len(part); i++ {
		v := f[part[i:i+1]]
		if v == "" {
			continue
		}
		if value == "" {
			value = v
		} else {
			value += " " + v
		}
	}
	return value
}

func (r *record) associate(item map[string]any, fieldNo int, part, name string, transform func(string) string) {
	for _, f := range r.getFieldSubfields(fieldNo) {
		value := r.combine(f, part)
		if value == "" {
			continue
		}
		value = clean(value)
		if transform != nil {
			value = transform(value)
		}
		if value == "" {
			continue
		}
		if name == "ISBN" {
			if existing, _ := item["ISBN"].(string); existing != "" {
				item["ISBN"] = existing + " " + value
			} else {
				item["ISBN"] = value
			}
			continue
		}
		item[name] = value
		return
	}
}

func (r *record) associateCreator(item map[string]any, fieldNo int, part string, transform func(string) map[string]any) {
	for _, f := range r.getFieldSubfields(fieldNo) {
		value := r.combine(f, part)
		if value == "" {
			continue
		}
		value = clean(value)
		pushCreator(item, transform(value))
	}
}

func (r *record) associateNotes(item map[string]any, fieldNo int, part string) {
	texts := []string{}
	for _, f := range r.getFieldSubfields(fieldNo) {
		for i := 0; i < len(part); i++ {
			if v := f[part[i:i+1]]; v != "" {
				texts = append(texts, clean(v))
			}
		}
	}
	text := strings.Join(texts, " ")
	if strings.TrimSpace(text) != "" {
		pushNote(item, text)
	}
}

func (r *record) associateTags(item map[string]any, fieldNo int, part string) {
	for _, f := range r.getFieldSubfields(fieldNo) {
		for i := 0; i < len(part); i++ {
			if v := f[part[i:i+1]]; v != "" {
				pushTag(item, clean(v))
			}
		}
	}
}

func creatorsOf(item map[string]any) []any {
	list, _ := item["creators"].([]any)
	return list
}

func pushCreator(item map[string]any, creator map[string]any) {
	item["creators"] = append(creatorsOf(item), creator)
}

func pushTag(item map[string]any, tag string) {
	list, _ := item["tags"].([]any)
	item["tags"] = append(list, tag)
}

func pushNote(item map[string]any, note string) {
	list, _ := item["notes"].([]any)
	item["notes"] = append(list, map[string]any{"note": note})
}

var relatorTypes = map[string]string{
	"act": "castMember",
	"asn": "contributor",
	"aut": "author",
	"cmp": "composer",
	"ctb": "contributor",
	"drt": "director",
	"edt": "editor",
	"pbl": "SKIP",
	"prf": "performer",
	"pro": "producer",
	"pub": "SKIP",
	"trl": "translator",
}

func (r *record) translate(item map[string]any) {
	itemType, _ := item["itemType"].(string)
	if itemType == "" && r.leader != "" {
		marcType := ""
		if len(r.leader) > 6 {
			marcType = r.leader[6:7]
		}
		switch marcType {
		case "g":
			itemType = "film"
		case "j", "i":
			itemType = "audioRecording"
		case "e", "f":
			itemType = "map"
		case "k":
			itemType = "artwork"
		case "t", "b":
			itemType = "manuscript"
		}
	}
	if itemType == "" {
		itemType = "book"
	}
	item["itemType"] = itemType

	if len(r.getFieldSubfields(200)) > 0 && len(r.getFieldSubfields(245)) == 0 {
		r.translateUnimarc(item)
	} else {
		r.translateMarc21(item)
	}

	if item["itemType"] == "book" {
		hasAuthor := false
		list := creatorsOf(item)
		for _, raw := range list {
			c, _ := raw.(map[string]any)
			if c["creatorType"] == "author" {
				hasAuthor = true
			}
		}
		if !hasAuthor {
			for _, raw := range list {
				c, _ := raw.(map[string]any)
				if c["creatorType"] == "contributor" {
					c["creatorType"] = "editor"
				}
			}
		}
	}
}

func (r *record) translateUnimarc(item map[string]any) {
	itemType, _ := item["itemType"].(string)
	if len(r.getFieldSubfields(328)) > 0 {
		itemType = "thesis"
		item["itemType"] = itemType
	}

	r.associate(item, 10, "a", "ISBN", pullISBN)
	r.associate(item, 11, "a", "ISSN", pullISBN)

	for tag := 700; tag < 703; tag++ {
		for _, aut := range r.getFieldSubfields(tag) {
			authorText := ""
			if aut["b"] != "" && aut["a"] != "" {
				authorText = trailingCommaRe.ReplaceAllString(aut["a"], "") + ", " + aut["b"]
			} else {
				authorText = aut["a"]
			}
			if authorText != "" {
				pushCreator(item, cleanAuthor(authorText, "author", true))
			}
		}
	}

	for tag := 710; tag < 713; tag++ {
		for _, aut := range r.getFieldSubfields(tag) {
			if aut["a"] != "" {
				pushCreator(item, map[string]any{"lastName": aut["a"], "creatorType": "contributor", "fieldMode": 1})
			}
		}
	}

	r.associate(item, 101, "a", "language", nil)
	r.associate(item, 328, "a", "abstractNote", nil)
	r.associate(item, 330, "a", "abstractNote", nil)
	r.associateTags(item, 610, "a")
	r.associate(item, 206, "a", "scale", nil)

	if fields := r.getField(200); len(fields) > 0 {
		raw := trimSubfieldDRe.ReplaceAllString(fields[0].value, "")
		title := r.extractSubfields(raw)
		item["title"] = glueTogether(clean(title["a"]), clean(title["e"]), ": ")
	}

	r.associate(item, 205, "a", "edition", nil)

	if len(r.getField(214)) > 0 {
		r.associate(item, 214, "a", "place", nil)
		if itemType == "film" {
			r.associate(item, 214, "c", "distributor", nil)
		} else {
			r.associate(item, 214, "c", "publisher", nil)
		}
		r.associate(item, 214, "d", "date", pullNumber)
	} else {
		r.associate(item, 210, "a", "place", nil)
		if itemType == "film" {
			r.associate(item, 210, "c", "distributor", nil)
		} else {
			r.associate(item, 210, "c", "publisher", nil)
		}
		r.associate(item, 210, "d", "date", pullNumber)
	}

	r.associate(item, 225, "a", "series", nil)
	r.associate(item, 225, "v", "seriesNumber", nil)
	r.associate(item, 686, "ab", "callNumber", nil)
	r.associate(item, 676, "a", "callNumber", nil)
	r.associate(item, 675, "a", "callNumber", nil)
	r.associate(item, 680, "ab", "callNumber", nil)
}

func (r *record) translateMarc21(item map[string]any) {
	itemType, _ := item["itemType"].(string)

	if len(r.getFieldSubfields(502)) > 0 && len(r.getFieldSubfields(20)) == 0 {
		itemType = "thesis"
		item["itemType"] = itemType
	}

	r.associate(item, 20, "a", "ISBN", pullISBN)
	r.associate(item, 22, "a", "ISSN", pullISBN)
	r.associate(item, 41, "a", "language", nil)

	hasMainEntry := len(r.getFieldSubfields(100)) > 0
	for _, tag := range []int{100, 110, 700, 710, 720} {
		for _, authorField := range r.getFieldSubfields(tag) {
			name := authorField["a"]
			if name == "" {
				continue
			}
			if relation := authorField["4"]; relation != "" && relatorTypes[relation] == "SKIP" {
				continue
			}
			var creator map[string]any
			switch tag {
			case 100, 700:
				creator = cleanAuthor(name, "author", true)
			case 720:
				creator = cleanAuthor(name, "contributor", true)
			default:
				cleaned := authorLeadRe.ReplaceAllString(name, "")
				cleaned = authorTrailRe.ReplaceAllString(cleaned, "")
				cleaned = authorSpaceRe.ReplaceAllString(cleaned, " ")
				creator = map[string]any{"lastName": cleaned, "creatorType": "contributor", "fieldMode": 1}
			}
			if tag == 700 && !hasMainEntry && itemType == "book" {
				creator["creatorType"] = "editor"
			}
			if relation := authorField["4"]; relation != "" && relatorTypes[relation] != "" {
				creator["creatorType"] = relatorTypes[relation]
			}
			pushCreator(item, creator)
		}
	}

	r.associate(item, 111, "a", "meetingName", nil)
	r.associate(item, 711, "a", "meetingName", nil)

	if itemType == "book" && len(creatorsOf(item)) == 0 {
		if fields := r.getFieldSubfields(600); len(fields) > 0 && fields[0]["a"] != "" {
			pushCreator(item, cleanAuthor(fields[0]["a"], "author", true))
		}
	}

	tagParts := []struct {
		tag  int
		part string
	}{
		{600, "aqtxyzv"},
		{610, "abxyzv"},
		{611, "abtxyzv"},
		{630, "acetxyzv"},
		{648, "atxyzv"},
		{650, "axyzv"},
		{651, "abcxyzv"},
		{653, "axyzv"},
		{654, "abcyzv"},
		{655, "abcxyzv"},
		{656, "axyzv"},
		{657, "axyzv"},
		{658, "ab"},
		{662, "abcdfgh"},
	}
	for _, tp := range tagParts {
		r.associateTags(item, tp.tag, tp.part)
	}

	r.associateNotes(item, 500, "a")
	r.associateNotes(item, 502, "a")
	r.associateNotes(item, 505, "art")

	if abstractNote, _ := item["abstractNote"].(string); abstractNote == "" && len(r.getField(520)) == 1 {
		r.associate(item, 520, "ab", "abstractNote", nil)
	} else {
		r.associateNotes(item, 520, "ab")
	}
	r.associateNotes(item, 545, "ab")

	if titles := r.getFieldSubfields(245); len(titles) > 0 {
		titlesubfields := titles[0]
		item["title"] = glueTogether(
			glueTogether(clean(titlesubfields["a"]), clean(titlesubfields["b"]), ": "),
			glueTogether(clean(titlesubfields["n"]), clean(titlesubfields["p"]), ": "),
			". ",
		)
	}

	r.associate(item, 250, "a", "edition", nil)
	r.associate(item, 260, "a", "place", nil)
	if itemType == "film" {
		r.associate(item, 260, "b", "distributor", nil)
	} else {
		r.associate(item, 260, "b", "publisher", nil)
	}
	r.associate(item, 260, "c", "date", pullNumber)
	r.associate(item, 300, "a", "numPages", pullNumber)
	r.associate(item, 490, "a", "series", nil)
	r.associate(item, 490, "v", "seriesNumber", nil)
	r.associate(item, 440, "a", "series", nil)
	r.associate(item, 440, "v", "seriesNumber", nil)

	for _, cn := range []struct {
		tag  int
		part string
	}{{84, "ab"}, {82, "a"}, {80, "ab"}, {70, "ab"}, {60, "ab"}, {50, "ab"}, {90, "ab"}, {99, "a"}, {852, "khim"}} {
		r.associate(item, cn.tag, cn.part, "callNumber", nil)
	}

	if controls := r.getFieldSubfields(35); len(controls) > 0 {
		if a := controls[0]["a"]; strings.HasPrefix(a, "(OCoLC)") {
			item["extra"] = "OCLC: " + a[7:]
		}
	}

	medium := ""
	if fields := r.getFieldSubfields(245); len(fields) > 0 {
		medium = clean(r.combine(fields[0], "h"))
	}
	if medium == "electronic resource" || medium == "Elektronische Ressource" {
		r.associate(item, 856, "u", "url", nil)
	}

	if v, _ := item["place"].(string); v == "" {
		r.associate(item, 264, "a", "place", nil)
	}
	if v, _ := item["publisher"].(string); v == "" {
		r.associate(item, 264, "b", "publisher", nil)
	}
	if v, _ := item["date"].(string); v == "" {
		r.associate(item, 264, "c", "date", pullNumber)
	}

	if v, _ := item["place"].(string); v == "" {
		r.associate(item, 410, "a", "place", nil)
	}
	if v, _ := item["publisher"].(string); v == "" {
		r.associate(item, 412, "a", "publisher", nil)
	}
	if v, _ := item["title"].(string); v == "" {
		r.associate(item, 331, "a", "title", nil)
	}
	if v, _ := item["title"].(string); v == "" {
		r.associate(item, 1300, "a", "title", nil)
	}
	if v, _ := item["date"].(string); v == "" {
		r.associate(item, 425, "a", "date", pullNumber)
	}
	if v, _ := item["date"].(string); v == "" {
		r.associate(item, 595, "a", "date", pullNumber)
	}
	if len(r.getFieldSubfields(104)) > 0 {
		r.associateCreator(item, 104, "a", func(v string) map[string]any {
			return cleanAuthor(v, "author", true)
		})
	}
	if len(r.getFieldSubfields(800)) > 0 {
		r.associateCreator(item, 800, "a", func(v string) map[string]any {
			return cleanAuthor(v, "author", true)
		})
	}

	if v, _ := item["title"].(string); v == "" {
		r.associate(item, 200, "a", "title", nil)
	}
	if v, _ := item["place"].(string); v == "" {
		r.associate(item, 210, "a", "place", nil)
	}
	if v, _ := item["publisher"].(string); v == "" {
		r.associate(item, 210, "c", "publisher", nil)
	}
	if v, _ := item["date"].(string); v == "" {
		r.associate(item, 210, "d", "date", nil)
	}
	if len(creatorsOf(item)) == 0 {
		for tag := 700; tag < 703; tag++ {
			fields := r.getFieldSubfields(tag)
			if len(fields) == 0 {
				continue
			}
			aut := fields[0]
			authorText := ""
			if aut["b"] != "" {
				authorText = nonWordAfterCommaRe.ReplaceAllString(aut["b"], "") + " " + commaSpaceRe.ReplaceAllString(aut["a"], "")
			} else {
				authorText = strings.ReplaceAll(aut["a"], ", ", " ")
			}
			pushCreator(item, cleanAuthor(authorText, "author", false))
		}
	}
	if title, _ := item["title"].(string); title != "" {
		item["title"] = capitalizeTitle(title, false)
	}
	if parts := r.getFieldSubfields(335); len(parts) > 0 {
		title, _ := item["title"].(string)
		item["title"] = title + ": " + parts[0]["a"]
	}
	for _, id := range r.getFieldSubfields(24) {
		if id["2"] == "doi" {
			item["DOI"] = id["a"]
		}
	}

	if containers := r.getFieldSubfields(773); len(containers) > 0 {
		container := containers[0]
		switch container["7"] {
		case "nnam":
			itemType = "bookSection"
			item["itemType"] = itemType
		case "nnas":
			itemType = "journalArticle"
			item["itemType"] = itemType
		case "m2am":
			itemType = "conferencePaper"
			item["itemType"] = itemType
		default:
			if container["t"] != "" && container["z"] != "" {
				itemType = "bookSection"
				item["itemType"] = itemType
			} else if container["t"] != "" {
				itemType = "journalArticle"
				item["itemType"] = itemType
			}
		}
		publication := container["t"]
		if itemType == "bookSection" || itemType == "conferencePaper" {
			if pubinfo := container["d"]; pubinfo != "" {
				item["place"] = colonRestRe.ReplaceAllString(pubinfo, "")
				if m := publisherRe.FindStringSubmatch(pubinfo); m != nil {
					item["publisher"] = m[1]
				}
				if m := yearRe.FindStringSubmatch(pubinfo); m != nil {
					item["date"] = m[1]
				}
			}
			if publication != "" {
				publicationTitle := dotRestRe.ReplaceAllString(publication, "")
				if itemType == "bookSection" {
					item["bookTitle"] = publicationTitle
				} else {
					item["proceedingsTitle"] = publicationTitle
				}
				if strings.Contains(publication, "Edited by") {
					if m := editedByRe.FindStringSubmatch(publication); m != nil {
						for _, name := range editorsSplitRe.Split(m[1], -1) {
							name = strings.TrimSpace(name)
							if name != "" {
								pushCreator(item, cleanAuthor(name, "editor", false))
							}
						}
					}
				}
			}
			if pages := container["g"]; pages != "" {
				pagerange := pageMarkerRe.FindStringSubmatch(pages)
				if pagerange == nil {
					pagerange = pageRangeRe.FindStringSubmatch(pages)
				}
				if pagerange != nil {
					item["pages"] = pagerange[1]
				}
			}
			if event := container["a"]; event != "" {
				item["conferenceName"] = bracesRe.ReplaceAllString(event, "")
			}
			item["ISBN"] = container["z"]
		} else {
			if publication != "" {
				item["publicationTitle"] = trailingPunctRe.ReplaceAllString(publication, "")
			}
			item["journalAbbreviation"] = container["p"]
			if locators := container["g"]; locators != "" {
				pagerange := pageMarkerRe.FindStringSubmatch(locators)
				if pagerange == nil {
					pagerange = journalRangeRe.FindStringSubmatch(locators)
				}
				if pagerange != nil {
					item["pages"] = pagerange[1]
				}
				if m := locatorDateRe.FindString(locators); m != "" {
					item["date"] = m
				}
				if m := volumeRe.FindStringSubmatch(locators); m != nil {
					item["volume"] = m[1]
				}
				if m := issueRe.FindStringSubmatch(locators); m != nil {
					item["issue"] = m[1]
				}
				if v, _ := item["volume"].(string); v == "" {
					if volumeColonRe.MatchString(locators) {
						item["volume"] = volumeColonRe.FindStringSubmatch(locators)[1]
						item["issue"] = issueColonRe.FindStringSubmatch(locators)[1]
					}
				}
				item["ISSN"] = container["x"]
			}
		}
	}

	if medium != "" {
		setMedium(item, medium)
	}
}

func setMedium(item map[string]any, value string) {
	item["medium"] = value
	itemType, _ := item["itemType"].(string)
	if target := nativeSchema().FieldForBase(itemType, "medium"); target != "" {
		item[target] = value
	}
}
