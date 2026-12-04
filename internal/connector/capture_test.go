package connector_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"gotero/internal/connector"
	"gotero/internal/webcapture"
)

type testPrefs map[string]bool

func (p testPrefs) PrefBool(key string, fallback bool) bool {
	if v, ok := p[key]; ok {
		return v
	}
	return fallback
}

type stubMCP struct {
	calls int
}

func (m *stubMCP) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	m.calls++
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("mcp-ok"))
}

func TestPort23119RejectsZoteroOrgCORS(t *testing.T) {
	store := connector.NewMemoryStore()
	srv, err := connector.New(connector.Config{Store: store})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// OPTIONS preflight from https://www.zotero.org must NOT get Access-Control-Allow-Origin.
	req, err := http.NewRequest(http.MethodOptions, ts.URL+"/connector/ping", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://www.zotero.org")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("OPTIONS Access-Control-Allow-Origin = %q, want empty", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Methods"); got != "" {
		t.Fatalf("OPTIONS Access-Control-Allow-Methods = %q, want empty", got)
	}

	// POST /connector/ping with Origin: https://www.zotero.org (even with connector header)
	// must NOT receive CORS allow headers.
	postReq, err := http.NewRequest(http.MethodPost, ts.URL+"/connector/ping", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	postReq.Header.Set("Origin", "https://www.zotero.org")
	postReq.Header.Set("Content-Type", "application/json")
	postReq.Header.Set("X-Zotero-Connector-API-Version", "3")
	postResp, err := http.DefaultClient.Do(postReq)
	if err != nil {
		t.Fatal(err)
	}
	postResp.Body.Close()
	if got := postResp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("POST Access-Control-Allow-Origin = %q, want empty", got)
	}
}

func TestPort23119ZoteroCompatSwitch(t *testing.T) {
	store := connector.NewMemoryStore()
	mcp := &stubMCP{}
	wordCalled := make(chan string, 1)
	srv, err := connector.New(connector.Config{
		Store: store,
		Prefs: testPrefs{
			connector.PrefZoteroCompat: false,
			"mcp.enabled":              true,
		},
		MCP: mcp,
		Word: func(agent, command, document, templateVersion string) {
			wordCalled <- command
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// Legacy /connector/* endpoints must return 404 when connector.zoteroCompat is false.
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/connector/ping", ""},
		{http.MethodPost, "/connector/saveItems", `{"items":[]}`},
		{http.MethodPost, "/connector/getSelectedCollection", `{}`},
	} {
		var rdr io.Reader
		if tc.body != "" {
			rdr = strings.NewReader(tc.body)
		}
		req, _ := http.NewRequest(tc.method, ts.URL+tc.path, rdr)
		req.Header.Set("X-Zotero-Connector-API-Version", "3")
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s %s status = %d, want 404 when zoteroCompat=false", tc.method, tc.path, resp.StatusCode)
		}
	}

	// Word plugin (/integration/macWordCommand) must still work!
	wordResp, err := http.Get(ts.URL + "/integration/macWordCommand?agent=Word&command=addEditCitation")
	if err != nil {
		t.Fatal(err)
	}
	wordResp.Body.Close()
	if wordResp.StatusCode != http.StatusOK {
		t.Fatalf("Word command status = %d, want 200", wordResp.StatusCode)
	}
	select {
	case cmd := <-wordCalled:
		if cmd != "addEditCitation" {
			t.Fatalf("word command = %q", cmd)
		}
	case <-time.After(time.Second):
		t.Fatal("word callback not invoked")
	}

	// Local API (/api/users/0/items) must still work!
	apiResp, err := http.Get(ts.URL + "/api/users/0/items")
	if err != nil {
		t.Fatal(err)
	}
	apiResp.Body.Close()
	if apiResp.StatusCode != http.StatusOK {
		t.Fatalf("Local API status = %d, want 200", apiResp.StatusCode)
	}

	// MCP (/mcp) must still work!
	mcpResp, err := http.Post(ts.URL+"/mcp", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	mcpResp.Body.Close()
	if mcpResp.StatusCode != http.StatusOK || mcp.calls != 1 {
		t.Fatalf("MCP status = %d calls = %d", mcpResp.StatusCode, mcp.calls)
	}
}

func TestCaptureDefaultPortConstant(t *testing.T) {
	if connector.CaptureDefaultPort != 23129 {
		t.Fatalf("CaptureDefaultPort = %d, want 23129", connector.CaptureDefaultPort)
	}
}

type captureTestEnv struct {
	t      *testing.T
	srv    *connector.CaptureServer
	store  *connector.MemoryStore
	sel    *connector.StaticSelection
	ts     *httptest.Server
	coll1  connector.Collection
	coll2  connector.Collection
	tokens *connector.MemoryCaptureTokenStore

	mu         sync.Mutex
	started    []connector.PairingChallenge
	ended      map[string]connector.PairingStatus
	currentNow time.Time
}

func newCaptureEnv(t *testing.T, mutate ...func(*connector.CaptureConfig)) *captureTestEnv {
	t.Helper()
	store := connector.NewMemoryStore()
	c1, err := store.AddCollection(1, "Papers", "")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := store.AddCollection(1, "Reading List", "")
	if err != nil {
		t.Fatal(err)
	}
	sel := connector.NewStaticSelection(store)
	if err := sel.SelectTarget(context.Background(), c2.TreeViewID()); err != nil {
		t.Fatal(err)
	}
	tokens := connector.NewMemoryCaptureTokenStore()
	env := &captureTestEnv{
		t:          t,
		store:      store,
		sel:        sel,
		coll1:      c1,
		coll2:      c2,
		tokens:     tokens,
		ended:      map[string]connector.PairingStatus{},
		currentNow: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC),
	}
	cfg := connector.CaptureConfig{
		Store:      store,
		Selection:  sel,
		TokenStore: tokens,
		Capturer:   webcapture.New(nil),
		Hooks: connector.CaptureHooks{
			OnPairingStart: func(ch connector.PairingChallenge) {
				env.mu.Lock()
				env.started = append(env.started, ch)
				env.mu.Unlock()
			},
			OnPairingEnd: func(pairID string, status connector.PairingStatus) {
				env.mu.Lock()
				env.ended[pairID] = status
				env.mu.Unlock()
			},
		},
	}
	for _, m := range mutate {
		m(&cfg)
	}
	srv, err := connector.NewCaptureServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv.SetClock(func() time.Time {
		env.mu.Lock()
		defer env.mu.Unlock()
		return env.currentNow
	})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	env.srv = srv
	env.ts = ts
	return env
}

func (e *captureTestEnv) do(method, path, token string, body any, headers map[string]string) (*http.Response, []byte) {
	e.t.Helper()
	var rdr io.Reader
	if body != nil {
		switch v := body.(type) {
		case string:
			rdr = strings.NewReader(v)
		case []byte:
			rdr = bytes.NewReader(v)
		default:
			b, err := json.Marshal(v)
			if err != nil {
				e.t.Fatal(err)
			}
			rdr = bytes.NewReader(b)
		}
	}
	req, err := http.NewRequest(method, e.ts.URL+path, rdr)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp, raw
}

func (e *captureTestEnv) pairAndGetToken(clientName, browser string) (string, string) {
	e.t.Helper()
	resp, raw := e.do(http.MethodPost, "/gotero/v1/pair/start", "", map[string]string{
		"clientName": clientName,
		"browser":    browser,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		e.t.Fatalf("pair/start status = %d: %s", resp.StatusCode, raw)
	}
	var startResp struct {
		PairID string `json:"pairID"`
		Code   string `json:"code"`
	}
	if err := json.Unmarshal(raw, &startResp); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.srv.ApprovePairing(startResp.PairID); err != nil {
		e.t.Fatalf("ApprovePairing: %v", err)
	}
	resp, raw = e.do(http.MethodGet, "/gotero/v1/pair/status?id="+startResp.PairID, "", nil, nil)
	if resp.StatusCode != http.StatusOK {
		e.t.Fatalf("pair/status = %d: %s", resp.StatusCode, raw)
	}
	var st struct {
		Status   string `json:"status"`
		Token    string `json:"token"`
		ClientID string `json:"clientID"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		e.t.Fatal(err)
	}
	if st.Status != "approved" || st.Token == "" {
		e.t.Fatalf("unexpected pair status: %+v", st)
	}
	return st.Token, st.ClientID
}

func TestCapturePairingApproveAuthAndRevoke(t *testing.T) {
	e := newCaptureEnv(t)

	// Protected routes must reject missing/bad Bearer token.
	for _, path := range []string{"/gotero/v1/ping", "/gotero/v1/targets"} {
		resp, _ := e.do(http.MethodGet, path, "", nil, nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("GET %s without token = %d, want 401", path, resp.StatusCode)
		}
	}
	for _, path := range []string{"/gotero/v1/capture", "/gotero/v1/import", "/gotero/v1/save"} {
		resp, _ := e.do(http.MethodPost, path, "invalid-token", map[string]any{}, nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("POST %s with bad token = %d, want 401", path, resp.StatusCode)
		}
	}

	// Start pairing.
	resp, raw := e.do(http.MethodPost, "/gotero/v1/pair/start", "", map[string]string{
		"clientName": "Firefox - Gotero 抓取",
		"browser":    "firefox",
	}, map[string]string{"Origin": "moz-extension://random-uuid-every-install"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("pair/start status = %d: %s", resp.StatusCode, raw)
	}
	var start struct {
		PairID    string `json:"pairID"`
		Code      string `json:"code"`
		Status    string `json:"status"`
		ExpiresIn int    `json:"expiresIn"`
	}
	if err := json.Unmarshal(raw, &start); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9]{4}$`).MatchString(start.Code) {
		t.Fatalf("code = %q, want 4 digits", start.Code)
	}
	if start.PairID == "" || start.Status != "pending" || start.ExpiresIn != 180 {
		t.Fatalf("unexpected start response: %+v", start)
	}

	e.mu.Lock()
	startedCount := len(e.started)
	e.mu.Unlock()
	if startedCount != 1 || e.started[0].Code != start.Code {
		t.Fatalf("OnPairingStart hook mismatch: %+v", e.started)
	}
	if pending := e.srv.PendingPairings(); len(pending) != 1 || pending[0].PairID != start.PairID {
		t.Fatalf("PendingPairings = %+v", pending)
	}

	// Poll while pending: no token yet.
	resp, raw = e.do(http.MethodGet, "/gotero/v1/pair/status?id="+start.PairID, "", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pair/status pending = %d", resp.StatusCode)
	}
	var pendingStatus connector.PairingStatusResult
	_ = json.Unmarshal(raw, &pendingStatus)
	if pendingStatus.Status != connector.PairingPending || pendingStatus.Token != "" {
		t.Fatalf("pendingStatus = %+v", pendingStatus)
	}

	// Desktop approves pairing.
	client, err := e.srv.ApprovePairing(start.PairID)
	if err != nil {
		t.Fatalf("ApprovePairing: %v", err)
	}
	if client.TokenHash == "" {
		t.Fatal("expected TokenHash to be stored")
	}
	if len(e.srv.PendingPairings()) != 0 {
		t.Fatal("expected no pending pairings after approval")
	}

	// Poll after approval: receives bearer token.
	resp, raw = e.do(http.MethodGet, "/gotero/v1/pair/status?id="+start.PairID, "", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pair/status approved = %d", resp.StatusCode)
	}
	var approvedStatus connector.PairingStatusResult
	_ = json.Unmarshal(raw, &approvedStatus)
	if approvedStatus.Status != connector.PairingApproved || !strings.HasPrefix(approvedStatus.Token, "gtr_") {
		t.Fatalf("approvedStatus = %+v", approvedStatus)
	}
	if client.TokenHash == approvedStatus.Token {
		t.Fatal("TokenHash must not store raw token")
	}

	// Ping succeeds with bearer token.
	resp, raw = e.do(http.MethodGet, "/gotero/v1/ping", approvedStatus.Token, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ping status = %d: %s", resp.StatusCode, raw)
	}
	if !strings.Contains(string(raw), `"paired":true`) {
		t.Fatalf("ping body = %s", raw)
	}

	// ListClients and RevokeToken.
	clients, err := e.srv.ListClients(context.Background())
	if err != nil || len(clients) != 1 || clients[0].ID != client.ID {
		t.Fatalf("ListClients = %+v, err=%v", clients, err)
	}
	if err := e.srv.RevokeToken(context.Background(), client.ID); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	resp, _ = e.do(http.MethodGet, "/gotero/v1/ping", approvedStatus.Token, nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked token ping status = %d, want 401", resp.StatusCode)
	}
}

func TestCapturePairingRejectAndExpire(t *testing.T) {
	e := newCaptureEnv(t)

	// Reject flow.
	_, raw := e.do(http.MethodPost, "/gotero/v1/pair/start", "", map[string]string{"clientName": "Edge"}, nil)
	var s1 struct{ PairID string `json:"pairID"` }
	_ = json.Unmarshal(raw, &s1)
	if err := e.srv.RejectPairing(s1.PairID); err != nil {
		t.Fatalf("RejectPairing: %v", err)
	}
	_, raw = e.do(http.MethodGet, "/gotero/v1/pair/status?id="+s1.PairID, "", nil, nil)
	var st1 connector.PairingStatusResult
	_ = json.Unmarshal(raw, &st1)
	if st1.Status != connector.PairingRejected || st1.Token != "" {
		t.Fatalf("rejected status = %+v", st1)
	}
	if _, err := e.srv.ApprovePairing(s1.PairID); err == nil {
		t.Fatal("expected approving rejected pairing to fail")
	}

	// Expiration flow.
	_, raw = e.do(http.MethodPost, "/gotero/v1/pair/start", "", map[string]string{"clientName": "Chrome"}, nil)
	var s2 struct{ PairID string `json:"pairID"` }
	_ = json.Unmarshal(raw, &s2)

	e.mu.Lock()
	e.currentNow = e.currentNow.Add(4 * time.Minute)
	e.mu.Unlock()

	_, raw = e.do(http.MethodGet, "/gotero/v1/pair/status?id="+s2.PairID, "", nil, nil)
	var st2 connector.PairingStatusResult
	_ = json.Unmarshal(raw, &st2)
	if st2.Status != connector.PairingExpired {
		t.Fatalf("expired status = %+v", st2)
	}
	if _, err := e.srv.ApprovePairing(s2.PairID); err != connector.ErrPairingExpired {
		t.Fatalf("ApprovePairing expired err = %v", err)
	}
}

func TestCaptureCORSAndHostChecks(t *testing.T) {
	e := newCaptureEnv(t)
	token, _ := e.pairAndGetToken("Chrome", "chrome")

	// Chrome / Firefox extension origins work regardless of changing extension IDs.
	for _, origin := range []string{
		"chrome-extension://abcdefghijklmnop",
		"moz-extension://12345678-1234-1234-1234-1234567890ab",
	} {
		resp, _ := e.do(http.MethodOptions, "/gotero/v1/ping", "", nil, map[string]string{"Origin": origin})
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("OPTIONS %s status = %d", origin, resp.StatusCode)
		}
		if resp.Header.Get("Access-Control-Allow-Origin") == "" {
			t.Fatalf("expected CORS header for %s", origin)
		}
		resp, _ = e.do(http.MethodGet, "/gotero/v1/ping", token, nil, map[string]string{"Origin": origin})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET ping %s status = %d", origin, resp.StatusCode)
		}
	}

	// https://www.zotero.org must NOT be granted CORS on 23129 either.
	resp, _ := e.do(http.MethodOptions, "/gotero/v1/ping", "", nil, map[string]string{"Origin": "https://www.zotero.org"})
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("zotero.org Access-Control-Allow-Origin = %q, want empty", got)
	}

	// Invalid Host header must be rejected (DNS rebinding guard).
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/gotero/v1/ping", nil)
	req.Host = "evil.example.com:23129"
	req.Header.Set("Authorization", "Bearer "+token)
	badHostResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	badHostResp.Body.Close()
	if badHostResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad host status = %d, want 400", badHostResp.StatusCode)
	}
}

func TestCaptureTargetsAndPageCapture(t *testing.T) {
	e := newCaptureEnv(t)
	token, _ := e.pairAndGetToken("Chrome", "chrome")

	// Targets endpoint.
	resp, raw := e.do(http.MethodGet, "/gotero/v1/targets", token, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("targets status = %d: %s", resp.StatusCode, raw)
	}
	var targetsResp struct {
		Selected struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"selected"`
		Targets []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(raw, &targetsResp); err != nil {
		t.Fatal(err)
	}
	if targetsResp.Selected.ID != e.coll2.TreeViewID() || len(targetsResp.Targets) < 3 {
		t.Fatalf("unexpected targetsResp: %+v", targetsResp)
	}

	// Capture HTML page into coll1 with snapshot + tags + note.
	html := `<!DOCTYPE html>
<html>
<head>
  <title>Captured Journal Paper</title>
  <meta name="citation_title" content="Go Concurrency Patterns">
  <meta name="citation_author" content="Pike, Rob">
  <meta name="citation_journal_title" content="Systems Quarterly">
  <meta name="citation_doi" content="10.1145/123456.789">
  <meta name="citation_publication_date" content="2024/08/01">
</head>
<body><p>Content</p></body>
</html>`
	resp, raw = e.do(http.MethodPost, "/gotero/v1/capture", token, map[string]any{
		"url":          "https://systems.example.org/pike",
		"html":         html,
		"target":       e.coll1.TreeViewID(),
		"tags":         []string{"golang", "concurrency"},
		"note":         "Read section 3 carefully.",
		"saveSnapshot": true,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("capture status = %d: %s", resp.StatusCode, raw)
	}

	items, err := e.store.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("expected parent + note + snapshot (3 items), got %d", len(items))
	}
	var parent connector.Item
	for _, it := range items {
		if it.Data.ItemType == "journalArticle" {
			parent = it
		}
	}
	if parent.Key == "" || parent.Data.Title != "Go Concurrency Patterns" {
		t.Fatalf("parent item missing/wrong: %+v", items)
	}
	if len(parent.Data.Collections) != 1 || parent.Data.Collections[0] != e.coll1.Key {
		t.Fatalf("parent collections = %+v, want %s", parent.Data.Collections, e.coll1.Key)
	}
	if parent.Data.Field("DOI") != "10.1145/123456.789" {
		t.Fatalf("DOI = %q", parent.Data.Field("DOI"))
	}
	children, _ := e.store.Children(context.Background(), 1, parent.Key)
	if len(children) != 2 {
		t.Fatalf("expected note + snapshot children, got %d", len(children))
	}
	var snapKey string
	for _, ch := range children {
		if ch.Data.ItemType == connector.ItemTypeAttachment {
			snapKey = ch.Key
		}
	}
	if snapKey == "" {
		t.Fatal("snapshot attachment not created")
	}
	f, err := e.store.File(context.Background(), snapKey)
	if err != nil || !strings.Contains(string(f.Data), "Go Concurrency Patterns") {
		t.Fatalf("snapshot file err=%v data=%q", err, string(f.Data))
	}
}

func TestCaptureImportBibTeXRISCSLJSON(t *testing.T) {
	e := newCaptureEnv(t)
	token, _ := e.pairAndGetToken("Chrome", "chrome")

	// 1. BibTeX import (saved)
	bibtex := `@article{knuth1984,
  author = {Donald E. Knuth},
  title = {Literate Programming},
  journal = {The Computer Journal},
  year = {1984},
  volume = {27},
  number = {2},
  pages = {97--111}
}`
	resp, raw := e.do(http.MethodPost, "/gotero/v1/import", token, map[string]any{
		"data":   bibtex,
		"target": e.coll1.TreeViewID(),
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("import bibtex status = %d: %s", resp.StatusCode, raw)
	}

	// 2. RIS import (saved)
	ris := "TY  - JOUR\nTI  - MapReduce: Simplified Data Processing on Large Clusters\nAU  - Dean, Jeffrey\nAU  - Ghemawat, Sanjay\nJO  - Communications of the ACM\nPY  - 2008\nER  - \n"
	resp, raw = e.do(http.MethodPost, "/gotero/v1/import", token, map[string]any{
		"data": ris,
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("import ris status = %d: %s", resp.StatusCode, raw)
	}

	// 3. CSL-JSON import (dryRun)
	csl := `[{"type":"article-journal","title":"Dry Run CSL Paper","author":[{"family":"Turing","given":"Alan"}],"issued":{"date-parts":[[1950]]}}]`
	resp, raw = e.do(http.MethodPost, "/gotero/v1/import", token, map[string]any{
		"data":   csl,
		"dryRun": true,
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import csl dryRun status = %d: %s", resp.StatusCode, raw)
	}
	if !strings.Contains(string(raw), "Dry Run CSL Paper") {
		t.Fatalf("dryRun body = %s", raw)
	}

	items, _ := e.store.Items(context.Background(), 1)
	if len(items) != 2 {
		t.Fatalf("expected 2 saved items (BibTeX + RIS, not dryRun), got %d", len(items))
	}
}

func TestCaptureSaveMultiItemsWithAttachments(t *testing.T) {
	e := newCaptureEnv(t)
	token, _ := e.pairAndGetToken("Firefox", "firefox")

	pdfBytes := []byte("%PDF-1.4\n%test pdf\n")
	resp, raw := e.do(http.MethodPost, "/gotero/v1/save", token, map[string]any{
		"target": e.coll1.TreeViewID(),
		"tags":   []string{"cnki-batch"},
		"items": []map[string]any{
			{
				"itemType":         "journalArticle",
				"title":            "中国知网多选论文一",
				"publicationTitle": "计算机学报",
				"DOI":              "10.11897/SP.J.1016.2025.001",
				"creators":         []map[string]any{{"creatorType": "author", "name": "王小明"}},
				"notes":            []string{"重点精读"},
				"attachments": []map[string]any{
					{
						"title":       "全文 PDF",
						"url":         "https://cnki.example.net/pdf/1",
						"contentType": "application/pdf",
						"filename":    "paper1.pdf",
						"dataBase64":  base64.StdEncoding.EncodeToString(pdfBytes),
					},
				},
			},
			{
				"itemType":         "journalArticle",
				"title":            "中国知网多选论文二",
				"publicationTitle": "软件学报",
				"creators":         []map[string]any{{"creatorType": "author", "name": "李华"}},
				"tags":             []string{"分布式系统"},
			},
		},
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("save status = %d: %s", resp.StatusCode, raw)
	}

	items, _ := e.store.Items(context.Background(), 1)
	if len(items) != 4 {
		t.Fatalf("expected 2 parents + 1 note + 1 pdf (4 items), got %d", len(items))
	}
	var firstParent, pdfAtt connector.Item
	for _, it := range items {
		if it.Data.Title == "中国知网多选论文一" {
			firstParent = it
		}
		if it.Data.ItemType == connector.ItemTypeAttachment {
			pdfAtt = it
		}
	}
	if firstParent.Key == "" || pdfAtt.Key == "" || pdfAtt.Data.ParentItem != firstParent.Key {
		t.Fatalf("parent/pdf mismatch: parent=%+v pdf=%+v", firstParent, pdfAtt)
	}
	storedFile, err := e.store.File(context.Background(), pdfAtt.Key)
	if err != nil || string(storedFile.Data) != string(pdfBytes) {
		t.Fatalf("stored pdf err=%v data=%q", err, string(storedFile.Data))
	}
}

func TestCaptureSaveCNKICajAttachmentNormalized(t *testing.T) {
	e := newCaptureEnv(t)
	token, _ := e.pairAndGetToken("Chrome", "chrome")

	cajBytes := []byte("CAJ\x00test-caj-payload")
	resp, raw := e.do(http.MethodPost, "/gotero/v1/save", token, map[string]any{
		"target": e.coll1.TreeViewID(),
		"items": []map[string]any{
			{
				"itemType": "thesis",
				"title":    "知网博士学位论文",
				"attachments": []map[string]any{
					{
						"title":       "Full Text CAJ",
						"url":         "https://bar.cnki.net/bar/download/order?id=caj1",
						"contentType": "application/vnd.cnki.caj",
						"dataBase64":  base64.StdEncoding.EncodeToString(cajBytes),
					},
				},
			},
		},
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("save status = %d: %s", resp.StatusCode, raw)
	}

	items, _ := e.store.Items(context.Background(), 1)
	var cajAtt connector.Item
	for _, it := range items {
		if it.Data.ItemType == connector.ItemTypeAttachment {
			cajAtt = it
		}
	}
	if cajAtt.Key == "" {
		t.Fatalf("expected CAJ attachment to be saved, got items=%+v", items)
	}
	if cajAtt.Data.ContentType != "application/caj" {
		t.Fatalf("contentType = %q, want application/caj", cajAtt.Data.ContentType)
	}
	if !strings.HasSuffix(cajAtt.Data.Filename, ".caj") {
		t.Fatalf("filename = %q, want .caj suffix", cajAtt.Data.Filename)
	}
	storedFile, err := e.store.File(context.Background(), cajAtt.Key)
	if err != nil || string(storedFile.Data) != string(cajBytes) {
		t.Fatalf("stored caj err=%v data=%q", err, string(storedFile.Data))
	}
}

func TestCaptureServerStartClose(t *testing.T) {
	store := connector.NewMemoryStore()
	srv, err := connector.NewCaptureServer(connector.CaptureConfig{
		Ephemeral: true,
		Store:     store,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	if srv.Port() <= 0 {
		t.Fatalf("expected positive ephemeral port, got %d", srv.Port())
	}
	resp, err := http.Post("http://"+srv.Addr()+"/gotero/v1/pair/start", "application/json", strings.NewReader(`{"clientName":"Smoke"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("live capture server pair/start status = %d", resp.StatusCode)
	}
}
