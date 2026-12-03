package csl

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"golang.org/x/text/language"
)

var suiteFieldOpen = regexp.MustCompile(`^>>=+\s*([A-Z-]+)\s*=+>>$`)
var suiteFieldClose = regexp.MustCompile(`^<<=+\s*([A-Z-]+)\s*=+<<$`)

func parseSuiteFields(text string) map[string]string {
	fields := map[string]string{}
	var current string
	var buf []string
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if m := suiteFieldOpen.FindStringSubmatch(trimmed); m != nil {
			current = m[1]
			buf = nil
			continue
		}
		if m := suiteFieldClose.FindStringSubmatch(trimmed); m != nil {
			if current != "" && m[1] == current {
				fields[current] = strings.Join(buf, "\n")
			}
			current = ""
			buf = nil
			continue
		}
		if current != "" {
			buf = append(buf, line)
		}
	}
	return fields
}

func suiteCategory(name string) string {
	if i := strings.Index(name, "_"); i > 0 {
		return name[:i]
	}
	return name
}

func loadSuitePass(t *testing.T) map[string]bool {
	pass := map[string]bool{}
	data, err := os.ReadFile(filepath.Join("testdata", "suite_pass.txt"))
	if err != nil {
		if os.IsNotExist(err) {
			return pass
		}
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		pass[line] = true
	}
	return pass
}

var suiteLocaleOnce bool
var suiteLocaleXML string

func suiteLocale(t *testing.T) string {
	if !suiteLocaleOnce {
		suiteLocaleXML = readLocaleXML(t, "en-US")
		suiteLocaleOnce = true
	}
	return suiteLocaleXML
}

type suiteResult struct {
	name     string
	category string
	ok       bool
	skipped  bool
	got      string
	want     string
}

func runSuiteTest(t *testing.T, name string, fields map[string]string) suiteResult {
	res := suiteResult{name: name, category: suiteCategory(name)}
	for _, skip := range []string{"BIBSECTION", "ABBREVIATIONS"} {
		if _, ok := fields[skip]; ok {
			res.skipped = true
			return res
		}
	}
	mode := strings.TrimSpace(fields["MODE"])
	styleXML := fields["CSL"]
	inputJSON := fields["INPUT"]
	want := strings.TrimRight(fields["RESULT"], " \t\r\n")

	var rawItems []map[string]any
	if err := json.Unmarshal([]byte(inputJSON), &rawItems); err != nil {
		res.got = "input-parse-error"
		return res
	}
	st, err := newStyle([]byte(styleXML))
	if err != nil {
		res.got = "style-error: " + err.Error()
		return res
	}
	lang := "en-US"
	if st.defaultLocale != "" {
		lang = st.defaultLocale
	}
	locales := map[string]string{"en-US": suiteLocale(t)}
	if langFamily(lang) != "en" {
		if xml, ok := readSuiteLocaleFile(lang); ok {
			locales[lang] = xml
		}
	}
	e, err := newEngine(styleXML, lang, locales, "html", false, false)
	if err != nil {
		res.got = "style-error: " + err.Error()
		return res
	}
	e.parseNames = true
	var ids []string
	for i, raw := range rawItems {
		id := jsonString(raw["id"])
		if id == "" {
			id = "ITEM-" + itoa(i+1)
		}
		e.putItem(id, raw)
		ids = append(ids, id)
	}
	if cit, ok := fields["CITATIONS"]; ok {
		res.got = runCitations(t, e, cit, mode)
		res.want = strings.TrimRight(fields["RESULT"], " \t\r\n")
		res.ok = res.got == res.want
		return res
	}
	switch mode {
	case "bibliography":
		e.updateItems(ids)
		bib := e.makeBibliography()
		if bib == nil {
			res.got = "no-bibliography"
			return res
		}
		var b strings.Builder
		b.WriteString(bib.params.BibStart)
		for _, entry := range bib.entries {
			b.WriteString(entry)
		}
		b.WriteString(bib.params.BibEnd)
		res.got = b.String()
	default:
		var clusters [][]citeItem
		if ci, ok := fields["CITATION-ITEMS"]; ok {
			var raw [][]map[string]any
			if err := json.Unmarshal([]byte(ci), &raw); err != nil {
				res.got = "citation-items-parse-error"
				return res
			}
			for _, cluster := range raw {
				var items []citeItem
				for _, m := range cluster {
					items = append(items, citeItem{
						id:      jsonString(m["id"]),
						locator: jsonString(m["locator"]),
						label:   jsonString(m["label"]),
						prefix:  jsonString(m["prefix"]),
						suffix:  jsonString(m["suffix"]),
					})
				}
				clusters = append(clusters, items)
			}
		} else {
			var items []citeItem
			for _, id := range ids {
				items = append(items, citeItem{id: id})
			}
			clusters = append(clusters, items)
		}
		var allIDs []string
		for _, cluster := range clusters {
			for _, ci := range cluster {
				allIDs = append(allIDs, ci.id)
			}
		}
		e.updateItems(allIDs)
		var groups [][]citeItem
		for _, cluster := range clusters {
			groups = append(groups, cluster)
		}
		e.registerClusters(groups)
		st := newDocState()
		var outs []string
		for i, cluster := range clusters {
			outs = append(outs, e.citationTextWith(&citationCluster{items: cluster, noteIndex: i + 1}, st))
		}
		res.got = strings.Join(outs, "\n")
	}
	res.want = want
	res.ok = res.got == want
	return res
}

func TestSuite(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "suite", "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	pass := loadSuitePass(t)
	type stat struct{ pass, total int }
	stats := map[string]*stat{}
	var results []suiteResult
	var skipped int
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".txt")
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		fields := parseSuiteFields(string(data))
		if fields["MODE"] == "" {
			continue
		}
		res := runSuiteTest(t, name, fields)
		if res.skipped {
			skipped++
			continue
		}
		results = append(results, res)
		s := stats[res.category]
		if s == nil {
			s = &stat{}
			stats[res.category] = s
		}
		s.total++
		if res.ok {
			s.pass++
		}
	}
	if cat := os.Getenv("CSL_CATEGORY"); cat != "" {
		for _, r := range results {
			if r.ok || !strings.HasPrefix(r.name, cat) {
				continue
			}
			t.Logf("%s\n got: %q\nwant: %q", r.name, r.got, r.want)
		}
	}
	var cats []string
	for c := range stats {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	totalPass, totalAll := 0, 0
	for _, c := range cats {
		s := stats[c]
		totalPass += s.pass
		totalAll += s.total
		t.Logf("%-16s %3d/%-3d", c, s.pass, s.total)
	}
	t.Logf("%-16s %3d/%-3d (skipped %d)", "TOTAL", totalPass, totalAll, skipped)

	if os.Getenv("CSL_UPDATE_PASS") != "" {
		var names []string
		for _, r := range results {
			if r.ok {
				names = append(names, r.name)
			}
		}
		sort.Strings(names)
		if err := os.WriteFile(filepath.Join("testdata", "suite_pass.txt"), []byte(strings.Join(names, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %d passing tests", len(names))
	}

	failed := 0
	for _, r := range results {
		if r.ok || !pass[r.name] {
			continue
		}
		failed++
		if failed <= 25 {
			t.Errorf("%s: listed as passing but got %q, want %q", r.name, r.got, r.want)
		}
	}
	if failed > 25 {
		t.Errorf("... and %d more regressions", failed-25)
	}
}

type docCitation struct {
	id      string
	items   []citeItem
	note    int
	text    string
	present bool
}

func parseCiteItems(v any) []citeItem {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []citeItem
	for _, raw := range arr {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, citeItem{
			id:             jsonString(m["id"]),
			locator:        jsonString(m["locator"]),
			label:          jsonString(m["label"]),
			prefix:         jsonString(m["prefix"]),
			suffix:         jsonString(m["suffix"]),
			suppressAuthor: m["suppress-author"] == true,
			authorOnly:     m["author-only"] == true,
		})
	}
	return out
}

func runCitations(t *testing.T, e *engine, raw, mode string) string {
	var steps [][]any
	if err := json.Unmarshal([]byte(raw), &steps); err != nil {
		return "citations-parse-error"
	}
	var doc []*docCitation
	recompute := func() (map[string]bool, []string) {
		var groups [][]citeItem
		var ids []string
		for _, dc := range doc {
			groups = append(groups, dc.items)
			for _, ci := range dc.items {
				ids = append(ids, ci.id)
			}
		}
		e.updateItems(ids)
		e.registerClusters(groups)
		st := newDocState()
		changed := map[string]bool{}
		var texts []string
		for _, dc := range doc {
			text := e.citationTextWith(&citationCluster{id: dc.id, items: dc.items, noteIndex: dc.note}, st)
			if text != dc.text {
				changed[dc.id] = true
			}
			dc.text = text
			texts = append(texts, text)
		}
		return changed, texts
	}
	var lastChanged map[string]bool
	for _, step := range steps {
		if len(step) == 0 {
			continue
		}
		m, ok := step[0].(map[string]any)
		if !ok {
			continue
		}
		id := jsonString(m["citationID"])
		items := parseCiteItems(m["citationItems"])
		note := 0
		if props, ok := m["properties"].(map[string]any); ok {
			if n, ok := props["noteIndex"].(float64); ok {
				note = int(n)
			}
		}
		pos := -1
		for i, dc := range doc {
			if dc.id == id {
				pos = i
				break
			}
		}
		if pos >= 0 {
			doc[pos].items = items
			doc[pos].note = note
		} else {
			insert := len(doc)
			if pre, ok := step[1].([]any); ok && len(pre) > 0 {
				insert = len(pre)
			}
			if insert > len(doc) {
				insert = len(doc)
			}
			dc := &docCitation{id: id, items: items, note: note}
			doc = append(doc, nil)
			copy(doc[insert+1:], doc[insert:])
			doc[insert] = dc
		}
		lastChanged, _ = recompute()
	}
	if mode == "bibliography" {
		bib := e.makeBibliography()
		if bib == nil {
			return "no-bibliography"
		}
		var b strings.Builder
		b.WriteString(bib.params.BibStart)
		for _, entry := range bib.entries {
			b.WriteString(entry)
		}
		b.WriteString(bib.params.BibEnd)
		return b.String()
	}
	var lines []string
	for i, dc := range doc {
		marker := ".."
		if lastChanged[dc.id] {
			marker = ">>"
		}
		lines = append(lines, marker+"["+itoa(i)+"] "+dc.text)
	}
	_ = len(doc)
	return strings.Join(lines, "\n")
}

func readSuiteLocaleFile(lang string) (string, bool) {
	dir := filepath.Join("..", "cite", "data", "locales")
	for _, name := range []string{lang, langFamily(lang)} {
		if xml, err := os.ReadFile(filepath.Join(dir, "locales-"+name+".xml")); err == nil {
			return string(xml), true
		}
	}
	if region, _ := language.Make(lang).Region(); region.String() != "ZZ" {
		if xml, err := os.ReadFile(filepath.Join(dir, "locales-"+lang+"-"+region.String()+".xml")); err == nil {
			return string(xml), true
		}
	}
	return "", false
}
