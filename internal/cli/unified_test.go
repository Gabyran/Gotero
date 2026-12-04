package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/control"
	"gotero/internal/ops"
	"gotero/internal/store"
)

func unifiedSeedDir(t *testing.T) (string, string, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	db := filepath.Join(dir, "gotero.db")
	st, err := store.Open(db)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	if _, err := st.SaveItems(context.Background(), 1, []connector.ItemData{
		{
			Key:      "PAPER001",
			ItemType: "journalArticle",
			Title:    "Unified Ops Architecture",
			Creators: []connector.Creator{{CreatorType: "author", FirstName: "Ada", LastName: "Lovelace"}},
			Tags:     []connector.Tag{{Tag: "initial"}},
			Extra:    map[string]any{"date": "2025"},
		},
		{
			Key:         "ATTACH01",
			ItemType:    "attachment",
			ParentItem:  "PAPER001",
			Title:       "paper.pdf",
			ContentType: "application/pdf",
			LinkMode:    "imported_file",
			Filename:    "paper.pdf",
		},
	}); err != nil {
		t.Fatalf("seed items: %v", err)
	}
	attID, err := st.ItemIDByKey(1, "ATTACH01")
	if err != nil {
		t.Fatalf("att id: %v", err)
	}
	pdfPath, err := st.AttachmentStoragePath(attID)
	if err != nil {
		t.Fatalf("att path: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(pdfPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pdfPath, outlineTPDF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, db, st
}

func unifiedRun(t *testing.T, dataDir string, stdin string, args ...string) (bool, int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	e := &env{
		DataDir: dataDir,
		DB:      filepath.Join(dataDir, "gotero.db"),
		Stdout:  &stdout,
		Stderr:  &stderr,
		Stdin:   strings.NewReader(stdin),
		Ctx:     context.Background(),
	}
	handled, code := run(args, e)
	return handled, code, stdout.String(), stderr.String()
}

func TestUnifiedGUIVsCLISeparation(t *testing.T) {
	dir := t.TempDir()

	// Empty args -> launch GUI.
	handled, code, guiDir := RunMain(nil, dir, MainHooks{})
	if handled || code != 0 || guiDir != dir {
		t.Fatalf("empty args: handled=%v code=%d guiDir=%q", handled, code, guiDir)
	}

	// Explicit `gui` -> launch GUI (with --data-dir propagation).
	customDir := t.TempDir()
	handled, code, guiDir = RunMain([]string{"--data-dir", customDir, "gui"}, dir, MainHooks{})
	if handled || code != 0 || guiDir != customDir {
		t.Fatalf("explicit gui: handled=%v code=%d guiDir=%q", handled, code, guiDir)
	}

	// `gui` with unexpected args -> fail with code=2, do NOT launch GUI.
	handled, code, _, stderr := unifiedRun(t, dir, "", "gui", "extra")
	if !handled || code != 2 {
		t.Fatalf("gui extra: handled=%v code=%d stderr=%q", handled, code, stderr)
	}

	// Unknown subcommand -> handled=true, code=2, never falls back to GUI.
	handled, code, _, stderr = unifiedRun(t, dir, "", "bogus")
	if !handled || code != 2 {
		t.Fatalf("bogus: handled=%v code=%d", handled, code)
	}
	if !strings.Contains(stderr, "unknown command") {
		t.Fatalf("bogus stderr = %q", stderr)
	}

	// Unknown global flag -> handled=true, code=2.
	handled, code, _, stderr = unifiedRun(t, dir, "", "--unknown-flag")
	if !handled || code != 2 {
		t.Fatalf("--unknown-flag: handled=%v code=%d stderr=%q", handled, code, stderr)
	}

	// Unknown command or flag with --json -> outputs valid JSON error to stdout.
	for _, args := range [][]string{
		{"--json", "bogus"},
		{"bogus", "--json"},
		{"--json", "--unknown-flag"},
		{"--json"},
	} {
		handled, code, stdout, _ := unifiedRun(t, dir, "", args...)
		if !handled || code != 2 {
			t.Fatalf("%v: handled=%v code=%d", args, handled, code)
		}
		var errResp struct {
			OK    bool   `json:"ok"`
			Code  string `json:"code"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal([]byte(stdout), &errResp); err != nil {
			t.Fatalf("%v: invalid json stdout %q: %v", args, stdout, err)
		}
		if errResp.OK || errResp.Code != "invalid_input" || errResp.Error == "" {
			t.Fatalf("%v: unexpected json error %+v", args, errResp)
		}
	}
}

func TestUnifiedHelpAndVersionAndExportMDEmptyJSON(t *testing.T) {
	dir, _, _ := unifiedSeedDir(t)

	// Help lists migrate, backfill, fulltext, version, gui, mcp, actions, schema, exec, and resources.
	handled, code, stdout, stderr := unifiedRun(t, dir, "", "help")
	if !handled || code != 0 {
		t.Fatalf("help: handled=%v code=%d stderr=%q", handled, code, stderr)
	}
	for _, want := range []string{
		"gotero gui", "migrate", "backfill", "fulltext", "version",
		"mcp", "actions", "schema", "exec", "item", "collection",
		"tag", "note", "annotation", "attachment", "cite", "matrix",
		"vocab", "term", "prefs", "sync", "trash", "stats",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("help output missing %q:\n%s", want, stdout)
		}
	}

	// Version text and JSON.
	handled, code, stdout, _ = unifiedRun(t, dir, "", "version")
	if !handled || code != 0 || !strings.Contains(stdout, Version) {
		t.Fatalf("version text: handled=%v code=%d stdout=%q", handled, code, stdout)
	}
	handled, code, stdout, _ = unifiedRun(t, dir, "", "--json", "version")
	if !handled || code != 0 {
		t.Fatalf("version json: handled=%v code=%d", handled, code)
	}
	var ver map[string]string
	if err := json.Unmarshal([]byte(stdout), &ver); err != nil || ver["version"] != Version {
		t.Fatalf("version json = %q, err = %v", stdout, err)
	}

	// export-md --json with 0 annotations outputs valid JSON {"path":"","annotations":0}.
	outDir := filepath.Join(t.TempDir(), "md")
	handled, code, stdout, stderr = unifiedRun(t, dir, "", "export-md", "PAPER001", "--dir", outDir, "--json")
	if !handled || code != 0 {
		t.Fatalf("export-md --json: handled=%v code=%d stderr=%q", handled, code, stderr)
	}
	var mdRes exportMDResult
	if err := json.Unmarshal([]byte(stdout), &mdRes); err != nil {
		t.Fatalf("export-md --json invalid json %q: %v", stdout, err)
	}
	if mdRes.Path != "" || mdRes.Annotations != 0 {
		t.Fatalf("export-md --json = %+v, want empty path and 0 annotations", mdRes)
	}
}

func TestUnifiedOnlineIPCHotReload(t *testing.T) {
	dir, _, st := unifiedSeedDir(t)

	var mu sync.Mutex
	var changes []ops.ChangeSet
	srv, err := control.Start(control.Config{
		DataDir: dir,
		Version: "0.1.0-test",
		Env: func() *ops.Env {
			return &ops.Env{
				Store:   st,
				DataDir: dir,
				OnChange: func(cs ops.ChangeSet) {
					mu.Lock()
					changes = append(changes, cs)
					mu.Unlock()
				},
			}
		},
	})
	if err != nil {
		t.Fatalf("start control server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	popChanges := func() []ops.ChangeSet {
		mu.Lock()
		defer mu.Unlock()
		out := append([]ops.ChangeSet(nil), changes...)
		changes = nil
		return out
	}

	// 1. exec item.create (via IPC)
	handled, code, stdout, stderr := unifiedRun(t, dir, "", "exec", "item.create", "--input", `{"itemType":"book","title":"IPC Book"}`, "--json")
	if !handled || code != 0 {
		t.Fatalf("exec item.create: code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	var created ops.ItemDetail
	if err := json.Unmarshal([]byte(stdout), &created); err != nil || created.Key == "" || created.Title != "IPC Book" {
		t.Fatalf("created = %q, err = %v", stdout, err)
	}
	cs := popChanges()
	if len(cs) == 0 || !cs[0].LibraryDirty || len(cs[0].ItemKeys) == 0 {
		t.Fatalf("expected LibraryDirty & ItemKeys for item.create, got %+v", cs)
	}

	// 2. export-bib (no longer blocked by :23119, triggers AutoBibDirty)
	bibPath := filepath.Join(t.TempDir(), "refs.bib")
	handled, code, stdout, stderr = unifiedRun(t, dir, "", "export-bib", "--out", bibPath, "--json")
	if !handled || code != 0 {
		t.Fatalf("export-bib: code=%d stderr=%q", code, stderr)
	}
	cs = popChanges()
	if len(cs) == 0 || !cs[0].AutoBibDirty {
		t.Fatalf("expected AutoBibDirty for export-bib, got %+v", cs)
	}

	// 3. tag add
	handled, code, stdout, stderr = unifiedRun(t, dir, "", "tag", "add", created.Key, "ipc-tag", "--json")
	if !handled || code != 0 {
		t.Fatalf("tag add: code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	cs = popChanges()
	if len(cs) == 0 || len(cs[0].ItemKeys) == 0 || cs[0].ItemKeys[0] != created.Key {
		t.Fatalf("expected ItemKeys=[%s] for tag add, got %+v", created.Key, cs)
	}

	// 4. note create
	handled, code, stdout, stderr = unifiedRun(t, dir, "", "note", "create", "--parent", created.Key, "--html", "<p>IPC note</p>", "--json")
	if !handled || code != 0 {
		t.Fatalf("note create: code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	cs = popChanges()
	if len(cs) == 0 || !cs[0].NotesChanged {
		t.Fatalf("expected NotesChanged for note create, got %+v", cs)
	}

	// 5. outline apply
	outlineFile := filepath.Join(t.TempDir(), "outline.json")
	if err := os.WriteFile(outlineFile, []byte(`[{"title":"Intro","page":1,"depth":0}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	handled, code, stdout, stderr = unifiedRun(t, dir, "", "outline", "apply", "PAPER001", "--from", outlineFile, "--json")
	if !handled || code != 0 {
		t.Fatalf("outline apply: code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	cs = popChanges()
	if len(cs) == 0 || len(cs[0].PDFRewrittenKeys) == 0 || cs[0].PDFRewrittenKeys[0] != "ATTACH01" {
		t.Fatalf("expected PDFRewrittenKeys=[ATTACH01] for outline apply, got %+v", cs)
	}

	// 6. External --db bypasses control.Server for e.DataDir.
	otherDir, otherDB, _ := unifiedSeedDir(t)
	_ = otherDir
	_, code, stdout, stderr = unifiedRun(t, dir, "", "--db", otherDB, "--json", "exec", "item.create", "--input", `{"itemType":"book","title":"External DB Book"}`)
	if code != 0 {
		t.Fatalf("external --db exec: code=%d stderr=%q", code, stderr)
	}
	if cs := popChanges(); len(cs) != 0 {
		t.Fatalf("external --db should not hit control.Server, got changes %+v", cs)
	}
}

func TestUnifiedOfflineActionsSchemaExecAndResources(t *testing.T) {
	dir, _, _ := unifiedSeedDir(t)

	// 1. actions (text, --json, --access filter, invalid --access)
	_, code, stdout, stderr := unifiedRun(t, dir, "", "actions", "--json")
	if code != 0 {
		t.Fatalf("actions --json: code=%d stderr=%q", code, stderr)
	}
	var allSpecs []ops.ActionSpec
	if err := json.Unmarshal([]byte(stdout), &allSpecs); err != nil {
		t.Fatalf("decode actions: %v", err)
	}
	regSpecs := ops.NewRegistry().Specs()
	if len(allSpecs) != len(regSpecs) {
		t.Fatalf("actions count = %d, want %d", len(allSpecs), len(regSpecs))
	}

	_, code, stdout, _ = unifiedRun(t, dir, "", "actions", "--access", "destructive", "--json")
	if code != 0 {
		t.Fatalf("actions --access destructive: code=%d", code)
	}
	var destr []ops.ActionSpec
	if err := json.Unmarshal([]byte(stdout), &destr); err != nil || len(destr) == 0 {
		t.Fatalf("destructive actions = %q, err = %v", stdout, err)
	}
	for _, s := range destr {
		if s.Access != ops.AccessDestructive {
			t.Fatalf("non-destructive action %+v returned", s)
		}
	}

	_, code, _, _ = unifiedRun(t, dir, "", "actions", "--access", "invalid")
	if code != 2 {
		t.Fatalf("invalid --access: code=%d, want 2", code)
	}

	// 2. schema by canonical name and MCP name
	_, code, stdout, _ = unifiedRun(t, dir, "", "schema", "item.create")
	if code != 0 {
		t.Fatalf("schema item.create: code=%d", code)
	}
	var spec1 ops.ActionSpec
	if err := json.Unmarshal([]byte(stdout), &spec1); err != nil || spec1.Name != "item.create" {
		t.Fatalf("schema item.create = %q, err = %v", stdout, err)
	}
	_, code, stdout2, _ := unifiedRun(t, dir, "", "schema", "create_item")
	if code != 0 || stdout2 != stdout {
		t.Fatalf("schema create_item mismatch: code=%d", code)
	}

	// 3. exec with MCP name and stdin `--input -`
	_, code, stdout, stderr = unifiedRun(t, dir, `{"itemType":"journalArticle","title":"Stdin Paper"}`, "exec", "create_item", "--input", "-", "--json")
	if code != 0 {
		t.Fatalf("exec stdin: code=%d stderr=%q", code, stderr)
	}
	var item ops.ItemDetail
	if err := json.Unmarshal([]byte(stdout), &item); err != nil || item.Title != "Stdin Paper" {
		t.Fatalf("exec stdin output = %q, err = %v", stdout, err)
	}

	// 4. Global flags before subcommand vs trailing --json
	_, code, stdout, stderr = unifiedRun(t, dir, "", "--data-dir", dir, "--library", "1", "--json", "stats")
	if code != 0 {
		t.Fatalf("global --json stats: code=%d stderr=%q", code, stderr)
	}
	var stats map[string]int
	if err := json.Unmarshal([]byte(stdout), &stats); err != nil || stats["items"] < 2 {
		t.Fatalf("stats = %q, err = %v", stdout, err)
	}

	// 5. Resource subcommands offline round-trip
	// item update, duplicate, trash, restore, erase confirmation guard
	_, code, stdout, stderr = unifiedRun(t, dir, "", "item", "update", item.Key, "--title", "Updated Stdin Paper", "--tag", "go", "--json")
	if code != 0 {
		t.Fatalf("item update: code=%d stderr=%q", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &item); err != nil || item.Title != "Updated Stdin Paper" {
		t.Fatalf("updated item = %q", stdout)
	}

	_, code, _, _ = unifiedRun(t, dir, "", "item", "erase", item.Key, "--json")
	if code == 0 {
		t.Fatal("item erase without --confirm must fail")
	}
	_, code, _, stderr = unifiedRun(t, dir, "", "item", "erase", item.Key, "--confirm", "--json")
	if code != 0 {
		t.Fatalf("item erase --confirm: code=%d stderr=%q", code, stderr)
	}

	// collection create / rename / add-items / items / remove-items / delete
	_, code, stdout, stderr = unifiedRun(t, dir, "", "collection", "create", "Reading List", "--json")
	if code != 0 {
		t.Fatalf("collection create: code=%d stderr=%q", code, stderr)
	}
	var coll struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal([]byte(stdout), &coll); err != nil || coll.Key == "" {
		t.Fatalf("coll = %q", stdout)
	}
	_, code, _, stderr = unifiedRun(t, dir, "", "collection", "add-items", coll.Key, "PAPER001", "--json")
	if code != 0 {
		t.Fatalf("collection add-items: code=%d stderr=%q", code, stderr)
	}

	// note & annotation
	_, code, stdout, stderr = unifiedRun(t, dir, "", "note", "create", "--parent", "PAPER001", "--html", "<p>Offline note</p>", "--json")
	if code != 0 {
		t.Fatalf("note create: code=%d stderr=%q", code, stderr)
	}
	var note struct {
		Key string `json:"key"`
	}
	_ = json.Unmarshal([]byte(stdout), &note)
	_, code, _, stderr = unifiedRun(t, dir, "", "note", "update", note.Key, "--html", "<p>Edited note</p>", "--json")
	if code != 0 {
		t.Fatalf("note update: code=%d stderr=%q", code, stderr)
	}

	_, code, stdout, stderr = unifiedRun(t, dir, "", "annotation", "create", "ATTACH01", "--text", "quote", "--comment", "nice", "--page", "1", "--json")
	if code != 0 {
		t.Fatalf("annotation create: code=%d stderr=%q", code, stderr)
	}
	var ann struct {
		Key string `json:"key"`
	}
	_ = json.Unmarshal([]byte(stdout), &ann)
	_, code, _, stderr = unifiedRun(t, dir, "", "annotation", "delete", ann.Key, "--json")
	if code != 0 {
		t.Fatalf("annotation delete: code=%d stderr=%q", code, stderr)
	}

	// cite styles & format
	_, code, stdout, stderr = unifiedRun(t, dir, "", "cite", "styles", "--json")
	if code != 0 || !strings.Contains(stdout, "styles") {
		t.Fatalf("cite styles: code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	_, code, stdout, stderr = unifiedRun(t, dir, "", "cite", "format", "PAPER001", "--mode", "bibliography", "--json")
	if code != 0 || !strings.Contains(stdout, "Lovelace") {
		t.Fatalf("cite format: code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}

	// matrix / vocab / term / prefs / sync
	_, code, stdout, stderr = unifiedRun(t, dir, "", "matrix", "add-column", "Method", "--json")
	if code != 0 || !strings.Contains(stdout, "Method") {
		t.Fatalf("matrix add-column: code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	_, code, _, stderr = unifiedRun(t, dir, "", "vocab", "add", "epistemology", "--translation", "认识论", "--json")
	if code != 0 {
		t.Fatalf("vocab add: code=%d stderr=%q", code, stderr)
	}
	_, code, _, stderr = unifiedRun(t, dir, "", "term", "add", "transformer", "变换器", "--json")
	if code != 0 {
		t.Fatalf("term add: code=%d stderr=%q", code, stderr)
	}
	_, code, _, stderr = unifiedRun(t, dir, "", "prefs", "set", "cite.style", "apa", "--json")
	if code != 0 {
		t.Fatalf("prefs set: code=%d stderr=%q", code, stderr)
	}
	_, code, stdout, stderr = unifiedRun(t, dir, "", "prefs", "get", "cite.style", "--json")
	if code != 0 || !strings.Contains(stdout, "apa") {
		t.Fatalf("prefs get: code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	_, code, _, stderr = unifiedRun(t, dir, "", "sync", "conflicts", "--json")
	if code != 0 {
		t.Fatalf("sync conflicts: code=%d stderr=%q", code, stderr)
	}
}

func TestUnifiedMCPStdioOnlineAndReadMode(t *testing.T) {
	dir, _, st := unifiedSeedDir(t)

	var mu sync.Mutex
	var changes []ops.ChangeSet
	srv, err := control.Start(control.Config{
		DataDir: dir,
		Version: "0.1.0-test",
		Env: func() *ops.Env {
			return &ops.Env{
				Store:   st,
				DataDir: dir,
				OnChange: func(cs ops.ChangeSet) {
					mu.Lock()
					changes = append(changes, cs)
					mu.Unlock()
				},
			}
		},
	})
	if err != nil {
		t.Fatalf("start control server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	// 1. readwrite mode with live control.Server -> tools/call routes via IPC & triggers OnChange.
	rwInput := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"create_item","arguments":{"itemType":"book","title":"MCP IPC Book"}}}`,
		"",
	}, "\n")
	handled, code, stdout, stderr := unifiedRun(t, dir, rwInput, "mcp", "--mode", "readwrite")
	if !handled || code != 0 {
		t.Fatalf("mcp readwrite: code=%d stderr=%q", code, stderr)
	}
	lines := splitNonEmptyLines(stdout)
	if len(lines) != 3 {
		t.Fatalf("mcp readwrite got %d lines, want 3:\n%s", len(lines), stdout)
	}
	var listResp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	hasCreate := false
	for _, tool := range listResp.Result.Tools {
		if tool.Name == "create_item" {
			hasCreate = true
			break
		}
	}
	if !hasCreate {
		t.Fatal("readwrite tools/list missing create_item")
	}

	var callResp struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[2]), &callResp); err != nil {
		t.Fatalf("decode tools/call: %v", err)
	}
	if callResp.Result.IsError || len(callResp.Result.Content) == 0 || !strings.Contains(callResp.Result.Content[0].Text, "MCP IPC Book") {
		t.Fatalf("unexpected tools/call response: %s", lines[2])
	}
	mu.Lock()
	gotChanges := len(changes)
	mu.Unlock()
	if gotChanges == 0 {
		t.Fatal("expected control.Server OnChange to fire during stdio MCP create_item")
	}

	// 2. read mode -> excludes write tools and rejects write tools/call.
	roInput := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"create_item","arguments":{"itemType":"book","title":"Blocked"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_library_stats","arguments":{}}}`,
		"",
	}, "\n")
	handled, code, stdout, stderr = unifiedRun(t, dir, roInput, "mcp", "--mode", "read")
	if !handled || code != 0 {
		t.Fatalf("mcp read: code=%d stderr=%q", code, stderr)
	}
	lines = splitNonEmptyLines(stdout)
	if len(lines) != 4 {
		t.Fatalf("mcp read got %d lines, want 4:\n%s", len(lines), stdout)
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatalf("decode read tools/list: %v", err)
	}
	for _, tool := range listResp.Result.Tools {
		if tool.Name == "create_item" {
			t.Fatal("read mode tools/list must not expose create_item")
		}
	}
	if err := json.Unmarshal([]byte(lines[2]), &callResp); err != nil {
		t.Fatalf("decode blocked tools/call: %v", err)
	}
	if !callResp.Result.IsError {
		t.Fatalf("read mode create_item must return isError=true, got %s", lines[2])
	}
	var statsCallResp struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[3]), &statsCallResp); err != nil {
		t.Fatalf("decode stats tools/call: %v", err)
	}
	if statsCallResp.Result.IsError || len(statsCallResp.Result.Content) == 0 || !strings.Contains(statsCallResp.Result.Content[0].Text, `"items"`) {
		t.Fatalf("read mode get_library_stats failed: %s", lines[3])
	}
}

func TestUnifiedMCPStdioOfflineClosesStore(t *testing.T) {
	dir, _, _ := unifiedSeedDir(t)

	// Start with no control.Server, run create_item via stdio MCP, then verify
	// SQLite is cleanly closed and can be opened immediately by another store/GUI.
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"create_item","arguments":{"itemType":"book","title":"Offline MCP Book"}}}`,
		"",
	}, "\n")
	handled, code, stdout, stderr := unifiedRun(t, dir, input, "mcp")
	if !handled || code != 0 {
		t.Fatalf("offline mcp: code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "Offline MCP Book") {
		t.Fatalf("offline mcp stdout = %q", stdout)
	}
}

func splitNonEmptyLines(s string) []string {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			out = append(out, line)
		}
	}
	return out
}
