package preprint

import (
	"context"
	"errors"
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
				"DOI":        "10.21203/rs.3.rs-123456/v1",
				"repository": "Research Square",
			},
			wantOK:    true,
			wantKind:  "preprint",
			wantDOI:   "10.21203/rs.3.rs-123456/v1",
			wantQuery: "10.21203/rs.3.rs-123456/v1",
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

func TestCheckerBioRxivAndMedRxivLookup(t *testing.T) {
	var bioHits atomic.Int32
	var pubHits atomic.Int32
	var crossrefPreprintHits atomic.Int32
	var sawUserHeader atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("mailto") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			sawUserHeader.Store(true)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/details/biorxiv/10.1101/2020.03.22.002386":
			bioHits.Add(1)
			_, _ = w.Write([]byte(`{
				"collection": [
					{"doi": "10.1101/2020.03.22.002386", "version": "1", "published": "NA"},
					{"doi": "10.1101/2020.03.22.002386", "version": "2", "published": "10.1038/s41586-020-2286-9"}
				]
			}`))
		case "/details/medrxiv/10.1101/2022.09.10.22279800":
			_, _ = w.Write([]byte(`{
				"collection": [
					{"doi": "10.1101/2022.09.10.22279800", "version": "1", "published": "10.1001/jama.2023.0001"},
					{"doi": "10.1101/2022.09.10.22279800", "version": "2", "published": "NA"}
				]
			}`))
		case "/details/biorxiv/10.1101/2024.01.01.000001":
			_, _ = w.Write([]byte(`{
				"collection": [
					{"doi": "10.1101/2024.01.01.000001", "version": "1", "published": "NA"}
				]
			}`))
		case "/works/10.1038/s41586-020-2286-9":
			pubHits.Add(1)
			_, _ = w.Write([]byte(`{
				"status": "ok",
				"message": {
					"DOI": "10.1038/s41586-020-2286-9",
					"title": ["Cryo-EM Structure Study"],
					"container-title": ["Nature"],
					"published-print": {"date-parts": [[2020, 6, 4]]},
					"volume": "582",
					"issue": "7810",
					"page": "123-130",
					"URL": "https://doi.org/10.1038/s41586-020-2286-9"
				}
			}`))
		case "/works/10.1001/jama.2023.0001":
			_, _ = w.Write([]byte(`{
				"status": "ok",
				"message": {
					"DOI": "10.1001/jama.2023.0001",
					"title": ["Clinical Cohort Outcomes"],
					"container-title": ["JAMA"],
					"published-print": {"date-parts": [[2023, 2]]},
					"volume": "329",
					"issue": "5",
					"page": "401-410",
					"URL": "https://doi.org/10.1001/jama.2023.0001"
				}
			}`))
		case "/works/10.1101/2020.03.22.002386", "/works/10.1101/2022.09.10.22279800":
			crossrefPreprintHits.Add(1)
			_, _ = w.Write([]byte(`{"status":"ok","message":{"DOI":"10.1101/2020.03.22.002386","relation":{}}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	checker := &Checker{
		CrossrefBaseURL: srv.URL,
		BioRxivBaseURL:  srv.URL,
		ArXivBaseURL:    srv.URL,
	}
	ctx := context.Background()

	bioRef, ok := DetectPreprint("preprint", map[string]string{
		"DOI": "10.1101/2020.03.22.002386",
		"url": "https://www.biorxiv.org/content/10.1101/2020.03.22.002386v2",
	})
	if !ok {
		t.Fatal("expected bioRxiv detection")
	}
	pub, found, err := checker.Check(ctx, bioRef)
	if err != nil {
		t.Fatalf("bioRxiv Check() error: %v", err)
	}
	if !found {
		t.Fatal("expected bioRxiv published version to be found")
	}
	if pub.DOI != "10.1038/s41586-020-2286-9" ||
		pub.Title != "Cryo-EM Structure Study" ||
		pub.Journal != "Nature" ||
		pub.Date != "2020-06-04" ||
		pub.Volume != "582" ||
		pub.Issue != "7810" ||
		pub.Pages != "123-130" {
		t.Fatalf("unexpected bioRxiv published metadata: %+v", pub)
	}
	if crossrefPreprintHits.Load() != 0 {
		t.Fatalf("bioRxiv lookup must not query Crossref for preprint DOI, got %d hits", crossrefPreprintHits.Load())
	}
	if sawUserHeader.Load() {
		t.Fatal("checker sent disallowed privacy/auth metadata")
	}

	pub2, found2, err2 := checker.Check(ctx, bioRef)
	if err2 != nil || !found2 || pub2 != pub {
		t.Fatalf("expected cached bioRxiv result (%+v, %v, %v), got (%+v, %v, %v)", pub, found, err, pub2, found2, err2)
	}
	if bioHits.Load() != 1 || pubHits.Load() != 1 {
		t.Fatalf("expected deduplicated cache hits (1, 1), got (%d, %d)", bioHits.Load(), pubHits.Load())
	}

	medRef, ok := DetectPreprint("webpage", map[string]string{
		"url": "https://www.medrxiv.org/content/10.1101/2022.09.10.22279800v2.full",
	})
	if !ok {
		t.Fatal("expected medRxiv detection")
	}
	medPub, medFound, err := checker.Check(ctx, medRef)
	if err != nil || !medFound || medPub.DOI != "10.1001/jama.2023.0001" || medPub.Journal != "JAMA" {
		t.Fatalf("medRxiv Check() got (%+v, %v, %v)", medPub, medFound, err)
	}

	unpubBio := PreprintRef{Kind: "biorxiv", DOI: "10.1101/2024.01.01.000001"}
	if _, found, err := checker.Check(ctx, unpubBio); err != nil || found {
		t.Fatalf("unpublished bioRxiv expected (false, nil), got (%v, %v)", found, err)
	}
}

func TestCheckerArXivAtomLookup(t *testing.T) {
	var arxivHits atomic.Int32
	var pubHits atomic.Int32
	var crossrefArXivHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/query":
			arxivHits.Add(1)
			w.Header().Set("Content-Type", "application/atom+xml")
			switch r.URL.Query().Get("id_list") {
			case "1706.03762":
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <id>http://arxiv.org/abs/1706.03762v7</id>
    <title>Attention Is All You Need</title>
    <arxiv:doi xmlns:arxiv="http://arxiv.org/schemas/atom">10.5555/3295222.3295349</arxiv:doi>
  </entry>
</feed>`))
			case "2301.00002":
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <id>http://arxiv.org/abs/2301.00002v1</id>
    <title>Unpublished Draft</title>
  </entry>
</feed>`))
			default:
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"></feed>`))
			}
		case "/works/10.5555/3295222.3295349":
			pubHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"status": "ok",
				"message": {
					"DOI": "10.5555/3295222.3295349",
					"title": ["Attention Is All You Need"],
					"container-title": ["Advances in Neural Information Processing Systems"],
					"published-print": {"date-parts": [[2017, 12]]},
					"volume": "30",
					"page": "6000-6010",
					"URL": "https://doi.org/10.5555/3295222.3295349"
				}
			}`))
		case "/works/10.48550/arXiv.1706.03762":
			crossrefArXivHits.Add(1)
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	checker := &Checker{
		CrossrefBaseURL: srv.URL,
		BioRxivBaseURL:  srv.URL,
		ArXivBaseURL:    srv.URL,
	}
	ctx := context.Background()

	ref, ok := DetectPreprint("preprint", map[string]string{
		"DOI":       "10.48550/arXiv.1706.03762",
		"archiveID": "arXiv:1706.03762",
	})
	if !ok {
		t.Fatal("expected arXiv detection")
	}
	pub, found, err := checker.Check(ctx, ref)
	if err != nil {
		t.Fatalf("arXiv Check() error: %v", err)
	}
	if !found {
		t.Fatal("expected arXiv published version to be found")
	}
	if pub.DOI != "10.5555/3295222.3295349" ||
		pub.Journal != "Advances in Neural Information Processing Systems" ||
		pub.Date != "2017-12" ||
		pub.Volume != "30" ||
		pub.Pages != "6000-6010" {
		t.Fatalf("unexpected arXiv published metadata: %+v", pub)
	}
	if crossrefArXivHits.Load() != 0 {
		t.Fatalf("arXiv lookup must not query Crossref for 10.48550/arXiv.*, got %d hits", crossrefArXivHits.Load())
	}

	pub2, found2, err2 := checker.Check(ctx, ref)
	if err2 != nil || !found2 || pub2 != pub {
		t.Fatalf("expected cached arXiv result (%+v, %v, %v), got (%+v, %v, %v)", pub, found, err, pub2, found2, err2)
	}
	if arxivHits.Load() != 1 || pubHits.Load() != 1 {
		t.Fatalf("expected deduplicated cache hits (1, 1), got (%d, %d)", arxivHits.Load(), pubHits.Load())
	}

	noDOIRef := PreprintRef{Kind: "arxiv", DOI: "10.48550/arXiv.2301.00002", ArXivID: "2301.00002"}
	if _, found, err := checker.Check(ctx, noDOIRef); err != nil || found {
		t.Fatalf("arXiv without doi expected (false, nil), got (%v, %v)", found, err)
	}

	emptyRef := PreprintRef{Kind: "arxiv", DOI: "10.48550/arXiv.9999.99999", ArXivID: "9999.99999"}
	if _, found, err := checker.Check(ctx, emptyRef); err != nil || found {
		t.Fatalf("arXiv empty feed expected (false, nil), got (%v, %v)", found, err)
	}

	srv.Close()
	offlineRef := PreprintRef{Kind: "arxiv", ArXivID: "2401.00001"}
	if _, found, err := checker.Check(ctx, offlineRef); found {
		t.Fatalf("offline expected found=false, got true (err=%v)", err)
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
		case "/works/10.21203/rs.3.rs-123456/v1":
			preprintHits.Add(1)
			_, _ = w.Write([]byte(`{
				"status": "ok",
				"message": {
					"DOI": "10.21203/rs.3.rs-123456/v1",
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
		case "/works/10.31234/osf.io/norel":
			_, _ = w.Write([]byte(`{
				"status": "ok",
				"message": {
					"DOI": "10.31234/osf.io/norel",
					"relation": {}
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	checker := &Checker{
		CrossrefBaseURL: srv.URL,
		BioRxivBaseURL:  srv.URL,
		ArXivBaseURL:    srv.URL,
	}
	ctx := context.Background()

	ref, ok := DetectPreprint("preprint", map[string]string{
		"DOI":        "10.21203/rs.3.rs-123456/v1",
		"repository": "Research Square",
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

	noRelRef := PreprintRef{Kind: "preprint", DOI: "10.31234/osf.io/norel"}
	if _, found, err := checker.Check(ctx, noRelRef); err != nil || found {
		t.Fatalf("no-relation expected (false, nil), got (%v, %v)", found, err)
	}

	notFoundRef := PreprintRef{Kind: "preprint", DOI: "10.31234/osf.io/missing"}
	if _, found, err := checker.Check(ctx, notFoundRef); err != nil || found {
		t.Fatalf("404 expected (false, nil), got (%v, %v)", found, err)
	}

	srv.Close()
	offlineRef := PreprintRef{Kind: "preprint", DOI: "10.21203/rs.3.rs-999999/v1"}
	if _, found, err := checker.Check(ctx, offlineRef); found {
		t.Fatalf("offline expected found=false, got true (err=%v)", err)
	}
}

func TestCheckerBlocksExternalNetworkInTests(t *testing.T) {
	ctx := context.Background()
	defaultChecker := NewChecker()

	cases := []struct {
		name string
		ref  PreprintRef
	}{
		{
			name: "arxiv default url",
			ref:  PreprintRef{Kind: "arxiv", DOI: "10.48550/arXiv.1706.03762", ArXivID: "1706.03762"},
		},
		{
			name: "biorxiv default url",
			ref:  PreprintRef{Kind: "biorxiv", DOI: "10.1101/2020.03.22.002386"},
		},
		{
			name: "crossref default url",
			ref:  PreprintRef{Kind: "preprint", DOI: "10.21203/rs.3.rs-123456/v1"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, found, err := defaultChecker.Check(ctx, tc.ref)
			if found {
				t.Fatalf("expected found=false when external network is blocked in tests")
			}
			if !errors.Is(err, ErrNetworkDisabled) {
				t.Fatalf("expected ErrNetworkDisabled, got %v", err)
			}
		})
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request to %s", r.URL.String())
	}))
	defer srv.Close()

	partialChecker := &Checker{CrossrefBaseURL: srv.URL}
	_, found, err := partialChecker.Check(ctx, PreprintRef{Kind: "arxiv", ArXivID: "1706.03762"})
	if found || !errors.Is(err, ErrNetworkDisabled) {
		t.Fatalf("partial checker without ArXivBaseURL expected (false, ErrNetworkDisabled), got (%v, %v)", found, err)
	}
}

func TestBuildMergePatchPreservesCitationKeyAndExtra(t *testing.T) {
	existingFields := map[string]string{
		"title":       "Old Preprint Title",
		"DOI":         "10.48550/arXiv.2301.12345",
		"url":         "https://arxiv.org/abs/2301.12345",
		"date":        "2023-01",
		"citationKey": "smith2023scaling",
		"extra":       "arXiv:2301.12345\n\nNote: keep me",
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
	if !strings.Contains(extra, "arXiv:2301.12345\n\nNote: keep me\nPreprint DOI: 10.48550/arXiv.2301.12345") {
		t.Fatalf("extra must preserve existing blank lines and append at tail, got: %q", extra)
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
