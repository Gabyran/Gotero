package app

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/i18n"
	"gotero/internal/retraction"
	"gotero/internal/sync"
)

func z11LibRetractionIndex(t *testing.T) *retraction.Index {
	t.Helper()
	idx := retraction.NewIndex()
	csvData := "OriginalPaperDOI,RetractionNature,Reason,RetractionDate,Title,Journal\n" +
		"10.1038/s41586-023-00999-1,Retraction,+Duplication of Image,2024-05-10,Retracted Study One,Nature\n" +
		"10.1038/s41586-023-00999-2,Retraction,+Data Fabrication,2024-06-15,Retracted Study Two,Nature\n"
	if err := idx.LoadCSV(strings.NewReader(csvData)); err != nil {
		t.Fatal(err)
	}
	return idx
}

func TestZ11LibRetractionBannerDismissPersistsAcrossReselectResyncAndRestart(t *testing.T) {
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

	dir := t.TempDir()
	a := retractionSyncTestApp(t, dir)
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}

	for _, item := range []struct {
		key, title, doi string
	}{
		{"RWDISM01", "Retracted Study One", "https://doi.org/10.1038/s41586-023-00999-1"},
		{"RWDISM02", "Retracted Study Two", "10.1038/s41586-023-00999-2"},
	} {
		if err := a.st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{
			Key:     item.key,
			Version: 1,
			Synced:  true,
			Data: map[string]any{
				"itemType":         "journalArticle",
				"title":            item.title,
				"publicationTitle": "Nature",
				"date":             "2023",
				"DOI":              item.doi,
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	wp2bInitApp(a)
	a.setRetractionIndex(z11LibRetractionIndex(t))

	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1400, 800)
	tt.Frame()

	if err := tt.Click("Retracted Study One"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("撤稿预警") || !tt.HasText("隐藏此提示") {
		t.Fatalf("expected retraction banner and dismiss button; texts=%v", tt.Texts())
	}

	a.setUILanguage(i18n.EnUS)
	tt.Frame()
	if !tt.HasText("Hide Notice") {
		t.Fatalf("expected English dismiss button Hide Notice; texts=%v", tt.Texts())
	}
	a.setUILanguage(i18n.ZhCN)
	tt.Frame()

	if err := tt.Click("隐藏此提示"); err != nil {
		t.Fatalf("click dismiss button: %v; texts=%v", err, tt.Texts())
	}
	tt.Frame()

	if tt.HasText("撤稿预警") {
		t.Fatalf("dismissed banner still visible; texts=%v", tt.Texts())
	}
	if raw := strings.TrimSpace(a.st.Pref("retraction.dismissed", "")); raw == "" {
		t.Fatal("expected retraction.dismissed pref to be persisted")
	}

	if err := tt.Click("Retracted Study Two"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("撤稿预警") {
		t.Fatalf("other retracted item should still show banner; texts=%v", tt.Texts())
	}

	if err := tt.Click("Retracted Study One"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("撤稿预警") {
		t.Fatalf("reselecting dismissed item resurfaced banner; texts=%v", tt.Texts())
	}

	a.setRetractionIndex(z11LibRetractionIndex(t))
	tt.Frame()
	if tt.HasText("撤稿预警") {
		t.Fatalf("resyncing retraction index resurfaced dismissed banner; texts=%v", tt.Texts())
	}

	tt.Close()
	a.st.Close()

	a2 := retractionSyncTestApp(t, dir)
	a2.setRetractionIndex(z11LibRetractionIndex(t))
	tt2 := newV1Tester(t, func() { wp2bHarnessView(a2) }, 1400, 800)
	tt2.Frame()

	if err := tt2.Click("Retracted Study One"); err != nil {
		t.Fatal(err)
	}
	tt2.Frame()
	if tt2.HasText("撤稿预警") {
		t.Fatalf("dismissed banner resurfaced after restart; texts=%v", tt2.Texts())
	}

	if err := tt2.Click("Retracted Study Two"); err != nil {
		t.Fatal(err)
	}
	tt2.Frame()
	if !tt2.HasText("撤稿预警") {
		t.Fatalf("non-dismissed item should still show banner after restart; texts=%v", tt2.Texts())
	}
}
