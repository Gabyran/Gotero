package gbooksisbn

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
	t   *testing.T
	api string
}

func (f fakeFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	f.t.Helper()
	parsed, err := url.Parse(req.URL)
	if err != nil {
		f.t.Fatalf("bad url %s: %v", req.URL, err)
	}
	switch parsed.Host {
	case "www.googleapis.com":
		if f.api == "quota" {
			return &translate.HTTPResponse{Status: 429, StatusText: "Too Many Requests", Text: `{"error":{"code":429,"message":"Quota exceeded"}}`}, nil
		}
		return &translate.HTTPResponse{Status: 200, StatusText: "OK", Text: f.api}, nil
	case "books.google.com":
		isbn := strings.TrimPrefix(parsed.Query().Get("q"), "isbn:")
		raw, err := os.ReadFile(filepath.Join("testdata", isbn+".xml"))
		if err != nil {
			return &translate.HTTPResponse{Status: 200, Text: `<?xml version="1.0"?><feed><title>x</title></feed>`}, nil
		}
		return &translate.HTTPResponse{Status: 200, StatusText: "OK", URL: req.URL, Text: string(raw)}, nil
	}
	f.t.Fatalf("unexpected host %s", parsed.Host)
	return nil, nil
}

func lookupItems(t *testing.T, isbn string) []translate.Item {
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

func TestOrientalism(t *testing.T) {
	item := lookupItems(t, "9780394740676")[0]
	checks := map[string]any{
		"itemType":       "book",
		"title":          "Orientalism",
		"publisher":      "Vintage",
		"date":           "1979",
		"numPages":       "433",
		"ISBN":           "9780394740676",
		"libraryCatalog": "Google Books ISBN",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 1 {
		t.Fatalf("creators = %v", creators)
	}
	person, _ := creators[0].(map[string]any)
	if person["lastName"] != "Said" || person["firstName"] != "Edward W." {
		t.Errorf("creator = %v", person)
	}
}

func TestDialogicImagination(t *testing.T) {
	item := lookupItems(t, "9780292715349")[0]
	checks := map[string]any{
		"title":     "The Dialogic Imagination: Four Essays",
		"publisher": "University of Texas Press",
		"date":      "1981",
		"numPages":  "480",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	person, _ := creators[0].(map[string]any)
	if person["lastName"] != "Bakhtin" || person["firstName"] != "M. M." {
		t.Errorf("creator = %v", person)
	}
}

func TestCienAnosCatedra(t *testing.T) {
	item := lookupItems(t, "9788437604947")[0]
	checks := map[string]any{
		"title":     "Cien años de soledad",
		"publisher": "Lectorum Publications",
		"date":      "1984",
		"numPages":  "570",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
}

const apiBody = `{"totalItems":1,"items":[{"volumeInfo":{"title":"Cien años de soledad","subtitle":"edición conmemorativa","authors":["Gabriel García Márquez"],"publisher":"Real Academia Española","publishedDate":"2007-03-15","pageCount":609,"language":"es"}}]}`

func TestAPIWithInjectedKey(t *testing.T) {
	APIKey = func() string { return "test-key" }
	defer func() { APIKey = nil }()
	items, err := Lookup(context.Background(), fakeFetcher{t: t, api: apiBody}, map[string]string{"ISBN": "9788437604947"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatal("no items")
	}
	item := items[0]
	checks := map[string]any{
		"title":     "Cien años de soledad: edición conmemorativa",
		"publisher": "Real Academia Española",
		"date":      "2007",
		"numPages":  "609",
		"language":  "es",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	person, _ := creators[0].(map[string]any)
	if person["lastName"] != "Márquez" {
		t.Errorf("creator = %v", person)
	}
}

func TestQuotaFallsBackToFeed(t *testing.T) {
	APIKey = func() string { return "test-key" }
	defer func() { APIKey = nil }()
	items, err := Lookup(context.Background(), fakeFetcher{t: t, api: "quota"}, map[string]string{"ISBN": "9780394740676"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 || items[0]["title"] != "Orientalism" {
		t.Fatalf("items = %v", items)
	}
}

func TestNoRecords(t *testing.T) {
	items, err := Lookup(context.Background(), fakeFetcher{t: t}, map[string]string{"ISBN": "9780000000002"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Errorf("items = %v", items)
	}
}

func TestAccepts(t *testing.T) {
	for _, s := range native.Searches() {
		if s.ID != id {
			continue
		}
		if s.Priority != 100 || s.Label != label {
			t.Errorf("search = %+v", s)
		}
		if !s.Accepts(map[string]string{"ISBN": "978-0-394-74067-6"}) {
			t.Error("ISBN not accepted")
		}
		if s.Accepts(map[string]string{"ISBN": "9780306406158"}) {
			t.Error("invalid ISBN accepted")
		}
		return
	}
	t.Fatal("google books isbn not registered")
}

func TestErrorStatus(t *testing.T) {
	broken := brokenFetcher{}
	if _, err := Lookup(context.Background(), broken, map[string]string{"ISBN": "9780394740676"}); err == nil {
		t.Fatal("want error")
	}
}

type brokenFetcher struct{}

func (brokenFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	return &translate.HTTPResponse{Status: 500, StatusText: "Internal Server Error", Text: "boom"}, nil
}
