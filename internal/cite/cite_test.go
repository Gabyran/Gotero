package cite

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func readTestFile(path string) (string, error) {
	raw, err := os.ReadFile(path)
	return string(raw), err
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	out, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestDateParsing(t *testing.T) {
	parser, err := NewDateParser("en-US")
	if err != nil {
		t.Fatal(err)
	}
	spanish, err := NewDateParser("es-ES")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		Name   string
		Parser *DateParser
		Input  string
		Want   string
	}{
		{"iso", parser, "2015-05-28", `{"date-parts":[[2015,5,28]]}`},
		{"year", parser, "2016", `{"date-parts":[[2016]]}`},
		{"month-name", parser, "January 2015", `{"date-parts":[["2015",1]]}`},
		{"chinese", parser, "2020年1月5日", `{"date-parts":[["2020",1,5]]}`},
		{"chinese-issue", parser, "2019年第3期", `{"date-parts":[["2019"]]}`},
		{"us-date", parser, "5/13/2021", `{"date-parts":[["2021",5,13]]}`},
		{"es-date", spanish, "13.5.2021", `{"date-parts":[["2021",5,13]]}`},
		{"es-long", spanish, "5 de enero de 2020", `{"date-parts":[["2020",1,5]]}`},
		{"season", parser, "Summer 2021", `{"date-parts":[["2021"]],"season":"Summer"}`},
		{"edtf-range", parser, "1995-1996", `{"date-parts":[[1995],[1996]]}`},
		{"edtf-circa", parser, "circa 1990", `{"circa":true,"date-parts":[[1990]]}`},
		{"edtf-bce", parser, "100 BCE", `{"date-parts":[[-100]]}`},
		{"quoted", parser, "“vers 1230”", `{"literal":"vers 1230"}`},
		{"literal", parser, "n.d.", `{"literal":"n.d."}`},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.Name, func(t *testing.T) {
			got := mustJSON(t, testCase.Parser.DateToCSL(testCase.Input, false))
			if got != testCase.Want {
				t.Fatalf("%q: got %s want %s", testCase.Input, got, testCase.Want)
			}
		})
	}
}

func TestStyleParseAndResolve(t *testing.T) {
	store := NewMemoryStyleStore()
	manager := NewStyleManager(store)
	ctx := context.Background()
	raw, err := readTestFile("testdata/styles/apa.csl")
	if err != nil {
		t.Fatal(err)
	}
	style, err := manager.Install(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	if !style.HasBibliography || style.Class != "in-text" {
		t.Fatalf("unexpected style metadata: %+v", style)
	}
	dependentXML := `<?xml version="1.0" encoding="utf-8"?>
<style xmlns="http://purl.org/net/xbiblio/csl" version="1.0" default-locale="es-ES" class="in-text">
  <info>
    <title>APA en español</title>
    <id>http://example.org/styles/apa-es</id>
    <link href="http://www.zotero.org/styles/apa" rel="independent-parent"/>
    <updated>2024-01-01T00:00:00+00:00</updated>
  </info>
</style>`
	dependent, err := manager.Install(ctx, dependentXML)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := manager.Resolve(ctx, dependent.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Independent.ID != style.ID || !resolved.ForceLocale || resolved.Locale != "es-ES" {
		t.Fatalf("unexpected resolution: %+v", resolved)
	}
	list, err := manager.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("list length %d", len(list))
	}
	orphan := strings.ReplaceAll(dependentXML, "apa-es", "apa-orphan")
	orphan = strings.ReplaceAll(orphan, "http://www.zotero.org/styles/apa", "http://www.zotero.org/styles/not-installed")
	if _, err := manager.Install(ctx, orphan); err == nil {
		t.Fatal("expected missing parent error")
	}
	if err := manager.Remove(ctx, dependent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Get(ctx, dependent.ID); !errors.Is(err, ErrStyleNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}

type fakeFetcher struct {
	Bodies map[string]string
	Calls  []string
}

func (f *fakeFetcher) Fetch(ctx context.Context, url string) ([]byte, error) {
	f.Calls = append(f.Calls, url)
	if body, ok := f.Bodies[url]; ok {
		return []byte(body), nil
	}
	return nil, errors.New("not found")
}
