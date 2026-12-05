package csl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadTestStyleAndLocale(t *testing.T, styleFile, localeFile string) (string, string) {
	t.Helper()
	styleBytes, err := os.ReadFile(styleFile)
	if err != nil {
		t.Fatalf("read style %s: %v", styleFile, err)
	}
	locBytes, err := os.ReadFile(localeFile)
	if err != nil {
		t.Fatalf("read locale %s: %v", localeFile, err)
	}
	return string(styleBytes), string(locBytes)
}

func renderDocForTest(t *testing.T, styleXML, locale, localeXML string, items []map[string]any, citations []map[string]any, uncited []string, linkCitations bool) (map[string]string, []map[string]any) {
	t.Helper()
	rt := New()
	ctx := context.Background()
	if _, err := rt.Call(ctx, map[string]any{
		"op":       "acquire",
		"handle":   "h1",
		"styleXML": styleXML,
		"locale":   locale,
		"locales":  map[string]any{locale: localeXML},
		"format":   "rtf",
	}); err != nil {
		t.Fatalf("acquire: %v", err)
	}
	rawItems := make([]any, len(items))
	for i, it := range items {
		rawItems[i] = it
	}
	if _, err := rt.Call(ctx, map[string]any{
		"op":     "put",
		"handle": "h1",
		"items":  rawItems,
	}); err != nil {
		t.Fatalf("put: %v", err)
	}
	rawCites := make([]any, len(citations))
	for i, c := range citations {
		rawCites[i] = c
	}
	rawUncited := make([]any, len(uncited))
	for i, u := range uncited {
		rawUncited[i] = u
	}
	resBytes, err := rt.Call(ctx, map[string]any{
		"op":            "renderDocument",
		"handle":        "h1",
		"format":        "rtf",
		"citations":     rawCites,
		"uncited":       rawUncited,
		"bibliography":  true,
		"linkCitations": linkCitations,
	})
	if err != nil {
		t.Fatalf("renderDocument: %v", err)
	}
	var out struct {
		Clusters map[string]string `json:"clusters"`
		Entries  []map[string]any  `json:"entries"`
	}
	if err := json.Unmarshal(resBytes, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out.Clusters, out.Entries
}

func TestBidirectionalLinksNumericGB7714(t *testing.T) {
	styleXML, localeXML := loadTestStyleAndLocale(
		t,
		filepath.Join("testdata", "styles", "china-national-standard-gb-t-7714-2015-numeric.csl"),
		filepath.Join("..", "cite", "data", "locales", "locales-zh-CN.xml"),
	)
	items := []map[string]any{
		{
			"id":     "item-1",
			"type":   "article-journal",
			"title":  "Attention Is All You Need",
			"author": []any{map[string]any{"family": "Vaswani", "given": "Ashish"}},
			"issued": map[string]any{"date-parts": []any{[]any{2017}}},
			"DOI":    "10.48550/arXiv.1706.03762",
		},
		{
			"id":     "item-2",
			"type":   "article-journal",
			"title":  "Deep Residual Learning for Image Recognition",
			"author": []any{map[string]any{"family": "He", "given": "Kaiming"}},
			"issued": map[string]any{"date-parts": []any{[]any{2016}}},
			"DOI":    "10.1109/CVPR.2016.90",
		},
		{
			"id":     "item-3",
			"type":   "article-journal",
			"title":  "BERT: Pre-training of Deep Bidirectional Transformers",
			"author": []any{map[string]any{"family": "Devlin", "given": "Jacob"}},
			"issued": map[string]any{"date-parts": []any{[]any{2019}}},
		},
		{
			"id":     "item-4",
			"type":   "article-journal",
			"title":  "Language Models are Few-Shot Learners",
			"author": []any{map[string]any{"family": "Brown", "given": "Tom"}},
			"issued": map[string]any{"date-parts": []any{[]any{2020}}},
		},
		{
			"id":     "item-uncited",
			"type":   "book",
			"title":  "Uncited Reference",
			"author": []any{map[string]any{"family": "Knuth", "given": "Donald"}},
			"issued": map[string]any{"date-parts": []any{[]any{1997}}},
		},
	}
	citations := []map[string]any{
		{"citationID": "c1", "citationItems": []any{map[string]any{"id": "item-1"}}},
		{"citationID": "c2", "citationItems": []any{
			map[string]any{"id": "item-2"},
			map[string]any{"id": "item-3"},
			map[string]any{"id": "item-4"},
		}},
		{"citationID": "c3", "citationItems": []any{map[string]any{"id": "item-1"}}},
	}

	// Unlinked mode stays completely free of bookmarks/hyperlinks.
	plainClusters, plainEntries := renderDocForTest(t, styleXML, "zh-CN", localeXML, items, citations, []string{"item-uncited"}, false)
	for id, text := range plainClusters {
		if strings.Contains(text, "HYPERLINK") || strings.Contains(text, "bkmkstart") {
			t.Fatalf("unlinked cluster %s unexpectedly contains links: %s", id, text)
		}
	}
	for _, entry := range plainEntries {
		text, _ := entry["text"].(string)
		if strings.Contains(text, "HYPERLINK") || strings.Contains(text, "bkmkstart") {
			t.Fatalf("unlinked bib entry unexpectedly contains links: %s", text)
		}
	}

	// Linked mode emits bidirectional links, hidden range bookmarks, and external DOI links.
	clusters, entries := renderDocForTest(t, styleXML, "zh-CN", localeXML, items, citations, []string{"item-uncited"}, true)

	// c1: first citation of item-1 gets both GT_CITE bookmark and HYPERLINK -> GT_REF.
	c1 := clusters["c1"]
	if !strings.Contains(c1, `{\*\bkmkstart `+CiteBookmarkName("item-1")+`}`) {
		t.Fatalf("c1 missing first-cite bookmark: %s", c1)
	}
	if !strings.Contains(c1, `HYPERLINK \\l "`+RefBookmarkName("item-1")+`"`) {
		t.Fatalf("c1 missing ref hyperlink: %s", c1)
	}

	// c3: second citation of item-1 gets HYPERLINK -> GT_REF, but NOT a duplicate GT_CITE bookmark.
	c3 := clusters["c3"]
	if strings.Contains(c3, `bkmkstart `+CiteBookmarkName("item-1")) {
		t.Fatalf("c3 must not duplicate first-cite bookmark: %s", c3)
	}
	if !strings.Contains(c3, `HYPERLINK \\l "`+RefBookmarkName("item-1")+`"`) {
		t.Fatalf("c3 missing ref hyperlink: %s", c3)
	}

	// c2: collapsed range [2–4]: item-2 and item-4 have hyperlinks, and hidden item-3 still gets zero-width cite bookmark.
	c2 := clusters["c2"]
	for _, id := range []string{"item-2", "item-4"} {
		if !strings.Contains(c2, `HYPERLINK \\l "`+RefBookmarkName(id)+`"`) {
			t.Fatalf("c2 missing ref hyperlink for %s: %s", id, c2)
		}
		if !strings.Contains(c2, `{\*\bkmkstart `+CiteBookmarkName(id)+`}`) {
			t.Fatalf("c2 missing cite bookmark for %s: %s", id, c2)
		}
	}
	if !strings.Contains(c2, `{\*\bkmkstart `+CiteBookmarkName("item-3")+`}{\*\bkmkend `+CiteBookmarkName("item-3")+`}`) {
		t.Fatalf("c2 missing hidden zero-width cite bookmark for collapsed item-3: %s", c2)
	}

	// Bibliography entries: cited entries have GT_REF bookmark + GT_CITE backlink; uncited entry has GT_REF only.
	byID := map[string]string{}
	for _, entry := range entries {
		id, _ := entry["id"].(string)
		text, _ := entry["text"].(string)
		byID[id] = text
	}
	for _, id := range []string{"item-1", "item-2", "item-3", "item-4"} {
		text := byID[id]
		if !strings.Contains(text, `{\*\bkmkstart `+RefBookmarkName(id)+`}`) {
			t.Fatalf("bib %s missing ref bookmark: %s", id, text)
		}
		if !strings.Contains(text, `HYPERLINK \\l "`+CiteBookmarkName(id)+`"`) {
			t.Fatalf("bib %s missing cite backlink: %s", id, text)
		}
	}
	uncitedText := byID["item-uncited"]
	if !strings.Contains(uncitedText, `{\*\bkmkstart `+RefBookmarkName("item-uncited")+`}`) {
		t.Fatalf("uncited bib missing ref bookmark: %s", uncitedText)
	}
	if strings.Contains(uncitedText, `HYPERLINK \\l "`+CiteBookmarkName("item-uncited")+`"`) {
		t.Fatalf("uncited bib should not link to non-existent citation bookmark: %s", uncitedText)
	}
	// DOI link on item-1 or item-2.
	if !strings.Contains(byID["item-1"], `HYPERLINK "https://doi.org/10.48550/arXiv.1706.03762"`) {
		t.Fatalf("bib item-1 missing DOI external hyperlink: %s", byID["item-1"])
	}
}

func TestBidirectionalLinksAuthorYearAPA(t *testing.T) {
	styleXML, localeXML := loadTestStyleAndLocale(
		t,
		filepath.Join("testdata", "styles", "apa.csl"),
		filepath.Join("..", "cite", "data", "locales", "locales-en-US.xml"),
	)
	items := []map[string]any{
		{
			"id":              "smith-2020a",
			"type":            "article-journal",
			"title":           "Neural Scaling Laws",
			"container-title": "Nature",
			"author":          []any{map[string]any{"family": "Smith", "given": "Alice"}},
			"issued":          map[string]any{"date-parts": []any{[]any{2020}}},
			"DOI":             "10.1038/s41586-020-0001-x",
		},
		{
			"id":              "smith-2020b",
			"type":            "article-journal",
			"title":           "Efficient Attention",
			"container-title": "Science",
			"author":          []any{map[string]any{"family": "Smith", "given": "Alice"}},
			"issued":          map[string]any{"date-parts": []any{[]any{2020}}},
		},
		{
			"id":              "jones-2021",
			"type":            "article-journal",
			"title":           "Grounded Evaluation",
			"container-title": "ICML",
			"author":          []any{map[string]any{"family": "Jones", "given": "Bob"}},
			"issued":          map[string]any{"date-parts": []any{[]any{2021}}},
		},
	}
	citations := []map[string]any{
		{"citationID": "c1", "citationItems": []any{
			map[string]any{"id": "smith-2020a"},
			map[string]any{"id": "smith-2020b"},
			map[string]any{"id": "jones-2021"},
		}},
	}
	clusters, entries := renderDocForTest(t, styleXML, "en-US", localeXML, items, citations, nil, true)
	c1 := clusters["c1"]
	for _, id := range []string{"smith-2020a", "smith-2020b", "jones-2021"} {
		if !strings.Contains(c1, `HYPERLINK \\l "`+RefBookmarkName(id)+`"`) {
			t.Fatalf("APA cluster missing hyperlink for %s: %s", id, c1)
		}
		if !strings.Contains(c1, `{\*\bkmkstart `+CiteBookmarkName(id)+`}`) {
			t.Fatalf("APA cluster missing cite bookmark for %s: %s", id, c1)
		}
	}

	byID := map[string]string{}
	for _, entry := range entries {
		id, _ := entry["id"].(string)
		text, _ := entry["text"].(string)
		byID[id] = text
	}
	s1 := byID["smith-2020a"]
	if !strings.Contains(s1, `HYPERLINK \\l "`+CiteBookmarkName("smith-2020a")+`"`) {
		t.Fatalf("APA bib smith-2020a missing backlink: %s", s1)
	}
	if !strings.Contains(s1, `HYPERLINK "https://doi.org/10.1038/s41586-020-0001-x"`) {
		t.Fatalf("APA bib smith-2020a missing DOI hyperlink: %s", s1)
	}
	// Ensure external DOI hyperlink is NOT nested inside the backlink field.
	backlinkIdx := strings.Index(s1, `HYPERLINK \\l "`+CiteBookmarkName("smith-2020a")+`"`)
	doiIdx := strings.Index(s1, `HYPERLINK "https://doi.org/10.1038/s41586-020-0001-x"`)
	if backlinkIdx < 0 || doiIdx < 0 || doiIdx <= backlinkIdx {
		t.Fatalf("unexpected link ordering in APA bib: %s", s1)
	}
	between := s1[backlinkIdx:doiIdx]
	if !strings.Contains(between, "}}") {
		t.Fatalf("backlink field was not closed before external DOI hyperlink: %s", s1)
	}
}
