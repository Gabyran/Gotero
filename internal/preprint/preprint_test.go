package preprint

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDetectPreprint(t *testing.T) {
	tests := []struct {
		name      string
		itemType  string
		fields    map[string]string
		wantOK    bool
		wantKind  string
		wantDOI   string
		wantArXiv string
		wantQuery string
	}{
		{
			name:     "arxiv doi",
			itemType: "journalArticle",
			fields: map[string]string{
				"DOI": "https://doi.org/10.48550/arXiv.2301.12345",
			},
			wantOK:    true,
			wantKind:  "arxiv",
			wantDOI:   "10.48550/arXiv.2301.12345",
			wantArXiv: "2301.12345",
			wantQuery: "10.48550/arXiv.2301.12345",
		},
		{
			name:     "biorxiv doi",
			itemType: "preprint",
			fields: map[string]string{
				"DOI": "10.1101/2023.05.01.538999",
				"url": "https://www.biorxiv.org/content/10.1101/2023.05.01.538999v1",
			},
			wantOK:    true,
			wantKind:  "biorxiv",
			wantDOI:   "10.1101/2023.05.01.538999",
			wantQuery: "10.1101/2023.05.01.538999",
		},
		{
			name:     "medrxiv url",
			itemType: "webpage",
			fields: map[string]string{
				"url": "https://www.medrxiv.org/content/10.1101/2022.09.10.22279800v2.full",
			},
			wantOK:    true,
			wantKind:  "medrxiv",
			wantDOI:   "10.1101/2022.09.10.22279800",
			wantQuery: "10.1101/2022.09.10.22279800",
		},
		{
			name:     "arxiv url with version",
			itemType: "document",
			fields: map[string]string{
				"url": "https://arxiv.org/abs/2402.09999v2",
			},
			wantOK:    true,
			wantKind:  "arxiv",
			wantArXiv: "2402.09999",
			wantQuery: "10.48550/arXiv.2402.09999",
		},
		{
			name:     "archiveID arxiv",
			itemType: "preprint",
			fields: map[string]string{
				"archiveID": "arXiv:2311.01001",
			},
			wantOK:    true,
			wantKind:  "arxiv",
			wantArXiv: "2311.01001",
			wantQuery: "10.48550/arXiv.2311.01001",
		},
		{
			name:     "extra arxiv",
			itemType: "journalArticle",
			fields: map[string]string{
				"extra": "arXiv:2307.08888 [cs.CL]",
			},
			wantOK:    true,
			wantKind:  "arxiv",
			wantArXiv: "2307.08888",
			wantQuery: "10.48550/arXiv.2307.08888",
		},
		{
			name:     "generic preprint itemType",
			itemType: "preprint",
			fields: map[string]string{
				"DOI":        "10.31234/osf.io/xyz12",
				"repository": "PsyArXiv",
			},
			wantOK:    true,
			wantKind:  "preprint",
			wantDOI:   "10.31234/osf.io/xyz12",
			wantQuery: "10.31234/osf.io/xyz12",
		},
		{
			name:     "regular journal article",
			itemType: "journalArticle",
			fields: map[string]string{
				"DOI":              "10.1038/s41586-023-06000-0",
				"publicationTitle": "Nature",
			},
			wantOK: false,
		},
		{
			name:     "already upgraded journal article with provenance",
			itemType: "journalArticle",
			fields: map[string]string{
				"DOI":   "10.1038/s41586-024-07777-1",
				"extra": "arXiv:2301.12345\nPreprint DOI: 10.48550/arXiv.2301.12345",
			},
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ref, ok := DetectPreprint(tc.itemType, tc.fields)
			if ok != tc.wantOK {
				t.Fatalf("DetectPreprint() ok = %v, want %v (ref=%+v)", ok, tc.wantOK, ref)
			}
			if !tc.wantOK {
				return
			}
			if ref.Kind != tc.wantKind {
				t.Fatalf("Kind = %q, want %q", ref.Kind, tc.wantKind)
			}
			if tc.wantDOI != "" && ref.DOI != tc.wantDOI {
				t.Fatalf("DOI = %q, want %q", ref.DOI, tc.wantDOI)
			}
			if tc.wantArXiv != "" && ref.ArXivID != tc.wantArXiv {
				t.Fatalf("ArXivID = %q, want %q", ref.ArXivID, tc.wantArXiv)
			}
			if tc.wantQuery != "" && ref.LookupDOI() != tc.wantQuery {
				t.Fatalf("LookupDOI() = %q, want %q", ref.LookupDOI(), tc.wantQuery)
			}
		})
	}
}

func TestCheckerCrossrefLookupAndCache(t *testing.T) {
	var preprintHits atomic.Int32
	var pubHits atomic.Int32
	var sawUserHeader atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("mailto") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			sawUserHeader.Store(true)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/works/10.1101/2023.05.01.538999":
			preprintHits.Add(1)
			_, _ = w.Write([]byte(`{
				"status": "ok",
				"message": {
					"DOI": "10.1101/2023.05.01.538999",
					"relation": {
						"is-preprint-of": [
							{"id-type": "doi", "id": "10.1038/s41586-024-07777-1", "asserted-by": "subject"}
						]
					}
				}
			}`))
		case "/works/10.1038/s41586-024-07777-1":
			pubHits.Add(1)
			_, _ = w.Write([]byte(`{
				"status": "ok",
				"message": {
					"DOI": "10.1038/s41586-024-07777-1",
					"title": ["Published Neural Scaling Study"],
					"container-title": ["Nature"],
					"published-print": {"date-parts": [[2024, 6, 15]]},
					"volume": "630",
					"issue": "8016",
					"page": "123-130",
					"URL": "https://doi.org/10.1038/s41586-024-07777-1"
				}
			}`))
		case "/works/10.48550/arXiv.2301.00002":
			_, _ = w.Write([]byte(`{
				"status": "ok",
				"message": {
					"DOI": "10.48550/arXiv.2301.00002",
					"relation": {}
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	checker := &Checker{CrossrefBaseURL: srv.URL}
	ctx := context.Background()

	ref, ok := DetectPreprint("preprint", map[string]string{
		"DOI": "10.1101/2023.05.01.538999",
	})
	if !ok {
		t.Fatal("expected preprint detection")
	}

	pub, found, err := checker.Check(ctx, ref)
	if err != nil {
		t.Fatalf("Check() unexpected error: %v", err)
	}
	if !found {
		t.Fatal("expected published version to be found")
	}
	if pub.DOI != "10.1038/s41586-024-07777-1" ||
		pub.Title != "Published Neural Scaling Study" ||
		pub.Journal != "Nature" ||
		pub.Date != "2024-06-15" ||
		pub.Volume != "630" ||
		pub.Issue != "8016" ||
		pub.Pages != "123-130" ||
		pub.URL != "https://doi.org/10.1038/s41586-024-07777-1" {
		t.Fatalf("unexpected published metadata: %+v", pub)
	}
	if sawUserHeader.Load() {
		t.Fatal("checker sent disallowed privacy/auth metadata")
	}

	pub2, found2, err2 := checker.Check(ctx, ref)
	if err2 != nil || !found2 || pub2 != pub {
		t.Fatalf("expected cached result (%+v, %v, %v), got (%+v, %v, %v)", pub, found, err, pub2, found2, err2)
	}
	if preprintHits.Load() != 1 || pubHits.Load() != 1 {
		t.Fatalf("expected deduplicated cache hits (1, 1), got (%d, %d)", preprintHits.Load(), pubHits.Load())
	}

	noRelRef := PreprintRef{Kind: "arxiv", DOI: "10.48550/arXiv.2301.00002", ArXivID: "2301.00002"}
	if _, found, err := checker.Check(ctx, noRelRef); err != nil || found {
		t.Fatalf("no-relation expected (false, nil), got (%v, %v)", found, err)
	}

	notFoundRef := PreprintRef{Kind: "arxiv", DOI: "10.48550/arXiv.9999.99999", ArXivID: "9999.99999"}
	if _, found, err := checker.Check(ctx, notFoundRef); err != nil || found {
		t.Fatalf("404 expected (false, nil), got (%v, %v)", found, err)
	}

	srv.Close()
	offlineRef := PreprintRef{Kind: "biorxiv", DOI: "10.1101/2024.01.01.000001"}
	if _, found, err := checker.Check(ctx, offlineRef); found {
		t.Fatalf("offline expected found=false, got true (err=%v)", err)
	}
}

func TestBuildMergePatchPreservesCitationKeyAndExtra(t *testing.T) {
	existingFields := map[string]string{
		"title":       "Old Preprint Title",
		"DOI":         "10.48550/arXiv.2301.12345",
		"url":         "https://arxiv.org/abs/2301.12345",
		"date":        "2023-01",
		"citationKey": "smith2023scaling",
		"extra":       "arXiv:2301.12345\nNote: keep me",
	}
	ref := PreprintRef{
		Kind:    "arxiv",
		DOI:     "10.48550/arXiv.2301.12345",
		ArXivID: "2301.12345",
		URL:     "https://arxiv.org/abs/2301.12345",
	}
	pub := PublishedVersion{
		DOI:     "10.1038/s41586-024-07777-1",
		Title:   "Published Neural Scaling Study",
		Journal: "Nature",
		Date:    "2024-06-15",
		Volume:  "630",
		Issue:   "8016",
		Pages:   "123-130",
		URL:     "https://doi.org/10.1038/s41586-024-07777-1",
	}

	newType, patch := BuildMergePatch("preprint", existingFields, ref, pub)
	if newType != "journalArticle" {
		t.Fatalf("newType = %q, want journalArticle", newType)
	}
	if _, touchesCK := patch["citationKey"]; touchesCK {
		t.Fatalf("patch must not overwrite citationKey, got %q", patch["citationKey"])
	}
	if patch["DOI"] != pub.DOI ||
		patch["title"] != pub.Title ||
		patch["publicationTitle"] != pub.Journal ||
		patch["date"] != pub.Date ||
		patch["volume"] != pub.Volume ||
		patch["issue"] != pub.Issue ||
		patch["pages"] != pub.Pages ||
		patch["url"] != pub.URL {
		t.Fatalf("patch missing published fields: %+v", patch)
	}
	extra := patch["extra"]
	if !strings.Contains(extra, "Preprint DOI: 10.48550/arXiv.2301.12345") {
		t.Fatalf("extra missing Preprint DOI provenance: %q", extra)
	}
	if !strings.Contains(extra, "Note: keep me") {
		t.Fatalf("extra dropped existing line: %q", extra)
	}
	if count := strings.Count(strings.ToLower(extra), "arxiv:"); count != 1 {
		t.Fatalf("expected single arXiv line without duplication, got %d in %q", count, extra)
	}

	mergedFields := make(map[string]string, len(existingFields)+len(patch))
	for k, v := range existingFields {
		mergedFields[k] = v
	}
	for k, v := range patch {
		mergedFields[k] = v
	}
	_, patchAgain := BuildMergePatch(newType, mergedFields, ref, pub)
	if patchAgain["extra"] != "" && patchAgain["extra"] != extra {
		t.Fatalf("second BuildMergePatch should not duplicate provenance lines: %q vs %q", patchAgain["extra"], extra)
	}
}
