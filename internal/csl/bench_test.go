package csl

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func benchItems(tb testing.TB, n int) (string, []any) {
	tb.Helper()
	styleXML, err := os.ReadFile(filepath.Join("testdata", "styles", "apa.csl"))
	if err != nil {
		tb.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("testdata", "tapes", "apa.en-US.json"))
	if err != nil {
		tb.Fatal(err)
	}
	var tape tapeFile
	if err := json.Unmarshal(data, &tape); err != nil {
		tb.Fatal(err)
	}
	var src []map[string]any
	for _, raw := range tape.Steps[1].Request["items"].([]any) {
		src = append(src, raw.(map[string]any))
	}
	items := make([]any, 0, n)
	for i := 0; i < n; i++ {
		base := src[i%len(src)]
		cp := map[string]any{}
		for k, v := range base {
			cp[k] = v
		}
		cp["id"] = fmt.Sprintf("ITEM-%05d", i)
		if i >= len(src) {
			cp["title"] = fmt.Sprintf("%s %d", jsonString(base["title"]), i/len(src))
		}
		items = append(items, cp)
	}
	return string(styleXML), items
}

func BenchmarkBibliography1000(b *testing.B) {
	styleXML, items := benchItems(b, 1000)
	data2, err := os.ReadFile(filepath.Join("..", "cite", "data", "locales", "locales-en-US.xml"))
	if err != nil {
		b.Fatal(err)
	}
	loc := string(data2)
	var ids []any
	for _, it := range items {
		ids = append(ids, jsonString(it.(map[string]any)["id"]))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rt := New()
		bg := context.Background()
		if _, err := rt.Call(bg, map[string]any{
			"op": "acquire", "handle": "h", "format": "html", "locale": "en-US",
			"styleXML": styleXML, "locales": map[string]any{"en-US": loc},
		}); err != nil {
			b.Fatal(err)
		}
		if _, err := rt.Call(bg, map[string]any{"op": "put", "handle": "h", "items": items}); err != nil {
			b.Fatal(err)
		}
		out, err := rt.Call(bg, map[string]any{"op": "bibliography", "handle": "h", "format": "html", "ids": ids})
		if err != nil {
			b.Fatal(err)
		}
		var res struct {
			Out string `json:"out"`
		}
		json.Unmarshal(out, &res)
		if len(res.Out) < 1000 {
			b.Fatalf("short bibliography: %d bytes", len(res.Out))
		}
	}
}

func TestConcurrentCalls(t *testing.T) {
	t.Parallel()
	styleXML, items := benchItems(t, 40)
	loc := readLocaleXML(t, "en-US")
	rt := New()
	bg := context.Background()
	handles := []string{"a", "b", "c", "d"}
	for _, h := range handles {
		if _, err := rt.Call(bg, map[string]any{
			"op": "acquire", "handle": h, "format": "html", "locale": "en-US",
			"styleXML": styleXML, "locales": map[string]any{"en-US": loc},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := rt.Call(bg, map[string]any{"op": "put", "handle": h, "items": items}); err != nil {
			t.Fatal(err)
		}
	}
	var ids []any
	for _, it := range items {
		ids = append(ids, jsonString(it.(map[string]any)["id"]))
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(handles)*8)
	for _, h := range handles {
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func(h string, i int) {
				defer wg.Done()
				format := []string{"html", "text", "rtf"}[i%3]
				if _, err := rt.Call(bg, map[string]any{"op": "bibliography", "handle": h, "format": format, "ids": ids}); err != nil {
					errs <- err
					return
				}
				if _, err := rt.Call(bg, map[string]any{
					"op": "citation", "handle": h, "format": "text",
					"citationItems": []any{map[string]any{"id": jsonString(ids[i])}},
				}); err != nil {
					errs <- err
					return
				}
				if _, err := rt.Call(bg, map[string]any{
					"op": "renderDocument", "handle": h, "format": "text",
					"citations":    []any{map[string]any{"citationID": "c1", "citationItems": []any{map[string]any{"id": jsonString(ids[0])}}}},
					"bibliography": true,
				}); err != nil {
					errs <- err
					return
				}
			}(h, i)
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
