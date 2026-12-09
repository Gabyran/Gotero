package cite

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRepoClientDefaultsHaveNoZoteroOrg(t *testing.T) {
	client := NewRepoClient(filepath.Join(t.TempDir(), "index.json"))
	if strings.Contains(strings.ToLower(client.IndexURL), "zotero.org") {
		t.Fatalf("IndexURL references zotero.org: %s", client.IndexURL)
	}
	if strings.Contains(strings.ToLower(client.RawBaseURL), "zotero.org") {
		t.Fatalf("RawBaseURL references zotero.org: %s", client.RawBaseURL)
	}
	if !strings.Contains(client.IndexURL, "citation-style-language/styles") {
		t.Fatalf("IndexURL does not target citation-style-language/styles: %s", client.IndexURL)
	}
	if !strings.Contains(client.RawBaseURL, "citation-style-language/styles") {
		t.Fatalf("RawBaseURL does not target citation-style-language/styles: %s", client.RawBaseURL)
	}
}

func TestRepoClientFetchIndexAndOfflineCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/tree":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tree":[
				{"path":"apa.csl","type":"blob"},
				{"path":"ieee.csl","type":"blob"},
				{"path":"README.md","type":"blob"},
				{"path":"dependent/nature-biotechnology.csl","type":"blob"}
			]}`))
		case "/entries":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]RepoEntry{
				{Slug: "chicago-author-date", Title: "Chicago Manual of Style 17th edition (author-date)"},
				{Slug: "apa", Title: "American Psychological Association 7th edition"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cachePath := filepath.Join(t.TempDir(), "styles-cache.json")
	client := NewRepoClient(cachePath)
	client.IndexURL = srv.URL + "/tree"
	client.RawBaseURL = srv.URL

	entries, err := client.FetchIndex(context.Background())
	if err != nil {
		t.Fatalf("FetchIndex(tree) error = %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("len(entries) = %d, want 2 (%+v)", len(entries), entries)
	}
	if entries[0].Slug != "apa" || entries[1].Slug != "ieee" {
		t.Fatalf("unexpected entries from tree: %+v", entries)
	}
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("cache file not written: %v", err)
	}

	hitsBefore := hits.Load()
	cachedEntries, err := client.FetchIndex(context.Background())
	if err != nil {
		t.Fatalf("FetchIndex(fresh cache) error = %v", err)
	}
	if hits.Load() != hitsBefore {
		t.Fatalf("expected cache hit without HTTP call, hits went %d -> %d", hitsBefore, hits.Load())
	}
	if len(cachedEntries) != 2 {
		t.Fatalf("cached len = %d, want 2", len(cachedEntries))
	}

	cachePath2 := filepath.Join(t.TempDir(), "entries-cache.json")
	client2 := NewRepoClient(cachePath2)
	client2.IndexURL = srv.URL + "/entries"
	client2.RawBaseURL = srv.URL
	entries2, err := client2.FetchIndex(context.Background())
	if err != nil {
		t.Fatalf("FetchIndex(entries) error = %v", err)
	}
	if len(entries2) != 2 || entries2[0].Slug != "apa" || entries2[0].Title != "American Psychological Association 7th edition" {
		t.Fatalf("unexpected sorted entries: %+v", entries2)
	}

	srv.Close()
	offlineClient := NewRepoClient(cachePath2)
	offlineClient.IndexURL = srv.URL + "/entries"
	offlineClient.CacheTTL = time.Nanosecond
	time.Sleep(time.Millisecond)
	offlineEntries, err := offlineClient.FetchIndex(context.Background())
	if err != nil {
		t.Fatalf("FetchIndex(offline stale cache) error = %v", err)
	}
	if len(offlineEntries) != 2 {
		t.Fatalf("offline cached len = %d, want 2", len(offlineEntries))
	}
}

func TestSearchStylesCaseInsensitiveMultiWordAndLimit(t *testing.T) {
	entries := []RepoEntry{
		{Slug: "apa-6th-edition", Title: "American Psychological Association 6th edition"},
		{Slug: "apa", Title: "American Psychological Association 7th edition"},
		{Slug: "chicago-author-date", Title: "Chicago Manual of Style 17th edition (author-date)"},
		{Slug: "china-national-standard-gb-t-7714-2015-numeric", Title: "China National Standard GB/T 7714-2015 (numeric, 中文)"},
		{Slug: "ieee-transactions-on-medical-imaging", Title: "IEEE Transactions on Medical Imaging"},
	}

	res := SearchStyles(entries, "APA", 10)
	if len(res) != 2 {
		t.Fatalf("SearchStyles(APA) len = %d, want 2 (%+v)", len(res), res)
	}
	if res[0].Slug != "apa" {
		t.Fatalf("exact slug should rank first, got %q", res[0].Slug)
	}

	multi := SearchStyles(entries, "chicago AUTHOR", 10)
	if len(multi) != 1 || multi[0].Slug != "chicago-author-date" {
		t.Fatalf("multi-word search failed: %+v", multi)
	}

	gb := SearchStyles(entries, "gb-t 7714", 10)
	if len(gb) != 1 || gb[0].Slug != "china-national-standard-gb-t-7714-2015-numeric" {
		t.Fatalf("slug+title multi-word failed: %+v", gb)
	}

	limited := SearchStyles(entries, "", 2)
	if len(limited) != 2 {
		t.Fatalf("empty query with limit=2 returned %d", len(limited))
	}
}

func TestFetchStyleXMLValidationAndLimits(t *testing.T) {
	validXML, err := os.ReadFile(filepath.Join("testdata", "styles", "apa.csl"))
	if err != nil {
		t.Fatal(err)
	}

	var reqCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		switch r.URL.Path {
		case "/apa.csl":
			_, _ = w.Write(validXML)
		case "/oversize.csl":
			payload := strings.Repeat("a", (2<<20)+1024)
			_, _ = w.Write([]byte(payload))
		case "/invalid-xml.csl":
			_, _ = w.Write([]byte("<style><broken"))
		case "/non-csl.csl":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><article><info><title>Bad</title><id>bad</id></info></article>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewRepoClient(filepath.Join(t.TempDir(), "cache.json"))
	client.RawBaseURL = srv.URL

	badSlugs := []string{"", "../secret", "a/b", `a\b`, ".hidden", "foo?bar=1", "foo#bar", "foo..bar", "has space"}
	for _, slug := range badSlugs {
		if _, _, err := client.FetchStyleXML(context.Background(), slug); err == nil {
			t.Fatalf("expected slug %q to be rejected", slug)
		}
	}
	if reqCount.Load() != 0 {
		t.Fatalf("invalid slugs triggered %d HTTP requests", reqCount.Load())
	}

	for _, slug := range []string{"oversize", "invalid-xml", "non-csl", "missing"} {
		if _, _, err := client.FetchStyleXML(context.Background(), slug); err == nil {
			t.Fatalf("expected FetchStyleXML(%q) to fail", slug)
		}
	}

	raw, style, err := client.FetchStyleXML(context.Background(), "apa")
	if err != nil {
		t.Fatalf("FetchStyleXML(apa) error = %v", err)
	}
	if len(raw) == 0 || style == nil || style.Title == "" || style.ID == "" {
		t.Fatalf("unexpected valid FetchStyleXML result: len=%d style=%+v", len(raw), style)
	}
}

func TestPreviewStyleRendersCitationAndBibliography(t *testing.T) {
	apaXML, err := os.ReadFile(filepath.Join("testdata", "styles", "apa.csl"))
	if err != nil {
		t.Fatal(err)
	}
	apaPreview, err := PreviewStyle(apaXML, "en-US")
	if err != nil {
		t.Fatalf("PreviewStyle(apa) error = %v", err)
	}
	if strings.TrimSpace(apaPreview.Citation) == "" {
		t.Fatal("APA preview citation is empty")
	}
	if strings.TrimSpace(apaPreview.Bibliography) == "" {
		t.Fatal("APA preview bibliography is empty")
	}
	if !strings.Contains(apaPreview.Citation, "2015") || !strings.Contains(apaPreview.Citation, "2016") {
		t.Fatalf("APA preview citation missing sample years: %q", apaPreview.Citation)
	}
	if !strings.Contains(apaPreview.Bibliography, "Deep Learning") || !strings.Contains(apaPreview.Bibliography, "The Craft of Research") {
		t.Fatalf("APA preview bibliography missing sample titles: %q", apaPreview.Bibliography)
	}

	gbXML, err := os.ReadFile(filepath.Join("testdata", "styles", "china-national-standard-gb-t-7714-2015-numeric.csl"))
	if err != nil {
		t.Fatal(err)
	}
	gbPreview, err := PreviewStyle(gbXML, "")
	if err != nil {
		t.Fatalf("PreviewStyle(gb) error = %v", err)
	}
	if !strings.Contains(gbPreview.Citation, "[1") || !strings.Contains(gbPreview.Bibliography, "[1]") {
		t.Fatalf("GB/T 7714 preview missing numeric markers: cit=%q bib=%q", gbPreview.Citation, gbPreview.Bibliography)
	}

	if _, err := PreviewStyle([]byte("<invalid"), "en-US"); err == nil {
		t.Fatal("expected PreviewStyle to reject invalid CSL XML")
	}
}
