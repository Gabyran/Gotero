package openlibisbn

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
	if parsed.Host != "openlibrary.org" {
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	isbn := strings.TrimPrefix(parsed.Query().Get("bibkeys"), "ISBN:")
	if isbn == "" || parsed.Query().Get("jscmd") != "data" {
		f.t.Fatalf("unexpected query %s", parsed.RawQuery)
	}
	raw, err := os.ReadFile(filepath.Join("testdata", isbn+".json"))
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

func TestLaberinto(t *testing.T) {
	item := lookup(t, "9788437633992")[0]
	checks := map[string]any{
		"itemType":       "book",
		"title":          "El laberinto de la soledad",
		"publisher":      "Ediciones Cátedra",
		"date":           "2015",
		"numPages":       "608",
		"libraryCatalog": "Open Library ISBN",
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
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Paz" || first["firstName"] != "Octavio" {
		t.Errorf("creator = %v", first)
	}
}

func TestCienAnosArgentine(t *testing.T) {
	item := lookup(t, "9789502513072")[0]
	checks := map[string]any{
		"title":     "Cien años de soledad: una interpretación",
		"publisher": "Centro Editor de América Latina",
		"place":     "Buenos Aires",
		"date":      "1985",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Ludmer" || first["firstName"] != "Josefina" {
		t.Errorf("creator = %v", first)
	}
}

func TestRayuelaColombia(t *testing.T) {
	item := lookup(t, "9789583008054")[0]
	checks := map[string]any{
		"title":     "Rayuela",
		"publisher": "Panamericana Editorial",
		"date":      "2003",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
}

func TestNoEntry(t *testing.T) {
	items, err := Lookup(context.Background(), emptyFetcher{}, map[string]string{"ISBN": "9789684060234"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Errorf("items = %v", items)
	}
}

type emptyFetcher struct{}

func (emptyFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	return &translate.HTTPResponse{Status: 200, Text: `{"ISBN:9789684060234": {}}`}, nil
}

func TestAccepts(t *testing.T) {
	for _, s := range native.Searches() {
		if s.ID != id {
			continue
		}
		if s.Priority != 101 || s.Label != label {
			t.Errorf("search = %+v", s)
		}
		if !s.Accepts(map[string]string{"ISBN": "978-84-376-3399-2"}) {
			t.Error("ISBN not accepted")
		}
		if s.Accepts(map[string]string{"ISBN": "9780306406158"}) {
			t.Error("invalid ISBN accepted")
		}
		return
	}
	t.Fatal("open library isbn not registered")
}

func TestErrorStatus(t *testing.T) {
	if _, err := Lookup(context.Background(), fakeFetcher{t: t, status: 500}, map[string]string{"ISBN": "9788437633992"}); err == nil {
		t.Fatal("want error")
	}
}
