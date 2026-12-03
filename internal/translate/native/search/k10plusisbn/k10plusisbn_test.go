package k10plusisbn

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
	if parsed.Host != "sru.k10plus.de" {
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	if parsed.Query().Get("operation") != "searchRetrieve" || parsed.Query().Get("maximumRecords") != "1" {
		f.t.Fatalf("unexpected query %s", parsed.RawQuery)
	}
	isbn := strings.TrimPrefix(parsed.Query().Get("query"), "pica.isb=")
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

func TestChineseBook(t *testing.T) {
	item := lookup(t, "9787101003048")[0]
	checks := map[string]any{
		"itemType":       "book",
		"title":          "Shi ji",
		"date":           "1982",
		"language":       "chi",
		"publisher":      "Zhong hua shu ju",
		"place":          "Bei jing",
		"numPages":       "10",
		"libraryCatalog": "K10plus ISBN",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	if isbn, _ := item["ISBN"].(string); !strings.HasPrefix(isbn, "9787101003048") {
		t.Errorf("ISBN = %v", item["ISBN"])
	}
	abstract, _ := item["abstractNote"].(string)
	if !strings.Contains(abstract, "史記") {
		t.Errorf("abstract = %.80s", abstract)
	}
	creators, _ := item["creators"].([]any)
	if len(creators) == 0 {
		t.Fatal("no creators")
	}
	if tags, ok := item["tags"].([]any); ok && len(tags) != 0 {
		t.Errorf("tags = %v", tags)
	}
}

func TestSpanishBook(t *testing.T) {
	item := lookup(t, "9788437604947")[0]
	checks := map[string]any{
		"itemType":     "book",
		"title":        "Cien años de soledad",
		"date":         "2023",
		"language":     "spa",
		"publisher":    "Cátedra",
		"place":        "Madrid",
		"numPages":     "550",
		"series":       "Letras hispánicas",
		"seriesNumber": "215",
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
	second, _ := creators[1].(map[string]any)
	if second["lastName"] != "Joset" || second["firstName"] != "Jacques" {
		t.Errorf("creator = %v", second)
	}
	if item["callNumber"] != "" {
		t.Errorf("callNumber = %v", item["callNumber"])
	}
}

func TestISBN10(t *testing.T) {
	item := lookup(t, "3866882408")[0]
	if item["title"] != "Bilinguale Lexik" {
		t.Errorf("title = %v", item["title"])
	}
	if isbn, _ := item["ISBN"].(string); !strings.HasPrefix(isbn, "3866882408") {
		t.Errorf("ISBN = %v", item["ISBN"])
	}
	if item["DOI"] != "10.3726/b11976" {
		t.Errorf("DOI = %v", item["DOI"])
	}
}

func TestAccepts(t *testing.T) {
	found := false
	for _, s := range native.Searches() {
		if s.ID == id {
			found = true
			if s.Priority != 99 || s.Label != "K10plus ISBN" {
				t.Errorf("search = %+v", s)
			}
			if !s.Accepts(map[string]string{"ISBN": "978-3-8370-9314-8"}) {
				t.Error("ISBN not accepted")
			}
			if s.Accepts(map[string]string{"ISBN": "3866882409"}) {
				t.Error("invalid ISBN accepted")
			}
		}
	}
	if !found {
		t.Fatal("k10plus isbn not registered")
	}
}

func TestErrorStatus(t *testing.T) {
	if _, err := Lookup(context.Background(), fakeFetcher{t: t, status: 500}, map[string]string{"ISBN": "9787101003048"}); err == nil {
		t.Fatal("want error")
	}
}
