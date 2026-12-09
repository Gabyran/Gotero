package retraction

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestNormalizeDOI(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"10.1038/s41586-020-2649-2", "10.1038/s41586-020-2649-2"},
		{"https://doi.org/10.1038/S41586-020-2649-2", "10.1038/s41586-020-2649-2"},
		{"http://dx.doi.org/10.1126/science.abc1234.", "10.1126/science.abc1234"},
		{"  doi: 10.1016/j.cell.2021.01.001;  ", "10.1016/j.cell.2021.01.001"},
		{"HTTPS://DX.DOI.ORG/10.1000/XYZ,", "10.1000/xyz"},
		{"doi:https://doi.org/10.1000/ABC", "10.1000/abc"},
		{"10.1016/S0140-6736(20)31180-6", "10.1016/s0140-6736(20)31180-6"},
		{"", ""},
		{"   ", ""},
		{"https://doi.org/", ""},
	}
	for _, tc := range cases {
		if got := NormalizeDOI(tc.raw); got != tc.want {
			t.Errorf("NormalizeDOI(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestExtractDOI(t *testing.T) {
	cases := []struct {
		name   string
		fields map[string]string
		want   string
	}{
		{
			name: "prefers DOI field over extra",
			fields: map[string]string{
				"DOI":   "https://doi.org/10.1038/s41586-020-2649-2",
				"extra": "DOI: 10.9999/should-not-win",
			},
			want: "10.1038/s41586-020-2649-2",
		},
		{
			name: "falls back to extra DOI line",
			fields: map[string]string{
				"DOI":   "",
				"extra": "PMID: 123456\nDOI: http://dx.doi.org/10.1126/SCIENCE.abc1234.\nNote: extra note",
			},
			want: "10.1126/science.abc1234",
		},
		{
			name: "extracts lowercase doi line in extra",
			fields: map[string]string{
				"extra": "doi: 10.1016/j.cell.2021.01.001",
			},
			want: "10.1016/j.cell.2021.01.001",
		},
		{
			name: "returns empty when absent",
			fields: map[string]string{
				"extra": "PMID: 987654",
			},
			want: "",
		},
		{
			name:   "nil fields",
			fields: nil,
			want:   "",
		},
	}
	for _, tc := range cases {
		if got := ExtractDOI(tc.fields); got != tc.want {
			t.Errorf("%s: ExtractDOI = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestIndexLoadCSVAndLookup(t *testing.T) {
	csvData := "\xef\xbb\xbfOriginalPaperDOI,RetractionNature,Reason,RetractionDate,Title,Journal\n" +
		"https://doi.org/10.1038/s41586-020-2649-2,Retraction,+Duplication of Image;+Concerns/Issues About Data,2023-06-15,Sample Retracted Paper,Nature\n" +
		"10.1126/science.eoc2024,Expression of Concern,+Investigation by Journal,2024-02-01,Sample Concern Paper,Science\n" +
		",Retraction,+Missing DOI,2022-01-01,No DOI Paper,Unknown\n"

	idx := NewIndex()
	if err := idx.LoadCSV(strings.NewReader(csvData)); err != nil {
		t.Fatalf("LoadCSV failed: %v", err)
	}
	if idx.Len() != 2 {
		t.Fatalf("Len() = %d, want 2", idx.Len())
	}

	rec, ok := idx.Lookup("doi:10.1038/S41586-020-2649-2.")
	if !ok {
		t.Fatal("expected hit for 10.1038/s41586-020-2649-2")
	}
	if rec.RetractionNature != "Retraction" {
		t.Errorf("RetractionNature = %q, want Retraction", rec.RetractionNature)
	}
	if rec.RetractionDate != "2023-06-15" {
		t.Errorf("RetractionDate = %q, want 2023-06-15", rec.RetractionDate)
	}
	if rec.Title != "Sample Retracted Paper" || rec.Journal != "Nature" {
		t.Errorf("unexpected metadata: %+v", rec)
	}
	if !strings.Contains(rec.Reason, "Duplication of Image") {
		t.Errorf("Reason = %q, want Duplication of Image", rec.Reason)
	}

	concern, ok := idx.LookupFields(map[string]string{
		"extra": "PMID: 111\nDOI: http://dx.doi.org/10.1126/SCIENCE.eoc2024",
	})
	if !ok {
		t.Fatal("expected LookupFields hit from extra DOI")
	}
	if concern.RetractionNature != "Expression of Concern" {
		t.Errorf("RetractionNature = %q, want Expression of Concern", concern.RetractionNature)
	}

	if _, ok := idx.Lookup("10.1000/clean-paper"); ok {
		t.Fatal("unexpected hit for clean paper")
	}
}

func TestIndexCachePersistence(t *testing.T) {
	csvData := "Journal,Title,RetractionDate,Reason,RetractionNature,OriginalPaperDOI\n" +
		"Lancet,Cached Retracted Study,2024-03-20,+Falsification/Fabrication of Data,Retraction,10.1016/s0140-6736(24)00001-1\n"

	idx := NewIndex()
	if err := idx.LoadCSV(strings.NewReader(csvData)); err != nil {
		t.Fatalf("LoadCSV failed: %v", err)
	}

	cachePath := filepath.Join(t.TempDir(), "retraction-cache.json")
	if err := idx.SaveCache(cachePath); err != nil {
		t.Fatalf("SaveCache failed: %v", err)
	}

	reloaded := NewIndex()
	if err := reloaded.LoadCache(cachePath); err != nil {
		t.Fatalf("LoadCache failed: %v", err)
	}
	rec, ok := reloaded.Lookup("https://doi.org/10.1016/S0140-6736(24)00001-1")
	if !ok {
		t.Fatal("expected hit after LoadCache")
	}
	if rec.Title != "Cached Retracted Study" || rec.Journal != "Lancet" || rec.RetractionDate != "2024-03-20" {
		t.Errorf("unexpected reloaded record: %+v", rec)
	}
}

func TestIndexSyncETagAndOfflineFallback(t *testing.T) {
	var (
		mu       sync.Mutex
		etag     = `"rw-v1"`
		body     = "OriginalPaperDOI,RetractionNature,Reason,RetractionDate,Title,Journal\n10.1000/rw-sync-1,Retraction,+Plagiarism,2024-01-10,Sync V1,Journal One\n"
		failMode bool
		gotINM   []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		gotINM = append(gotINM, r.Header.Get("If-None-Match"))
		if failMode {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	cachePath := filepath.Join(t.TempDir(), "retraction-cache.json")
	ctx := context.Background()

	idx1 := NewIndex()
	if err := idx1.Sync(ctx, srv.URL, cachePath); err != nil {
		t.Fatalf("initial Sync failed: %v", err)
	}
	if rec, ok := idx1.Lookup("10.1000/rw-sync-1"); !ok || rec.Title != "Sync V1" {
		t.Fatalf("expected Sync V1 hit, got %+v ok=%v", rec, ok)
	}

	idx2 := NewIndex()
	if err := idx2.Sync(ctx, srv.URL, cachePath); err != nil {
		t.Fatalf("304 Sync failed: %v", err)
	}
	if rec, ok := idx2.Lookup("10.1000/rw-sync-1"); !ok || rec.Title != "Sync V1" {
		t.Fatalf("expected cached V1 hit on 304, got %+v ok=%v", rec, ok)
	}

	mu.Lock()
	if len(gotINM) < 2 || gotINM[1] != `"rw-v1"` {
		t.Fatalf("expected If-None-Match \"rw-v1\", got %v", gotINM)
	}
	etag = `"rw-v2"`
	body = "OriginalPaperDOI,RetractionNature,Reason,RetractionDate,Title,Journal\n10.1000/rw-sync-2,Expression of Concern,+Error in Analyses,2024-05-01,Sync V2,Journal Two\n"
	mu.Unlock()

	if err := idx2.Sync(ctx, srv.URL, cachePath); err != nil {
		t.Fatalf("v2 Sync failed: %v", err)
	}
	if rec, ok := idx2.Lookup("10.1000/rw-sync-2"); !ok || rec.Title != "Sync V2" {
		t.Fatalf("expected Sync V2 hit, got %+v ok=%v", rec, ok)
	}

	mu.Lock()
	failMode = true
	mu.Unlock()
	idx3 := NewIndex()
	if err := idx3.Sync(ctx, srv.URL, cachePath); err != nil {
		t.Fatalf("HTTP 500 should gracefully fall back to cache, got err: %v", err)
	}
	if _, ok := idx3.Lookup("10.1000/rw-sync-2"); !ok {
		t.Fatal("expected V2 hit from cache on HTTP 500 fallback")
	}

	srv.Close()
	idx4 := NewIndex()
	if err := idx4.Sync(ctx, srv.URL, cachePath); err != nil {
		t.Fatalf("offline Sync should gracefully fall back to cache, got err: %v", err)
	}
	if rec, ok := idx4.Lookup("10.1000/rw-sync-2"); !ok || rec.RetractionNature != "Expression of Concern" {
		t.Fatalf("expected cached V2 hit when offline, got %+v ok=%v", rec, ok)
	}
}

func TestIndexConcurrentAccess(t *testing.T) {
	csvData := "OriginalPaperDOI,RetractionNature,Reason,RetractionDate,Title,Journal\n" +
		"10.1000/conc-1,Retraction,+Duplication,2024-01-01,Concurrent Paper,J1\n"
	idx := NewIndex()
	if err := idx.LoadCSV(strings.NewReader(csvData)); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if id%4 == 0 && j%5 == 0 {
					_ = idx.LoadCSV(strings.NewReader(csvData))
				}
				_, _ = idx.Lookup("10.1000/conc-1")
				_, _ = idx.LookupFields(map[string]string{"DOI": "10.1000/conc-1"})
				_ = idx.Len()
			}
		}(i)
	}
	wg.Wait()
}

func TestIndexSyncEmptyCSVPreservesCacheAndErrors(t *testing.T) {
	var (
		mu   sync.Mutex
		body = "OriginalPaperDOI,RetractionNature,Reason,RetractionDate,Title,Journal\n" +
			"10.1000/keep-1,Retraction,+Duplication,2024-04-01,Keep Me,Journal Keep\n"
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		respBody := body
		mu.Unlock()
		w.Header().Set("ETag", `"v1"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(respBody))
	}))
	defer srv.Close()

	cachePath := filepath.Join(t.TempDir(), "retraction-cache.json")
	ctx := context.Background()

	idx := NewIndex()
	if err := idx.Sync(ctx, srv.URL, cachePath); err != nil {
		t.Fatalf("initial Sync failed: %v", err)
	}
	if _, ok := idx.Lookup("10.1000/keep-1"); !ok {
		t.Fatal("expected initial record to be present")
	}

	mu.Lock()
	body = "OriginalPaperDOI,RetractionNature,Reason,RetractionDate,Title,Journal\n"
	mu.Unlock()

	if err := idx.Sync(ctx, srv.URL, cachePath); err == nil {
		t.Fatal("expected error when server returns HTTP 200 with zero records")
	}
	if _, ok := idx.Lookup("10.1000/keep-1"); !ok {
		t.Fatal("expected in-memory index to preserve old records on zero-record response")
	}

	reloaded := NewIndex()
	if err := reloaded.LoadCache(cachePath); err != nil {
		t.Fatalf("LoadCache failed: %v", err)
	}
	if _, ok := reloaded.Lookup("10.1000/keep-1"); !ok {
		t.Fatal("expected on-disk cache to preserve old records on zero-record response")
	}
}
