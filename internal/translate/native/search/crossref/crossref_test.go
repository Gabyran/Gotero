package crossref

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

type fakeFetcher struct {
	t      *testing.T
	status int
}

func (f fakeFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	f.t.Helper()
	parsed, err := url.Parse(req.URL)
	if err != nil {
		f.t.Fatalf("bad url %s: %v", req.URL, err)
	}
	if parsed.Host != "api.crossref.org" {
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	doi := strings.TrimPrefix(parsed.Query().Get("filter"), "doi:")
	name := strings.ReplaceAll(strings.ReplaceAll(doi, "/", "_"), ":", "_")
	raw, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		return nil, err
	}
	status := f.status
	if status == 0 {
		status = 200
	}
	return &translate.HTTPResponse{Status: status, StatusText: "200 OK", URL: req.URL, Text: string(raw)}, nil
}

func lookup(t *testing.T, doi string) []translate.Item {
	t.Helper()
	if !Accept(t, map[string]string{"DOI": doi}) {
		t.Fatalf("%s not accepted", doi)
	}
	items, err := Lookup(context.Background(), fakeFetcher{t: t}, map[string]string{"DOI": doi})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatalf("%s: no items", doi)
	}
	return items
}

func Accept(t *testing.T, identifier map[string]string) bool {
	t.Helper()
	for _, s := range native.Searches() {
		if s.ID == id {
			if s.Accepts == nil {
				return true
			}
			return s.Accepts(identifier)
		}
	}
	t.Fatal("crossref not registered")
	return false
}

func TestJournalArticle(t *testing.T) {
	item := lookup(t, "10.1111/1574-6941.12040")[0]
	if item["itemType"] != "journalArticle" {
		t.Errorf("itemType = %v", item["itemType"])
	}
	want := "Microbial community changes at a terrestrial volcanic CO<sub>2</sub>vent induced by soil acidification and anaerobic microhabitats within the soil column"
	if item["title"] != want {
		t.Errorf("title = %v", item["title"])
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 6 {
		t.Fatalf("creators = %v", creators)
	}
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Frerichs" || first["firstName"] != "Janin" || first["creatorType"] != "author" {
		t.Errorf("first creator = %v", first)
	}
	if item["date"] != "04/2013" {
		t.Errorf("date = %v", item["date"])
	}
	checks := map[string]any{
		"publicationTitle":    "FEMS Microbiology Ecology",
		"journalAbbreviation": "FEMS Microbiol Ecol",
		"volume":              "84",
		"issue":               "1",
		"pages":               "60-74",
		"ISSN":                "0168-6496",
		"DOI":                 "10.1111/1574-6941.12040",
		"language":            "en",
		"libraryCatalog":      "Crossref",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
}

func TestBook(t *testing.T) {
	item := lookup(t, "10.1017/CBO9780511813313")[0]
	if item["itemType"] != "book" {
		t.Errorf("itemType = %v", item["itemType"])
	}
	if item["title"] != "Pragmatics" {
		t.Errorf("title = %v", item["title"])
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 1 {
		t.Fatalf("creators = %v", creators)
	}
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Levinson" || first["firstName"] != "Stephen C." {
		t.Errorf("creator = %v", first)
	}
	checks := map[string]any{
		"date":      "1983-06-09",
		"publisher": "Cambridge University Press",
		"ISBN":      "9780521222358, 9780511813313, 9780521294140",
		"DOI":       "10.1017/cbo9780511813313",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
}

func TestBookSection(t *testing.T) {
	item := lookup(t, "10.1057/9780230391116.0016")[0]
	if item["itemType"] != "bookSection" {
		t.Errorf("itemType = %v", item["itemType"])
	}
	want := "Conceptions, Competences and Limits of German Regional Planning during the Four Year Plan, 1936–1940"
	if item["title"] != want {
		t.Errorf("title = %v", item["title"])
	}
	if item["bookTitle"] != "Heimat, Region, and Empire" {
		t.Errorf("bookTitle = %v", item["bookTitle"])
	}
	if item["publisher"] != "Palgrave Macmillan" {
		t.Errorf("publisher = %v", item["publisher"])
	}
	if item["ISBN"] != "9780230391116" {
		t.Errorf("ISBN = %v", item["ISBN"])
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 1 {
		t.Fatalf("creators = %v", creators)
	}
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Werner" || first["creatorType"] != "bookAuthor" {
		t.Errorf("creator = %v", first)
	}
}

func TestBookSectionPages(t *testing.T) {
	item := lookup(t, "10.1017/CBO9780511813313.002")[0]
	if item["itemType"] != "bookSection" || item["title"] != "Preface" || item["pages"] != "ix-xiii" {
		t.Errorf("unexpected item: %v", item)
	}
}

func TestAccepts(t *testing.T) {
	if !Accept(t, map[string]string{"DOI": "10.1000/xyz"}) {
		t.Error("DOI not accepted")
	}
	if Accept(t, map[string]string{"ISBN": "9780306406157"}) {
		t.Error("ISBN accepted")
	}
	if _, err := Lookup(context.Background(), fakeFetcher{t: t}, map[string]string{"ISBN": "x"}); err != nil {
		t.Errorf("empty lookup: %v", err)
	}
}

func TestErrorStatus(t *testing.T) {
	_, err := Lookup(context.Background(), fakeFetcher{t: t, status: 500}, map[string]string{"DOI": "10.1111/1574-6941.12040"})
	if err == nil {
		t.Fatal("want error")
	}
	if errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected error: %v", err)
	}
}
