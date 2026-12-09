package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gotero/internal/i18n"
	"gotero/internal/preprint"
	"gotero/internal/sync"
)

func TestPreprintDetailBannerAndOneClickUpgrade(t *testing.T) {
	prev := i18n.Requested()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() {
		i18n.SetLocale(prev)
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/query":
			w.Header().Set("Content-Type", "application/atom+xml")
			switch r.URL.Query().Get("id_list") {
			case "2301.12345":
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <id>http://arxiv.org/abs/2301.12345v1</id>
    <arxiv:doi xmlns:arxiv="http://arxiv.org/schemas/atom">10.1038/s41586-024-07777-1</arxiv:doi>
  </entry>
</feed>`))
			default:
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"></feed>`))
			}
		case "/works/10.1038/s41586-024-07777-1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"status": "ok",
				"message": {
					"DOI": "10.1038/s41586-024-07777-1",
					"title": ["Published Neural Scaling Paper"],
					"container-title": ["Nature"],
					"published-print": {"date-parts": [[2024, 6, 15]]},
					"volume": "630",
					"issue": "8016",
					"page": "123-130",
					"URL": "https://doi.org/10.1038/s41586-024-07777-1"
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	a, _ := wp2bFreshApp(t)
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}

	if err := a.st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{
		Key:     "PRE00001",
		Version: 1,
		Synced:  true,
		Data: map[string]any{
			"itemType":    "preprint",
			"title":       "Scaling Preprint Draft",
			"repository":  "arXiv",
			"archiveID":   "arXiv:2301.12345",
			"date":        "2023-01",
			"DOI":         "10.48550/arXiv.2301.12345",
			"url":         "https://arxiv.org/abs/2301.12345",
			"citationKey": "smith2023preprint",
			"extra":       "arXiv:2301.12345",
			"tags": []any{
				map[string]any{"tag": "ml"},
				map[string]any{"tag": "keep-tag"},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{
		Key:     "ATT00001",
		Version: 1,
		Synced:  true,
		Data: map[string]any{
			"itemType":    "attachment",
			"parentItem":  "PRE00001",
			"linkMode":    "imported_file",
			"title":       "preprint.pdf",
			"contentType": "application/pdf",
			"filename":    "preprint.pdf",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{
		Key:     "NOT00001",
		Version: 1,
		Synced:  true,
		Data: map[string]any{
			"itemType":   "note",
			"parentItem": "PRE00001",
			"note":       "<p>Important reading note</p>",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{
		Key:     "ANN00001",
		Version: 1,
		Synced:  true,
		Data: map[string]any{
			"itemType":            "annotation",
			"parentItem":          "ATT00001",
			"annotationType":      "highlight",
			"annotationText":      "Key highlight",
			"annotationComment":   "Keep annotation",
			"annotationColor":     "#ffd400",
			"annotationPageLabel": "1",
			"annotationSortIndex": "00001|000001|00000",
			"annotationPosition":  "{}",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{
		Key:     "PRE00002",
		Version: 1,
		Synced:  true,
		Data: map[string]any{
			"itemType": "preprint",
			"title":    "Unpublished Preprint",
			"DOI":      "10.48550/arXiv.2401.99999",
		},
	}); err != nil {
		t.Fatal(err)
	}

	a.setPreprintChecker(&preprint.Checker{
		CrossrefBaseURL: srv.URL,
		BioRxivBaseURL:  srv.URL,
		ArXivBaseURL:    srv.URL,
	})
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

	if err := tt.Click("Unpublished Preprint"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.imp.wg.Wait()
	drainV1UI(a)
	tt.Frame()

	unpubTexts := strings.Join(tt.Texts(), "\n")
	for _, banned := range []string{"发现正式发表版", "Published Version Available", "更新为正式发表版", "Update to Published Version"} {
		if strings.Contains(unpubTexts, banned) {
			t.Fatalf("unpublished preprint should not show banner (%q found); texts=%v", banned, tt.Texts())
		}
	}

	if err := tt.Click("Scaling Preprint Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.imp.wg.Wait()
	drainV1UI(a)
	tt.Frame()

	zhTexts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"发现正式发表版", "Nature", "10.1038/s41586-024-07777-1", "更新为正式发表版"} {
		if !strings.Contains(zhTexts, want) {
			t.Fatalf("expected Chinese preprint banner to contain %q; texts=%v", want, tt.Texts())
		}
	}

	a.setUILanguage(i18n.EnUS)
	tt.Frame()
	enTexts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"Published Version Available", "Nature", "10.1038/s41586-024-07777-1", "Update to Published Version"} {
		if !strings.Contains(enTexts, want) {
			t.Fatalf("expected English preprint banner to contain %q; texts=%v", want, tt.Texts())
		}
	}

	if err := tt.Click("Update to Published Version"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	afterTexts := strings.Join(tt.Texts(), "\n")
	for _, banned := range []string{"Published Version Available", "Update to Published Version", "发现正式发表版", "更新为正式发表版"} {
		if strings.Contains(afterTexts, banned) {
			t.Fatalf("expected preprint banner to disappear after upgrade (%q found); texts=%v", banned, tt.Texts())
		}
	}
	if !strings.Contains(afterTexts, "Published Neural Scaling Paper") {
		t.Fatalf("expected updated title in UI; texts=%v", tt.Texts())
	}

	id, err := a.st.ItemIDByKey(1, "PRE00001")
	if err != nil || id == 0 {
		t.Fatalf("ItemIDByKey error=%v id=%d", err, id)
	}
	d, err := a.st.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	if d.Type != "journalArticle" {
		t.Fatalf("Detail.Type = %q, want journalArticle", d.Type)
	}
	if d.Title != "Published Neural Scaling Paper" {
		t.Fatalf("Detail.Title = %q", d.Title)
	}
	fields := detailFieldsMap(d.Fields)
	if fields["citationKey"] != "smith2023preprint" {
		t.Fatalf("citationKey = %q, want smith2023preprint", fields["citationKey"])
	}
	if fields["DOI"] != "10.1038/s41586-024-07777-1" ||
		fields["publicationTitle"] != "Nature" ||
		fields["date"] != "2024-06-15" ||
		fields["volume"] != "630" ||
		fields["issue"] != "8016" ||
		fields["pages"] != "123-130" {
		t.Fatalf("unexpected updated fields: %+v", fields)
	}
	if !strings.Contains(fields["extra"], "Preprint DOI: 10.48550/arXiv.2301.12345") {
		t.Fatalf("extra missing Preprint DOI provenance: %q", fields["extra"])
	}
	if len(d.Attachments) != 1 || d.Attachments[0].Title != "preprint.pdf" {
		t.Fatalf("attachments not preserved: %+v", d.Attachments)
	}
	if len(d.Notes) != 1 {
		t.Fatalf("notes not preserved: %+v", d.Notes)
	}
	if len(d.Annotations) != 1 || d.Annotations[0].Comment != "Keep annotation" {
		t.Fatalf("annotations not preserved: %+v", d.Annotations)
	}
	if len(d.Tags) != 2 {
		t.Fatalf("tags not preserved: %+v", d.Tags)
	}
}
