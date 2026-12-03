package pubmed

import (
	"context"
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
	body   string
}

func (f fakeFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	f.t.Helper()
	parsed, err := url.Parse(req.URL)
	if err != nil {
		f.t.Fatalf("bad url %s: %v", req.URL, err)
	}
	if parsed.Host != "eutils.ncbi.nlm.nih.gov" {
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	if parsed.Query().Get("db") != "PubMed" || parsed.Query().Get("retmode") != "xml" || parsed.Query().Get("rettype") != "citation" {
		f.t.Fatalf("unexpected query %s", parsed.RawQuery)
	}
	if f.body != "" {
		return &translate.HTTPResponse{Status: 200, StatusText: "200 OK", URL: req.URL, Text: f.body}, nil
	}
	name := parsed.Query().Get("id")
	raw, err := os.ReadFile(filepath.Join("testdata", name+".xml"))
	if err != nil {
		return nil, err
	}
	status := f.status
	if status == 0 {
		status = 200
	}
	return &translate.HTTPResponse{Status: status, StatusText: "200 OK", URL: req.URL, Text: string(raw)}, nil
}

func lookup(t *testing.T, pmid string) []translate.Item {
	t.Helper()
	items, err := Lookup(context.Background(), fakeFetcher{t: t}, map[string]string{"PMID": pmid})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatalf("%s: no items", pmid)
	}
	return items
}

func TestCoarSewell(t *testing.T) {
	items := lookup(t, "20729678")
	item := items[0]
	checks := map[string]any{
		"itemType":            "journalArticle",
		"title":               "Zotero: harnessing the power of a personal bibliographic manager",
		"date":                "2010",
		"ISSN":                "1538-9855",
		"issue":               "5",
		"journalAbbreviation": "Nurse Educ",
		"volume":              "35",
		"publicationTitle":    "Nurse Educator",
		"language":            "eng",
		"libraryCatalog":      "PubMed",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 2 {
		t.Fatalf("creators = %v", creators)
	}
	first, _ := creators[0].(map[string]any)
	if first["firstName"] != "Jaekea T." || first["lastName"] != "Coar" {
		t.Errorf("creator = %v", first)
	}
	abstract, _ := item["abstractNote"].(string)
	if !strings.HasPrefix(abstract, "Zotero is a powerful free personal bibliographic manager") {
		t.Errorf("abstract = %.60s", abstract)
	}
}

func TestSecondPMID(t *testing.T) {
	item := lookup(t, "35029745")[0]
	if item["itemType"] != "journalArticle" {
		t.Errorf("itemType = %v", item["itemType"])
	}
	if item["title"] == "" || item["date"] == "" {
		t.Errorf("incomplete item: %v", item)
	}
	creators, _ := item["creators"].([]any)
	if len(creators) == 0 {
		t.Errorf("no creators")
	}
	if item["libraryCatalog"] != "PubMed" {
		t.Errorf("libraryCatalog = %v", item["libraryCatalog"])
	}
}

func TestAccepts(t *testing.T) {
	found := false
	for _, s := range native.Searches() {
		if s.ID == id {
			found = true
			if s.Priority != 100 || s.Label != "PubMed" {
				t.Errorf("search = %+v", s)
			}
			if !s.Accepts(map[string]string{"PMID": "12345678"}) {
				t.Error("PMID not accepted")
			}
			if s.Accepts(map[string]string{"DOI": "10.1000/xyz"}) {
				t.Error("DOI accepted")
			}
		}
	}
	if !found {
		t.Fatal("pubmed not registered")
	}
	if _, err := Lookup(context.Background(), fakeFetcher{t: t}, map[string]string{"DOI": "x"}); err != nil {
		t.Errorf("empty lookup: %v", err)
	}
}

func TestNoData(t *testing.T) {
	f := fakeFetcher{t: t, body: "<html>down</html>"}
	if _, err := Lookup(context.Background(), f, map[string]string{"PMID": "20729678"}); err == nil {
		t.Fatal("want error")
	}
}

func TestErrorStatus(t *testing.T) {
	if _, err := Lookup(context.Background(), fakeFetcher{t: t, status: 500}, map[string]string{"PMID": "20729678"}); err == nil {
		t.Fatal("want error")
	}
}

func TestSplitIDs(t *testing.T) {
	got := splitIDs("123, 456;789")
	if strings.Join(got, "|") != "123|456|789" {
		t.Errorf("splitIDs = %v", got)
	}
}
