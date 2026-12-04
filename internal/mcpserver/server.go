package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

const (
	defaultProtocolVersion = "2025-06-18"
	serverName             = "gotero"
	serverVersion          = "0.1.0"
	maxBodyBytes           = 1 << 20
)

var ErrNotFound = errors.New("not found")

type AttachmentInfo struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	ContentType string `json:"contentType"`
}

type ItemSummary struct {
	Key      string   `json:"key"`
	ItemType string   `json:"itemType"`
	Title    string   `json:"title"`
	Creators []string `json:"creators"`
	Date     string   `json:"date"`
}

type ItemDetail struct {
	ItemSummary
	Abstract    string            `json:"abstract"`
	Fields      map[string]string `json:"fields"`
	Tags        []string          `json:"tags"`
	Collections []string          `json:"collections"`
	Attachments []AttachmentInfo  `json:"attachments"`
}

type Annotation struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	Comment   string `json:"comment"`
	Color     string `json:"color"`
	PageLabel string `json:"pageLabel"`
}

type Collection struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	ParentKey string `json:"parentKey"`
	ItemCount int    `json:"itemCount"`
}

type Backend interface {
	SearchItems(ctx context.Context, query string, limit int) ([]ItemSummary, error)
	GetItem(ctx context.Context, key string) (*ItemDetail, error)
	ItemFulltext(ctx context.Context, key string, offset, length int) (text string, total int, err error)
	ItemAnnotations(ctx context.Context, key string) ([]Annotation, error)
	ListCollections(ctx context.Context) ([]Collection, error)
	CollectionItems(ctx context.Context, collectionKey string, limit int) ([]ItemSummary, error)
}

type handler struct {
	backend Backend
}

func NewHandler(b Backend) http.Handler {
	return &handler{backend: b}
}

type rpcRequest struct {
	ID     json.RawMessage
	hasID  bool
	Method string
	Params json.RawMessage
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcCallFunc func(ctx context.Context, req *rpcRequest) (any, *rpcError)

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	serveRPC(w, r, maxBodyBytes, h.call)
}

func serveRPC(w http.ResponseWriter, r *http.Request, maxBytes int64, call rpcCallFunc) {
	if !allowedHost(r.Host) {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}
	if !allowedOrigin(r.Header) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	if err != nil {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return
	}
	payload, ok := dispatchJSONRPC(r.Context(), bytes.TrimSpace(body), call)
	if !ok {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func dispatchJSONRPC(ctx context.Context, trimmed []byte, call rpcCallFunc) (any, bool) {
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return parseError(), true
	}
	if trimmed[0] == '[' {
		var batch []json.RawMessage
		if err := json.Unmarshal(trimmed, &batch); err != nil {
			return parseError(), true
		}
		if len(batch) == 0 {
			return invalidRequest(nil), true
		}
		responses := make([]*rpcResponse, 0, len(batch))
		for _, raw := range batch {
			if resp := handleOne(ctx, raw, call); resp != nil {
				responses = append(responses, resp)
			}
		}
		if len(responses) == 0 {
			return nil, false
		}
		return responses, true
	}
	resp := handleOne(ctx, trimmed, call)
	if resp == nil {
		return nil, false
	}
	return resp, true
}

func handleOne(ctx context.Context, raw json.RawMessage, call rpcCallFunc) *rpcResponse {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return invalidRequest(nil)
	}
	req := &rpcRequest{}
	if v, ok := obj["id"]; ok {
		req.ID = v
		req.hasID = true
	}
	if v, ok := obj["method"]; ok {
		_ = json.Unmarshal(v, &req.Method)
	}
	if v, ok := obj["params"]; ok {
		req.Params = v
	}
	if !req.hasID {
		return nil
	}
	if req.Method == "" {
		return invalidRequest(req.ID)
	}
	result, rerr := call(ctx, req)
	id := req.ID
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	if rerr != nil {
		return &rpcResponse{JSONRPC: "2.0", ID: id, Error: rerr}
	}
	return &rpcResponse{JSONRPC: "2.0", ID: id, Result: result}
}

func handleInitialize(params json.RawMessage) (any, *rpcError) {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if e := decodeArgs(params, &p); e != nil {
		return nil, e
	}
	version := p.ProtocolVersion
	if version == "" {
		version = defaultProtocolVersion
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      map[string]any{"name": serverName, "version": serverVersion},
	}, nil
}

func (h *handler) call(ctx context.Context, req *rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return handleInitialize(req.Params)
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolSpecs()}, nil
	case "tools/call":
		return h.callToolRequest(ctx, req.Params)
	default:
		return nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type callResult struct {
	Content []contentBlock `json:"content"`
	IsError bool           `json:"isError,omitempty"`
}

func errorCallResult(msg string) callResult {
	return callResult{
		Content: []contentBlock{{Type: "text", Text: msg}},
		IsError: true,
	}
}

func (h *handler) callToolRequest(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if e := decodeArgs(params, &p); e != nil {
		return nil, e
	}
	if strings.TrimSpace(p.Name) == "" {
		return nil, &rpcError{Code: -32602, Message: "missing tool name"}
	}
	payload, toolErr, rerr := h.callTool(ctx, p.Name, p.Arguments)
	if rerr != nil {
		return nil, rerr
	}
	if toolErr != nil {
		return errorCallResult(toolErr.Error()), nil
	}
	text, err := json.Marshal(payload)
	if err != nil {
		return errorCallResult(err.Error()), nil
	}
	return callResult{Content: []contentBlock{{Type: "text", Text: string(text)}}}, nil
}

func decodeArgs(raw json.RawMessage, v any) *rpcError {
	if len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}
	}
	return nil
}

func parseError() *rpcResponse {
	return &rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "parse error"}}
}

func invalidRequest(id json.RawMessage) *rpcResponse {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return &rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: -32600, Message: "invalid request"}}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func allowedHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	switch host {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func allowedOrigin(header http.Header) bool {
	values, ok := header["Origin"]
	if !ok {
		return true
	}
	if len(values) != 1 || values[0] == "" {
		return false
	}
	u, err := url.Parse(values[0])
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}
