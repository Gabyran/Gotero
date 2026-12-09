package webcapture

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func signTestRulePack(t *testing.T, priv ed25519.PrivateKey, pack RulePack) []byte {
	t.Helper()
	payload, err := json.Marshal(pack)
	if err != nil {
		t.Fatalf("marshal RulePack: %v", err)
	}
	return signTestPayload(t, priv, payload)
}

func signTestPayload(t *testing.T, priv ed25519.PrivateKey, payload []byte) []byte {
	t.Helper()
	sum := sha256.Sum256(payload)
	sig := ed25519.Sign(priv, payload)
	bundle := SignedBundle{
		Payload:   json.RawMessage(payload),
		SHA256:    hex.EncodeToString(sum[:]),
		Signature: base64.StdEncoding.EncodeToString(sig),
	}
	raw, err := json.Marshal(bundle)
	if err != nil {
		t.Fatalf("marshal SignedBundle: %v", err)
	}
	return raw
}

func TestDeclarativeRuleExtractAllFields(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	pack := RulePack{
		Version:   1,
		UpdatedAt: "2026-12-09T10:00:00Z",
		Rules: []SiteRule{
			{
				ID:         "custom-journal-1",
				Name:       "Custom Journal",
				URLPattern: `^https://custom-journal\.example\.org/article/[0-9]+`,
				ItemType:   "journalArticle",
				Fields: map[string]FieldExtractor{
					"title": {
						Sources: []string{
							"meta:custom_title",
							"jsonld:headline",
							`regex:<h1[^>]*class="paper-title"[^>]*>(.*?)</h1>`,
						},
					},
					"creators": {
						Sources:      []string{"meta:custom_authors", "jsonld:author.name"},
						CreatorSplit: ";",
					},
					"DOI": {
						Sources: []string{`regex:data-doi="([^"]+)"`, "meta:citation_doi"},
					},
					"publicationTitle": {
						Sources: []string{"jsonld:isPartOf.name", "meta:citation_journal_title"},
					},
					"date": {
						Sources: []string{"meta:pub_date", "jsonld:datePublished"},
					},
					"abstractNote": {
						Sources: []string{`regex:<section[^>]*id="abs"[^>]*>(.*?)</section>`},
					},
					"itemType": {
						Sources: []string{"meta:custom_item_type"},
					},
				},
			},
		},
	}

	raw := signTestRulePack(t, priv, pack)
	rs, err := VerifyAndParseBundle(raw, pub)
	if err != nil {
		t.Fatalf("VerifyAndParseBundle failed: %v", err)
	}

	html := `<!DOCTYPE html>
<html>
<head>
  <title>Wrapper Title</title>
  <meta name="custom_title" content="Declarative Zero-Eval Extraction">
  <meta name="custom_authors" content="Lovelace, Ada; Hopper, Grace">
  <meta name="pub_date" content="2026/08/19">
  <meta name="custom_item_type" content="conferencePaper">
  <script type="application/ld+json">
  {
    "@context": "https://schema.org",
    "@type": "ScholarlyArticle",
    "headline": "Fallback JSON-LD Headline",
    "datePublished": "2026-01-01",
    "isPartOf": {"@type": "Periodical", "name": "Proceedings of Declarative Systems"},
    "author": [{"@type": "Person", "name": "Ignored Author"}]
  }
  </script>
</head>
<body>
  <h1 class="paper-title">Fallback H1</h1>
  <div data-doi="10.4242/zero.eval.2026"></div>
  <section id="abs">Pure Go declarative extraction without any eval or scripts.</section>
</body>
</html>`

	match, ok := rs.Extract("https://custom-journal.example.org/article/77", html)
	if !ok {
		t.Fatalf("expected URL to match rule")
	}
	if match.RuleID != "custom-journal-1" {
		t.Fatalf("RuleID = %q, want custom-journal-1", match.RuleID)
	}
	if match.ItemType != "conferencePaper" {
		t.Fatalf("ItemType = %q, want conferencePaper", match.ItemType)
	}
	if match.Title != "Declarative Zero-Eval Extraction" {
		t.Fatalf("Title = %q", match.Title)
	}
	if len(match.Creators) != 2 {
		t.Fatalf("Creators = %+v, want 2", match.Creators)
	}
	if match.Creators[0].LastName != "Lovelace" || match.Creators[0].FirstName != "Ada" {
		t.Fatalf("Creators[0] = %+v", match.Creators[0])
	}
	if match.Creators[1].LastName != "Hopper" || match.Creators[1].FirstName != "Grace" {
		t.Fatalf("Creators[1] = %+v", match.Creators[1])
	}
	if match.Fields["DOI"] != "10.4242/zero.eval.2026" {
		t.Fatalf("DOI = %q", match.Fields["DOI"])
	}
	if match.Fields["publicationTitle"] != "Proceedings of Declarative Systems" {
		t.Fatalf("publicationTitle = %q", match.Fields["publicationTitle"])
	}
	if match.Fields["date"] != "2026-08-19" {
		t.Fatalf("date = %q", match.Fields["date"])
	}
	if match.Fields["abstractNote"] != "Pure Go declarative extraction without any eval or scripts." {
		t.Fatalf("abstractNote = %q", match.Fields["abstractNote"])
	}

	fallbackHTML := `<!DOCTYPE html>
<html>
<head>
  <script type="application/ld+json">
  {
    "@context": "https://schema.org",
    "@type": "ScholarlyArticle",
    "headline": "JSON-LD Priority Fallback",
    "datePublished": "2026-02-02",
    "author": [{"@type": "Person", "name": "Alan Turing"}]
  }
  </script>
</head>
<body></body>
</html>`
	fbMatch, ok := rs.Extract("https://custom-journal.example.org/article/88", fallbackHTML)
	if !ok {
		t.Fatalf("expected fallback URL to match rule")
	}
	if fbMatch.ItemType != "journalArticle" {
		t.Fatalf("ItemType = %q, want default rule itemType journalArticle", fbMatch.ItemType)
	}
	if fbMatch.Title != "JSON-LD Priority Fallback" {
		t.Fatalf("Title = %q, want JSON-LD fallback", fbMatch.Title)
	}
	if len(fbMatch.Creators) != 1 || fbMatch.Creators[0].LastName != "Turing" {
		t.Fatalf("Creators = %+v", fbMatch.Creators)
	}

	if _, ok := rs.Extract("https://other.example.org/article/77", html); ok {
		t.Fatalf("unexpected match for non-matching domain")
	}
}

func TestRuleUpdaterRefreshETag304AndAtomicCache(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	packV1 := RulePack{
		Version:   1,
		UpdatedAt: "2026-12-09T10:00:00Z",
		Rules: []SiteRule{
			{
				ID:         "site-v1",
				Name:       "Site V1",
				URLPattern: `^https://example\.edu/v1/`,
				ItemType:   "journalArticle",
				Fields: map[string]FieldExtractor{
					"title": {Sources: []string{"meta:v1_title"}},
				},
			},
		},
	}
	packV2 := RulePack{
		Version:   2,
		UpdatedAt: "2026-12-09T12:00:00Z",
		Rules: []SiteRule{
			{
				ID:         "site-v2",
				Name:       "Site V2",
				URLPattern: `^https://example\.edu/v2/`,
				ItemType:   "book",
				Fields: map[string]FieldExtractor{
					"title": {Sources: []string{"meta:v2_title"}},
				},
			},
		},
	}
	rawV1 := signTestRulePack(t, priv, packV1)
	rawV2 := signTestRulePack(t, priv, packV2)

	var (
		mu             sync.Mutex
		phase          = 1
		sawIfNoneMatch []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		p := phase
		if inm := r.Header.Get("If-None-Match"); inm != "" {
			sawIfNoneMatch = append(sawIfNoneMatch, inm)
		}
		mu.Unlock()

		switch p {
		case 1:
			w.Header().Set("ETag", `"etag-v1"`)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(rawV1)
		case 2:
			if r.Header.Get("If-None-Match") == `"etag-v1"` {
				w.Header().Set("ETag", `"etag-v1"`)
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.Header().Set("ETag", `"etag-v2"`)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(rawV2)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	cachePath := filepath.Join(dir, "rules.json")
	var updater *RuleUpdater = NewRuleStore(cachePath, pub)

	ctx := context.Background()
	if err := updater.Refresh(ctx, srv.URL, srv.Client()); err != nil {
		t.Fatalf("first Refresh failed: %v", err)
	}
	if updater.Current() == nil || updater.Current().Version != 1 {
		t.Fatalf("Version after v1 = %+v", updater.Current())
	}
	if updater.ETag() != `"etag-v1"` {
		t.Fatalf("ETag = %q, want %q", updater.ETag(), `"etag-v1"`)
	}
	m1, ok := updater.Extract("https://example.edu/v1/doc", `<meta name="v1_title" content="Doc One">`)
	if !ok || m1.Title != "Doc One" {
		t.Fatalf("v1 Extract = %+v, ok=%v", m1, ok)
	}

	mu.Lock()
	phase = 2
	mu.Unlock()
	if err := updater.Refresh(ctx, srv.URL, srv.Client()); err != nil {
		t.Fatalf("304 Refresh failed: %v", err)
	}
	if updater.Current().Version != 1 {
		t.Fatalf("Version changed on 304: %d", updater.Current().Version)
	}
	mu.Lock()
	inmLen := len(sawIfNoneMatch)
	inmFirst := ""
	if inmLen > 0 {
		inmFirst = sawIfNoneMatch[0]
	}
	mu.Unlock()
	if inmLen == 0 || inmFirst != `"etag-v1"` {
		t.Fatalf("expected If-None-Match header %q, got %v", `"etag-v1"`, sawIfNoneMatch)
	}

	mu.Lock()
	phase = 3
	mu.Unlock()
	if err := updater.Refresh(ctx, srv.URL, srv.Client()); err != nil {
		t.Fatalf("v2 Refresh failed: %v", err)
	}
	if updater.Current().Version != 2 {
		t.Fatalf("Version after v2 = %d, want 2", updater.Current().Version)
	}
	if updater.ETag() != `"etag-v2"` {
		t.Fatalf("ETag after v2 = %q", updater.ETag())
	}
	m2, ok := updater.Extract("https://example.edu/v2/book", `<meta name="v2_title" content="Book Two">`)
	if !ok || m2.Title != "Book Two" || m2.ItemType != "book" {
		t.Fatalf("v2 Extract = %+v, ok=%v", m2, ok)
	}

	diskBytes, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("read cache file: %v", err)
	}
	if !bytes.Equal(diskBytes, rawV2) {
		t.Fatalf("cache file content mismatch with v2 bundle")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "rules.json" {
		t.Fatalf("expected only rules.json after atomic write, got %d entries", len(entries))
	}

	reloaded := NewRuleStore(cachePath, pub)
	if err := reloaded.LoadCache(); err != nil {
		t.Fatalf("LoadCache failed: %v", err)
	}
	if reloaded.Current() == nil || reloaded.Current().Version != 2 {
		t.Fatalf("reloaded Version = %+v", reloaded.Current())
	}
}

func TestRuleUpdaterRejectsInvalidBundlesAndPreservesCache(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey other: %v", err)
	}

	packV1 := RulePack{
		Version:   1,
		UpdatedAt: "2026-12-09T10:00:00Z",
		Rules: []SiteRule{
			{
				ID:         "stable-v1",
				Name:       "Stable V1",
				URLPattern: `^https://stable\.example\.org/`,
				ItemType:   "journalArticle",
				Fields: map[string]FieldExtractor{
					"title": {Sources: []string{"meta:citation_title"}},
				},
			},
		},
	}
	rawV1 := signTestRulePack(t, priv, packV1)

	tamperedBundleRaw := func() []byte {
		var b SignedBundle
		_ = json.Unmarshal(rawV1, &b)
		b.Payload = json.RawMessage(strings.ReplaceAll(string(b.Payload), "Stable V1", "Hacked V1"))
		out, _ := json.Marshal(b)
		return out
	}()

	wrongSigBundleRaw := signTestRulePack(t, otherPriv, packV1)

	badRegexPack := RulePack{
		Version:   2,
		UpdatedAt: "2026-12-09T11:00:00Z",
		Rules: []SiteRule{
			{
				ID:         "bad-regex",
				Name:       "Bad Regex",
				URLPattern: `^https://[unclosed`,
				ItemType:   "webpage",
				Fields: map[string]FieldExtractor{
					"title": {Sources: []string{"meta:title"}},
				},
			},
		},
	}
	badRegexRaw := signTestRulePack(t, priv, badRegexPack)

	badExtractorRegexPack := RulePack{
		Version:   2,
		UpdatedAt: "2026-12-09T11:00:00Z",
		Rules: []SiteRule{
			{
				ID:         "bad-field-regex",
				Name:       "Bad Field Regex",
				URLPattern: `^https://ok\.example\.org/`,
				ItemType:   "webpage",
				Fields: map[string]FieldExtractor{
					"title": {Sources: []string{"regex:(unclosed"}},
				},
			},
		},
	}
	badExtractorRegexRaw := signTestRulePack(t, priv, badExtractorRegexPack)

	oversizedPayload := []byte(`{"version":2,"updatedAt":"2026-12-09T11:00:00Z","rules":[{"id":"big","name":"` + strings.Repeat("a", MaxRuleBundleBytes+1024) + `","urlPattern":"^https://a\\.b/","itemType":"webpage","fields":{"title":{"sources":["meta:title"]}}}]}`)
	oversizedRaw := signTestPayload(t, priv, oversizedPayload)

	var (
		mu         sync.Mutex
		nextStatus = http.StatusOK
		nextBody   = rawV1
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		st := nextStatus
		body := nextBody
		mu.Unlock()
		w.WriteHeader(st)
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	cachePath := filepath.Join(t.TempDir(), "rules.json")
	store := NewRuleStore(cachePath, pub)
	ctx := context.Background()

	if err := store.Refresh(ctx, srv.URL, srv.Client()); err != nil {
		t.Fatalf("seed Refresh failed: %v", err)
	}

	badCases := []struct {
		name   string
		status int
		body   []byte
	}{
		{name: "tampered JSON payload", status: http.StatusOK, body: tamperedBundleRaw},
		{name: "wrong Ed25519 signature", status: http.StatusOK, body: wrongSigBundleRaw},
		{name: "invalid URL regex", status: http.StatusOK, body: badRegexRaw},
		{name: "invalid field regex", status: http.StatusOK, body: badExtractorRegexRaw},
		{name: "oversized over 4 MiB", status: http.StatusOK, body: oversizedRaw},
		{name: "HTTP 500 error", status: http.StatusInternalServerError, body: []byte("internal error")},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			mu.Lock()
			nextStatus = tc.status
			nextBody = tc.body
			mu.Unlock()

			if err := store.Refresh(ctx, srv.URL, srv.Client()); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if store.Current() == nil || store.Current().Version != 1 {
				t.Fatalf("expected version 1 preserved after %s, got %+v", tc.name, store.Current())
			}
			m, ok := store.Extract("https://stable.example.org/p/1", `<meta name="citation_title" content="Preserved Title">`)
			if !ok || m.Title != "Preserved Title" {
				t.Fatalf("expected v1 rule preserved after %s, got match=%+v ok=%v", tc.name, m, ok)
			}
			diskBytes, err := os.ReadFile(cachePath)
			if err != nil {
				t.Fatalf("read cache file: %v", err)
			}
			if !bytes.Equal(diskBytes, rawV1) {
				t.Fatalf("cache file mutated on failed refresh (%s)", tc.name)
			}
		})
	}
}

func TestCapturerMergesDeclarativeRulePriority(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	pack := RulePack{
		Version:   1,
		UpdatedAt: "2026-12-09T10:00:00Z",
		Rules: []SiteRule{
			{
				ID:         "repo-priority",
				Name:       "Institutional Repo",
				URLPattern: `^https://repo\.example\.edu/paper/`,
				ItemType:   "conferencePaper",
				Fields: map[string]FieldExtractor{
					"title": {
						Sources: []string{`regex:<h1[^>]*class="doc-title"[^>]*>(.*?)</h1>`},
					},
					"creators": {
						Sources:      []string{`regex:<meta[^>]*name="repo_authors"[^>]*content="([^"]+)"`},
						CreatorSplit: ";",
					},
					"DOI": {
						Sources: []string{`regex:data-doi="([^"]+)"`},
					},
					"publicationTitle": {
						Sources: []string{"meta:repo_venue"},
					},
					"date": {
						Sources: []string{"meta:repo_date"},
					},
					"abstractNote": {
						Sources: []string{`regex:<div[^>]*class="repo-abs"[^>]*>(.*?)</div>`},
					},
				},
			},
		},
	}

	raw := signTestRulePack(t, priv, pack)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
	}))
	defer srv.Close()

	store := NewRuleStore(filepath.Join(t.TempDir(), "rules.json"), pub)
	if err := store.Refresh(context.Background(), srv.URL, srv.Client()); err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}

	html := `<!DOCTYPE html>
<html>
<head>
  <title>Site Wrapper - Generic Wrong Title</title>
  <meta property="og:title" content="Generic OG Title">
  <meta name="author" content="Generic Author">
  <meta name="repo_authors" content="Lin, Grace; Hopper, Ada">
  <meta name="repo_venue" content="Symposium on Native Go">
  <meta name="repo_date" content="2026/09/01">
</head>
<body>
  <h1 class="doc-title">Declarative Rule Priority Title</h1>
  <span data-doi="10.8888/rule.priority"></span>
  <div class="repo-abs">Extracted cleanly by declarative rule without eval.</div>
</body>
</html>`

	cap := New(nil)
	cap.Now = fixedNow
	cap.Rules = store

	item, err := cap.Capture(context.Background(), "https://repo.example.edu/paper/42", html)
	if err != nil {
		t.Fatalf("Capture failed: %v", err)
	}
	if item.ItemType != "conferencePaper" {
		t.Fatalf("ItemType = %q, want conferencePaper", item.ItemType)
	}
	if item.Title != "Declarative Rule Priority Title" {
		t.Fatalf("Title = %q, want Declarative Rule Priority Title", item.Title)
	}
	if len(item.Creators) != 2 || item.Creators[0].LastName != "Lin" || item.Creators[1].LastName != "Hopper" {
		t.Fatalf("Creators = %+v", item.Creators)
	}
	if item.Field("DOI") != "10.8888/rule.priority" {
		t.Fatalf("DOI = %q", item.Field("DOI"))
	}
	if item.Field("publicationTitle") != "Symposium on Native Go" {
		t.Fatalf("publicationTitle = %q", item.Field("publicationTitle"))
	}
	if item.Field("date") != "2026-09-01" {
		t.Fatalf("date = %q", item.Field("date"))
	}
	if item.Field("abstractNote") != "Extracted cleanly by declarative rule without eval." {
		t.Fatalf("abstractNote = %q", item.Field("abstractNote"))
	}

	plainItem, err := cap.Capture(context.Background(), "https://unmatched.example.com/p/1", `<html><head><title>Plain Fallback</title></head><body></body></html>`)
	if err != nil {
		t.Fatalf("Capture unmatched failed: %v", err)
	}
	if plainItem.Title != "Plain Fallback" || plainItem.ItemType != "webpage" {
		t.Fatalf("unexpected unmatched item: %+v", plainItem)
	}
}
