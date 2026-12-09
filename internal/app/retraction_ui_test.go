package app

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/i18n"
	"gotero/internal/retraction"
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
