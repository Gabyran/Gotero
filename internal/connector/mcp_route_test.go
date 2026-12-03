package connector

import (
	"io"
	"net/http"
	"testing"
)

type stubMCPHandler struct {
	calls int
}

func (h *stubMCPHandler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	h.calls++
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("mcp"))
}

func postMCP(t *testing.T, e *testEnv, host string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, e.ts.URL+"/mcp", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("User-Agent", "Some-API-Client/1.0")
	req.Header.Set("X-Zotero-Connector-API-Version", "3")
	if host != "" {
		req.Host = host
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /mcp: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, body
}

func TestMCPRouteServesWhenEnabled(t *testing.T) {
	stub := &stubMCPHandler{}
	e := newTestEnv(t, func(cfg *Config) {
		cfg.Prefs = stubPrefs{"mcp.enabled": true}
		cfg.MCP = stub
	})
	resp, body := postMCP(t, e, "")
	expectStatus(t, resp, 200)
	expectContains(t, body, "mcp")
	if stub.calls != 1 {
		t.Fatalf("mcp handler calls = %d, want 1", stub.calls)
	}
}

func TestMCPRouteNotFoundWhenDisabled(t *testing.T) {
	stub := &stubMCPHandler{}
	e := newTestEnv(t, func(cfg *Config) {
		cfg.Prefs = stubPrefs{"mcp.enabled": false}
		cfg.MCP = stub
	})
	resp, _ := postMCP(t, e, "")
	expectStatus(t, resp, 404)
	if stub.calls != 0 {
		t.Fatalf("mcp handler calls = %d, want 0", stub.calls)
	}
}

func TestMCPRouteNotFoundWhenHandlerNil(t *testing.T) {
	e := newTestEnv(t, func(cfg *Config) {
		cfg.Prefs = stubPrefs{"mcp.enabled": true}
	})
	resp, _ := postMCP(t, e, "")
	expectStatus(t, resp, 404)
}

func TestMCPRouteRejectsBadHost(t *testing.T) {
	stub := &stubMCPHandler{}
	e := newTestEnv(t, func(cfg *Config) {
		cfg.Prefs = stubPrefs{"mcp.enabled": true}
		cfg.MCP = stub
	})
	resp, _ := postMCP(t, e, "evil.com")
	expectStatus(t, resp, 400)
	if stub.calls != 0 {
		t.Fatalf("mcp handler calls = %d, want 0", stub.calls)
	}
}
