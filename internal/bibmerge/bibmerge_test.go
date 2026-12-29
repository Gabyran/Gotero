package bibmerge

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
	_ "gotero/internal/translate/native/formats/bibtex"
)

func bibItems(t *testing.T, text string) []connector.ItemData {
	t.Helper()
	res, err := native.NewService(nil).Import(context.Background(), []byte(text), translate.ImportOptions{
		Filename: "refs.bib", KeepCitationKeys: true, KeepUnknownFields: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	out := make([]connector.ItemData, len(res.Items))
	for i, item := range res.Items {
		raw, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &out[i]); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func libItem(key, itemType, title string, fields map[string]any, authors ...connector.Creator) connector.ItemData {
	for i := range authors {
		if authors[i].CreatorType == "" {
			authors[i].CreatorType = "author"
		}
	}
	return connector.ItemData{Key: key, ItemType: itemType, Title: title, Creators: authors, Extra: fields}
}

func plan(t *testing.T, library []connector.ItemData, bib string) Plan {
	t.Helper()
	p, err := Build(library, bibItems(t, bib), nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type row struct{ field, label, old, new string }

func rows(changes []Change) []row {
	out := []row{}
	for _, c := range changes {
		out = append(out, row{c.Field, c.Label, c.Old, c.New})
	}
	return out
}

func requireRows(t *testing.T, p Plan, want ...row) {
	t.Helper()
	if len(p.Updates) != 1 {
		t.Fatalf("updates = %+v, want one", p.Updates)
	}
	if got := rows(p.Updates[0].Changes); !slices.Equal(got, want) {
		t.Errorf("changes\n got %+v\nwant %+v", got, want)
	}
}

func TestMatchesByCitationKeyThenDOIThenTitle(t *testing.T) {
	library := []connector.ItemData{
		libItem("RESNET01", "conferencePaper", "Deep residual learning for image recognition", map[string]any{"citationKey": "He2016"}),
		libItem("BERT0001", "conferencePaper", "BERT", map[string]any{"DOI": "10.18653/v1/N19-1423", "citationKey": "bert"}),
		libItem("ATTN0001", "conferencePaper", "Attention is all you need", map[string]any{"date": "2017-06-12"},
			connector.Creator{FirstName: "Ashish", LastName: "Vaswani"}),
		libItem("OTHER001", "book", "Unrelated", nil),
	}
	p := plan(t, library, `
@inproceedings{he2016, title = {Deep Residual Learning for Image Recognition}, address = {Las Vegas}}
@inproceedings{devlin2019, title = {Pre-training of deep bidirectional transformers}, doi = {https://doi.org/10.18653/V1/n19-1423}, address = {Minneapolis}}
@inproceedings{vaswani, title = {Attention Is All You Need}, author = {Vaswani, Ashish}, year = 2017, address = {Long Beach}}
@article{fresh, title = {Something new entirely}}
`)
	got := map[string]Match{}
	for _, u := range p.Updates {
		got[u.Key] = u.Match
	}
	want := map[string]Match{"RESNET01": ByCitationKey, "BERT0001": ByDOI, "ATTN0001": ByTitle}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("matches %v, want %v", got, want)
	}
	if p.NewTop != 1 || !slices.Equal(p.New, []int{3}) {
		t.Errorf("new = %v (%d), want [3]", p.New, p.NewTop)
	}
}

func TestClashingKeyOnADifferentWorkIsNotAMatch(t *testing.T) {
	library := []connector.ItemData{
		libItem("SMITH001", "book", "A history of rivers", map[string]any{"citationKey": "smith2020"}),
	}
	p := plan(t, library, `@article{smith2020, title = {Protein folding at scale}, year = 2020}`)
	if p.Matched() != 0 || p.NewTop != 1 {
		t.Errorf("plan %+v, want one new item", p)
	}
}

func TestSameTitleNeedsAuthorAndYearToAgree(t *testing.T) {
	bib := `@article{x, title = {Introduction to the special issue}, author = {Roe, Ann}, year = 2020}`
	for name, tc := range map[string]struct {
		item    connector.ItemData
		matched int
	}{
		"same": {libItem("A", "journalArticle", "Introduction to the Special Issue", map[string]any{"date": "2021"},
			connector.Creator{FirstName: "Ann", LastName: "Roe"}), 1},
		"other author": {libItem("A", "journalArticle", "Introduction to the special issue", map[string]any{"date": "2020"},
			connector.Creator{FirstName: "Bo", LastName: "Poe"}), 0},
		"other year": {libItem("A", "journalArticle", "Introduction to the special issue", map[string]any{"date": "2012"},
			connector.Creator{FirstName: "Ann", LastName: "Roe"}), 0},
	} {
		if p := plan(t, []connector.ItemData{tc.item}, bib); p.Matched() != tc.matched {
			t.Errorf("%s: matched %d, want %d", name, p.Matched(), tc.matched)
		}
	}
}

func TestDifferentDOIsKeepSameTitledWorksApart(t *testing.T) {
	bib := `@article{x, title = {A long enough shared title}, doi = {10.1000/second}}`
	journal := libItem("A", "journalArticle", "A long enough shared title", map[string]any{"DOI": "10.1000/first"})
	if p := plan(t, []connector.ItemData{journal}, bib); p.Matched() != 0 {
		t.Errorf("matched %d, want 0", p.Matched())
	}
	arxiv := libItem("A", "preprint", "A long enough shared title", map[string]any{"DOI": "10.48550/arXiv.1706.03762"})
	if p := plan(t, []connector.ItemData{arxiv}, bib); p.Matched() != 1 {
		t.Errorf("preprint matched %d, want 1", p.Matched())
	}
}

func TestEachLibraryItemIsMatchedOnce(t *testing.T) {
	library := []connector.ItemData{libItem("A", "book", "One and only title", map[string]any{"citationKey": "k"})}
	p := plan(t, library, "@book{k, title = {One and only title}, address = {Paris}}\n@book{k, title = {One and only title}, address = {Rome}}")
	if len(p.Updates) != 1 || p.NewTop != 1 {
		t.Errorf("updates %d new %d, want 1 and 1", len(p.Updates), p.NewTop)
	}
}

func TestListsEveryDifferingFieldInReadingOrder(t *testing.T) {
	library := []connector.ItemData{libItem("A", "conferencePaper", "Deep residual learning", map[string]any{
		"citationKey": "he2016", "proceedingsTitle": "CVPR", "date": "2016", "pages": "770-778",
	}, connector.Creator{FirstName: "K.", LastName: "He"})}
	p := plan(t, library, `@inproceedings{he2016,
  title = {Deep residual learning},
  author = {He, Kaiming},
  booktitle = {Proceedings of CVPR},
  eventtitle = {CVPR 2016},
  venue = {Las Vegas, NV, USA},
  address = {New York},
  pages = {770--778},
  year = {2016},
  eventdate = {2016-06-27},
  timestamp = {2020-01-01},
  mendeley-groups = {vision}
}`)
	requireRows(t, p,
		row{"creators", "author", "He, K.", "He, Kaiming"},
		row{"proceedingsTitle", "", "CVPR", "Proceedings of CVPR"},
		row{"conferenceName", "", "", "CVPR 2016"},
		row{"eventPlace", "", "", "Las Vegas, NV, USA"},
		row{"place", "", "", "New York"},
		row{"extra", "event-date", "", "2016-06-27"},
	)
	if fills := []bool{p.Updates[0].Changes[1].FillsEmpty(), p.Updates[0].Changes[2].FillsEmpty()}; !slices.Equal(fills, []bool{false, true}) {
		t.Errorf("fills empty = %v, want [false true]", fills)
	}
}

func TestEquivalentValuesAreNotDifferences(t *testing.T) {
	library := []connector.ItemData{{
		Key: "A", ItemType: "journalArticle", Title: "The role of H<sub>2</sub>O in “wet” cells", URL: "https://example.org/paper/",
		Creators: []connector.Creator{
			{CreatorType: "author", FirstName: "Ashish Kumar", LastName: "Vaswani"},
			{CreatorType: "author", Name: "张三"},
			{CreatorType: "author", FirstName: "Noam", LastName: "Shazeer"},
			{CreatorType: "editor", FirstName: "Ed", LastName: "Itor"},
		},
		Extra: map[string]any{
			"citationKey": "k", "pages": "41–86", "DOI": "https://doi.org/10.1000/ABC", "date": "2017-06-12 June 12, 2017",
			"ISSN": "1234-5678", "extra": "event-date: 2017-06-12",
		},
	}}
	p := plan(t, library, `@article{k,
  title = {The role of {H}2O in "wet" cells},
  author = {Vaswani, A. and 张三 and others},
  pages = {41--86}, doi = {10.1000/abc}, year = 2017, issn = {12345678},
  url = {http://example.org/paper}, eventdate = {2017-06-12}
}`)
	if len(p.Updates) != 0 || p.Same != 1 {
		t.Errorf("updates %+v same %d, want none and 1", p.Updates, p.Same)
	}
}

func TestLibraryCitationKeyIsNeverChanged(t *testing.T) {
	bib := `@book{newkey, title = {A book with a title}, address = {Paris}}`
	kept := plan(t, []connector.ItemData{libItem("A", "book", "A book with a title", map[string]any{"citationKey": "oldkey"})}, bib)
	requireRows(t, kept, row{"place", "", "", "Paris"})
	filled := plan(t, []connector.ItemData{libItem("A", "book", "A book with a title", nil)}, bib)
	requireRows(t, filled, row{"place", "", "", "Paris"}, row{"citationKey", "", "", "newkey"})
	taken, err := Build([]connector.ItemData{libItem("A", "book", "A book with a title", nil)}, bibItems(t, bib), map[string]bool{"NewKey": true})
	if err != nil {
		t.Fatal(err)
	}
	requireRows(t, taken, row{"place", "", "", "Paris"})
}

func TestFieldsWithoutAHomeGoToExtra(t *testing.T) {
	library := []connector.ItemData{libItem("A", "preprint", "Attention is all you need", map[string]any{"citationKey": "k", "extra": "event-title: NIPS"})}
	p := plan(t, library, `@inproceedings{k, title = {Attention is all you need}, booktitle = {Advances}, eventtitle = {NeurIPS 2017}, venue = {Long Beach}}`)
	requireRows(t, p,
		row{"extra", "container-title", "", "Advances"},
		row{"extra", "event-title", "NIPS", "NeurIPS 2017"},
		row{"extra", "event-place", "", "Long Beach"},
	)
	got := p.Patch(func(_, _ int) bool { return true })
	want := "event-title: NeurIPS 2017\ncontainer-title: Advances\nevent-place: Long Beach"
	if len(got) != 1 || len(got[0].Fields) != 1 || got[0].Fields[0].After != want {
		t.Errorf("patch %+v, want extra %q", got, want)
	}
}

func TestPatchHoldsOnlySelectedChanges(t *testing.T) {
	library := []connector.ItemData{
		libItem("A", "conferencePaper", "First conference paper", map[string]any{"citationKey": "a", "pages": "1-2", "extra": "my note"},
			connector.Creator{FirstName: "Al", LastName: "Old"}, connector.Creator{CreatorType: "editor", FirstName: "Ed", LastName: "Itor"}),
		libItem("B", "conferencePaper", "Second conference paper", map[string]any{"citationKey": "b"}),
	}
	p := plan(t, library, `
@inproceedings{a, title = {First conference paper}, author = {New, Nia}, pages = {3--4}, address = {Rome}, eventdate = {2020}}
@inproceedings{b, title = {Second conference paper}, address = {Oslo}}`)
	got := p.Patch(func(u, c int) bool {
		field := p.Updates[u].Changes[c].Field
		return u == 0 && field != "pages"
	})
	if len(got) != 1 || got[0].Key != "A" {
		t.Fatalf("patch %+v, want only item A", got)
	}
	after := map[string]any{}
	for _, f := range got[0].Fields {
		after[f.Field] = f.After
	}
	want := map[string]any{
		"place": "Rome",
		"extra": "my note\nevent-date: 2020",
		"creators": []any{
			map[string]any{"creatorType": "author", "firstName": "Nia", "lastName": "New"},
			map[string]any{"creatorType": "editor", "firstName": "Ed", "lastName": "Itor"},
		},
	}
	if !reflect.DeepEqual(after, want) {
		t.Errorf("after\n got %#v\nwant %#v", after, want)
	}
}

func TestNotesFollowTheirParentIntoOrOutOfTheNewItems(t *testing.T) {
	library := []connector.ItemData{libItem("A", "book", "Already in the library", map[string]any{"citationKey": "a"})}
	p := plan(t, library, "@book{a, title = {Already in the library}, note = {old thoughts}}\n@book{b, title = {Not there yet at all}, note = {new thoughts}}")
	if !slices.Equal(p.New, []int{2, 3}) || p.NewTop != 1 || p.Same != 1 {
		t.Errorf("new %v top %d same %d, want [2 3] 1 1", p.New, p.NewTop, p.Same)
	}
}
