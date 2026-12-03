package harvardisbn

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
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
	if parsed.Host != "api.lib.harvard.edu" {
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	isbn := parsed.Query().Get("identifier")
	if isbn == "" || parsed.Query().Get("limit") != "1" {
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

func TestBaiNianGuDu(t *testing.T) {
	item := lookup(t, "9787544253994")[0]
	checks := map[string]any{
		"title":          "百年孤独",
		"publisher":      "Nan hai chu ban gong si",
		"place":          "Haikou Shi",
		"date":           "2011",
		"numPages":       "360",
		"libraryCatalog": "Harvard LibraryCloud ISBN",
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
	if first["lastName"] != "García Márquez" || first["firstName"] != "Gabriel" {
		t.Errorf("creator = %v", first)
	}
}

func TestShiJi(t *testing.T) {
	item := lookup(t, "9787101003048")[0]
	checks := map[string]any{
		"title":     "史記",
		"publisher": "中華書局",
		"place":     "北京",
		"date":      "1982",
		"series":    "二十五史系列",
		"language":  "zh",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	if _, ok := item["creators"]; ok {
		t.Errorf("creators = %v", item["creators"])
	}
}

func TestCambridgeCompanion(t *testing.T) {
	item := lookup(t, "9780521779241")[0]
	checks := map[string]any{
		"title":     "Cambridge companion to Adam Smith",
		"publisher": "Cambridge University Press",
		"place":     "New York",
		"date":      "2006",
		"numPages":  "409",
		"series":    "Cambridge companions to philosophy",
		"language":  "en",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Haakonssen" || first["firstName"] != "Knud" {
		t.Errorf("creator = %v", first)
	}
}

type emptyFetcher struct{}

func (emptyFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	return &translate.HTTPResponse{Status: 200, Text: `{"pagination":{"numFound":0,"query":"x"},"items":null}`}, nil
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
		if s.Priority != 103 || s.Label != label {
			t.Errorf("search = %+v", s)
		}
		if !s.Accepts(map[string]string{"ISBN": "978-7-5442-5399-4"}) {
			t.Error("ISBN not accepted")
		}
		if s.Accepts(map[string]string{"ISBN": "9780306406158"}) {
			t.Error("invalid ISBN accepted")
		}
		return
	}
	t.Fatal("harvard isbn not registered")
}

func TestErrorStatus(t *testing.T) {
	if _, err := Lookup(context.Background(), fakeFetcher{t: t, status: 500}, map[string]string{"ISBN": "9787544253994"}); err == nil {
		t.Fatal("want error")
	}
}
