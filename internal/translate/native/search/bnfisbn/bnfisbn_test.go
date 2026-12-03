package bnfisbn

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
}

func (f fakeFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	f.t.Helper()
	parsed, err := url.Parse(req.URL)
	if err != nil {
		f.t.Fatalf("bad url %s: %v", req.URL, err)
	}
	if parsed.Host != "catalogue.bnf.fr" {
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	if parsed.Query().Get("operation") != "searchRetrieve" || parsed.Query().Get("version") != "1.2" {
		f.t.Fatalf("unexpected query %s", parsed.RawQuery)
	}
	query := parsed.Query().Get("query")
	start := strings.Index(query, `"`)
	isbn := strings.Trim(query[start+1:], `"`)
	raw, err := os.ReadFile(filepath.Join("testdata", isbn+".xml"))
	if err != nil {
		return nil, err
	}
	status := f.status
	if status == 0 {
		status = 200
	}
	return &translate.HTTPResponse{Status: status, StatusText: "200 OK", URL: req.URL, Text: string(raw)}, nil
}

func lookup(t *testing.T, isbn string) []translate.Item {
	t.Helper()
	items, err := Lookup(context.Background(), fakeFetcher{t: t}, map[string]string{"ISBN": isbn})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatalf("%s: no items", isbn)
	}
	return items
}

func TestOkoda(t *testing.T) {
	item := lookup(t, "9782070652099")[0]
	checks := map[string]any{
		"itemType":       "book",
		"title":          "Le Petit Prince et Okoda",
		"date":           "2013",
		"language":       "fre",
		"publisher":      "Gallimard jeunesse",
		"place":          "Paris",
		"series":         "Le Petit Prince",
		"seriesNumber":   "16",
		"callNumber":     "809",
		"libraryCatalog": "BnF ISBN",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	if isbn, _ := item["ISBN"].(string); !strings.Contains(isbn, "065209") {
		t.Errorf("ISBN = %v", item["ISBN"])
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 1 {
		t.Fatalf("creators = %v", creators)
	}
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Quénot" || first["firstName"] != "Katherine" {
		t.Errorf("creator = %v", first)
	}
}

func TestAshkabaar(t *testing.T) {
	item := lookup(t, "9782070652082")[0]
	checks := map[string]any{
		"itemType":     "book",
		"title":        "Le Petit Prince et Ashkabaar",
		"date":         "2013",
		"publisher":    "Gallimard jeunesse",
		"seriesNumber": "15",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	abstract, _ := item["abstractNote"].(string)
	if !strings.Contains(abstract, "Sphérolites") {
		t.Errorf("abstract = %.80s", abstract)
	}
}

func TestNoRecords(t *testing.T) {
	empty := emptyFetcher{}
	items, err := Lookup(context.Background(), empty, map[string]string{"ISBN": "9788437604947"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Errorf("items = %v", items)
	}
}

type emptyFetcher struct{}

func (emptyFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	return &translate.HTTPResponse{
		Status: 200,
		Text:   `<?xml version="1.0" encoding="UTF-8"?><srw:searchRetrieveResponse xmlns:srw="http://www.loc.gov/zing/srw/"><srw:numberOfRecords>0</srw:numberOfRecords><srw:records/></srw:searchRetrieveResponse>`,
	}, nil
}

func TestAcceptsAndRegistration(t *testing.T) {
	found := false
	for _, s := range native.Searches() {
		if s.ID == id {
			found = true
			if s.Priority != 98 || s.Label != "BnF ISBN" {
				t.Errorf("search = %+v", s)
			}
			if !s.Accepts(map[string]string{"ISBN": "978-2-07-065209-9"}) {
				t.Error("ISBN not accepted")
			}
			if s.Accepts(map[string]string{"ISBN": "9782070652090"}) {
				t.Error("invalid ISBN accepted")
			}
		}
	}
	if !found {
		t.Fatal("bnf isbn not registered")
	}
}

func TestErrorStatus(t *testing.T) {
	if _, err := Lookup(context.Background(), fakeFetcher{t: t, status: 503}, map[string]string{"ISBN": "9782070652099"}); err == nil {
		t.Fatal("want error")
	}
}
