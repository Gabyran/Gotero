package ndlisbn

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
	if parsed.Host != "ndlsearch.ndl.go.jp" {
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	isbn := parsed.Query().Get("isbn")
	if isbn == "" || parsed.Query().Get("cnt") != "5" {
		f.t.Fatalf("unexpected query %s", parsed.RawQuery)
	}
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

func TestHongLouMeng(t *testing.T) {
	item := lookup(t, "9787020002207")[0]
	checks := map[string]any{
		"itemType":       "book",
		"title":          "紅楼夣",
		"publisher":      "人民文学出版社",
		"date":           "2008",
		"ISBN":           "9787020002207",
		"libraryCatalog": "National Diet Library ISBN",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) == 0 {
		t.Fatal("no creators")
	}
	person, _ := creators[1].(map[string]any)
	if person["lastName"] != "曹" || person["firstName"] != "雪芹" {
		t.Errorf("creator = %v", person)
	}
}

func TestBaiNianGuDu(t *testing.T) {
	item := lookup(t, "9787544253994")[0]
	checks := map[string]any{
		"title":     "百年孤独",
		"publisher": "南海出版",
		"date":      "2011",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	person, _ := creators[0].(map[string]any)
	if person["lastName"] != "García Márquez" || person["firstName"] != "Gabriel" {
		t.Errorf("creator = %v", person)
	}
}

func TestXianDaiWenXue(t *testing.T) {
	item := lookup(t, "9787301347775")[0]
	checks := map[string]any{
		"title":     "中国现代文学三十年",
		"publisher": "北京大学出版社",
		"date":      "2024",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 3 {
		t.Fatalf("creators = %v", creators)
	}
	person, _ := creators[0].(map[string]any)
	if person["lastName"] != "钱" || person["firstName"] != "理群" {
		t.Errorf("creator = %v", person)
	}
}

type emptyFetcher struct{}

func (emptyFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	return &translate.HTTPResponse{Status: 200, Text: `<?xml version="1.0"?><rss><channel><title>x</title></channel></rss>`}, nil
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
		if s.Priority != 104 || s.Label != label {
			t.Errorf("search = %+v", s)
		}
		if !s.Accepts(map[string]string{"ISBN": "978-7-301-34777-5"}) {
			t.Error("ISBN not accepted")
		}
		if s.Accepts(map[string]string{"ISBN": "9780306406158"}) {
			t.Error("invalid ISBN accepted")
		}
		return
	}
	t.Fatal("ndl isbn not registered")
}

func TestErrorStatus(t *testing.T) {
	if _, err := Lookup(context.Background(), fakeFetcher{t: t, status: 500}, map[string]string{"ISBN": "9787020002207"}); err == nil {
		t.Fatal("want error")
	}
}
