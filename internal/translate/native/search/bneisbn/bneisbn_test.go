package bneisbn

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
	if parsed.Host != "catalogo.bne.es" {
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	query := parsed.Query().Get("query")
	if !strings.HasPrefix(query, "alma.isbn=") || parsed.Query().Get("operation") != "searchRetrieve" {
		f.t.Fatalf("unexpected query %s", parsed.RawQuery)
	}
	isbn := strings.TrimPrefix(query, "alma.isbn=")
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

func creator(item translate.Item) map[string]any {
	creators, _ := item["creators"].([]any)
	if len(creators) == 0 {
		return nil
	}
	first, _ := creators[0].(map[string]any)
	return first
}

func TestCienAnosCatedra(t *testing.T) {
	item := lookup(t, "9788437604947")[0]
	checks := map[string]any{
		"itemType":       "book",
		"title":          "Cien años de soledad",
		"publisher":      "Cátedra",
		"place":          "Madrid",
		"date":           "1984",
		"numPages":       "493",
		"series":         "Letras hispánicas",
		"ISBN":           "9788437604947",
		"libraryCatalog": "Biblioteca Nacional de España ISBN",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	first := creator(item)
	if first["lastName"] != "García Márquez" || first["firstName"] != "Gabriel" {
		t.Errorf("creator = %v", first)
	}
}

func TestLaberintoFCE(t *testing.T) {
	item := lookup(t, "9786071668882")[0]
	checks := map[string]any{
		"title":     "El laberinto de la soledad",
		"publisher": "Fondo de Cultura Económico",
		"place":     "Ciudad de México",
		"date":      "2020",
		"edition":   "Quinta edición (21 para el 21), 2020",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	first := creator(item)
	if first["lastName"] != "Paz" || first["firstName"] != "Octavio" {
		t.Errorf("creator = %v", first)
	}
}

func TestCiudadYPerros(t *testing.T) {
	item := lookup(t, "9788420420769")[0]
	checks := map[string]any{
		"title":     "La ciudad y los perros",
		"publisher": "Alfaguara",
		"place":     "Barcelona",
		"date":      "2016",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	first := creator(item)
	if first["lastName"] != "Vargas Llosa" || first["firstName"] != "Mario" {
		t.Errorf("creator = %v", first)
	}
}

type emptyFetcher struct{}

func (emptyFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	return &translate.HTTPResponse{Status: 200, Text: `<?xml version="1.0"?><sru:searchRetrieveResponse xmlns:sru="http://www.loc.gov/zing/srw/"><sru:numberOfRecords>0</sru:numberOfRecords><sru:records/></sru:searchRetrieveResponse>`}, nil
}

func TestNoRecords(t *testing.T) {
	items, err := Lookup(context.Background(), emptyFetcher{}, map[string]string{"ISBN": "9789684060234"})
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
		if s.Priority != 102 || s.Label != label {
			t.Errorf("search = %+v", s)
		}
		if !s.Accepts(map[string]string{"ISBN": "978-84-376-0494-7"}) {
			t.Error("ISBN not accepted")
		}
		if s.Accepts(map[string]string{"ISBN": "9780306406158"}) {
			t.Error("invalid ISBN accepted")
		}
		if s.Accepts(map[string]string{"DOI": "10.1000/xyz"}) {
			t.Error("DOI accepted")
		}
		return
	}
	t.Fatal("bne isbn not registered")
}

func TestErrorStatus(t *testing.T) {
	if _, err := Lookup(context.Background(), fakeFetcher{t: t, status: 500}, map[string]string{"ISBN": "9788437604947"}); err == nil {
		t.Fatal("want error")
	}
}
