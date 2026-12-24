package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gotero/internal/ops"
	"gotero/internal/store"
)

func listToolNames(t *testing.T, h http.Handler) map[string]toolSpec {
	t.Helper()
	reply := decodeReply(t, post(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil))
	if reply.Error != nil {
		t.Fatalf("tools/list rpc error: %+v", reply.Error)
	}
	var listed struct {
		Tools []toolSpec `json:"tools"`
	}
	if err := json.Unmarshal(reply.Result, &listed); err != nil {
		t.Fatalf("decode tools/list: %v, raw = %s", err, reply.Result)
	}
	byName := make(map[string]toolSpec, len(listed.Tools))
	for _, spec := range listed.Tools {
		byName[spec.Name] = spec
	}
	return byName
}

func TestOpsHandlerReadOnlyAndNilPolicy(t *testing.T) {
	reg := ops.NewRegistry()
	var wantRead int
	for _, s := range reg.Specs() {
		if s.Access == ops.AccessRead {
			wantRead++
		}
	}
	if wantRead == 0 {
		t.Fatal("expected at least one read action in default registry")
	}

	var execCalls atomic.Int32
	exec := func(ctx context.Context, action string, args json.RawMessage) (any, error) {
		execCalls.Add(1)
		return map[string]any{"action": action}, nil
	}

	for _, tc := range []struct {
		name   string
		policy AccessPolicy
	}{
		{name: "ReadOnlyPolicy", policy: ReadOnlyPolicy()},
		{name: "NilPolicyDefaultsToReadOnly", policy: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			execCalls.Store(0)
			h := NewOpsHandler(reg, exec, tc.policy)

			initReply := decodeReply(t, post(t, h,
				`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`, nil))
			var initRes struct {
				ProtocolVersion string `json:"protocolVersion"`
				Capabilities    struct {
					Tools *json.RawMessage `json:"tools"`
				} `json:"capabilities"`
				ServerInfo struct {
					Name    string `json:"name"`
					Version string `json:"version"`
				} `json:"serverInfo"`
			}
			if err := json.Unmarshal(initReply.Result, &initRes); err != nil {
				t.Fatalf("decode initialize: %v", err)
			}
			if initRes.ProtocolVersion != "2025-06-18" || initRes.Capabilities.Tools == nil || initRes.ServerInfo.Name != "gotero" || initRes.ServerInfo.Version != "0.1.0" {
				t.Fatalf("unexpected initialize result: %s", initReply.Result)
			}

			notifRec := post(t, h, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, nil)
			if notifRec.Code != http.StatusAccepted || notifRec.Body.Len() != 0 {
				t.Fatalf("notification status = %d, body = %q", notifRec.Code, notifRec.Body.String())
			}

			foreignRec := post(t, h, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, map[string]string{"Origin": "https://attacker.example"})
			if foreignRec.Code != http.StatusForbidden {
				t.Fatalf("foreign origin status = %d", foreignRec.Code)
			}
			getReq := httptest.NewRequest(http.MethodGet, "/mcp", nil)
			getReq.Host = "127.0.0.1:23119"
			getRec := httptest.NewRecorder()
			h.ServeHTTP(getRec, getReq)
			if getRec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("GET status = %d", getRec.Code)
			}

			tools := listToolNames(t, h)
			if len(tools) != wantRead {
				t.Fatalf("tools/list count = %d, want %d", len(tools), wantRead)
			}
			for _, spec := range reg.Specs() {
				got, listed := tools[spec.MCPName]
				if spec.Access == ops.AccessRead {
					if !listed {
						t.Fatalf("read action %q (%s) missing from tools/list", spec.MCPName, spec.Name)
					}
					if got.Description != spec.Description || got.InputSchema["type"] != "object" {
						t.Fatalf("tool spec mismatch for %q: %+v", spec.MCPName, got)
					}
				} else if listed {
					t.Fatalf("non-read action %q (access=%s) leaked in tools/list", spec.MCPName, spec.Access)
				}
			}

			readTool, rpcRep := callTool(t, h, "search_items", map[string]any{"query": "test"})
			if rpcRep.Error != nil || readTool.IsError {
				t.Fatalf("read tool failed: rpc=%+v, tool=%+v", rpcRep.Error, readTool)
			}
			if execCalls.Load() != 1 {
				t.Fatalf("execCalls = %d, want 1", execCalls.Load())
			}

			writeTool, rpcRep := callTool(t, h, "create_item", map[string]any{"itemType": "journalArticle", "title": "Denied"})
			if rpcRep.Error != nil {
				t.Fatalf("write rejection returned protocol error: %+v", rpcRep.Error)
			}
			if !writeTool.IsError || len(writeTool.Content) == 0 || !strings.Contains(strings.ToLower(writeTool.Content[0].Text), "write") {
				t.Fatalf("expected isError=true with write permission explanation, got: %+v", writeTool)
			}

			eraseTool, rpcRep := callTool(t, h, "item.erase", map[string]any{"keys": []string{"K1"}, "confirm": true})
			if rpcRep.Error != nil {
				t.Fatalf("destructive rejection returned protocol error: %+v", rpcRep.Error)
			}
			if !eraseTool.IsError || len(eraseTool.Content) == 0 || !strings.Contains(strings.ToLower(eraseTool.Content[0].Text), "write") {
				t.Fatalf("expected isError=true with write permission explanation, got: %+v", eraseTool)
			}
			if execCalls.Load() != 1 {
				t.Fatalf("rejected write/destructive tools must not invoke executor, execCalls = %d", execCalls.Load())
			}
		})
	}
}

func TestOpsHandlerDynamicPolicySwitch(t *testing.T) {
	reg := ops.NewRegistry()
	allCount := len(reg.Specs())
	var readCount int
	for _, s := range reg.Specs() {
		if s.Access == ops.AccessRead {
			readCount++
		}
	}
	if allCount <= readCount {
		t.Fatalf("expected write/destructive actions in registry: all=%d, read=%d", allCount, readCount)
	}

	var writeEnabled atomic.Bool
	dynamicPolicy := func(access ops.Access) bool {
		if writeEnabled.Load() {
			return ReadWritePolicy()(access)
		}
		return ReadOnlyPolicy()(access)
	}

	var lastAction string
	exec := func(ctx context.Context, action string, args json.RawMessage) (any, error) {
		lastAction = action
		return map[string]any{"ok": true, "action": action}, nil
	}
	h := NewOpsHandler(reg, exec, dynamicPolicy)

	if got := len(listToolNames(t, h)); got != readCount {
		t.Fatalf("initial tools count = %d, want %d", got, readCount)
	}
	denied, _ := callTool(t, h, "create_item", map[string]any{"itemType": "book", "title": "Before Switch"})
	if !denied.IsError {
		t.Fatalf("expected create_item denied when writeEnabled=false: %+v", denied)
	}

	writeEnabled.Store(true)
	tools := listToolNames(t, h)
	if len(tools) != allCount {
		t.Fatalf("tools count after enabling write = %d, want %d", len(tools), allCount)
	}
	if _, ok := tools["create_item"]; !ok {
		t.Fatal("create_item missing after enabling write")
	}
	if _, ok := tools["erase_items"]; !ok {
		t.Fatal("erase_items missing after enabling write")
	}

	allowed, rpcRep := callTool(t, h, "create_item", map[string]any{"itemType": "book", "title": "After Switch"})
	if rpcRep.Error != nil || allowed.IsError {
		t.Fatalf("create_item should succeed when writeEnabled=true: rpc=%+v, tool=%+v", rpcRep.Error, allowed)
	}
	if lastAction != "item.create" {
		t.Fatalf("executor received action %q, want canonical %q", lastAction, "item.create")
	}

	writeEnabled.Store(false)
	if got := len(listToolNames(t, h)); got != readCount {
		t.Fatalf("tools count after disabling write = %d, want %d", got, readCount)
	}
	deniedAgain, _ := callTool(t, h, "erase_items", map[string]any{"keys": []string{"K1"}, "confirm": true})
	if !deniedAgain.IsError {
		t.Fatalf("expected erase_items denied after disabling write: %+v", deniedAgain)
	}
}

func TestOpsHandlerLocalOpsExecutorRealStoreLifecycle(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.Open(filepath.Join(tmpDir, "gotero.sqlite"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var changes []ops.ChangeSet
	reg := ops.NewRegistry()
	exec := LocalOpsExecutor(reg, func() *ops.Env {
		return &ops.Env{
			Store:   st,
			DataDir: tmpDir,
			OnChange: func(cs ops.ChangeSet) {
				changes = append(changes, cs)
			},
		}
	})
	h := NewOpsHandler(reg, exec, ReadWritePolicy())

	createdTool, rpcRep := callTool(t, h, "create_item", map[string]any{
		"itemType": "journalArticle",
		"title":    "Time, Clocks, and the Ordering of Events",
		"creators": []string{"Lamport, Leslie"},
		"tags":     []string{"distributed-systems"},
	})
	if rpcRep.Error != nil || createdTool.IsError {
		t.Fatalf("create_item failed: rpc=%+v, tool=%+v", rpcRep.Error, createdTool)
	}
	var created ItemDetail
	if err := json.Unmarshal([]byte(createdTool.Content[0].Text), &created); err != nil {
		t.Fatalf("decode created item: %v, text=%s", err, createdTool.Content[0].Text)
	}
	if created.Key == "" || created.Title != "Time, Clocks, and the Ordering of Events" {
		t.Fatalf("unexpected created item: %+v", created)
	}
	if len(changes) != 1 || !changes[0].LibraryDirty {
		t.Fatalf("expected OnChange callback from LocalOpsExecutor, got %+v", changes)
	}

	for _, toolName := range []string{"get_item", "item.get"} {
		gotTool, rpcRep := callTool(t, h, toolName, map[string]any{"key": created.Key})
		if rpcRep.Error != nil || gotTool.IsError {
			t.Fatalf("%s failed: rpc=%+v, tool=%+v", toolName, rpcRep.Error, gotTool)
		}
		var detail ItemDetail
		if err := json.Unmarshal([]byte(gotTool.Content[0].Text), &detail); err != nil {
			t.Fatalf("decode %s detail: %v", toolName, err)
		}
		if detail.Key != created.Key || detail.Title != created.Title {
			t.Fatalf("%s returned %+v, want key=%s title=%q", toolName, detail, created.Key, created.Title)
		}
		if len(detail.Tags) != 1 || detail.Tags[0] != "distributed-systems" {
			t.Fatalf("%s tags = %+v", toolName, detail.Tags)
		}
	}

	noConfirm, rpcRep := callTool(t, h, "erase_items", map[string]any{"keys": []string{created.Key}})
	if rpcRep.Error != nil {
		t.Fatalf("erase_items without confirm returned rpc error: %+v", rpcRep.Error)
	}
	if !noConfirm.IsError || len(noConfirm.Content) == 0 || !strings.Contains(strings.ToLower(noConfirm.Content[0].Text), "confirm") {
		t.Fatalf("expected confirmation required error, got: %+v", noConfirm)
	}
	stillThere, _ := callTool(t, h, "get_item", map[string]any{"key": created.Key})
	if stillThere.IsError {
		t.Fatalf("item should still exist after unconfirmed erase: %+v", stillThere)
	}

	erased, rpcRep := callTool(t, h, "erase_items", map[string]any{
		"keys":    []string{created.Key},
		"confirm": true,
	})
	if rpcRep.Error != nil || erased.IsError {
		t.Fatalf("erase_items with confirm=true failed: rpc=%+v, tool=%+v", rpcRep.Error, erased)
	}
	gone, _ := callTool(t, h, "get_item", map[string]any{"key": created.Key})
	if !gone.IsError {
		t.Fatalf("expected get_item to return isError=true after erase, got: %+v", gone)
	}

	unknown, rpcRep := callTool(t, h, "totally_unknown_tool", nil)
	if rpcRep.Error != nil || !unknown.IsError {
		t.Fatalf("expected unknown tool isError=true, got rpc=%+v tool=%+v", rpcRep.Error, unknown)
	}
}

func TestServeStdioFullProtocolLargePayloadsAndEOF(t *testing.T) {
	reg := ops.NewEmptyRegistry()
	largeText := strings.Repeat("Gotero-Fulltext-Line-", 15000)

	reg.Register(ops.Action{
		Name:        "doc.echo_large",
		MCPName:     "echo_large",
		Description: "Echoes a large body to verify stdio framing above 64KB.",
		Access:      ops.AccessRead,
		InputSchema: ops.ObjectSchema(map[string]any{
			"blob": ops.StringProp("Large input string."),
		}, "blob"),
		Run: func(ctx context.Context, env *ops.Env, raw json.RawMessage) (ops.Result, error) {
			var in struct {
				Blob string `json:"blob"`
			}
			if err := ops.DecodeArgs(raw, &in); err != nil {
				return ops.Result{}, err
			}
			return ops.Result{
				Data: map[string]any{
					"inLen":    len(in.Blob),
					"fulltext": largeText,
				},
			}, nil
		},
	})
	reg.Register(ops.Action{
		Name:        "doc.write",
		MCPName:     "write_doc",
		Description: "Write action filtered by policy.",
		Access:      ops.AccessWrite,
		InputSchema: ops.ObjectSchema(map[string]any{}),
		Run: func(ctx context.Context, env *ops.Env, raw json.RawMessage) (ops.Result, error) {
			return ops.Result{Data: map[string]any{"written": true}}, nil
		},
	})

	exec := LocalOpsExecutor(reg, func() *ops.Env { return &ops.Env{} })

	largeInputArg := strings.Repeat("X", 200*1024)
	callLargeReq, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "echo_large",
			"arguments": map[string]any{"blob": largeInputArg},
		},
	})
	if err != nil {
		t.Fatalf("marshal large call: %v", err)
	}

	inputLines := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		"",
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		string(callLargeReq),
		`{invalid json line`,
		`[{"jsonrpc":"2.0","method":"notifications/cancelled"},{"jsonrpc":"2.0","id":4,"method":"ping"}]`,
	}
	inBuf := strings.NewReader(strings.Join(inputLines, "\n") + "\n")
	var outBuf bytes.Buffer

	if err := ServeStdio(context.Background(), inBuf, &outBuf, reg, exec, ReadOnlyPolicy()); err != nil {
		t.Fatalf("ServeStdio returned error on clean EOF: %v", err)
	}

	rawOut := outBuf.String()
	if !strings.HasSuffix(rawOut, "\n") {
		t.Fatalf("expected newline-delimited output ending with \\n")
	}
	lines := strings.Split(strings.TrimSuffix(rawOut, "\n"), "\n")

	if len(lines) != 5 {
		t.Fatalf("got %d output lines, want 5:\n%s", len(lines), rawOut[:min(len(rawOut), 500)])
	}

	var initRep rpcReply
	if err := json.Unmarshal([]byte(lines[0]), &initRep); err != nil || string(initRep.ID) != "1" || initRep.Error != nil {
		t.Fatalf("line 0 initialize = %s, err = %v", lines[0], err)
	}
	if !strings.Contains(string(initRep.Result), `"gotero"`) {
		t.Fatalf("initialize missing serverInfo gotero: %s", initRep.Result)
	}

	var listRep rpcReply
	if err := json.Unmarshal([]byte(lines[1]), &listRep); err != nil || string(listRep.ID) != "2" || listRep.Error != nil {
		t.Fatalf("line 1 tools/list = %s, err = %v", lines[1], err)
	}
	var listed struct {
		Tools []toolSpec `json:"tools"`
	}
	if err := json.Unmarshal(listRep.Result, &listed); err != nil {
		t.Fatalf("decode stdio tools/list: %v", err)
	}
	if len(listed.Tools) != 1 || listed.Tools[0].Name != "echo_large" {
		t.Fatalf("stdio tools/list = %+v", listed.Tools)
	}

	var callRep rpcReply
	if err := json.Unmarshal([]byte(lines[2]), &callRep); err != nil || string(callRep.ID) != "3" || callRep.Error != nil {
		t.Fatalf("line 2 large tools/call decode err = %v", err)
	}
	var toolRes toolReply
	if err := json.Unmarshal(callRep.Result, &toolRes); err != nil || toolRes.IsError || len(toolRes.Content) != 1 {
		t.Fatalf("decode large toolReply: err=%v, res=%+v", err, toolRes)
	}
	var payload struct {
		InLen    int    `json:"inLen"`
		Fulltext string `json:"fulltext"`
	}
	if err := json.Unmarshal([]byte(toolRes.Content[0].Text), &payload); err != nil {
		t.Fatalf("decode large payload: %v", err)
	}
	if payload.InLen != len(largeInputArg) || payload.Fulltext != largeText {
		t.Fatalf("large payload mismatch: inLen=%d (want %d), fulltextLen=%d (want %d)",
			payload.InLen, len(largeInputArg), len(payload.Fulltext), len(largeText))
	}

	var parseRep rpcReply
	if err := json.Unmarshal([]byte(lines[3]), &parseRep); err != nil {
		t.Fatalf("line 3 parse error decode: %v, raw=%s", err, lines[3])
	}
	if parseRep.Error == nil || parseRep.Error.Code != -32700 {
		t.Fatalf("expected -32700 parse error, got %+v", parseRep)
	}

	var batchRep []rpcReply
	if err := json.Unmarshal([]byte(lines[4]), &batchRep); err != nil || len(batchRep) != 1 || string(batchRep[0].ID) != "4" {
		t.Fatalf("line 4 batch = %s, err = %v", lines[4], err)
	}
}

func TestServeStdioExitsCleanlyOnContextCancel(t *testing.T) {
	reg := ops.NewEmptyRegistry()
	exec := LocalOpsExecutor(reg, func() *ops.Env { return &ops.Env{} })

	pr, pw := io.Pipe()
	defer pw.Close()

	outR, outW := io.Pipe()
	defer outR.Close()
	defer outW.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		errCh <- ServeStdio(ctx, pr, outW, reg, exec, ReadOnlyPolicy())
	}()

	writeDone := make(chan error, 1)
	go func() {
		_, werr := pw.Write([]byte("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}\n"))
		writeDone <- werr
	}()
	select {
	case werr := <-writeDone:
		if werr != nil {
			t.Fatalf("write ping: %v", werr)
		}
	case serr := <-errCh:
		t.Fatalf("ServeStdio exited prematurely: %v", serr)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out writing ping to ServeStdio")
	}

	buf := make([]byte, 4096)
	n, err := outR.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), `"id":1`) {
		t.Fatalf("read ping response: n=%d, err=%v, out=%q", n, err, string(buf[:n]))
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("ServeStdio returned %v on ctx.Done(), want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ServeStdio hung after context cancellation")
	}
}

func TestServeStdioMultiMegabyteLineAndUnterminatedFinalLine(t *testing.T) {
	reg := ops.NewEmptyRegistry()
	reg.Register(ops.Action{
		Name:        "doc.echo_mb",
		MCPName:     "echo_mb",
		Description: "Echoes multi-megabyte payload.",
		Access:      ops.AccessRead,
		InputSchema: ops.ObjectSchema(map[string]any{
			"blob": ops.StringProp("Multi-megabyte blob."),
		}, "blob"),
		Run: func(ctx context.Context, env *ops.Env, raw json.RawMessage) (ops.Result, error) {
			var in struct {
				Blob string `json:"blob"`
			}
			if err := ops.DecodeArgs(raw, &in); err != nil {
				return ops.Result{}, err
			}
			return ops.Result{Data: map[string]any{"size": len(in.Blob), "echo": in.Blob}}, nil
		},
	})
	exec := LocalOpsExecutor(reg, func() *ops.Env { return &ops.Env{} })

	blob := strings.Repeat("M", 2<<20)
	reqBytes, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      "mb-1",
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "echo_mb",
			"arguments": map[string]any{"blob": blob},
		},
	})
	if err != nil {
		t.Fatalf("marshal 2MB request: %v", err)
	}

	stream := string(reqBytes) + "\n" + `{"jsonrpc":"2.0","id":"final","method":"ping"}`
	var out bytes.Buffer
	if err := ServeStdio(context.Background(), strings.NewReader(stream), &out, reg, exec, ReadOnlyPolicy()); err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	var rep1 rpcReply
	if err := json.Unmarshal([]byte(lines[0]), &rep1); err != nil || string(rep1.ID) != `"mb-1"` || rep1.Error != nil {
		t.Fatalf("2MB response failed: err=%v, id=%s, rpcErr=%+v", err, rep1.ID, rep1.Error)
	}
	var tr1 toolReply
	if err := json.Unmarshal(rep1.Result, &tr1); err != nil || tr1.IsError {
		t.Fatalf("2MB toolReply failed: err=%v, isError=%v", err, tr1.IsError)
	}
	var body struct {
		Size int    `json:"size"`
		Echo string `json:"echo"`
	}
	if err := json.Unmarshal([]byte(tr1.Content[0].Text), &body); err != nil || body.Size != len(blob) || body.Echo != blob {
		t.Fatalf("2MB body mismatch: err=%v, size=%d", err, body.Size)
	}

	var rep2 rpcReply
	if err := json.Unmarshal([]byte(lines[1]), &rep2); err != nil || string(rep2.ID) != `"final"` || rep2.Error != nil {
		t.Fatalf("final unterminated line failed: err=%v, raw=%s", err, lines[1])
	}
}

func TestLocalOpsExecutorErrorPassthroughAndRawMessageEncoding(t *testing.T) {
	reg := ops.NewRegistry()
	exec := LocalOpsExecutor(reg, func() *ops.Env { return nil })
	if _, err := exec(context.Background(), "item.get", json.RawMessage(`{"key":"K1"}`)); !errors.Is(err, ops.ErrInvalidInput) {
		t.Fatalf("expected errors.Is(err, ops.ErrInvalidInput) for nil env, got %v", err)
	}

	ipcExec := func(ctx context.Context, action string, args json.RawMessage) (any, error) {
		return json.RawMessage(`{"source":"ipc","count":3}`), nil
	}
	h := NewOpsHandler(reg, ipcExec, ReadOnlyPolicy())
	tool, rpcRep := callTool(t, h, "get_library_stats", nil)
	if rpcRep.Error != nil || tool.IsError {
		t.Fatalf("ipcExec call failed: rpc=%+v, tool=%+v", rpcRep.Error, tool)
	}
	if tool.Content[0].Text != `{"source":"ipc","count":3}` {
		t.Fatalf("json.RawMessage payload = %q, want exact JSON object", tool.Content[0].Text)
	}
}

func TestOpsHandlerReadOnlyBlocksMarkdownExportAndCitekeyMutation(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.Open(filepath.Join(tmpDir, "gotero.sqlite"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	reg := ops.NewRegistry()
	exec := LocalOpsExecutor(reg, func() *ops.Env {
		return &ops.Env{Store: st, DataDir: tmpDir}
	})
	rw := NewOpsHandler(reg, exec, ReadWritePolicy())

	createdTool, rpcRep := callTool(t, rw, "create_item", map[string]any{
		"itemType": "book",
		"title":    "Read Only Boundary Test",
		"creators": []string{"Knuth, Donald"},
	})
	if rpcRep.Error != nil || createdTool.IsError {
		t.Fatalf("create_item failed: rpc=%+v, tool=%+v", rpcRep.Error, createdTool)
	}
	var created struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal([]byte(createdTool.Content[0].Text), &created); err != nil || created.Key == "" {
		t.Fatalf("decode created item: err=%v, text=%s", err, createdTool.Content[0].Text)
	}

	srcPDF := filepath.Join(tmpDir, "sample.pdf")
	if err := os.WriteFile(srcPDF, []byte("%PDF-1.7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	attTool, rpcRep := callTool(t, rw, "add_attachment", map[string]any{
		"parentKey": created.Key,
		"path":      srcPDF,
	})
	if rpcRep.Error != nil || attTool.IsError {
		t.Fatalf("add_attachment failed: rpc=%+v, tool=%+v", rpcRep.Error, attTool)
	}
	var att struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal([]byte(attTool.Content[0].Text), &att); err != nil || att.Key == "" {
		t.Fatalf("decode attachment: err=%v, text=%s", err, attTool.Content[0].Text)
	}

	annTool, rpcRep := callTool(t, rw, "create_annotation", map[string]any{
		"attachmentKey": att.Key,
		"type":          "highlight",
		"text":          "important quote",
		"pageLabel":     "1",
	})
	if rpcRep.Error != nil || annTool.IsError {
		t.Fatalf("create_annotation failed: rpc=%+v, tool=%+v", rpcRep.Error, annTool)
	}

	ro := NewOpsHandler(reg, exec, ReadOnlyPolicy())
	roTools := listToolNames(t, ro)
	if _, leaked := roTools["export_markdown"]; leaked {
		t.Fatal("export_markdown must not be exposed under ReadOnlyPolicy")
	}

	outDir := filepath.Join(tmpDir, "ro-export")
	expTool, rpcRep := callTool(t, ro, "export_markdown", map[string]any{
		"key": created.Key,
		"dir": outDir,
	})
	if rpcRep.Error != nil || !expTool.IsError || !strings.Contains(expTool.Content[0].Text, "write permission is disabled") {
		t.Fatalf("expected export_markdown rejected in read-only mode, got rpc=%+v, tool=%+v", rpcRep.Error, expTool)
	}
	if _, err := os.Stat(outDir); !os.IsNotExist(err) {
		t.Fatalf("export_markdown created %s in read-only mode (stat err=%v)", outDir, err)
	}

	ckAssignTool, rpcRep := callTool(t, ro, "get_citation_key", map[string]any{
		"key":             created.Key,
		"assignIfMissing": true,
	})
	if rpcRep.Error != nil || !ckAssignTool.IsError {
		t.Fatalf("expected get_citation_key assignIfMissing=true rejected in read-only mode, got rpc=%+v, tool=%+v", rpcRep.Error, ckAssignTool)
	}

	ckReadTool, rpcRep := callTool(t, ro, "get_citation_key", map[string]any{
		"key": created.Key,
	})
	if rpcRep.Error != nil || ckReadTool.IsError {
		t.Fatalf("get_citation_key read failed: rpc=%+v, tool=%+v", rpcRep.Error, ckReadTool)
	}
	var ck struct {
		CitationKey string `json:"citationKey"`
	}
	if err := json.Unmarshal([]byte(ckReadTool.Content[0].Text), &ck); err != nil {
		t.Fatalf("decode citationKey: %v", err)
	}
	if ck.CitationKey != "" {
		t.Fatalf("get_citation_key mutated citationKey in read-only mode: %q", ck.CitationKey)
	}
}
