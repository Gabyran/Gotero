package csl

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/text/language"
)

var reOpenTag = regexp.MustCompile(`<(/?)([a-zA-Z]+)[^>]*>`)

func extraStyleItems(t *testing.T) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "tapes", "apa.en-US.json"))
	if err != nil {
		t.Fatal(err)
	}
	var tape tapeFile
	if err := json.Unmarshal(data, &tape); err != nil {
		t.Fatal(err)
	}
	for _, step := range tape.Steps {
		items, ok := step.Request["items"].([]any)
		if !ok {
			continue
		}
		var out []map[string]any
		for _, raw := range items {
			if m, ok := raw.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	t.Fatal("no items in tape")
	return nil
}

func htmlBalanced(s string) bool {
	var stack []string
	for _, m := range reOpenTag.FindAllStringSubmatch(s, -1) {
		if strings.EqualFold(m[2], "br") {
			continue
		}
		if m[1] == "/" {
			if len(stack) == 0 || stack[len(stack)-1] != m[2] {
				return false
			}
			stack = stack[:len(stack)-1]
			continue
		}
		stack = append(stack, m[2])
	}
	return len(stack) == 0
}

func parensBalanced(s string) bool {
	plain := reOpenTag.ReplaceAllString(s, "")
	depth := 0
	for _, r := range plain {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

func checkStyleOutput(t *testing.T, styleName, kind, text string) {
	t.Helper()
	if strings.Contains(text, "undefined") {
		t.Errorf("%s %s: undefined placeholder: %q", styleName, kind, text)
	}
	if strings.Contains(text, "[CSL STYLE ERROR") {
		t.Errorf("%s %s: style error: %q", styleName, kind, text)
	}
	if strings.Contains(text, "[NO_PRINTED_FORM]") {
		t.Errorf("%s %s: unprinted form: %q", styleName, kind, text)
	}
	plain := collapseSpaces(stripTags(text))
	for _, bad := range []string{"..", ",,", ";;"} {
		if strings.Contains(plain, bad) {
			t.Errorf("%s %s: doubled punctuation %q in %q", styleName, kind, bad, plain)
		}
	}
	if !htmlBalanced(text) {
		t.Errorf("%s %s: unbalanced html: %q", styleName, kind, text)
	}
	if !parensBalanced(text) {
		t.Errorf("%s %s: unbalanced parentheses: %q", styleName, kind, text)
	}
}

func TestStylesExtra(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("testdata", "styles_extra", "*.csl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no extra styles found")
	}
	rawItems := extraStyleItems(t)
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".csl")
		styleXML, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		st, err := newStyle(styleXML)
		if err != nil {
			t.Errorf("%s: parse style: %v", name, err)
			continue
		}
		lang := "en-US"
		if st.defaultLocale != "" {
			lang = st.defaultLocale
		}
		locales := map[string]string{"en-US": readLocaleXML(t, "en-US")}
		if langFamily(lang) != "en" {
			if xml, ok := readSuiteLocaleFile(lang); ok {
				locales[lang] = xml
			}
		}
		f := func() (e *engine) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("%s: panic: %v", name, r)
				}
			}()
			eng, err := newEngine(string(styleXML), lang, locales, "html", false, false)
			if err != nil {
				t.Fatalf("%s: engine: %v", name, err)
			}
			return eng
		}
		e := f()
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
		e.updateItems(ids)
		e.registerClusters([][]citeItem{{citeItem{id: ids[0]}}})
		bib := e.makeBibliography()
		if bib == nil || len(bib.entries) == 0 {
			t.Errorf("%s: no bibliography entries", name)
			continue
		}
		shown := 0
		for _, entry := range bib.entries {
			plain := strings.TrimSpace(stripTags(entry))
			if plain == "" {
				t.Errorf("%s: empty bibliography entry %q", name, entry)
				continue
			}
			checkStyleOutput(t, name, "bib", entry)
			if shown < 3 {
				t.Logf("%s bib[%d]: %s", name, shown, strings.TrimSpace(entry))
				shown++
			}
		}
		st2 := newDocState()
		var citeIDs []string
		for _, id := range ids {
			it := e.items[id]
			if it == nil {
				continue
			}
			if len(it.names["author"]) == 0 && len(it.names["editor"]) == 0 && len(it.names["translator"]) == 0 {
				continue
			}
			citeIDs = append(citeIDs, id)
			if len(citeIDs) == 3 {
				break
			}
		}
		for i, id := range citeIDs {
			text := e.citationTextWith(&citationCluster{items: []citeItem{{id: id}}, noteIndex: i + 1}, st2)
			if strings.TrimSpace(stripTags(text)) == "" {
				t.Errorf("%s: empty citation for %s", name, id)
				continue
			}
			checkStyleOutput(t, name, "cite", text)
			t.Logf("%s cite[%d]: %s", name, i, text)
		}
		var multiItems []citeItem
		for _, id := range citeIDs {
			multiItems = append(multiItems, citeItem{id: id})
		}
		multi := e.citationTextWith(&citationCluster{items: multiItems, noteIndex: 9}, st2)
		if strings.TrimSpace(stripTags(multi)) == "" {
			t.Errorf("%s: empty multi-item citation", name)
		} else {
			checkStyleOutput(t, name, "multicite", multi)
			t.Logf("%s multicite: %s", name, multi)
		}
	}
}

func stripTags(s string) string {
	return reOpenTag.ReplaceAllString(s, "")
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

var _ = language.Make
