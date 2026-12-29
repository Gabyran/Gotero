package cite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func bundledStyleXML(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "cite", "styles", name+".csl"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func mustOptions(t *testing.T, xmlText string) StyleOptions {
	t.Helper()
	got, err := ReadStyleOptions(xmlText)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func mustCustomize(t *testing.T, xmlText string, want StyleOptions) string {
	t.Helper()
	out, err := CustomizeStyle(xmlText, want)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestReadStyleOptionsOfBundledStyles(t *testing.T) {
	for name, want := range map[string]StyleOptions{
		"american-medical-association": {AuthorLimit: 6, AuthorsAfter: 3, ShortJournals: true, DOI: true, URL: true},
		"american-chemical-society":    {ShortJournals: true, DOI: true},
		"apa":                          {AuthorLimit: 20, AuthorsAfter: 20, DOI: true, URL: true},
		"china-national-standard-gb-t-7714-2015-numeric": {AuthorLimit: 3, AuthorsAfter: 3, UppercaseFamily: true, DOI: true, URL: true},
		"ieee":       {AuthorLimit: 6, AuthorsAfter: 1, ShortJournals: true, DOI: true, URL: true},
		"nature":     {AuthorLimit: 5, AuthorsAfter: 1, ShortJournals: true},
		"mhra-notes": {AuthorLimit: 3, AuthorsAfter: 1, DOI: true, URL: true},
	} {
		if got := mustOptions(t, bundledStyleXML(t, name)); got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}

func TestEveryOptionCanBeChangedInEveryBundledStyle(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "web", "cite", "styles", "*.csl"))
	if err != nil || len(files) != 16 {
		t.Fatalf("bundled styles %d, %v", len(files), err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".csl")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := bundledStyleXML(t, name)
			before := mustOptions(t, source)
			if got := mustCustomize(t, source, before); got != source {
				t.Error("asking for the current options rewrote the style")
			}
			for change, edit := range map[string]func(*StyleOptions){
				"limit 2":   func(o *StyleOptions) { o.AuthorLimit, o.AuthorsAfter = 2, 2 },
				"limit 8":   func(o *StyleOptions) { o.AuthorLimit, o.AuthorsAfter = 8, 8 },
				"no limit":  func(o *StyleOptions) { o.AuthorLimit, o.AuthorsAfter = NoAuthorLimit, 0 },
				"uppercase": func(o *StyleOptions) { o.UppercaseFamily = !o.UppercaseFamily },
				"journals":  func(o *StyleOptions) { o.ShortJournals = !o.ShortJournals },
				"doi":       func(o *StyleOptions) { o.DOI = true },
				"url":       func(o *StyleOptions) { o.URL = true },
			} {
				want := before
				edit(&want)
				out := mustCustomize(t, source, want)
				if got := mustOptions(t, out); got != want {
					t.Errorf("%s: read back %+v, want %+v", change, got, want)
				}
				if style, err := ParseStyle(out); err != nil || style.Class == "note" {
					continue
				}
				was, err := PreviewStyle([]byte(source), "")
				if err != nil {
					t.Fatal(err)
				}
				now, err := PreviewStyle([]byte(out), "")
				if err != nil {
					t.Fatal(err)
				}
				if was.Citation != now.Citation {
					t.Errorf("%s changed in-text citations: %q became %q", change, was.Citation, now.Citation)
				}
			}
		})
	}
}

func TestCustomizedNationalStandardOutput(t *testing.T) {
	source := bundledStyleXML(t, "china-national-standard-gb-t-7714-2015-numeric")
	out := mustCustomize(t, source, StyleOptions{AuthorLimit: 6, AuthorsAfter: 6, ShortJournals: true, DOI: true, URL: true})
	preview, err := PreviewStyleWith(out, []string{"DOI", "URL"})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(preview.Bibliography, "\n")
	if want := "[1] Hinton G E, Osindero S, Teh Y W. A Fast Learning Algorithm for Deep Belief Nets[J]. Neural Comput., 2006, 18(7): 1527-1554."; lines[0] != want {
		t.Errorf("journal article\n got %q\nwant %q", lines[0], want)
	}
	if !strings.HasPrefix(lines[1], "[2] Vaswani A, Shazeer N, Parmar N, Uszkoreit J, Jones L, Gomez A N, ") || strings.Contains(lines[1], "Kaiser") {
		t.Errorf("eight authors were not cut to six: %q", lines[1])
	}
	if want := "[3] 周飞燕, 金林鹏, 董军. 卷积神经网络研究综述[J]. 计算机学报, 2017, 40(6): 1229-1251."; lines[2] != want {
		t.Errorf("Chinese article\n got %q\nwant %q", lines[2], want)
	}
}

func TestAddedDOIFollowsTheReference(t *testing.T) {
	source := bundledStyleXML(t, "nature")
	want := mustOptions(t, source)
	want.DOI = true
	preview, err := PreviewStyleWith(mustCustomize(t, source, want), nil)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Split(preview.Bibliography, "\n")[0]
	if !strings.HasSuffix(line, "(2006). https://doi.org/10.1162/neco.2006.18.7.1527.") {
		t.Errorf("reference %q", line)
	}
}

func TestNoteStylesChangeTheirNotesToo(t *testing.T) {
	source := bundledStyleXML(t, "mhra-notes")
	want := mustOptions(t, source)
	want.UppercaseFamily = true
	preview, err := PreviewStyleWith(mustCustomize(t, source, want), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(preview.Citation, "HINTON") || !strings.Contains(preview.Bibliography, "HINTON") {
		t.Errorf("note %q\nbibliography %q", preview.Citation, preview.Bibliography)
	}
}

func TestRenameStyleMakesAnIndependentCopy(t *testing.T) {
	source := bundledStyleXML(t, "apa")
	out, err := RenameStyle(source, "https://gotero.org/styles/apa-mine", `Lab <A> & "B"`)
	if err != nil {
		t.Fatal(err)
	}
	style, err := ParseStyle(out)
	if err != nil {
		t.Fatal(err)
	}
	if style.ID != "https://gotero.org/styles/apa-mine" || style.Title != `Lab <A> & "B"` || style.URL != "" || style.IsDependent() {
		t.Errorf("renamed style %+v", style)
	}
	if mustOptions(t, out) != mustOptions(t, source) {
		t.Error("renaming changed the output")
	}
}
