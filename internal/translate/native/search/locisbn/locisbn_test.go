package locisbn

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
	if parsed.Host != "lx2.loc.gov" {
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	if parsed.Query().Get("operation") != "searchRetrieve" || parsed.Query().Get("maximumRecords") != "1" {
		f.t.Fatalf("unexpected query %s", parsed.RawQuery)
	}
	isbn := strings.TrimPrefix(parsed.Query().Get("query"), "bath.ISBN=^")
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

func TestCambridgeCompanion(t *testing.T) {
	items := lookup(t, "9780521779241")
	item := items[0]
	checks := map[string]any{
		"itemType":       "book",
		"title":          "The Cambridge companion to Adam Smith",
		"date":           "2006",
		"publisher":      "Cambridge University Press",
		"place":          "Cambridge ; New York",
		"numPages":       "409",
		"series":         "Cambridge companions to philosophy",
		"callNumber":     "B1545.Z7 C36 2006",
		"libraryCatalog": "Library of Congress ISBN",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	isbn, _ := item["ISBN"].(string)
	if !strings.Contains(isbn, "9780521779241") {
		t.Errorf("ISBN = %v", item["ISBN"])
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 1 {
		t.Fatalf("creators = %v", creators)
	}
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Haakonssen" || first["firstName"] != "Knud" || first["creatorType"] != "editor" {
		t.Errorf("creator = %v", first)
	}
	if len(items) != 2 || items[1]["itemType"] != "note" {
		t.Errorf("notes = %v", items[1:])
	}
}

func TestCrimeAndPunishment(t *testing.T) {
	item := lookup(t, "9780140449136")[0]
	checks := map[string]any{
		"itemType":  "book",
		"title":     "Crime and punishment",
		"date":      "2003",
		"publisher": "Penguin",
		"place":     "London ; New York",
		"numPages":  "671",
		"edition":   "Rev. ed.",
		"language":  "eng",
		"series":    "Penguin classics",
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
	if first["lastName"] != "Dostoyevsky" || first["firstName"] != "Fyodor" {
		t.Errorf("creator = %v", first)
	}
}

type emptyFetcher struct{}

func (emptyFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	return &translate.HTTPResponse{
		Status: 200,
		Text:   `<?xml version="1.0"?><zs:searchRetrieveResponse xmlns:zs="http://www.loc.gov/zing/srw/"><zs:numberOfRecords>0</zs:numberOfRecords><zs:records/></zs:searchRetrieveResponse>`,
	}, nil
}

func TestNoRecords(t *testing.T) {
	items, err := Lookup(context.Background(), emptyFetcher{}, map[string]string{"ISBN": "9787101003048"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Errorf("items = %v", items)
	}
}

func TestAccepts(t *testing.T) {
	found := false
	for _, s := range native.Searches() {
		if s.ID == id {
			found = true
			if s.Priority != 97 || s.Label != "Library of Congress ISBN" {
				t.Errorf("search = %+v", s)
			}
			if !s.Accepts(map[string]string{"ISBN": "978-0-521-77924-1"}) {
				t.Error("ISBN not accepted")
			}
			if s.Accepts(map[string]string{"ISBN": "9780306406158"}) {
				t.Error("invalid ISBN accepted")
			}
			if s.Accepts(map[string]string{"DOI": "10.1000/xyz"}) {
				t.Error("DOI accepted")
			}
		}
	}
	if !found {
		t.Fatal("loc isbn not registered")
	}
}

func TestErrorStatus(t *testing.T) {
	if _, err := Lookup(context.Background(), fakeFetcher{t: t, status: 500}, map[string]string{"ISBN": "9780521779241"}); err == nil {
		t.Fatal("want error")
	}
}
