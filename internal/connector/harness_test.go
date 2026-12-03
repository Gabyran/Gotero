package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testEnv struct {
	t     *testing.T
	srv   *Server
	store *MemoryStore
	sel   *StaticSelection
	ts    *httptest.Server
	coll1 Collection
	coll2 Collection
}

func newTestEnv(t *testing.T, mutate ...func(*Config)) *testEnv {
	t.Helper()
	store := NewMemoryStore()
	c1, err := store.AddCollection(1, "Collection One", "")
	if err != nil {
		t.Fatalf("add collection: %v", err)
	}
	c2, err := store.AddCollection(1, "Collection Two", "")
	if err != nil {
		t.Fatalf("add collection: %v", err)
	}
	sel := &StaticSelection{store: store}
	if err := sel.SelectTarget(context.Background(), c2.TreeViewID()); err != nil {
		t.Fatalf("select target: %v", err)
	}
	cfg := Config{Port: 0, Store: store, Selection: sel}
	for _, m := range mutate {
		m(&cfg)
	}
	srv, err := New(cfg)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &testEnv{t: t, srv: srv, store: store, sel: sel, ts: ts, coll1: c1, coll2: c2}
}

func newLocalServer(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

func (e *testEnv) request(method, path string, body []byte, contentType string, headers map[string]string) (*http.Response, []byte) {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, reader)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	req.Header.Set("User-Agent", "Some-API-Client/1.0")
	req.Header.Set("X-Zotero-Connector-API-Version", "3")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("read body: %v", err)
	}
	return resp, respBody
}

func (e *testEnv) postJSON(path string, payload []byte) (*http.Response, []byte) {
	return e.request(http.MethodPost, path, payload, "application/json", nil)
}

func (e *testEnv) postJSONFile(path, fixture string) (*http.Response, []byte) {
	e.t.Helper()
	return e.postJSON(path, readFixture(e.t, fixture))
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return b
}

func (e *testEnv) items() []Item {
	e.t.Helper()
	items, err := e.store.Items(context.Background(), 1)
	if err != nil {
		e.t.Fatalf("items: %v", err)
	}
	return items
}

func findItem(t *testing.T, items []Item, title string) Item {
	t.Helper()
	for _, it := range items {
		if it.Data.Title == title {
			return it
		}
	}
	t.Fatalf("item with title %q not found in %d items", title, len(items))
	return Item{}
}

func findChild(t *testing.T, items []Item, parentKey string) []Item {
	t.Helper()
	var out []Item
	for _, it := range items {
		if it.Data.ParentItem == parentKey {
			out = append(out, it)
		}
	}
	return out
}

func fixtureSessionID(t *testing.T, fixture string) string {
	t.Helper()
	var payload struct {
		SessionID string `json:"sessionID"`
	}
	if err := json.Unmarshal(readFixture(t, fixture), &payload); err != nil {
		t.Fatalf("fixture %s: %v", fixture, err)
	}
	if payload.SessionID == "" {
		t.Fatalf("fixture %s has no sessionID", fixture)
	}
	return payload.SessionID
}

func decodeJSON[T any](t *testing.T, body []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode %s: %v", string(body), err)
	}
	return out
}

func expectStatus(t *testing.T, resp *http.Response, want int) {
	t.Helper()
	if resp.StatusCode != want {
		t.Fatalf("status = %d, want %d", resp.StatusCode, want)
	}
}

func expectHeader(t *testing.T, resp *http.Response, name, want string) {
	t.Helper()
	if got := resp.Header.Get(name); got != want {
		t.Fatalf("header %s = %q, want %q", name, got, want)
	}
}

func expectContains(t *testing.T, body []byte, want string) {
	t.Helper()
	if !strings.Contains(string(body), want) {
		t.Fatalf("body %q does not contain %q", string(body), want)
	}
}

type fakeRecognizer struct {
	title string
	done  chan struct{}
}

func (f *fakeRecognizer) CanRecognize(_ context.Context, attachment Item) bool {
	return strings.HasSuffix(attachment.Data.Filename, ".pdf")
}

func (f *fakeRecognizer) Recognize(ctx context.Context, attachment Item) (Item, error) {
	if f.done != nil {
		<-f.done
	}
	return Item{
		Key:     "RECOGN01",
		Version: 1,
		Library: attachment.Library,
		Data: ItemData{
			Key:      "RECOGN01",
			ItemType: "journalArticle",
			Title:    f.title,
		},
	}, nil
}
