package control

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"gotero/internal/ops"
)

func shortTempDir(t *testing.T) string {
	t.Helper()
	base := ""
	if runtime.GOOS != "windows" {
		base = "/tmp"
	}
	dir, err := os.MkdirTemp(base, "gtctl-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func mustJSONQuote(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("json.Marshal(%q): %v", s, err)
	}
	return string(b)
}

func TestStartDiscoverPingAndClose(t *testing.T) {
	dataDir := shortTempDir(t)
	srv, err := Start(Config{
		DataDir:  dataDir,
		Version:  "0.1.0-test",
		Registry: ops.NewEmptyRegistry(),
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	wantDescPath := filepath.Join(dataDir, "control.json")
	if srv.DescriptorPath() != wantDescPath {
		t.Fatalf("DescriptorPath = %q, want %q", srv.DescriptorPath(), wantDescPath)
	}

	fi, err := os.Stat(wantDescPath)
	if err != nil {
		t.Fatalf("Stat control.json: %v", err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("control.json perm = %#o, want 0600", fi.Mode().Perm())
	}

	raw, err := os.ReadFile(wantDescPath)
	if err != nil {
		t.Fatalf("ReadFile control.json: %v", err)
	}
	var rawMap map[string]any
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		t.Fatalf("Unmarshal raw control.json map: %v", err)
	}
	for _, key := range []string{"pid", "token", "transport", "addr", "dataDir", "version"} {
		if _, ok := rawMap[key]; !ok {
			t.Fatalf("control.json missing required field %q: %s", key, string(raw))
		}
	}
	var desc Descriptor
	if err := json.Unmarshal(raw, &desc); err != nil {
		t.Fatalf("Unmarshal control.json: %v", err)
	}
	if desc.PID != os.Getpid() {
		t.Fatalf("desc.PID = %d, want %d", desc.PID, os.Getpid())
	}
	tokBytes, err := hex.DecodeString(desc.Token)
	if err != nil || len(tokBytes) != 32 {
		t.Fatalf("desc.Token = %q (len=%d, err=%v), want 32-byte hex", desc.Token, len(tokBytes), err)
	}
	if desc.DataDir != filepath.Clean(dataDir) {
		t.Fatalf("desc.DataDir = %q, want %q", desc.DataDir, filepath.Clean(dataDir))
	}
	if desc.Version != "0.1.0-test" {
		t.Fatalf("desc.Version = %q, want %q", desc.Version, "0.1.0-test")
	}

	if runtime.GOOS != "windows" {
		wantSock := filepath.Join(dataDir, "control.sock")
		if desc.Transport != "unix" || desc.Addr != wantSock {
			t.Fatalf("unix desc = (%q, %q), want (\"unix\", %q)", desc.Transport, desc.Addr, wantSock)
		}
		sfi, err := os.Stat(wantSock)
		if err != nil {
			t.Fatalf("Stat control.sock: %v", err)
		}
		if sfi.Mode().Perm() != 0o600 {
			t.Fatalf("control.sock perm = %#o, want 0600", sfi.Mode().Perm())
		}
	}

	cli, ok := Discover(context.Background(), dataDir)
	if !ok || cli == nil {
		t.Fatal("Discover returned false for live server")
	}
	info, err := cli.Ping(context.Background())
	if err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if info.PID != os.Getpid() || info.DataDir != filepath.Clean(dataDir) || info.Version != "0.1.0-test" {
		t.Fatalf("unexpected PingInfo: %+v", info)
	}

	if err := srv.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(wantDescPath); !os.IsNotExist(err) {
		t.Fatalf("control.json still exists after Close: %v", err)
	}
	if runtime.GOOS != "windows" {
		if _, err := os.Stat(filepath.Join(dataDir, "control.sock")); !os.IsNotExist(err) {
			t.Fatalf("control.sock still exists after Close: %v", err)
		}
	}
	if _, ok := Discover(context.Background(), dataDir); ok {
		t.Fatal("Discover returned true after Close")
	}
}

func TestActionsExecAndOnChange(t *testing.T) {
	dataDir := shortTempDir(t)
	reg := ops.NewEmptyRegistry()
	reg.Register(ops.Action{
		Name:        "item.update",
		MCPName:     "update_item",
		Description: "Update an item title",
		Access:      ops.AccessWrite,
		InputSchema: ops.ObjectSchema(map[string]any{
			"key":   ops.StringProp("item key"),
			"title": ops.StringProp("new title"),
		}, "key", "title"),
		Run: func(ctx context.Context, env *ops.Env, raw json.RawMessage) (ops.Result, error) {
			var in struct {
				Key   string `json:"key"`
				Title string `json:"title"`
			}
			if err := ops.DecodeArgs(raw, &in); err != nil {
				return ops.Result{}, err
			}
			return ops.Result{
				Data: map[string]any{
					"key":       in.Key,
					"title":     in.Title,
					"libraryId": env.LibraryID,
					"dataDir":   env.DataDir,
				},
				Changes: ops.ChangeSet{
					LibraryDirty: true,
					ItemKeys:     []string{in.Key},
					AutoBibDirty: true,
				},
				Summary: "updated " + in.Key,
			}, nil
		},
	})

	var gotChanges []ops.ChangeSet
	srv, err := Start(Config{
		DataDir:  dataDir,
		Version:  "0.2.0",
		Registry: reg,
		Env: func() *ops.Env {
			return &ops.Env{
				DataDir: dataDir,
				OnChange: func(cs ops.ChangeSet) {
					gotChanges = append(gotChanges, cs)
				},
			}
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	cli, ok := Discover(context.Background(), dataDir)
	if !ok {
		t.Fatal("Discover failed")
	}

	specs, err := cli.Actions(context.Background())
	if err != nil {
		t.Fatalf("Actions: %v", err)
	}
	if len(specs) != 1 || specs[0].Name != "item.update" || specs[0].MCPName != "update_item" || specs[0].Access != ops.AccessWrite {
		t.Fatalf("unexpected specs: %+v", specs)
	}

	resp, err := cli.Exec(context.Background(), "item.update", json.RawMessage(`{"key":"ITEM0001","title":"Clean Title"}`), 7)
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if resp.Summary != "updated ITEM0001" {
		t.Fatalf("Summary = %q, want %q", resp.Summary, "updated ITEM0001")
	}
	if !resp.Changes.LibraryDirty || !resp.Changes.AutoBibDirty || len(resp.Changes.ItemKeys) != 1 || resp.Changes.ItemKeys[0] != "ITEM0001" {
		t.Fatalf("unexpected Changes: %+v", resp.Changes)
	}
	var payload struct {
		Key       string `json:"key"`
		Title     string `json:"title"`
		LibraryID int    `json:"libraryId"`
		DataDir   string `json:"dataDir"`
	}
	if err := json.Unmarshal(resp.Data, &payload); err != nil {
		t.Fatalf("Unmarshal resp.Data: %v", err)
	}
	if payload.Key != "ITEM0001" || payload.Title != "Clean Title" || payload.LibraryID != 7 || payload.DataDir != filepath.Clean(dataDir) {
		t.Fatalf("unexpected resp.Data: %+v", payload)
	}
	if len(gotChanges) != 1 || !gotChanges[0].LibraryDirty || len(gotChanges[0].ItemKeys) != 1 || gotChanges[0].ItemKeys[0] != "ITEM0001" {
		t.Fatalf("OnChange not triggered as expected: %+v", gotChanges)
	}
}

func TestZombieDescriptorAndDataDirMismatch(t *testing.T) {
	// 1. Zombie control.json pointing to a closed TCP port and non-existent PID.
	zombieDir := shortTempDir(t)
	zombieJSON := `{"pid":99999991,"token":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","transport":"tcp","addr":"127.0.0.1:1","dataDir":` + mustJSONQuote(t, zombieDir) + `,"version":"0.1.0"}`
	if err := os.WriteFile(filepath.Join(zombieDir, "control.json"), []byte(zombieJSON), 0o600); err != nil {
		t.Fatalf("write zombie control.json: %v", err)
	}
	if cli, ok := Discover(context.Background(), zombieDir); ok || cli != nil {
		t.Fatalf("expected Discover=false for zombie descriptor, got (%v, %v)", cli, ok)
	}
	if _, err := os.Stat(filepath.Join(zombieDir, "control.json")); !os.IsNotExist(err) {
		t.Fatalf("expected zombie control.json to be cleaned up, stat err=%v", err)
	}

	// 2. Copied control.json pointing to a live server for a DIFFERENT dataDir must be rejected
	// without harming the other live server.
	dirA := shortTempDir(t)
	dirB := shortTempDir(t)
	srvA, err := Start(Config{
		DataDir:  dirA,
		Version:  "0.1.0",
		Registry: ops.NewEmptyRegistry(),
	})
	if err != nil {
		t.Fatalf("Start dirA: %v", err)
	}
	defer srvA.Close()

	rawA, err := os.ReadFile(srvA.DescriptorPath())
	if err != nil {
		t.Fatalf("ReadFile dirA control.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dirB, "control.json"), rawA, 0o600); err != nil {
		t.Fatalf("WriteFile dirB control.json: %v", err)
	}
	if cliB, ok := Discover(context.Background(), dirB); ok || cliB != nil {
		t.Fatalf("Discover(dirB) must reject control.json belonging to dirA")
	}
	// dirA's live server must remain completely intact!
	if cliA, ok := Discover(context.Background(), dirA); !ok || cliA == nil {
		t.Fatalf("dirA live server should remain healthy")
	}

	// 3. Unresponsive endpoint with live PID times out quickly (<=500ms budget) and returns false
	// without deleting control.json.
	hungDir := shortTempDir(t)
	hungLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen hung tcp: %v", err)
	}
	defer hungLn.Close()
	hungJSON := fmt.Sprintf(`{"pid":%d,"token":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","transport":"tcp","addr":%s,"dataDir":%s,"version":"0.1.0"}`,
		os.Getpid(), mustJSONQuote(t, hungLn.Addr().String()), mustJSONQuote(t, hungDir))
	hungDescPath := filepath.Join(hungDir, "control.json")
	if err := os.WriteFile(hungDescPath, []byte(hungJSON), 0o600); err != nil {
		t.Fatalf("WriteFile hung control.json: %v", err)
	}
	t0 := time.Now()
	if cliH, ok := Discover(context.Background(), hungDir); ok || cliH != nil {
		t.Fatalf("Discover on hung endpoint must return false")
	}
	if elapsed := time.Since(t0); elapsed > 1*time.Second {
		t.Fatalf("Discover took %v on hung endpoint, expected short <=500ms ping timeout", elapsed)
	}
	if _, err := os.Stat(hungDescPath); err != nil {
		t.Fatalf("Discover should not delete control.json of live PID on timeout: %v", err)
	}
}

func rawHTTPClientForDesc(t *testing.T, desc Descriptor) (*http.Client, string) {
	t.Helper()
	if desc.Transport == "unix" {
		tr := &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", desc.Addr)
			},
		}
		return &http.Client{Transport: tr}, "http://gotero-control"
	}
	return &http.Client{}, "http://" + desc.Addr
}

func TestUnauthorizedAndMalformedRequests(t *testing.T) {
	dataDir := shortTempDir(t)
	reg := ops.NewEmptyRegistry()
	reg.Register(ops.Action{
		Name:   "demo.noop",
		Access: ops.AccessRead,
		Run: func(ctx context.Context, env *ops.Env, raw json.RawMessage) (ops.Result, error) {
			return ops.Result{Data: "ok"}, nil
		},
	})
	srv, err := Start(Config{
		DataDir:  dataDir,
		Version:  "0.1.0",
		Registry: reg,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	rawDesc, err := os.ReadFile(srv.DescriptorPath())
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var desc Descriptor
	if err := json.Unmarshal(rawDesc, &desc); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	hc, baseURL := rawHTTPClientForDesc(t, desc)
	defer hc.CloseIdleConnections()

	authCases := []struct {
		name   string
		method string
		path   string
		auth   string
	}{
		{"ping_no_token", http.MethodGet, "/v1/ping", ""},
		{"ping_basic_auth", http.MethodGet, "/v1/ping", "Basic not-bearer"},
		{"ping_wrong_token", http.MethodGet, "/v1/ping", "Bearer wrong-token-value"},
		{"actions_no_token", http.MethodGet, "/v1/actions", ""},
		{"actions_wrong_token", http.MethodGet, "/v1/actions", "Bearer " + strings.Repeat("0", 64)},
		{"exec_no_token", http.MethodPost, "/v1/exec", ""},
		{"exec_wrong_token", http.MethodPost, "/v1/exec", "Bearer bad"},
	}

	for _, tc := range authCases {
		req, err := http.NewRequest(tc.method, baseURL+tc.path, bytes.NewBufferString(`{"action":"demo.noop"}`))
		if err != nil {
			t.Fatalf("%s NewRequest: %v", tc.name, err)
		}
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatalf("%s Do: %v", tc.name, err)
		}
		var errBody struct {
			OK    bool   `json:"ok"`
			Code  string `json:"code"`
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&errBody)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized || errBody.OK {
			t.Fatalf("%s: status=%d body=%+v, want 401 ok=false", tc.name, resp.StatusCode, errBody)
		}
	}

	// Trailing garbage in /v1/exec request body must be rejected as 400 invalid_input.
	req, err := http.NewRequest(http.MethodPost, baseURL+"/v1/exec", bytes.NewBufferString(`{"action":"demo.noop"}{"extra":true}`))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+desc.Token)
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("Do trailing garbage: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("trailing garbage status = %d, want 400", resp.StatusCode)
	}
}

func TestLongPathFallbackToTCP(t *testing.T) {
	longDir := filepath.Join(t.TempDir(), strings.Repeat("deep-segment-", 8), "gotero-data")
	if len(filepath.Join(longDir, "control.sock")) <= 100 {
		t.Fatalf("expected long socket path > 100 bytes, got %d", len(filepath.Join(longDir, "control.sock")))
	}

	reg := ops.NewEmptyRegistry()
	reg.Register(ops.Action{
		Name:   "ping.echo",
		Access: ops.AccessRead,
		Run: func(ctx context.Context, env *ops.Env, raw json.RawMessage) (ops.Result, error) {
			return ops.Result{Data: map[string]string{"mode": "tcp-fallback"}}, nil
		},
	})

	srv, err := Start(Config{
		DataDir:  longDir,
		Version:  "0.3.0-long",
		Registry: reg,
	})
	if err != nil {
		t.Fatalf("Start on long path: %v", err)
	}
	defer srv.Close()

	rawDesc, err := os.ReadFile(srv.DescriptorPath())
	if err != nil {
		t.Fatalf("ReadFile control.json: %v", err)
	}
	var desc Descriptor
	if err := json.Unmarshal(rawDesc, &desc); err != nil {
		t.Fatalf("Unmarshal control.json: %v", err)
	}
	if desc.Transport != "tcp" {
		t.Fatalf("desc.Transport = %q, want \"tcp\"", desc.Transport)
	}
	if !strings.HasPrefix(desc.Addr, "127.0.0.1:") {
		t.Fatalf("desc.Addr = %q, want 127.0.0.1:<port>", desc.Addr)
	}
	if _, err := os.Stat(filepath.Join(longDir, "control.sock")); !os.IsNotExist(err) {
		t.Fatalf("control.sock should not exist on TCP fallback, stat err=%v", err)
	}

	cli, ok := Discover(context.Background(), longDir)
	if !ok || cli == nil {
		t.Fatal("Discover failed on long path TCP fallback")
	}
	info, err := cli.Ping(context.Background())
	if err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if info.Version != "0.3.0-long" || info.DataDir != filepath.Clean(longDir) {
		t.Fatalf("unexpected PingInfo: %+v", info)
	}
	res, err := cli.Exec(context.Background(), "ping.echo", nil, 0)
	if err != nil {
		t.Fatalf("Exec over TCP fallback: %v", err)
	}
	var out map[string]string
	if err := json.Unmarshal(res.Data, &out); err != nil || out["mode"] != "tcp-fallback" {
		t.Fatalf("unexpected Exec data: %s (err=%v)", string(res.Data), err)
	}

	if err := srv.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(srv.DescriptorPath()); !os.IsNotExist(err) {
		t.Fatalf("control.json not cleaned up after Close: %v", err)
	}
}

func TestErrorMappingAndSentinelRoundTrip(t *testing.T) {
	dataDir := shortTempDir(t)
	reg := ops.NewEmptyRegistry()
	reg.Register(ops.Action{
		Name:   "test.fail",
		Access: ops.AccessDestructive,
		Run: func(ctx context.Context, env *ops.Env, raw json.RawMessage) (ops.Result, error) {
			var in struct {
				Kind string `json:"kind"`
			}
			if err := ops.DecodeArgs(raw, &in); err != nil {
				return ops.Result{}, err
			}
			switch in.Kind {
			case "not_found":
				return ops.Result{}, fmt.Errorf("%w: item ZZZZ9999", ops.ErrNotFound)
			case "invalid_input":
				return ops.Result{}, fmt.Errorf("%w: bad field name", ops.ErrInvalidInput)
			case "confirmation_required":
				return ops.Result{}, fmt.Errorf("%w: item.erase requires confirm=true", ops.ErrConfirmationRequired)
			case "forbidden":
				return ops.Result{}, fmt.Errorf("%w: write mode disabled", ops.ErrForbidden)
			default:
				return ops.Result{}, errors.New("unexpected disk failure")
			}
		},
	})

	srv, err := Start(Config{
		DataDir:  dataDir,
		Version:  "0.1.0",
		Registry: reg,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	rawDesc, err := os.ReadFile(srv.DescriptorPath())
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var desc Descriptor
	if err := json.Unmarshal(rawDesc, &desc); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	hc, baseURL := rawHTTPClientForDesc(t, desc)
	defer hc.CloseIdleConnections()

	cli, ok := Discover(context.Background(), dataDir)
	if !ok {
		t.Fatal("Discover failed")
	}

	cases := []struct {
		name       string
		action     string
		args       string
		wantStatus int
		wantCode   string
		wantSent   error
		wantSubstr string
	}{
		{
			name:       "not_found_from_action",
			action:     "test.fail",
			args:       `{"kind":"not_found"}`,
			wantStatus: http.StatusNotFound,
			wantCode:   "not_found",
			wantSent:   ops.ErrNotFound,
			wantSubstr: "item ZZZZ9999",
		},
		{
			name:       "unknown_action_not_found",
			action:     "nonexistent.action",
			args:       `{}`,
			wantStatus: http.StatusNotFound,
			wantCode:   "not_found",
			wantSent:   ops.ErrNotFound,
			wantSubstr: "nonexistent.action",
		},
		{
			name:       "invalid_input",
			action:     "test.fail",
			args:       `{"kind":"invalid_input"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_input",
			wantSent:   ops.ErrInvalidInput,
			wantSubstr: "bad field name",
		},
		{
			name:       "confirmation_required",
			action:     "test.fail",
			args:       `{"kind":"confirmation_required"}`,
			wantStatus: http.StatusConflict,
			wantCode:   "confirmation_required",
			wantSent:   ops.ErrConfirmationRequired,
			wantSubstr: "confirm=true",
		},
		{
			name:       "forbidden",
			action:     "test.fail",
			args:       `{"kind":"forbidden"}`,
			wantStatus: http.StatusForbidden,
			wantCode:   "forbidden",
			wantSent:   ops.ErrForbidden,
			wantSubstr: "write mode disabled",
		},
		{
			name:       "internal_error",
			action:     "test.fail",
			args:       `{"kind":"boom"}`,
			wantStatus: http.StatusInternalServerError,
			wantCode:   "internal",
			wantSent:   nil,
			wantSubstr: "unexpected disk failure",
		},
	}

	for _, tc := range cases {
		// 1. Verify HTTP wire status and code.
		bodyBytes, _ := json.Marshal(map[string]any{
			"action": tc.action,
			"args":   json.RawMessage(tc.args),
		})
		req, err := http.NewRequest(http.MethodPost, baseURL+"/v1/exec", bytes.NewReader(bodyBytes))
		if err != nil {
			t.Fatalf("%s NewRequest: %v", tc.name, err)
		}
		req.Header.Set("Authorization", "Bearer "+desc.Token)
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatalf("%s Do: %v", tc.name, err)
		}
		var wireErr struct {
			OK    bool   `json:"ok"`
			Code  string `json:"code"`
			Error string `json:"error"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&wireErr); err != nil {
			resp.Body.Close()
			t.Fatalf("%s Decode: %v", tc.name, err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.wantStatus || wireErr.OK || wireErr.Code != tc.wantCode {
			t.Fatalf("%s wire = (status=%d, body=%+v), want (status=%d, code=%q)", tc.name, resp.StatusCode, wireErr, tc.wantStatus, tc.wantCode)
		}

		// 2. Verify Client.Exec sentinel error restoration.
		_, execErr := cli.Exec(context.Background(), tc.action, json.RawMessage(tc.args), 0)
		if execErr == nil {
			t.Fatalf("%s: expected Client.Exec error, got nil", tc.name)
		}
		if ops.ErrorCode(execErr) != tc.wantCode {
			t.Fatalf("%s: ops.ErrorCode(err) = %q, want %q (err=%v)", tc.name, ops.ErrorCode(execErr), tc.wantCode, execErr)
		}
		if tc.wantSent != nil && !errors.Is(execErr, tc.wantSent) {
			t.Fatalf("%s: errors.Is(%v, %v) = false", tc.name, execErr, tc.wantSent)
		}
		if !strings.Contains(execErr.Error(), tc.wantSubstr) {
			t.Fatalf("%s: error %q missing substring %q", tc.name, execErr.Error(), tc.wantSubstr)
		}
	}
}

func TestConcurrentExecAndDataDirIsolation(t *testing.T) {
	type instanceState struct {
		dir     string
		srv     *Server
		cli     *Client
		mu      sync.Mutex
		seenIDs map[string]bool
	}

	startInstance := func(tag string, ver string) *instanceState {
		dir := shortTempDir(t)
		st := &instanceState{
			dir:     dir,
			seenIDs: map[string]bool{},
		}
		reg := ops.NewEmptyRegistry()
		reg.Register(ops.Action{
			Name:   "work.record",
			Access: ops.AccessWrite,
			Run: func(ctx context.Context, env *ops.Env, raw json.RawMessage) (ops.Result, error) {
				var in struct {
					Key string `json:"key"`
				}
				if err := ops.DecodeArgs(raw, &in); err != nil {
					return ops.Result{}, err
				}
				return ops.Result{
					Data: map[string]any{
						"instance": tag,
						"key":      in.Key,
						"lib":      env.LibraryID,
					},
					Changes: ops.ChangeSet{
						ItemKeys: []string{tag + ":" + in.Key},
					},
				}, nil
			},
		})
		srv, err := Start(Config{
			DataDir:  dir,
			Version:  ver,
			Registry: reg,
			Env: func() *ops.Env {
				return &ops.Env{
					DataDir: dir,
					OnChange: func(cs ops.ChangeSet) {
						st.mu.Lock()
						for _, k := range cs.ItemKeys {
							st.seenIDs[k] = true
						}
						st.mu.Unlock()
					},
				}
			},
		})
		if err != nil {
			t.Fatalf("Start %s: %v", tag, err)
		}
		t.Cleanup(func() { _ = srv.Close() })
		cli, ok := Discover(context.Background(), dir)
		if !ok {
			t.Fatalf("Discover %s failed", tag)
		}
		st.srv = srv
		st.cli = cli
		return st
	}

	instA := startInstance("A", "1.0.0")
	instB := startInstance("B", "2.0.0")

	const workers = 24
	var wg sync.WaitGroup
	errCh := make(chan error, workers*2)

	runBatch := func(inst *instanceState, wantTag string, libID int) {
		for i := range workers {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				key := fmt.Sprintf("K%03d", idx)
				args := json.RawMessage(fmt.Sprintf(`{"key":%q}`, key))
				res, err := inst.cli.Exec(context.Background(), "work.record", args, libID)
				if err != nil {
					errCh <- fmt.Errorf("%s worker %d Exec: %w", wantTag, idx, err)
					return
				}
				var got struct {
					Instance string `json:"instance"`
					Key      string `json:"key"`
					Lib      int    `json:"lib"`
				}
				if err := json.Unmarshal(res.Data, &got); err != nil {
					errCh <- fmt.Errorf("%s worker %d Unmarshal: %w", wantTag, idx, err)
					return
				}
				if got.Instance != wantTag || got.Key != key || got.Lib != libID {
					errCh <- fmt.Errorf("%s worker %d got %+v", wantTag, idx, got)
				}
			}(i)
		}
	}

	runBatch(instA, "A", 11)
	runBatch(instB, "B", 22)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	instA.mu.Lock()
	lenA := len(instA.seenIDs)
	for k := range instA.seenIDs {
		if !strings.HasPrefix(k, "A:") {
			instA.mu.Unlock()
			t.Fatalf("instA received foreign key %q", k)
		}
	}
	instA.mu.Unlock()

	instB.mu.Lock()
	lenB := len(instB.seenIDs)
	for k := range instB.seenIDs {
		if !strings.HasPrefix(k, "B:") {
			instB.mu.Unlock()
			t.Fatalf("instB received foreign key %q", k)
		}
	}
	instB.mu.Unlock()

	if lenA != workers || lenB != workers {
		t.Fatalf("seen counts = (%d, %d), want (%d, %d)", lenA, lenB, workers, workers)
	}

	// Closing instA must not affect instB.
	if err := instA.srv.Close(); err != nil {
		t.Fatalf("Close instA: %v", err)
	}
	if _, ok := Discover(context.Background(), instA.dir); ok {
		t.Fatal("instA still discoverable after Close")
	}
	infoB, err := instB.cli.Ping(context.Background())
	if err != nil || infoB.Version != "2.0.0" {
		t.Fatalf("instB unhealthy after closing instA: info=%+v err=%v", infoB, err)
	}
}

func TestStaleSocketRecoveryAndCloseOwnership(t *testing.T) {
	dataDir := shortTempDir(t)

	if runtime.GOOS != "windows" {
		// Create a dead leftover Unix socket file simulating a SIGKILL crash.
		sockPath := filepath.Join(dataDir, "control.sock")
		uln, err := net.Listen("unix", sockPath)
		if err != nil {
			t.Fatalf("Listen stale unix: %v", err)
		}
		if ul, ok := uln.(*net.UnixListener); ok {
			ul.SetUnlinkOnClose(false)
		}
		_ = uln.Close()

		staleJSON := `{"pid":99999992,"token":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","transport":"unix","addr":` + mustJSONQuote(t, sockPath) + `,"dataDir":` + mustJSONQuote(t, dataDir) + `,"version":"0.0.1"}`
		if err := os.WriteFile(filepath.Join(dataDir, "control.json"), []byte(staleJSON), 0o600); err != nil {
			t.Fatalf("write stale control.json: %v", err)
		}
		if _, ok := Discover(context.Background(), dataDir); ok {
			t.Fatal("Discover must return false for dead unix socket")
		}
	}

	srv, err := Start(Config{
		DataDir:  dataDir,
		Version:  "0.4.0",
		Registry: ops.NewEmptyRegistry(),
	})
	if err != nil {
		t.Fatalf("Start after stale socket: %v", err)
	}
	defer srv.Close()

	if _, ok := Discover(context.Background(), dataDir); !ok {
		t.Fatal("Discover failed after recovering from stale socket")
	}

	// Overwrite control.json with a different token; srv.Close() must NOT remove someone else's descriptor.
	otherJSON := `{"pid":12345,"token":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","transport":"tcp","addr":"127.0.0.1:9","dataDir":` + mustJSONQuote(t, dataDir) + `,"version":"0.5.0"}`
	if err := os.WriteFile(srv.DescriptorPath(), []byte(otherJSON), 0o600); err != nil {
		t.Fatalf("overwrite control.json: %v", err)
	}
	if err := srv.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(srv.DescriptorPath()); err != nil {
		t.Fatalf("Close deleted descriptor owned by another token: %v", err)
	}
}
