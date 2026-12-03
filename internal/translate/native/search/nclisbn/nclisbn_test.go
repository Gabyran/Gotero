package nclisbn

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

func TestMain(m *testing.M) {
	minInterval = 0
	os.Exit(m.Run())
}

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
	if parsed.Host != "opac.nlc.cn" {
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	if parsed.Query().Get("find_code") != "ISB" || parsed.Query().Get("local_base") != "NLC01" {
		f.t.Fatalf("unexpected query %s", parsed.RawQuery)
	}
	isbn := parsed.Query().Get("request")
	raw, err := os.ReadFile(filepath.Join("testdata", isbn+".html"))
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

func creatorList(item translate.Item) []map[string]any {
	raw, _ := item["creators"].([]any)
	var out []map[string]any
	for _, entry := range raw {
		if person, ok := entry.(map[string]any); ok {
			out = append(out, person)
		}
	}
	return out
}

func TestHongLouMeng(t *testing.T) {
	item := lookup(t, "9787020002207")[0]
	checks := map[string]any{
		"itemType":       "book",
		"title":          "红楼梦",
		"publisher":      "人民文学出版社",
		"place":          "北京",
		"date":           "2022",
		"edition":        "4版",
		"series":         "中国古典文学读本丛书",
		"numPages":       "1605",
		"callNumber":     "I242.47",
		"language":       "zh",
		"ISBN":           "9787020002207",
		"libraryCatalog": "National Library of China ISBN",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators := creatorList(item)
	if len(creators) < 2 || creators[0]["name"] != "曹雪芹" || creators[0]["creatorType"] != "author" {
		t.Fatalf("creators = %v", creators)
	}
	if creators[1]["name"] != "无名氏" || creators[1]["creatorType"] != "author" {
		t.Errorf("second creator = %v", creators[1])
	}
}

func TestBaiNianGuDuWithTranslator(t *testing.T) {
	item := lookup(t, "9787544253994")[0]
	checks := map[string]any{
		"title":     "百年孤独",
		"publisher": "南海出版公司",
		"place":     "海口",
		"date":      "2011",
		"numPages":  "360",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators := creatorList(item)
	if len(creators) != 2 {
		t.Fatalf("creators = %v", creators)
	}
	if creators[0]["name"] != "加西亚·马尔克斯" || creators[0]["creatorType"] != "author" {
		t.Errorf("author = %v", creators[0])
	}
	if creators[1]["name"] != "范晔" || creators[1]["creatorType"] != "translator" {
		t.Errorf("translator = %v", creators[1])
	}
}

func TestSpanishLiteratureSurvey(t *testing.T) {
	item := lookup(t, "9787521349047")[0]
	checks := map[string]any{
		"title":     "西班牙语文学经典汉译评析",
		"publisher": "外语教学与研究出版社",
		"date":      "2023",
		"numPages":  "306",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	summary, _ := item["abstractNote"].(string)
	if !strings.Contains(summary, "西班牙文学") {
		t.Errorf("abstractNote = %q", summary)
	}
	if len(creatorList(item)) == 0 {
		t.Error("no creators")
	}
}

type flakyFetcher struct {
	t    *testing.T
	call int
}

func (f *flakyFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	f.call++
	if f.call == 1 {
		return nil, errors.New("connection reset")
	}
	return fakeFetcher{t: f.t}.Do(ctx, req)
}

func TestRetryOnTransportError(t *testing.T) {
	fetch := &flakyFetcher{t: t}
	items, err := Lookup(context.Background(), fetch, map[string]string{"ISBN": "9787020002207"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatal("no items after retry")
	}
	if fetch.call != 2 {
		t.Errorf("calls = %d", fetch.call)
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
		if s.Priority != 105 || s.Label != label {
			t.Errorf("search = %+v", s)
		}
		if !s.Accepts(map[string]string{"ISBN": "978-7-02-000220-7"}) {
			t.Error("ISBN not accepted")
		}
		if s.Accepts(map[string]string{"ISBN": "9780306406158"}) {
			t.Error("invalid ISBN accepted")
		}
		if s.Accepts(map[string]string{"ISBN": "9788437604947"}) {
			t.Error("non-Chinese ISBN accepted")
		}
		return
	}
	t.Fatal("nlc isbn not registered")
}

func TestErrorStatus(t *testing.T) {
	if _, err := Lookup(context.Background(), fakeFetcher{t: t, status: 500}, map[string]string{"ISBN": "9787020002207"}); err == nil {
		t.Fatal("want error")
	}
}
