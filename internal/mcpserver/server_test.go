package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeBackend struct {
	summaries       []ItemSummary
	details         map[string]*ItemDetail
	fulltext        map[string]string
	annotations     map[string][]Annotation
	collections     []Collection
	collectionItems map[string][]ItemSummary
	searchLimit     int
	calls           int
}

func (f *fakeBackend) SearchItems(ctx context.Context, query string, limit int) ([]ItemSummary, error) {
	f.calls++
	f.searchLimit = limit
	return f.summaries, nil
}

func (f *fakeBackend) GetItem(ctx context.Context, key string) (*ItemDetail, error) {
	f.calls++
	if detail, ok := f.details[key]; ok {
		return detail, nil
	}
	return nil, ErrNotFound
}

func (f *fakeBackend) ItemFulltext(ctx context.Context, key string, offset, length int) (string, int, error) {
	f.calls++
	full, ok := f.fulltext[key]
	if !ok {
		return "", 0, ErrNotFound
	}
	runes := []rune(full)
	total := len(runes)
	if offset > total {
		offset = total
	}
	end := total
	if length > 0 && offset+length < end {
		end = offset + length
	}
	return string(runes[offset:end]), total, nil
}

func (f *fakeBackend) ItemAnnotations(ctx context.Context, key string) ([]Annotation, error) {
	f.calls++
	return f.annotations[key], nil
}

func (f *fakeBackend) ListCollections(ctx context.Context) ([]Collection, error) {
	f.calls++
	return f.collections, nil
}

func (f *fakeBackend) CollectionItems(ctx context.Context, collectionKey string, limit int) ([]ItemSummary, error) {
	f.calls++
	items, ok := f.collectionItems[collectionKey]
	if !ok {
		return nil, ErrNotFound
	}
	return items, nil
}

type rpcReply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type toolReply struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	IsError bool `json:"isError"`
}

func post(t *testing.T, h http.Handler, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Host = "127.0.0.1:8080"
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeReply(t *testing.T, rec *httptest.ResponseRecorder) rpcReply {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var reply rpcReply
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
		t.Fatalf("decode reply: %v, body = %s", err, rec.Body.String())
	}
	if reply.JSONRPC != "2.0" {
		t.Fatalf("jsonrpc = %q", reply.JSONRPC)
	}
	return reply
}

func callTool(t *testing.T, h http.Handler, name string, args any) (toolReply, rpcReply) {
	t.Helper()
	params := map[string]any{"name": name}
	if args != nil {
		params["arguments"] = args
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "tools/call", "params": params})
	if err != nil {
		t.Fatalf("marshal call: %v", err)
	}
	reply := decodeReply(t, post(t, h, string(body), nil))
	var tool toolReply
	if reply.Error == nil {
		if err := json.Unmarshal(reply.Result, &tool); err != nil {
			t.Fatalf("decode tool result: %v, result = %s", err, reply.Result)
		}
	}
	return tool, reply
}

func TestClientHandshakeListAndSearch(t *testing.T) {
	backend := &fakeBackend{
		summaries: []ItemSummary{{
			Key: "ITEM0001", ItemType: "journalArticle", Title: "Deep Learning",
			Creators: []string{"LeCun, Yann"}, Date: "2015-05-28",
		}},
	}
	h := NewHandler(backend)

	init := decodeReply(t, post(t, h,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`, nil))
	var initResult struct {
		ProtocolVersion string `json:"protocolVersion"`
		Capabilities    struct {
			Tools *json.RawMessage `json:"tools"`
		} `json:"capabilities"`
		ServerInfo struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	if err := json.Unmarshal(init.Result, &initResult); err != nil {
		t.Fatalf("decode initialize: %v", err)
	}
	if initResult.ProtocolVersion != "2025-06-18" {
		t.Fatalf("protocolVersion = %q", initResult.ProtocolVersion)
	}
	if initResult.Capabilities.Tools == nil {
		t.Fatalf("capabilities.tools missing: %s", init.Result)
	}
	if initResult.ServerInfo.Name != "gotero" {
		t.Fatalf("serverInfo.name = %q", initResult.ServerInfo.Name)
	}

	list := decodeReply(t, post(t, h, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, nil))
	var listed struct {
		Tools []struct {
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(list.Result, &listed); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	found := false
	for _, tool := range listed.Tools {
		if tool.Name != "search_items" {
			continue
		}
		found = true
		if tool.InputSchema["type"] != "object" {
			t.Fatalf("search_items schema = %v", tool.InputSchema)
		}
	}
	if !found {
		t.Fatalf("search_items missing: %s", list.Result)
	}

	tool, reply := callTool(t, h, "search_items", map[string]any{"query": "deep learning", "limit": 5})
	if reply.Error != nil {
		t.Fatalf("unexpected rpc error: %+v", reply.Error)
	}
	if tool.IsError || len(tool.Content) != 1 || tool.Content[0].Type != "text" {
		t.Fatalf("tool reply = %+v", tool)
	}
	var result struct {
		Items []ItemSummary `json:"items"`
	}
	if err := json.Unmarshal([]byte(tool.Content[0].Text), &result); err != nil {
		t.Fatalf("decode search payload: %v, text = %s", err, tool.Content[0].Text)
	}
	if len(result.Items) != 1 || result.Items[0].Key != "ITEM0001" || result.Items[0].Title != "Deep Learning" {
		t.Fatalf("items = %+v", result.Items)
	}
	if backend.searchLimit != 5 {
		t.Fatalf("search limit = %d", backend.searchLimit)
	}

	notified := post(t, h, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, nil)
	if notified.Code != http.StatusAccepted || notified.Body.Len() != 0 {
		t.Fatalf("notification status = %d, body = %q", notified.Code, notified.Body.String())
	}

	rec := post(t, h, `[{"jsonrpc":"2.0","id":10,"method":"ping"},{"jsonrpc":"2.0","id":11,"method":"tools/list"}]`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch status = %d", rec.Code)
	}
	var replies []rpcReply
	if err := json.Unmarshal(rec.Body.Bytes(), &replies); err != nil || len(replies) != 2 {
		t.Fatalf("batch replies = %+v, err = %v", replies, err)
	}
	if string(replies[0].ID) != "10" || string(replies[1].ID) != "11" {
		t.Fatalf("batch ids = %s, %s", replies[0].ID, replies[1].ID)
	}
}

func TestRejectsForeignOrigin(t *testing.T) {
	h := NewHandler(&fakeBackend{})

	rec := post(t, h, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, map[string]string{"Origin": "https://evil.example"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign origin status = %d", rec.Code)
	}

	rec = post(t, h, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, map[string]string{"Origin": "http://127.0.0.1:3000"})
	if rec.Code != http.StatusOK {
		t.Fatalf("local origin status = %d", rec.Code)
	}

	badHost := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	badHost.Host = "rebind.example"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, badHost)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign host status = %d", rec.Code)
	}

	get := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	get.Host = "127.0.0.1:8080"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, get)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d", rec.Code)
	}
}

func TestToolErrorsAreReportedWithoutCrashing(t *testing.T) {
	backend := &fakeBackend{details: map[string]*ItemDetail{}}
	h := NewHandler(backend)

	tool, reply := callTool(t, h, "delete_everything", nil)
	if reply.Error != nil {
		t.Fatalf("unknown tool returned rpc error: %+v", reply.Error)
	}
	if !tool.IsError || len(tool.Content) == 0 {
		t.Fatalf("unknown tool reply = %+v", tool)
	}

	tool, reply = callTool(t, h, "get_item", map[string]any{"key": "MISSING1"})
	if reply.Error != nil {
		t.Fatalf("missing item returned rpc error: %+v", reply.Error)
	}
	if !tool.IsError {
		t.Fatalf("missing item reply = %+v", tool)
	}

	_, reply = callTool(t, h, "get_item", map[string]any{"key": 42})
	if reply.Error == nil || reply.Error.Code != -32602 {
		t.Fatalf("bad arguments reply = %+v", reply)
	}

	reply = decodeReply(t, post(t, h, `{"jsonrpc":"2.0","id":9,"method":"no/such"}`, nil))
	if reply.Error == nil || reply.Error.Code != -32601 {
		t.Fatalf("unknown method reply = %+v", reply)
	}
}

func TestToolListIsReadOnly(t *testing.T) {
	backend := &fakeBackend{}
	h := NewHandler(backend)

	list := decodeReply(t, post(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil))
	var listed struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(list.Result, &listed); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	if len(listed.Tools) != 6 {
		t.Fatalf("tools = %+v", listed.Tools)
	}
	for _, tool := range listed.Tools {
		name := strings.ToLower(tool.Name)
		for _, banned := range []string{"create", "update", "delete", "set", "add"} {
			if strings.Contains(name, banned) {
				t.Fatalf("tool %q looks like a write operation", tool.Name)
			}
		}
	}
	if backend.calls != 0 {
		t.Fatalf("tools/list touched the backend %d times", backend.calls)
	}
}
