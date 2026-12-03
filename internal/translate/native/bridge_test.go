package native

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"gotero/internal/translate"
)

func TestBridgeImportExport(t *testing.T) {
	Register(Format{
		ID:       "test-format",
		Label:    "Test",
		Target:   "tst",
		Priority: 100,
		Detect:   func(text string) bool { return strings.HasPrefix(text, "TEST:") },
		Import: func(ctx context.Context, in ImportInput) (*ImportOutput, error) {
			return &ImportOutput{Items: []translate.Item{{"itemType": "book", "title": strings.TrimPrefix(in.Text, "TEST:")}}}, nil
		},
		Export: func(ctx context.Context, in ExportInput) (string, error) {
			title, _ := in.Items[0]["title"].(string)
			return "TEST:" + title, nil
		},
	})
	svc := NewService(nil)
	ctx := context.Background()
	res, err := svc.ImportString(ctx, "TEST:hello", translate.ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0]["title"] != "hello" || res.Translator.TranslatorID != "test-format" {
		t.Fatalf("unexpected import result: %+v", res)
	}
	out, err := svc.Export(ctx, res.Items, translate.ExportOptions{TranslatorID: "test-format"})
	if err != nil {
		t.Fatal(err)
	}
	if string(out.Data) != "TEST:hello" {
		t.Fatalf("unexpected export: %s", out.Data)
	}
	if _, err := svc.ImportString(ctx, "nothing", translate.ImportOptions{}); !errors.Is(err, translate.ErrNoTranslator) {
		t.Fatalf("want ErrNoTranslator, got %v", err)
	}
	if _, err := svc.Export(ctx, res.Items, translate.ExportOptions{TranslatorID: "nope"}); !errors.Is(err, translate.ErrUnknownTranslator) {
		t.Fatalf("want ErrUnknownTranslator, got %v", err)
	}
}

func TestOrderSearchesByISBNPrefix(t *testing.T) {
	list := []Search{
		{ID: searchIDLOC, Priority: 97},
		{ID: searchIDNationalLib, Priority: 105},
		{ID: searchIDBNE, Priority: 102},
		{ID: searchIDOpenLibrary, Priority: 101},
	}
	cases := []struct {
		isbn  string
		first string
	}{
		{"9787020002207", searchIDNationalLib},
		{"978-5-0000-0000-0", ""},
		{"9788437604947", searchIDBNE},
		{"9780521779241", searchIDLOC},
		{"9781844670864", searchIDLOC},
		{"9786071668882", searchIDBNE},
		{"9789502513072", searchIDBNE},
		{"9789583008054", searchIDBNE},
		{"9785555555555", searchIDLOC},
	}
	for _, c := range cases {
		got := orderSearches(list, isbnKey(map[string]string{"ISBN": c.isbn}))
		if c.first == "" {
			if len(got) != len(list) {
				t.Fatalf("%s: length changed", c.isbn)
			}
			for i := range got {
				if got[i].ID != list[i].ID {
					t.Errorf("%s: order changed at %d: %s", c.isbn, i, got[i].ID)
				}
			}
			continue
		}
		if got[0].ID != c.first {
			t.Errorf("%s: first = %s want %s", c.isbn, got[0].ID, c.first)
		}
	}
	if list[0].ID != searchIDLOC || list[1].ID != searchIDNationalLib {
		t.Error("input list mutated")
	}
}

func TestIsbnKey(t *testing.T) {
	cases := map[string]string{
		"978-7-02-000220-7": "9787020002207",
		"84-376-0494-X":     "978843760494",
		"9787020002207":     "9787020002207",
		"abc":               "",
	}
	for raw, want := range cases {
		if got := isbnKey(map[string]string{"ISBN": raw}); got != want {
			t.Errorf("isbnKey(%q) = %q want %q", raw, got, want)
		}
	}
}

type chainFetcher struct {
	alpha string
	beta  string
	calls map[string]int
}

func (f *chainFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	switch {
	case strings.Contains(req.URL, "https://alpha.example/"):
		f.calls["alpha"]++
		return &translate.HTTPResponse{Status: 200, StatusText: "OK", URL: req.URL, Text: f.alpha}, nil
	case strings.Contains(req.URL, "https://beta.example/"):
		f.calls["beta"]++
		return &translate.HTTPResponse{Status: 200, StatusText: "OK", URL: req.URL, Text: f.beta}, nil
	}
	return &translate.HTTPResponse{Status: 404, StatusText: "Not Found", URL: req.URL}, nil
}

func chainLookup(host string) func(context.Context, Fetcher, map[string]string) ([]translate.Item, error) {
	return func(ctx context.Context, fetch Fetcher, identifier map[string]string) ([]translate.Item, error) {
		res, err := fetch.Do(ctx, translate.HTTPRequest{Method: "GET", URL: "https://" + host + ".example/isbn/" + identifier["ISBN"]})
		if err != nil {
			return nil, err
		}
		var item map[string]any
		if err := json.Unmarshal([]byte(res.Text), &item); err != nil {
			return nil, err
		}
		return []translate.Item{item}, nil
	}
}

var chainOnce sync.Once

func registerChainSearches() {
	chainOnce.Do(func() {
		accept := func(identifier map[string]string) bool {
			return identifier["ISBN"] == "9785000000007"
		}
		RegisterSearch(Search{ID: "test-chain-alpha", Label: "Alpha ISBN", Priority: 120, Accepts: accept, Lookup: chainLookup("alpha")})
		RegisterSearch(Search{ID: "test-chain-beta", Label: "Beta ISBN", Priority: 121, Accepts: accept, Lookup: chainLookup("beta")})
	})
}

func TestLookupFillsMissingFields(t *testing.T) {
	registerChainSearches()
	fetch := &chainFetcher{
		alpha: `{"itemType":"book","title":"Libro","creators":[{"lastName":"Paz","firstName":"Octavio","creatorType":"author"}],"date":"1984"}`,
		beta:  `{"itemType":"book","title":"Otro","publisher":"Cátedra","place":"Madrid","date":"2001","numPages":"493","ISBN":"9780000000002"}`,
	}
	svc := NewService(fetch)
	res, err := svc.Lookup(context.Background(), "ISBN 9785000000007")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("items = %v", res.Items)
	}
	item := res.Items[0]
	if item["title"] != "Libro" || item["publisher"] != "Cátedra" || item["place"] != "Madrid" {
		t.Errorf("item = %v", item)
	}
	if item["date"] != "1984" {
		t.Errorf("date overwritten: %v", item["date"])
	}
	if item["numPages"] != "493" {
		t.Errorf("numPages = %v", item["numPages"])
	}
	if fetch.calls["alpha"] != 1 || fetch.calls["beta"] != 1 {
		t.Errorf("calls = %v", fetch.calls)
	}
	seen := map[string]bool{}
	for _, ref := range res.Translators {
		seen[ref.TranslatorID] = true
	}
	if !seen["test-chain-alpha"] || !seen["test-chain-beta"] {
		t.Errorf("translators = %v", res.Translators)
	}
}

func TestLookupStopsWhenComplete(t *testing.T) {
	registerChainSearches()
	fetch := &chainFetcher{
		alpha: `{"itemType":"book","title":"Libro","publisher":"Alfaguara","date":"2016","creators":[{"lastName":"Vargas Llosa","firstName":"Mario","creatorType":"author"}]}`,
		beta:  `{"itemType":"book","title":"Otro","publisher":"Beta"}`,
	}
	svc := NewService(fetch)
	res, err := svc.Lookup(context.Background(), "9785000000007")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0]["publisher"] != "Alfaguara" {
		t.Fatalf("items = %v", res.Items)
	}
	if fetch.calls["beta"] != 0 {
		t.Errorf("beta called %d times", fetch.calls["beta"])
	}
}

func TestLookupFillsMissingCreators(t *testing.T) {
	registerChainSearches()
	fetch := &chainFetcher{
		alpha: `{"itemType":"book","title":"Libro","publisher":"Alfaguara","date":"2016"}`,
		beta:  `{"itemType":"book","title":"Otro","creators":[{"lastName":"Vargas Llosa","firstName":"Mario","creatorType":"author"}]}`,
	}
	svc := NewService(fetch)
	res, err := svc.Lookup(context.Background(), "9785000000007")
	if err != nil {
		t.Fatal(err)
	}
	creators, _ := res.Items[0]["creators"].([]any)
	if len(creators) != 1 {
		t.Fatalf("creators = %v", res.Items[0]["creators"])
	}
	person, _ := creators[0].(map[string]any)
	if person["lastName"] != "Vargas Llosa" {
		t.Errorf("creator = %v", person)
	}
	if fetch.calls["beta"] != 1 {
		t.Errorf("calls = %v", fetch.calls)
	}
}

type countingFetcher struct {
	calls int
}

func (f *countingFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	if !strings.Contains(req.URL, "https://cache.example/") {
		return &translate.HTTPResponse{Status: 404, StatusText: "Not Found", URL: req.URL}, nil
	}
	f.calls++
	return &translate.HTTPResponse{Status: 200, StatusText: "OK", URL: req.URL, Text: `{"itemType":"book","title":"Cacheado","publisher":"Editorial","date":"2020","creators":[{"lastName":"Paz","firstName":"Octavio","creatorType":"author"}]}`}, nil
}

var cacheOnce sync.Once

func registerCacheSearch() {
	cacheOnce.Do(func() {
		RegisterSearch(Search{
			ID:       "test-cache-isbn",
			Label:    "Cache ISBN",
			Priority: 130,
			Accepts: func(identifier map[string]string) bool {
				return identifier["ISBN"] == "9785000000120"
			},
			Lookup: func(ctx context.Context, fetch Fetcher, identifier map[string]string) ([]translate.Item, error) {
				if _, err := fetch.Do(ctx, translate.HTTPRequest{Method: "GET", URL: "https://cache.example/isbn/" + identifier["ISBN"]}); err != nil {
					return nil, err
				}
				return []translate.Item{{"itemType": "book", "title": "Cacheado", "publisher": "Editorial", "date": "2020", "creators": []any{map[string]any{"lastName": "Paz", "firstName": "Octavio", "creatorType": "author"}}}}, nil
			},
		})
	})
}

func TestISBNLookupCache(t *testing.T) {
	registerCacheSearch()
	fetch := &countingFetcher{}
	b := NewBridge(fetch)
	raw := []byte(`{"identifier":"ISBN 9785000000120"}`)
	first, err := b.lookup(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.lookup(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	if fetch.calls != 1 {
		t.Fatalf("calls = %d", fetch.calls)
	}
	res, ok := first.(translate.LookupResult)
	if !ok || len(res.Items) != 1 || res.Items[0]["title"] != "Cacheado" {
		t.Fatalf("result = %+v", first)
	}
	b.mu.Lock()
	e := b.isbnCache["9785000000120"]
	e.at = time.Now().Add(-2 * time.Hour)
	b.isbnCache["9785000000120"] = e
	b.mu.Unlock()
	if _, err := b.lookup(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	if fetch.calls != 2 {
		t.Fatalf("expired cache still used: calls = %d", fetch.calls)
	}
}
