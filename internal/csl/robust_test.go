package csl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func robustItems(t *testing.T) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "tapes", "apa.en-US.json"))
	if err != nil {
		t.Fatal(err)
	}
	var tape tapeFile
	if err := json.Unmarshal(data, &tape); err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	for _, raw := range tape.Steps[1].Request["items"].([]any) {
		items = append(items, raw.(map[string]any))
	}
	return items
}

func testStyleList(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, dir := range []string{
		filepath.Join("testdata", "styles"),
		filepath.Join("..", "cite", "testdata", "styles"),
	} {
		matches, err := filepath.Glob(filepath.Join(dir, "*.csl"))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	return files
}

func runStyle(t *testing.T, path string, items []map[string]any) {
	t.Helper()
	styleXML, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	rt := New()
	bg := context.Background()
	base := map[string]any{
		"op":       "acquire",
		"handle":   "h",
		"locale":   "en-US",
		"format":   "html",
		"styleXML": string(styleXML),
		"locales":  map[string]any{"en-US": readLocaleXML(t, "en-US")},
	}
	resp, err := rt.Call(bg, base)
	if err != nil {
		t.Fatalf("%s: acquire: %v", path, err)
	}
	var acq struct {
		HasBibliography bool `json:"hasBibliography"`
	}
	json.Unmarshal(resp, &acq)
	var ids []any
	for _, it := range items {
		ids = append(ids, jsonString(it["id"]))
	}
	var rawItems []any
	for _, it := range items {
		rawItems = append(rawItems, it)
	}
	if _, err := rt.Call(bg, map[string]any{"op": "put", "handle": "h", "items": rawItems}); err != nil {
		t.Fatalf("%s: put: %v", path, err)
	}
	for _, format := range []string{"html", "text", "rtf"} {
		resp, err := rt.Call(bg, map[string]any{"op": "bibliography", "handle": "h", "format": format, "ids": ids})
		if err != nil {
			t.Fatalf("%s: bibliography %s: %v", path, format, err)
		}
		var bib struct {
			Out string `json:"out"`
		}
		json.Unmarshal(resp, &bib)
		if acq.HasBibliography && strings.TrimSpace(bib.Out) == "" {
			t.Fatalf("%s: empty bibliography in %s", path, format)
		}
	}
	var cites []any
	for _, it := range items[:3] {
		cites = append(cites, map[string]any{"id": jsonString(it["id"])})
	}
	resp, err = rt.Call(bg, map[string]any{"op": "citation", "handle": "h", "format": "text", "citationItems": cites})
	if err != nil {
		t.Fatalf("%s: citation: %v", path, err)
	}
	var cit struct {
		Out string `json:"out"`
	}
	json.Unmarshal(resp, &cit)
	if strings.TrimSpace(cit.Out) == "" {
		t.Fatalf("%s: empty citation", path)
	}
	resp, err = rt.Call(bg, map[string]any{
		"op":           "renderDocument",
		"handle":       "h",
		"format":       "html",
		"citations":    []any{map[string]any{"citationID": "c1", "citationItems": cites}},
		"bibliography": true,
	})
	if err != nil {
		t.Fatalf("%s: renderDocument: %v", path, err)
	}
	var doc struct {
		Clusters map[string]string `json:"clusters"`
		HasBib   bool              `json:"hasBib"`
	}
	json.Unmarshal(resp, &doc)
	if doc.Clusters["c1"] == "" {
		t.Fatalf("%s: empty renderDocument cluster", path)
	}
}

func TestAllStylesRender(t *testing.T) {
	t.Parallel()
	items := robustItems(t)
	files := testStyleList(t)
	if len(files) == 0 {
		t.Fatal("no styles found")
	}
	for _, path := range files {
		path := path
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			runStyle(t, path, items)
		})
	}
}

func TestInvalidInputs(t *testing.T) {
	bg := context.Background()
	rt := New()
	loc := readLocaleXML(t, "en-US")
	cases := []struct {
		name    string
		request map[string]any
	}{
		{"nil-request", nil},
		{"missing-op", map[string]any{}},
		{"unknown-op", map[string]any{"op": "nope"}},
		{"acquire-no-handle", map[string]any{"op": "acquire"}},
		{"acquire-bad-format", map[string]any{"op": "acquire", "handle": "h", "format": "pdf", "styleXML": "<style/>", "locales": map[string]any{"en-US": loc}}},
		{"acquire-bad-xml", map[string]any{"op": "acquire", "handle": "h", "format": "html", "styleXML": "<style", "locales": map[string]any{"en-US": loc}}},
		{"acquire-empty-xml", map[string]any{"op": "acquire", "handle": "h", "format": "html", "styleXML": "", "locales": map[string]any{"en-US": loc}}},
		{"acquire-missing-locale", map[string]any{"op": "acquire", "handle": "h", "format": "html", "locale": "zz-ZZ", "styleXML": "<style xmlns=\"http://purl.org/net/xbiblio/csl\" class=\"in-text\" version=\"1.0\"><info><id>a</id><title>b</title><updated>2020-01-01T00:00:00+00:00</updated></info><citation><layout><text variable=\"title\"/></layout></citation></style>", "locales": map[string]any{}}},
		{"put-unknown-handle", map[string]any{"op": "put", "handle": "nope", "items": []any{}}},
		{"free-unknown-handle", map[string]any{"op": "free", "handle": "nope"}},
	}
	for _, tc := range cases {
		if _, err := rt.Call(bg, tc.request); err == nil {
			t.Errorf("%s: expected error", tc.name)
		}
	}
}

func TestBadItemData(t *testing.T) {
	bg := context.Background()
	rt := New()
	loc := readLocaleXML(t, "en-US")
	style := `<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0"><info><id>a</id><title>b</title><updated>2020-01-01T00:00:00+00:00</updated></info><citation><layout><group delimiter=", "><names variable="author"><name/></names><date variable="issued"><date-part name="year"/></date><text variable="title"/></layout></citation><bibliography><layout><group delimiter=". "><names variable="author"><name/></names><date variable="issued"><date-part name="year"/></date><text variable="title"/></group></layout></bibliography></style>`
	if _, err := rt.Call(bg, map[string]any{"op": "acquire", "handle": "h", "format": "text", "styleXML": style, "locales": map[string]any{"en-US": loc}}); err != nil {
		t.Fatal(err)
	}
	items := []any{
		map[string]any{"id": "no-type", "title": "No Type"},
		map[string]any{"id": "bad-date", "issued": map[string]any{"date-parts": "nope"}, "title": "Bad Date"},
		map[string]any{"id": "empty-name", "author": []any{map[string]any{}}, "title": "Empty Name"},
		map[string]any{"id": "scalar-name", "author": "just a string", "title": "Scalar Name"},
		map[string]any{"id": "nil-date", "issued": nil, "title": "Nil Date"},
		map[string]any{"id": "bad-year", "issued": map[string]any{"date-parts": []any{[]any{"notayear"}}}, "title": "Bad Year"},
		map[string]any{"id": "no-id"},
	}
	if _, err := rt.Call(bg, map[string]any{"op": "put", "handle": "h", "items": items}); err != nil {
		t.Fatalf("put: %v", err)
	}
	ids := []any{"no-type", "bad-date", "empty-name", "scalar-name", "nil-date", "bad-year"}
	for _, format := range []string{"text", "html", "rtf"} {
		if _, err := rt.Call(bg, map[string]any{"op": "bibliography", "handle": "h", "format": format, "ids": ids}); err != nil {
			t.Fatalf("bibliography %s: %v", format, err)
		}
	}
	if _, err := rt.Call(bg, map[string]any{"op": "citation", "handle": "h", "format": "text", "citationItems": []any{map[string]any{"id": "no-type"}, map[string]any{"id": "missing-item"}}}); err != nil {
		t.Fatalf("citation: %v", err)
	}
}

func TestRecoverOnPanic(t *testing.T) {
	rt := New()
	rt.panicHook = func() { panic("boom") }
	if _, err := rt.Call(context.Background(), map[string]any{"op": "ping"}); err == nil {
		t.Fatal("expected error from recovered panic")
	}
}
