package bibtex

import (
	"strings"
	"testing"

	"gotero/internal/connector"
)

func TestRenderOmitsChosenFields(t *testing.T) {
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
  keywords = {bio, dna},
  language = {en},
}
`
	wantEqual(t, renderOne(t, journalItem(), Options{Omit: []string{"DOI", " url ", "abstract"}}), want)
}

func TestRenderOmitsURLDateTogetherWithURL(t *testing.T) {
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
  abstract = {An abstract of it},
  keywords = {bio, dna},
  langid = {en},
}
`
	wantEqual(t, renderOne(t, journalItem(), Options{BibLaTeX: true, Omit: []string{"url"}}), want)
}

func TestRenderKeepsTheAddressOfWebPages(t *testing.T) {
	page := connector.Item{Key: "PAGE0001", Data: connector.ItemData{ItemType: "webpage", Title: "A Page", URL: "https://example.org/page", Extra: map[string]any{"citationKey": "page"}}}
	if got := renderOne(t, page, Options{Omit: []string{"url"}}); !strings.Contains(got, "url = {https://example.org/page}") {
		t.Fatalf("lost the address of a web page:\n%s", got)
	}
}
