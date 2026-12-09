package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gotero/internal/i18n"
	"gotero/internal/retraction"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func TestRetractionDetailBannerAppearsOnlyForRetractedItem(t *testing.T) {
	prev := i18n.Requested()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() {
		i18n.SetLocale(prev)
	})

	a, _ := wp2bFreshApp(t)
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}

	if err := a.st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{
		Key:     "RWITEM01",
		Version: 1,
		Synced:  true,
		Data: map[string]any{
			"itemType":         "journalArticle",
			"title":            "Retracted Neural Scaling Study",
			"publicationTitle": "Nature",
			"date":             "2023",
			"DOI":              "https://doi.org/10.1038/s41586-023-00999-1",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{
		Key:     "RWITEM02",
		Version: 1,
		Synced:  true,
		Data: map[string]any{
			"itemType":         "journalArticle",
			"title":            "Clean Baseline Paper",
			"publicationTitle": "Science",
			"date":             "2024",
			"DOI":              "10.1126/science.clean0001",
		},
	}); err != nil {
		t.Fatal(err)
	}

	idx := retraction.NewIndex()
	csvData := "OriginalPaperDOI,RetractionNature,Reason,RetractionDate,Title,Journal\n" +
		"10.1038/s41586-023-00999-1,Retraction,+Duplication of Image;+Concerns/Issues About Data,2024-05-10,Retracted Neural Scaling Study,Nature\n"
	if err := idx.LoadCSV(strings.NewReader(csvData)); err != nil {
		t.Fatal(err)
	}
	a.setRetractionIndex(idx)

	a.layout.collections = true
	a.layout.tags = true
	a.layout.item = true
	wp2bInitApp(a)
	a.sig().sideW.Set(195)
	prevSplit := splitPct
	splitPct = 72
	t.Cleanup(func() {
		splitPct = prevSplit
	})

	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1400, 800)
	tt.Frame()

	if err := tt.Click("Retracted Neural Scaling Study"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	retractedTexts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"撤稿预警", "Retraction", "2024-05-10", "Duplication of Image"} {
		if !strings.Contains(retractedTexts, want) {
			t.Fatalf("expected retraction banner to contain %q; texts=%v", want, tt.Texts())
		}
	}

	a.setUILanguage(i18n.EnUS)
	tt.Frame()
	enTexts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"Retraction Warning", "Retraction", "2024-05-10", "Duplication of Image"} {
		if !strings.Contains(enTexts, want) {
			t.Fatalf("expected English retraction banner to contain %q; texts=%v", want, tt.Texts())
		}
	}

	if err := tt.Click("Clean Baseline Paper"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	cleanTexts := strings.Join(tt.Texts(), "\n")
	for _, banned := range []string{"撤稿预警", "Retraction Warning", "Duplication of Image"} {
		if strings.Contains(cleanTexts, banned) {
			t.Fatalf("clean item should not render retraction banner (%q found); texts=%v", banned, tt.Texts())
		}
	}
}

func retractionSyncTestApp(t *testing.T, dir string) *App {
	t.Helper()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1}
	a.layout.collections = true
	a.layout.tags = true
	a.layout.item = true
	wp2bInitApp(a)
	a.sig().sideW.Set(195)
	return a
}

func TestRetractionStartupSyncAndOfflineFallback(t *testing.T) {
	prev := i18n.Requested()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() {
		i18n.SetLocale(prev)
	})
	prevSplit := splitPct
	splitPct = 72
	t.Cleanup(func() {
		splitPct = prevSplit
	})

	var failMode atomic.Bool
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if failMode.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("ETag", `"rw-startup-v1"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OriginalPaperDOI,RetractionNature,Reason,RetractionDate,Title,Journal\n" +
			"10.1038/s41586-024-07777-1,Retraction,+Duplication of Image,2024-08-12,Synced Retracted Paper,Nature\n"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	cachePath := filepath.Join(dir, "retraction-cache.json")

	t.Run("initial sync writes cache and refreshes detail banner", func(t *testing.T) {
		a := retractionSyncTestApp(t, dir)
		ctx := context.Background()
		lib := sync.Library{Type: sync.UserLibrary, ID: 1}
		if err := a.st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{
			Key:     "RWSYNC01",
			Version: 1,
			Synced:  true,
			Data: map[string]any{
				"itemType":         "journalArticle",
				"title":            "Synced Retracted Paper",
				"publicationTitle": "Nature",
				"date":             "2024",
				"DOI":              "https://doi.org/10.1038/s41586-024-07777-1",
			},
		}); err != nil {
			t.Fatal(err)
		}
		wp2bInitApp(a)

		tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1400, 800)
		tt.Frame()
		if err := tt.Click("Synced Retracted Paper"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()

		beforeTexts := strings.Join(tt.Texts(), "\n")
		if strings.Contains(beforeTexts, "撤稿预警") {
			t.Fatalf("expected no banner before startup sync; texts=%v", tt.Texts())
		}

		a.setRetractionSourceURL(srv.URL)
		a.startRetractionSync()
		a.imp.wg.Wait()
		drainV1UI(a)
		tt.Frame()

		afterTexts := strings.Join(tt.Texts(), "\n")
		for _, want := range []string{"撤稿预警", "Retraction", "2024-08-12", "Duplication of Image"} {
			if !strings.Contains(afterTexts, want) {
				t.Fatalf("expected banner after startup sync to contain %q; texts=%v", want, tt.Texts())
			}
		}

		info, err := os.Stat(cachePath)
		if err != nil || info.Size() == 0 {
			t.Fatalf("expected retraction-cache.json to exist and be non-empty, stat=%v err=%v", info, err)
		}
		if got := hits.Load(); got != 1 {
			t.Fatalf("expected 1 HTTP sync request, got %d", got)
		}
	})

	t.Run("fresh cache under 24h skips network and loads in background", func(t *testing.T) {
		failMode.Store(true)
		a := retractionSyncTestApp(t, dir)
		tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1400, 800)
		a.setRetractionSourceURL(srv.URL)
		a.startRetractionSync()
		a.imp.wg.Wait()
		drainV1UI(a)
		tt.Frame()

		if err := tt.Click("Synced Retracted Paper"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()

		if got := hits.Load(); got != 1 {
			t.Fatalf("expected fresh cache <24h to skip HTTP sync (hits=%d, want 1)", got)
		}
		texts := strings.Join(tt.Texts(), "\n")
		for _, want := range []string{"撤稿预警", "2024-08-12", "Duplication of Image"} {
			if !strings.Contains(texts, want) {
				t.Fatalf("expected banner from background-loaded fresh cache to contain %q; texts=%v", want, tt.Texts())
			}
		}
	})

	t.Run("stale cache falls back to local cache on HTTP 500", func(t *testing.T) {
		past := time.Now().Add(-25 * time.Hour)
		if err := os.Chtimes(cachePath, past, past); err != nil {
			t.Fatal(err)
		}
		failMode.Store(true)

		a := retractionSyncTestApp(t, dir)
		tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1400, 800)
		a.setRetractionSourceURL(srv.URL)
		a.startRetractionSync()
		a.imp.wg.Wait()
		drainV1UI(a)
		tt.Frame()

		if err := tt.Click("Synced Retracted Paper"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()

		if got := hits.Load(); got != 2 {
			t.Fatalf("expected stale cache >24h to attempt HTTP sync (hits=%d, want 2)", got)
		}
		texts := strings.Join(tt.Texts(), "\n")
		for _, want := range []string{"撤稿预警", "2024-08-12", "Duplication of Image"} {
			if !strings.Contains(texts, want) {
				t.Fatalf("expected banner from cache fallback on 500 to contain %q; texts=%v", want, tt.Texts())
			}
		}
	})

	t.Run("stale cache falls back to local cache when offline", func(t *testing.T) {
		srv.Close()
		a := retractionSyncTestApp(t, dir)
		tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1400, 800)
		a.setRetractionSourceURL(srv.URL)
		a.startRetractionSync()
		a.imp.wg.Wait()
		drainV1UI(a)
		tt.Frame()

		if err := tt.Click("Synced Retracted Paper"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()

		texts := strings.Join(tt.Texts(), "\n")
		for _, want := range []string{"撤稿预警", "2024-08-12", "Duplication of Image"} {
			if !strings.Contains(texts, want) {
				t.Fatalf("expected banner from cache fallback when offline to contain %q; texts=%v", want, tt.Texts())
			}
		}
	})
}
