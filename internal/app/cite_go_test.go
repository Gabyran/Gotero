package app

import (
	"context"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/rtfscan"
	"gotero/internal/wordint"
)

type citeGoItem struct {
	ID  int64
	Key string
	CSL map[string]any
}

func citeGoLibrary(t *testing.T, a *App) []citeGoItem {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{
		{
			ItemType: "journalArticle",
			Title:    "Deep learning",
			Creators: []connector.Creator{
				{CreatorType: "author", FirstName: "Yann", LastName: "LeCun"},
				{CreatorType: "author", FirstName: "Yoshua", LastName: "Bengio"},
				{CreatorType: "author", FirstName: "Geoffrey", LastName: "Hinton"},
			},
			Extra: map[string]any{
				"date":             "2015-05-28",
				"publicationTitle": "Nature",
				"volume":           "521",
				"issue":            "7553",
				"pages":            "436-444",
				"DOI":              "10.1038/nature14539",
			},
		},
		{
			ItemType: "book",
			Title:    "乡土中国",
			Creators: []connector.Creator{{CreatorType: "author", FirstName: "孝通", LastName: "费"}},
			Extra:    map[string]any{"date": "2012", "publisher": "北京大学出版社", "place": "北京", "language": "zh-CN"},
		},
		{
			ItemType: "book",
			Title:    "Ficciones",
			Creators: []connector.Creator{{CreatorType: "author", FirstName: "Jorge Luis", LastName: "Borges"}},
			Extra:    map[string]any{"date": "1944", "publisher": "Sur", "place": "Buenos Aires", "language": "es"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := cite.NewConverter("")
	if err != nil {
		t.Fatal(err)
	}
	out := make([]citeGoItem, 0, len(saved))
	for _, it := range saved {
		id := savedItemID(t, a, it.Key)
		items, err := a.copyItems(context.Background(), []int64{id})
		if err != nil || len(items) == 0 {
			t.Fatalf("copyItems(%d): %v", id, err)
		}
		csl, err := conv.ItemToCSL(items[0])
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, citeGoItem{ID: id, Key: it.Key, CSL: csl})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func citeGoIDs(l []citeGoItem) []int64 {
	out := make([]int64, 0, len(l))
	for _, it := range l {
		out = append(out, it.ID)
	}
	return out
}

func citeGoCSL(l []citeGoItem) []map[string]any {
	out := make([]map[string]any, 0, len(l))
	for _, it := range l {
		out = append(out, it.CSL)
	}
	return out
}

func citeGoApp(t *testing.T) (*App, []citeGoItem) {
	t.Helper()
	a, _ := freshApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	library := citeGoLibrary(t, a)
	apa := bundledStyleID(t, a, "/apa")
	if err := a.setQuickCopyFormat(quickCopyFormat{style: apa, locale: "en-US"}); err != nil {
		t.Fatal(err)
	}
	return a, library
}

func TestQuickCopyCiteEntry(t *testing.T) {
	a, library := citeGoApp(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		item int
		want []string
	}{
		{"article", 0, []string{"LeCun et al., 2015"}},
		{"chinese-book", 1, []string{"2012"}},
		{"spanish-book", 2, []string{"Borges, 1944"}},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			content, err := a.copyContent(ctx, []int64{library[tc.item].ID}, true)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.want {
				if !strings.Contains(content.Text, want) {
					t.Fatalf("citation text %q lacks %q", content.Text, want)
				}
				if !strings.Contains(content.HTML, want) {
					t.Fatalf("citation html %q lacks %q", content.HTML, want)
				}
			}
		})
	}

	bib, err := a.copyContent(ctx, citeGoIDs(library), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"LeCun, Y., Bengio, Y., & Hinton, G. (2015). Deep learning.",
		"Nature, 521(7553), 436–444.",
		"费孝通. (2012). 乡土中国.",
		"Borges, J. L. (1944). Ficciones.",
	} {
		if !strings.Contains(bib.Text, want) {
			t.Fatalf("bibliography text lacks %q:\n%s", want, bib.Text)
		}
	}
	if strings.Contains(bib.Text, "<div") {
		t.Fatalf("bibliography text has markup: %q", bib.Text)
	}
	for _, want := range []string{
		`<div class="csl-bib-body"`,
		"<i>Nature</i>",
		"<i>Ficciones</i>",
		"<i>乡土中国</i>",
		"&#38; Hinton, G.",
	} {
		if !strings.Contains(bib.HTML, want) {
			t.Fatalf("bibliography html lacks %q:\n%s", want, bib.HTML)
		}
	}

	gb := bundledStyleID(t, a, "/china-national-standard-gb-t-7714-2015-numeric")
	zh, err := a.createBibContent(ctx, []int64{library[1].ID}, gb, "zh-CN", false)
	if err != nil {
		t.Fatal(err)
	}
	if want := "[1] 费孝通. 乡土中国[M]. 北京: 北京大学出版社, 2012."; strings.TrimSpace(zh.Text) != want {
		t.Fatalf("GB/T entry = %q want %q", zh.Text, want)
	}
}

func TestCreateBibGoEngine(t *testing.T) {
	a, library := citeGoApp(t)
	ctx := context.Background()
	style := bundledStyleID(t, a, "/apa")
	content, err := a.createBibContent(ctx, citeGoIDs(library), style, "en-US", false)
	if err != nil {
		t.Fatal(err)
	}
	doc := createBibHTML(content.HTML)
	for _, want := range []string{"<!DOCTYPE html>", `<meta charset="utf-8">`, "csl-bib-body", "Deep learning", "Ficciones", "乡土中国", "<i>Nature</i>"} {
		if !strings.Contains(doc, want) {
			t.Fatalf("saved html lacks %q:\n%s", want, doc)
		}
	}

	svc, err := a.citeRuntime()
	if err != nil {
		t.Fatal(err)
	}
	engine, err := svc.Acquire(ctx, style, "en-US", "rtf")
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Put(ctx, citeGoCSL(library)...); err != nil {
		t.Fatal(err)
	}
	rtf, err := engine.Bibliography(ctx, engine.ItemIDs(), "rtf")
	if err != nil {
		t.Fatal(err)
	}
	if rtf.Kind != "bibliography" {
		t.Fatalf("rtf bibliography kind %q", rtf.Kind)
	}
	for _, want := range []string{"Deep learning", "{\\i{}Nature}", "{\\i{}Ficciones}", "Borges, J. L."} {
		if !strings.Contains(rtf.Output, want) {
			t.Fatalf("rtf bibliography lacks %q:\n%s", want, rtf.Output)
		}
	}
}

func wordCiteRequest(styleID string, items []citeGoItem) wordint.RenderRequest {
	req := wordint.RenderRequest{
		StyleID:      styleID,
		Locale:       "en-US",
		Format:       "rtf",
		Items:        citeGoCSL(items),
		Bibliography: true,
	}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		id, _ := it.CSL["id"].(string)
		ids = append(ids, id)
	}
	req.Clusters = []wordint.RenderCluster{
		{ID: "c1", Items: []wordint.RenderItem{{ID: ids[0], Locator: "12", Label: "page"}}},
		{ID: "c2", Items: []wordint.RenderItem{{ID: ids[1], Locator: "3", Label: "page"}}},
		{ID: "c3", Items: []wordint.RenderItem{{ID: ids[2], Locator: "44", Label: "page"}}},
		{ID: "c4", Items: []wordint.RenderItem{{ID: ids[0], Locator: "20", Label: "page"}}},
	}
	return req
}

func TestWordRenderGoEngine(t *testing.T) {
	needsWP(t, "WP-4c", "wordRenderer")
	a, library := citeGoApp(t)
	ctx := context.Background()
	apa := bundledStyleID(t, a, "/apa")
	result, err := (&wordRenderer{}).Render(ctx, wordCiteRequest(apa, library))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		cluster string
		texts   []string
	}{
		{"c1", []string{"LeCun et al., 2015", "p. 12"}},
		{"c2", []string{"2012", "p. 3"}},
		{"c3", []string{"Borges, 1944", "p. 44"}},
		{"c4", []string{"LeCun et al., 2015", "p. 20"}},
	} {
		got := result.Clusters[want.cluster]
		if got == "" {
			t.Fatalf("cluster %s not rendered: %v", want.cluster, result.Clusters)
		}
		for _, text := range want.texts {
			if !strings.Contains(got, text) {
				t.Fatalf("cluster %s = %q lacks %q", want.cluster, got, text)
			}
		}
	}
	if result.Bibliography == nil || len(result.Bibliography.Entries) != 3 {
		t.Fatalf("bibliography = %+v", result.Bibliography)
	}
	byID := map[string]string{}
	for _, entry := range result.Bibliography.Entries {
		byID[entry.ID] = entry.Text
	}
	article := byID[mustCSLID(t, library[0].CSL)]
	for _, want := range []string{"LeCun, Y.,", "Deep learning", "{\\i{}Nature}"} {
		if !strings.Contains(article, want) {
			t.Fatalf("bibliography entry %q lacks %q", article, want)
		}
	}

	notes := bundledStyleID(t, a, "/chicago-notes-bibliography")
	noteResult, err := (&wordRenderer{}).Render(ctx, wordCiteRequest(notes, library))
	if err != nil {
		t.Fatal(err)
	}
	first := noteResult.Clusters["c1"]
	repeat := noteResult.Clusters["c4"]
	if first == "" || repeat == "" {
		t.Fatalf("note clusters = %v", noteResult.Clusters)
	}
	if first == repeat {
		t.Fatalf("repeated note is not shortened: %q", repeat)
	}
	if len(repeat) >= len(first) {
		t.Fatalf("repeated note %q is not shorter than %q", repeat, first)
	}
	if !strings.Contains(repeat, "LeCun et al.") || !strings.Contains(repeat, "20") {
		t.Fatalf("repeated note = %q", repeat)
	}
	if strings.Contains(repeat, "no. 7553") || strings.Contains(repeat, "https://doi.org") {
		t.Fatalf("repeated note keeps the full reference: %q", repeat)
	}
}

func mustCSLID(t *testing.T, csl map[string]any) string {
	t.Helper()
	id, _ := csl["id"].(string)
	if id == "" {
		t.Fatalf("csl item has no id: %v", csl)
	}
	return id
}

func TestRTFScanGoEngine(t *testing.T) {
	a, library := citeGoApp(t)
	ctx := context.Background()
	content := "{\\rtf1\\ansi 正文 \\{LeCun, 2015\\} 结尾}"
	citations := rtfscan.ParseCitations(content)
	if len(citations) != 1 {
		t.Fatalf("citations = %+v", citations)
	}
	style := bundledStyleID(t, a, "/apa")
	out, err := a.rtfScanDocument(ctx, style, "en-US", "bibliography", []int64{library[0].ID}, citations, map[string]string{"LeCun, 2015": library[0].Key}, false, content)
	if err != nil {
		t.Fatal(err)
	}
	decoded := rtfscan.Decode(out)
	if !strings.Contains(decoded, "正文 (LeCun et al., 2015) 结尾") {
		t.Fatalf("body = %q", decoded)
	}
	if !strings.Contains(decoded, "Deep learning") {
		t.Fatalf("bibliography = %q", decoded)
	}
	if strings.Index(decoded, "Deep learning") < strings.Index(decoded, "(LeCun et al., 2015)") {
		t.Fatalf("bibliography before the citation: %q", decoded)
	}
}

func TestQuickCopyRepeatedDoesNotLeak(t *testing.T) {
	a, library := citeGoApp(t)
	ctx := context.Background()
	if _, err := a.copyContent(ctx, citeGoIDs(library), false); err != nil {
		t.Fatal(err)
	}
	a.settle()
	base := runtime.NumGoroutine()
	const runs = 200
	durations := make([]time.Duration, 0, runs)
	for i := 0; i < runs; i++ {
		start := time.Now()
		if _, err := a.copyContent(ctx, citeGoIDs(library), i%2 == 1); err != nil {
			t.Fatal(err)
		}
		durations = append(durations, time.Since(start))
	}
	a.settle()
	time.Sleep(50 * time.Millisecond)
	runtime.GC()
	if got := runtime.NumGoroutine(); got > base+2 {
		t.Fatalf("goroutines %d -> %d", base, got)
	}
	first := median(durations[:20])
	last := median(durations[runs-20:])
	if last > 3*first+20*time.Millisecond {
		t.Fatalf("quick copy slowed down: first %v last %v", first, last)
	}
}

func median(values []time.Duration) time.Duration {
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[len(sorted)/2]
}
