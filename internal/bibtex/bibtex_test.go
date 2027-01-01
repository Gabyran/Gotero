package bibtex

import (
	"strings"
	"testing"

	"gotero/internal/connector"
)

func mkItem(key, typ string, extra map[string]any, creators []connector.Creator) connector.Item {
	it := connector.Item{Key: key}
	it.Data.Key = key
	it.Data.ItemType = typ
	it.Data.Creators = creators
	it.Data.Extra = map[string]any{}
	for k, v := range extra {
		str, _ := v.(string)
		switch k {
		case "title":
			it.Data.Title = str
		case "url":
			it.Data.URL = str
		default:
			it.Data.Extra[k] = v
		}
	}
	return it
}

func renderOne(t *testing.T, it connector.Item, opts Options) string {
	t.Helper()
	return string(Render([]connector.Item{it}, opts))
}

func wantEqual(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("unexpected output\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func journalItem() connector.Item {
	it := mkItem("smith2020", "journalArticle", map[string]any{
		"citationKey":      "smith2020",
		"title":            "DNA Repair in Cells",
		"publicationTitle": "Journal of Tests",
		"volume":           "12",
		"issue":            "3",
		"pages":            "1\u201310",
		"date":             "2020-05-01",
		"DOI":              "10.1000/abc_def",
		"url":              "https://example.org/a?x=1&y=2",
		"accessDate":       "2020-06-01 12:00:00",
		"abstractNote":     "An <i>abstract</i> of it",
		"language":         "en",
	}, []connector.Creator{
		{CreatorType: "author", FirstName: "John", LastName: "Smith"},
		{CreatorType: "editor", FirstName: "Given", LastName: "Family"},
	})
	it.Data.Tags = []connector.Tag{{Tag: "bio"}, {Tag: "dna"}}
	return it
}

func TestJournalArticleBibTeX(t *testing.T) {
	want := `@article{smith2020,
  title = {{DNA} Repair in Cells},
  author = {Smith, John},
  editor = {Family, Given},
  journal = {Journal of Tests},
  year = {2020},
  month = may,
  volume = {12},
  number = {3},
  pages = {1--10},
  doi = {10.1000/abc_def},
  url = {https://example.org/a?x=1&y=2},
  abstract = {An abstract of it},
  keywords = {bio, dna},
  language = {en},
}
`
	wantEqual(t, renderOne(t, journalItem(), Options{}), want)
}

func TestJournalArticleBibLaTeX(t *testing.T) {
	want := `@article{smith2020,
  title = {{DNA} Repair in Cells},
  author = {Smith, John},
  editor = {Family, Given},
  journaltitle = {Journal of Tests},
  date = {2020-05-01},
  volume = {12},
  number = {3},
  pages = {1--10},
  doi = {10.1000/abc_def},
  url = {https://example.org/a?x=1&y=2},
  urldate = {2020-06-01},
  abstract = {An abstract of it},
  keywords = {bio, dna},
  langid = {en},
}
`
	wantEqual(t, renderOne(t, journalItem(), Options{BibLaTeX: true}), want)
}

func TestSingleFieldAuthor(t *testing.T) {
	it := mkItem("zhang2021", "book", map[string]any{
		"citationKey": "zhang2021",
		"title":       "中文书名",
	}, []connector.Creator{{CreatorType: "author", Name: "张三"}})
	want := "@book{zhang2021,\n  title = {中文书名},\n  author = {{张三}},\n}\n"
	wantEqual(t, renderOne(t, it, Options{}), want)
}

func TestMasterThesis(t *testing.T) {
	it := mkItem("li2019", "thesis", map[string]any{
		"citationKey": "li2019",
		"title":       "硕士学位论文题目",
		"thesisType":  "硕士学位论文",
		"university":  "示例大学",
		"date":        "2019",
	}, []connector.Creator{{CreatorType: "author", Name: "李四"}})
	want := `@mastersthesis{li2019,
  title = {硕士学位论文题目},
  author = {{李四}},
  year = {2019},
  school = {示例大学},
}
`
	wantEqual(t, renderOne(t, it, Options{}), want)

	wantLaTeX := `@thesis{li2019,
  title = {硕士学位论文题目},
  author = {{李四}},
  date = {2019},
  institution = {示例大学},
  type = {硕士学位论文},
}
`
	wantEqual(t, renderOne(t, it, Options{BibLaTeX: true}), wantLaTeX)
}

func TestPhDThesis(t *testing.T) {
	it := mkItem("wang2018", "thesis", map[string]any{
		"citationKey": "wang2018",
		"title":       "博士论文",
		"thesisType":  "PhD Thesis",
		"university":  "Some University",
	}, nil)
	got := renderOne(t, it, Options{})
	if !strings.HasPrefix(got, "@phdthesis{wang2018,") {
		t.Fatalf("expected phdthesis, got:\n%s", got)
	}
}

func TestEscaping(t *testing.T) {
	it := mkItem("esc1", "misc", map[string]any{
		"citationKey": "esc1",
		"title":       `A & B, 50% $5 #1 _x_ ~ ^ \ done`,
	}, nil)
	want := "@misc{esc1,\n  title = {A \\& B, 50\\% \\$5 \\#1 \\_x\\_ \\textasciitilde{} \\textasciicircum{} \\textbackslash{} done},\n}\n"
	wantEqual(t, renderOne(t, it, Options{}), want)
}

func TestDOIUnderscoreNotEscaped(t *testing.T) {
	it := mkItem("doi1", "journalArticle", map[string]any{
		"citationKey": "doi1",
		"title":       "T",
		"DOI":         "10.1000/a_b&c",
	}, nil)
	want := "@article{doi1,\n  title = {T},\n  doi = {10.1000/a_b&c},\n}\n"
	wantEqual(t, renderOne(t, it, Options{}), want)
}

func TestSkipAttachmentsAndChildren(t *testing.T) {
	att := mkItem("att1", "attachment", map[string]any{"citationKey": "att1"}, nil)
	note := mkItem("note1", "note", map[string]any{"citationKey": "note1"}, nil)
	child := mkItem("child1", "bookSection", map[string]any{"citationKey": "child1", "title": "x"}, nil)
	child.Data.ParentItem = "parent1"
	keep := mkItem("keep1", "book", map[string]any{"citationKey": "keep1", "title": "y"}, nil)
	out := string(Render([]connector.Item{att, note, child, keep}, Options{}))
	if strings.Contains(out, "att1") || strings.Contains(out, "note1") || strings.Contains(out, "child1") {
		t.Fatalf("skipped items leaked into output:\n%s", out)
	}
	if !strings.Contains(out, "keep1") {
		t.Fatalf("expected keep1 in output:\n%s", out)
	}
}

func TestCitationKeyFallsBackToItemKey(t *testing.T) {
	it := mkItem("itemkey9", "book", map[string]any{"title": "No Cite Key"}, nil)
	want := "@book{itemkey9,\n  title = {No Cite Key},\n}\n"
	wantEqual(t, renderOne(t, it, Options{}), want)
}

func TestSortedDeterministic(t *testing.T) {
	a := mkItem("b-key", "book", map[string]any{"citationKey": "b-key", "title": "B"}, nil)
	b := mkItem("a-key", "book", map[string]any{"citationKey": "a-key", "title": "A"}, nil)
	c := mkItem("c-key", "book", map[string]any{"citationKey": "c-key", "title": "C"}, nil)
	first := Render([]connector.Item{a, b, c}, Options{})
	second := Render([]connector.Item{c, a, b}, Options{})
	if string(first) != string(second) {
		t.Fatalf("output not deterministic:\n%s\n---\n%s", first, second)
	}
	want := "@book{a-key,\n  title = {A},\n}\n\n@book{b-key,\n  title = {B},\n}\n\n@book{c-key,\n  title = {C},\n}\n"
	wantEqual(t, string(first), want)
}

func TestUppercaseProtection(t *testing.T) {
	it := mkItem("up1", "book", map[string]any{
		"citationKey": "up1",
		"title":       "COVID-19 and DNA and mRNA",
	}, nil)
	want := "@book{up1,\n  title = {{COVID-19} and {DNA} and {mRNA}},\n}\n"
	wantEqual(t, renderOne(t, it, Options{}), want)
}

func TestEmptyInput(t *testing.T) {
	if got := Render(nil, Options{}); len(got) != 0 {
		t.Fatalf("expected empty output, got %q", got)
	}
}

func TestReportNumberExport(t *testing.T) {
	it := mkItem("rep1", "report", map[string]any{
		"citationKey":  "rep1",
		"title":        "Native Reference Engine Report",
		"institution":  "Systems Lab",
		"reportNumber": "TR-2025-007",
		"date":         "2025",
	}, nil)
	got := renderOne(t, it, Options{})
	if !strings.Contains(got, "number = {TR-2025-007}") {
		t.Fatalf("reportNumber missing from BibTeX export:\n%s", got)
	}
	if !strings.Contains(got, "institution = {Systems Lab}") {
		t.Fatalf("institution missing from BibTeX export:\n%s", got)
	}
}
