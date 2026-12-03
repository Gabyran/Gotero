package wos

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	translatorID = "594ebe3c-90a0-4830-83bc-9502825a6810"
	label        = "Web of Science Tagged"
	target       = "txt"
	priority     = 100
)

func init() {
	native.Register(native.Format{
		ID:       translatorID,
		Label:    label,
		Target:   target,
		Priority: priority,
		Detect:   detect,
		Import:   importAll,
	})
}

var wosItemTypes = map[string]string{
	"J":                 "journalArticle",
	"S":                 "bookSection",
	"P":                 "patent",
	"B":                 "book",
	"PROCEEDINGS PAPER": "conferencePaper",
	"DATA SET":          "dataset",
}

var wosFieldMap = map[string]string{
	"AE": "assignee",
	"AB": "abstractNote",
	"AR": "pages",
	"AW": "url",
	"BN": "ISBN",
	"BP": "pages",
	"CE": "edition",
	"CL": "place",
	"CT": "conferenceName",
	"DI": "DOI",
	"FN": "libraryCatalog",
	"IO": "issuingAuthority",
	"IS": "issue",
	"JI": "journalAbbreviation",
	"LA": "language",
	"PA": "place",
	"PC": "country",
	"PD": "date",
	"PG": "numPages",
	"PI": "place",
	"PN": "patentNumber",
	"PS": "pages",
	"PU": "publisher",
	"PV": "place",
	"PY": "date",
	"UR": "url",
	"VL": "volume",
	"VN": "versionNumber",
	"SE": "seriesTitle",
	"SO": "publicationTitle",
	"TI": "title",
}

var (
	wosTagLineRe   = regexp.MustCompile(`^( {2}|[A-Z][A-Z0-9])( .+)?$`)
	wosParensRe    = regexp.MustCompile(`\(.*\)`)
	wosDelimiterRe = regexp.MustCompile(`[ /\x{2D}\x{AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}]`)
	wosPunctRe     = regexp.MustCompile(`^['"¡¿“‘„«\s]+`)
	wosSkipCleanRe = regexp.MustCompile(`[^a-zA-Z]+`)
)

var wosSkipWords = map[string]bool{
	"but": true, "or": true, "yet": true, "so": true, "for": true, "and": true,
	"nor": true, "a": true, "an": true, "the": true, "at": true, "by": true,
	"from": true, "in": true, "into": true, "of": true, "on": true, "to": true,
	"with": true, "up": true, "down": true, "as": true,
}

func splitLine(line string) (string, string, bool) {
	line = strings.TrimRightFunc(line, isJSSpace)
	line = strings.ReplaceAll(line, "\uFEFF", "")
	if line == "" {
		return "", "", false
	}
	m := wosTagLineRe.FindStringSubmatch(line)
	if m == nil {
		return "  ", line, true
	}
	return m[1], trimJS(m[2]), true
}

func detect(text string) bool {
	i := 0
	for _, line := range splitLines(text) {
		if i >= 10 {
			break
		}
		head, _, ok := splitLine(line)
		if !ok {
			continue
		}
		i++
		if head == "PT" || head == "DT" {
			return true
		}
	}
	return false
}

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

type recordMap struct {
	keys    []string
	values  map[string][]string
	current string
}

func newRecordMap() *recordMap {
	return &recordMap{values: map[string][]string{}}
}

func (r *recordMap) has(key string) bool {
	_, ok := r.values[key]
	return ok
}

func (r *recordMap) get(key string) []string { return r.values[key] }

func (r *recordMap) set(key string, value []string) {
	if _, ok := r.values[key]; !ok {
		r.keys = append(r.keys, key)
	}
	r.values[key] = value
}

func (r *recordMap) del(key string) {
	if _, ok := r.values[key]; !ok {
		return
	}
	delete(r.values, key)
	for i, k := range r.keys {
		if k == key {
			r.keys = append(r.keys[:i], r.keys[i+1:]...)
			break
		}
	}
}

func (r *recordMap) size() int { return len(r.keys) }

func (r *recordMap) clear() {
	r.keys = nil
	r.values = map[string][]string{}
	r.current = ""
}

type itemMap struct {
	records   *recordMap
	terminate bool
	completed []*wosItem
}

func newItemMap() *itemMap {
	return &itemMap{records: newRecordMap()}
}

func (m *itemMap) reset() {
	m.records.clear()
	m.terminate = false
}

func (m *itemMap) scanLine(line string) {
	head, content, ok := splitLine(line)
	if !ok {
		return
	}
	if head == "  " {
		if m.records.current == "" {
			return
		}
		list := m.records.get(m.records.current)
		if list == nil {
			return
		}
		if content != "" {
			list = append(list, content)
		}
		m.records.set(m.records.current, list)
		return
	}
	if head == "ER" {
		m.save()
		m.reset()
		return
	}
	if head == "EF" {
		m.terminate = true
		return
	}
	if content != "" {
		m.records.set(head, []string{content})
	} else {
		m.records.set(head, []string{})
	}
	m.records.current = head
}

func wosToZoteroType(value []string) string {
	if len(value) == 0 {
		return ""
	}
	t := strings.ToUpper(value[0])
	return wosItemTypes[t]
}

func (m *itemMap) normalize() {
	r := m.records
	wosType := r.get("DT")
	zoteroType := wosToZoteroType(wosType)
	if zoteroType == "" {
		zoteroType = wosToZoteroType(r.get("PT"))
	}
	if zoteroType == "" {
		zoteroType = "journalArticle"
	}
	r.del("PT")
	r.set("DT", []string{zoteroType})

	if r.has("AF") && r.has("AU") {
		r.del("AU")
	}

	if r.has("PS") {
		r.del("BP")
		r.del("EP")
	} else {
		begin := r.get("BP")
		end := r.get("EP")
		if len(begin) > 0 {
			suffix := ""
			if len(end) > 0 && end[0] != "" {
				suffix = "-" + end[0]
			}
			r.set("PS", []string{begin[0] + suffix})
			r.del("BP")
			r.del("EP")
		}
	}

	if r.has("AR") && (r.has("PS") || r.has("BP")) {
		r.del("AR")
	}

	if r.has("PY") {
		if !r.has("PD") {
			r.set("PD", r.get("PY"))
		} else {
			py := r.get("PY")
			pd := r.get("PD")
			year := ""
			if len(py) > 0 {
				year = py[0]
			}
			text := ""
			if len(pd) > 0 {
				text = pd[0]
			}
			if !strings.Contains(text, year) {
				text += " " + year
				r.set("PD", []string{text})
			}
		}
		r.del("PY")
	}

	if r.has("PI") {
		pi := r.get("PI")
		city := ""
		if len(pi) > 0 {
			city = pi[0]
		}
		r.set("PI", []string{capitalizeTitle(city, true)})
		r.del("PA")
	}

	var issn []string
	for _, v := range r.get("SN") {
		if v != "" {
			issn = append(issn, v)
		}
	}
	for _, v := range r.get("EI") {
		if v != "" {
			issn = append(issn, v)
		}
	}
	if len(issn) > 0 {
		r.set("SN", issn)
		r.del("EI")
	}
}

func (m *itemMap) save() {
	m.normalize()
	r := m.records
	typ := ""
	if dt := r.get("DT"); len(dt) > 0 {
		typ = dt[0]
	}
	r.del("DT")

	item := &wosItem{Type: typ, Fields: map[string]string{}, Tags: []string{}}
	var extra []string
	tagMissed := 0

	for _, tag := range r.keys {
		values := r.values[tag]
		tagValueString := trimInternal(strings.Join(values, " "))
		switch tag {
		case "AF", "AU":
			role := "author"
			if typ == "patent" {
				role = "inventor"
			}
			addCreator(item, values, role)
		case "BE", "ED":
			addCreator(item, values, "editor")
		case "TR":
			addCreator(item, values, "translator")
		case "AA":
			addCreator(item, values, "contributor")
		case "BD", "DE", "ID", "IP", "MC", "MQ", "OR":
			item.Tags = append(item.Tags, strings.Split(tagValueString, "; ")...)
		case "NO":
			extra = append(extra, "Comments, Corrections, Erratum: "+tagValueString)
		case "NT":
			extra = append(extra, "Notes: "+tagValueString)
		case "UT":
			if trimJS(tagValueString) != "" {
				extra = append(extra, "Web of Science ID: "+tagValueString)
			}
		case "SN":
			item.set("ISSN", strings.Join(values, ", "))
		case "SE", "SO", "TI":
			item.set(wosFieldMap[tag], selectiveTitleCase(tagValueString, false))
		case "DI":
			item.set("DOI", cleanDOI(tagValueString))
		case "AE", "CT", "PU":
			field := wosFieldMap[tag]
			item.set(field, selectiveTitleCase(tagValueString, true))
		default:
			field := wosFieldMap[tag]
			if field == "" {
				tagMissed++
			} else {
				item.set(field, tagValueString)
			}
		}
	}

	if tagMissed == r.size() {
		return
	}
	if len(extra) > 0 {
		item.set("extra", strings.Join(extra, "\n"))
	}
	m.completed = append(m.completed, item)
}

type wosItem struct {
	Type     string
	Fields   map[string]string
	Creators []any
	Tags     []string
}

func (it *wosItem) get(field string) string { return it.Fields[field] }

func (it *wosItem) set(field, value string) {
	if value == "" {
		delete(it.Fields, field)
		return
	}
	it.Fields[field] = value
}

func (it *wosItem) apiMap() map[string]any {
	m := map[string]any{"itemType": it.Type}
	for k, v := range it.Fields {
		v = trimJS(v)
		if v != "" {
			m[k] = v
		}
	}
	creators := []any{}
	creators = append(creators, it.Creators...)
	m["creators"] = creators
	tags := []any{}
	for _, tag := range it.Tags {
		if tag == "" {
			continue
		}
		tags = append(tags, tag)
	}
	m["tags"] = tags
	return m
}

func addCreator(item *wosItem, authors []string, role string) {
	for _, author := range authors {
		item.Creators = append(item.Creators, stringToCreator(author, role))
	}
}

func stringToCreator(author, creatorType string) map[string]any {
	author = wosParensRe.ReplaceAllString(author, "")
	if !strings.Contains(author, ",") {
		author = strings.Replace(author, " ", ", ", 1)
	}
	return cleanAuthor(author, creatorType, true)
}

func indexOfAll(words []string, want string) []int {
	var out []int
	for i, word := range words {
		if word == want {
			out = append(out, i)
		}
	}
	return out
}

func selectiveTitleCase(input string, force bool) string {
	wordForms := []struct {
		word string
		form string
	}{
		{"IOP", "IoP"},
		{"PEERJ", "PeerJ"},
		{"PLOS", "PLoS"},
	}
	for _, w := range []string{"ACM", "AIP", "BMC", "BMJ", "CRC", "IEEE", "JAMA", "MDPI", "SAGE", "USA"} {
		wordForms = append(wordForms, struct {
			word string
			form string
		}{w, w})
	}

	cleanInput := trimInternal(input)
	words := strings.Split(cleanInput, " ")

	locations := map[int]string{}
	var order []int
	for _, wf := range wordForms {
		for _, index := range indexOfAll(words, wf.word) {
			if _, ok := locations[index]; !ok {
				order = append(order, index)
			}
			locations[index] = wf.form
		}
	}

	output := strings.Split(capitalizeTitle(cleanInput, force), " ")
	for _, index := range order {
		if index < len(output) {
			output[index] = locations[index]
		}
	}
	return strings.Join(output, " ")
}

func capitalizeTitle(s string, force bool) string {
	s = trimInternal(s)
	s = strings.ReplaceAll(s, " : ", ": ")
	if !force {
		return s
	}
	if s == "" {
		return ""
	}
	words := splitWithDelimiters(s)
	isUpperCase := strings.ToUpper(s) == s
	previousWordIndex := -1
	for i := range words {
		w := words[i]
		if len(w) == 0 || (len([]rune(w)) == 1 && wosDelimiterRe.MatchString(w)) {
			continue
		}
		lower := strings.ToLower(w)
		if isUpperCase || w == lower {
			cleaned := wosSkipCleanRe.ReplaceAllString(lower, "")
			afterColon := previousWordIndex == -1
			if !afterColon {
				prev := []rune(words[previousWordIndex])
				if len(prev) > 0 {
					last := string(prev[len(prev)-1])
					afterColon = strings.ContainsAny(last, ":?!")
				}
			}
			if wosSkipWords[cleaned] && i != 0 && i != len(words)-1 && !afterColon {
				words[i] = lower
			} else {
				runes := []rune(w)
				punct := wosPunctRe.FindString(w)
				p := 1
				if punct != "" {
					p = len([]rune(punct)) + 1
				}
				if p > len(runes) {
					p = len(runes)
				}
				words[i] = strings.ToUpper(string(runes[:p])) + strings.ToLower(string(runes[p:]))
			}
		}
		previousWordIndex = i
	}
	return strings.Join(words, "")
}

func splitWithDelimiters(s string) []string {
	var out []string
	var current strings.Builder
	for _, r := range s {
		if isDelimiterRune(r) {
			out = append(out, current.String())
			out = append(out, string(r))
			current.Reset()
			continue
		}
		current.WriteRune(r)
	}
	out = append(out, current.String())
	return out
}

func isDelimiterRune(r rune) bool {
	if r == ' ' || r == '/' || r == 0x2D || r == 0xAD || r == 0x2212 || r == 0x2E3A || r == 0x2E3B {
		return true
	}
	return r >= 0x2010 && r <= 0x2015
}

func trimInternal(s string) string {
	var b strings.Builder
	prevSpace := false
	for _, r := range s {
		if r == 0xA0 || r == '\r' || r == '\n' || isJSSpace(r) {
			if !prevSpace {
				b.WriteString(" ")
				prevSpace = true
			}
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return trimJS(b.String())
}

func importAll(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	m := newItemMap()
	for _, line := range splitLines(in.Text) {
		if m.terminate {
			break
		}
		m.scanLine(line)
	}
	m.save()
	items := []translate.Item{}
	for _, item := range m.completed {
		items = append(items, native.APIJSON(item.apiMap())...)
	}
	return &native.ImportOutput{Items: items}, nil
}
