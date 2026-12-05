package ops

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"gotero/internal/store"
	"gotero/internal/sync"
	"gotero/internal/vocab"
)

func TestJournalRankAndCitedList(t *testing.T) {
	st := newOpsStore(t)
	if err := st.SaveJournalRank(store.JournalRankRow{Key: "ISSN:0028-0836", Name: "Nature", Data: `{"quartile":"Q1"}`, Found: true, Fetched: 1700000000}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCitedCount(store.CitedCountRow{Key: "doi:10.1/x", Data: `{"count":42}`, Fetched: 1700000001}); err != nil {
		t.Fatal(err)
	}

	res, err := opsRun(t, st, "jrank.list", `{}`)
	if err != nil {
		t.Fatalf("jrank.list: %v", err)
	}
	ranks := res.Data.(map[string]any)["ranks"].([]map[string]any)
	if len(ranks) != 1 || ranks[0]["name"] != "Nature" || ranks[0]["found"] != true {
		t.Fatalf("unexpected ranks: %+v", ranks)
	}
	if !res.Changes.IsEmpty() {
		t.Fatalf("read action must not change state: %+v", res.Changes)
	}

	res, err = opsRun(t, st, "cited.list", `{}`)
	if err != nil {
		t.Fatalf("cited.list: %v", err)
	}
	counts := res.Data.(map[string]any)["counts"].([]map[string]any)
	if len(counts) != 1 || counts[0]["key"] != "doi:10.1/x" {
		t.Fatalf("unexpected counts: %+v", counts)
	}
}

func TestMatrixColumnAndCellFlow(t *testing.T) {
	st := newOpsStore(t)
	itemID := opsPutItem(t, st, "BOOK0020", "book", "Matriz", nil)
	_ = itemID

	res, err := opsRun(t, st, "matrix.column.add", `{"name":"方法"}`)
	if err != nil {
		t.Fatalf("matrix.column.add: %v", err)
	}
	colID := res.Data.(map[string]any)["id"].(int64)
	if colID <= 0 {
		t.Fatalf("bad column id: %+v", res.Data)
	}
	if !res.Changes.LibraryDirty {
		t.Fatalf("add column must set LibraryDirty: %+v", res.Changes)
	}

	res, err = opsRun(t, st, "matrix.columns", `{}`)
	if err != nil {
		t.Fatalf("matrix.columns: %v", err)
	}
	cols := res.Data.(map[string]any)["columns"].([]map[string]any)
	if len(cols) != 1 || cols[0]["name"] != "方法" {
		t.Fatalf("unexpected columns: %+v", cols)
	}

	raw := map[string]any{"itemKey": "BOOK0020", "columnId": colID, "value": "质性访谈"}
	b, _ := json.Marshal(raw)
	res, err = opsRun(t, st, "matrix.set", string(b))
	if err != nil {
		t.Fatalf("matrix.set: %v", err)
	}
	if !res.Changes.LibraryDirty || len(res.Changes.ItemKeys) != 1 || res.Changes.ItemKeys[0] != "BOOK0020" {
		t.Fatalf("unexpected changes: %+v", res.Changes)
	}

	res, err = opsRun(t, st, "matrix.get", `{"itemKeys":["BOOK0020"]}`)
	if err != nil {
		t.Fatalf("matrix.get: %v", err)
	}
	rows := res.Data.(map[string]any)["rows"].([]map[string]any)
	if len(rows) != 1 {
		t.Fatalf("unexpected rows: %+v", rows)
	}
	cells := rows[0]["cells"].(map[string]string)
	if cells[itoa(colID)] != "质性访谈" {
		t.Fatalf("cell not stored: %+v", cells)
	}

	// Clearing a cell deletes it.
	clear := map[string]any{"itemKey": "BOOK0020", "columnId": colID, "value": ""}
	b, _ = json.Marshal(clear)
	if _, err := opsRun(t, st, "matrix.set", string(b)); err != nil {
		t.Fatalf("matrix.set clear: %v", err)
	}
	val, err := st.MatrixCell(opsItemID(t, st, "BOOK0020"), colID)
	if err != nil || val != "" {
		t.Fatalf("cell not cleared: %q %v", val, err)
	}

	res, err = opsRun(t, st, "matrix.column.delete", `{"id":`+itoa(colID)+`}`)
	if err != nil {
		t.Fatalf("matrix.column.delete: %v", err)
	}
	if !res.Changes.LibraryDirty {
		t.Fatalf("delete column must set LibraryDirty: %+v", res.Changes)
	}
	if _, err := opsRun(t, st, "matrix.column.delete", `{"id":`+itoa(colID)+`}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestMatrixValidation(t *testing.T) {
	st := newOpsStore(t)
	opsPutItem(t, st, "BOOK0021", "book", "Validación", nil)
	if _, err := opsRun(t, st, "matrix.column.add", `{}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing name: %v", err)
	}
	if _, err := opsRun(t, st, "matrix.get", `{}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing itemKeys: %v", err)
	}
	if _, err := opsRun(t, st, "matrix.set", `{"itemKey":"BOOK0021","columnId":1,"value":"x"}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown column: %v", err)
	}
}

func TestVocabAddListDelete(t *testing.T) {
	st := newOpsStore(t)
	opsPutItem(t, st, "BOOK0022", "book", "Palabras", nil)

	res, err := opsRun(t, st, "vocab.add", `{"term":"hablábamos","translation":"我们当时在说","context":"Hablábamos del mar.","attachmentKey":"ATTAAAAA","page":4}`)
	if err != nil {
		t.Fatalf("vocab.add: %v", err)
	}
	id := res.Data.(map[string]any)["id"].(int64)
	if id <= 0 || !res.Changes.LibraryDirty {
		t.Fatalf("unexpected: %+v %+v", res.Data, res.Changes)
	}

	res, err = opsRun(t, st, "vocab.list", `{}`)
	if err != nil {
		t.Fatalf("vocab.list: %v", err)
	}
	entries := res.Data.(map[string]any)["entries"].([]map[string]any)
	if len(entries) != 1 {
		t.Fatalf("unexpected entries: %+v", entries)
	}
	if entries[0]["term"] != "hablábamos" || entries[0]["translation"] != "我们当时在说" {
		t.Fatalf("unexpected entry: %+v", entries[0])
	}
	if entries[0]["pos"] != "page:3" {
		t.Fatalf("pos should be 0-based page: %+v", entries[0]["pos"])
	}

	// Query + mastery filter.
	if err := st.VocabSetMastery([]int64{id}, vocab.MasteryLearning, timeNow()); err != nil {
		t.Fatal(err)
	}
	res, err = opsRun(t, st, "vocab.list", `{"query":"mar"}`)
	if err != nil {
		t.Fatalf("vocab.list query: %v", err)
	}
	if got := len(res.Data.(map[string]any)["entries"].([]map[string]any)); got != 1 {
		t.Fatalf("query should match the context sentence, got %d", got)
	}
	res, err = opsRun(t, st, "vocab.list", `{"mastery":1}`)
	if err != nil {
		t.Fatalf("vocab.list mastery: %v", err)
	}
	if got := len(res.Data.(map[string]any)["entries"].([]map[string]any)); got != 1 {
		t.Fatalf("mastery filter should match, got %d", got)
	}
	res, err = opsRun(t, st, "vocab.list", `{"mastery":2}`)
	if err != nil {
		t.Fatalf("vocab.list mastery 2: %v", err)
	}
	if got := len(res.Data.(map[string]any)["entries"].([]map[string]any)); got != 0 {
		t.Fatalf("mastery 2 should be empty, got %d", got)
	}

	res, err = opsRun(t, st, "vocab.delete", `{"ids":[`+itoa(id)+`]}`)
	if err != nil {
		t.Fatalf("vocab.delete: %v", err)
	}
	if res.Data.(map[string]any)["deleted"] != 1 {
		t.Fatalf("unexpected: %+v", res.Data)
	}
	if !res.Changes.LibraryDirty {
		t.Fatalf("delete must set LibraryDirty: %+v", res.Changes)
	}
}

func TestVocabValidation(t *testing.T) {
	st := newOpsStore(t)
	if _, err := opsRun(t, st, "vocab.add", `{"term":"  "}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty term: %v", err)
	}
	if _, err := opsRun(t, st, "vocab.add", `{"term":"x","page":0}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("page 0: %v", err)
	}
	if _, err := opsRun(t, st, "vocab.delete", `{}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing ids: %v", err)
	}
	if _, err := opsRun(t, st, "vocab.list", `{"mastery":9}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bad mastery: %v", err)
	}
}

func TestTermAddListDelete(t *testing.T) {
	st := newOpsStore(t)
	res, err := opsRun(t, st, "term.add", `{"source":"realismo mágico","target":"魔幻现实主义","note":"文艺流派"}`)
	if err != nil {
		t.Fatalf("term.add: %v", err)
	}
	id := res.Data.(map[string]any)["id"].(int64)
	if !res.Changes.LibraryDirty {
		t.Fatalf("term.add must set LibraryDirty: %+v", res.Changes)
	}

	res, err = opsRun(t, st, "term.list", `{}`)
	if err != nil {
		t.Fatalf("term.list: %v", err)
	}
	terms := res.Data.(map[string]any)["terms"].([]map[string]any)
	if len(terms) != 1 || terms[0]["src"] != "realismo mágico" || terms[0]["dst"] != "魔幻现实主义" {
		t.Fatalf("unexpected terms: %+v", terms)
	}

	res, err = opsRun(t, st, "term.delete", `{"id":`+itoa(id)+`}`)
	if err != nil {
		t.Fatalf("term.delete: %v", err)
	}
	if !res.Changes.LibraryDirty {
		t.Fatalf("term.delete must set LibraryDirty: %+v", res.Changes)
	}
	if _, err := opsRun(t, st, "term.delete", `{"id":`+itoa(id)+`}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if _, err := opsRun(t, st, "term.add", `{"source":"a"}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing target: %v", err)
	}
}

func TestPrefsGetSet(t *testing.T) {
	st := newOpsStore(t)
	res, err := opsRun(t, st, "prefs.get", `{"key":"cite.style","fallback":"apa"}`)
	if err != nil {
		t.Fatalf("prefs.get: %v", err)
	}
	out := res.Data.(map[string]any)
	if out["key"] != "cite.style" || out["value"] != "apa" {
		t.Fatalf("unexpected: %+v", out)
	}

	res, err = opsRun(t, st, "prefs.set", `{"key":"cite.style","value":"http://www.zotero.org/styles/ieee"}`)
	if err != nil {
		t.Fatalf("prefs.set: %v", err)
	}
	if !res.Changes.PrefsDirty {
		t.Fatalf("prefs.set must set PrefsDirty: %+v", res.Changes)
	}
	res, err = opsRun(t, st, "prefs.get", `{"key":"cite.style","fallback":"apa"}`)
	if err != nil {
		t.Fatalf("prefs.get after set: %v", err)
	}
	if got := res.Data.(map[string]any)["value"]; got != "http://www.zotero.org/styles/ieee" {
		t.Fatalf("value = %v", got)
	}
	if _, err := opsRun(t, st, "prefs.get", `{}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing key: %v", err)
	}
	// A missing/empty value is a valid "clear" write.
	if _, err := opsRun(t, st, "prefs.set", `{"key":"x"}`); err != nil {
		t.Fatalf("set empty value: %v", err)
	}
	if _, err := opsRun(t, st, "prefs.set", `{"value":"y"}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing key: %v", err)
	}
}

func TestSyncConflictsListAndResolve(t *testing.T) {
	st := newOpsStore(t)
	id, err := st.SaveConflict(store.WebDAVConflict{
		EntityType:    sync.OpEntityItem,
		EntityKey:     "ITEM1234",
		Field:         "title",
		LocalDevice:   st.DeviceID(),
		RemoteDevice:  "dev-remote",
		LocalHLC:      sync.HLC{Wall: 1700000000100, Logical: 0, DeviceID: st.DeviceID()},
		RemoteHLC:     sync.HLC{Wall: 1700000000200, Logical: 1, DeviceID: "dev-remote"},
		Winner:        "remote",
		LocalValue:    `"Old Local Title"`,
		RemoteValue:   `"Winning Remote Title"`,
		LocalPayload:  `{"title":"Old Local Title"}`,
		RemotePayload: `{"title":"Winning Remote Title"}`,
	})
	if err != nil || id == 0 {
		t.Fatalf("SaveConflict: %d %v", id, err)
	}

	res, err := opsRun(t, st, "sync.conflicts", `{}`)
	if err != nil {
		t.Fatalf("sync.conflicts: %v", err)
	}
	conflicts := res.Data.(map[string]any)["conflicts"].([]store.WebDAVConflict)
	if len(conflicts) != 1 || conflicts[0].EntityKey != "ITEM1234" {
		t.Fatalf("unexpected conflicts: %+v", conflicts)
	}
	if res.Data.(map[string]any)["unresolvedOnly"] != true {
		t.Fatalf("default must be unresolvedOnly")
	}

	res, err = opsRun(t, st, "sync.resolve_conflict", `{"id":`+itoa(id)+`}`)
	if err != nil {
		t.Fatalf("sync.resolve_conflict: %v", err)
	}
	if !res.Changes.LibraryDirty {
		t.Fatalf("resolve must set LibraryDirty: %+v", res.Changes)
	}

	res, err = opsRun(t, st, "sync.conflicts", `{}`)
	if err != nil {
		t.Fatalf("sync.conflicts after resolve: %v", err)
	}
	if got := len(res.Data.(map[string]any)["conflicts"].([]store.WebDAVConflict)); got != 0 {
		t.Fatalf("expected 0 unresolved, got %d", got)
	}

	res, err = opsRun(t, st, "sync.conflicts", `{"unresolvedOnly":false}`)
	if err != nil {
		t.Fatalf("sync.conflicts all: %v", err)
	}
	all := res.Data.(map[string]any)["conflicts"].([]store.WebDAVConflict)
	if len(all) != 1 || !all[0].Resolved {
		t.Fatalf("expected one resolved conflict: %+v", all)
	}

	if _, err := opsRun(t, st, "sync.resolve_conflict", `{}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing id: %v", err)
	}
	if _, err := opsRun(t, st, "sync.resolve_conflict", `{"id":999}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown conflict: %v", err)
	}
}

func TestSyncRunWithoutHost(t *testing.T) {
	st := newOpsStore(t)
	if _, err := opsRun(t, st, "sync.run", `{}`); !errors.Is(err, ErrForbidden) {
		t.Fatalf("sync.run without host: %v", err)
	}

	reg := NewRegistry()
	env := &Env{Store: st, LibraryID: opsTestLib, SyncNow: func(context.Context) (any, error) {
		return map[string]any{"pulled": 2, "pushed": 1}, nil
	}}
	res, err := reg.Execute(context.Background(), env, "run_sync", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("run_sync: %v", err)
	}
	data := res.Data.(map[string]any)
	if data["pulled"] != 2 || data["pushed"] != 1 {
		t.Fatalf("unexpected sync result: %+v", data)
	}
	if !res.Changes.LibraryDirty {
		t.Fatalf("sync.run must set LibraryDirty: %+v", res.Changes)
	}
	min, ok := reg.GetByMCP("run_sync")
	if !ok || min.Name != "sync.run" {
		t.Fatalf("run_sync not registered under its MCP name")
	}
}
func itoa(v int64) string { return strconv.FormatInt(v, 10) }

func timeNow() time.Time { return time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local) }

func opsItemID(t *testing.T, st *store.Store, key string) int64 {
	t.Helper()
	id, err := st.ItemIDByKey(opsTestLib, key)
	if err != nil || id == 0 {
		t.Fatalf("item %s: id=%d err=%v", key, id, err)
	}
	return id
}

// TestWP1dRegistryContract pins the exact action names, MCP names and access
// levels specified by PRD-0008 WP-1d.
func TestWP1dRegistryContract(t *testing.T) {
	want := map[string]struct {
		mcp    string
		access Access
	}{
		"citekey.get":           {"get_citation_key", AccessRead},
		"citekey.assign":        {"assign_citation_keys", AccessWrite},
		"bib.export":            {"export_bib", AccessWrite},
		"md.export":             {"export_markdown", AccessRead},
		"cite.styles":           {"list_citation_styles", AccessRead},
		"cite.format":           {"format_citation", AccessRead},
		"pdf.ocr":               {"ocr_pdf", AccessWrite},
		"pdf.outline.show":      {"get_pdf_outline", AccessRead},
		"pdf.outline.detect":    {"detect_pdf_outline", AccessRead},
		"pdf.outline.toc":       {"parse_pdf_toc", AccessRead},
		"pdf.outline.apply":     {"apply_pdf_outline", AccessWrite},
		"jrank.list":            {"list_journal_ranks", AccessRead},
		"cited.list":            {"list_cited_counts", AccessRead},
		"matrix.columns":        {"list_matrix_columns", AccessRead},
		"matrix.column.add":     {"add_matrix_column", AccessWrite},
		"matrix.column.delete":  {"delete_matrix_column", AccessWrite},
		"matrix.get":            {"get_matrix", AccessRead},
		"matrix.set":            {"set_matrix_cell", AccessWrite},
		"vocab.list":            {"list_vocab", AccessRead},
		"vocab.add":             {"add_vocab", AccessWrite},
		"vocab.delete":          {"delete_vocab", AccessWrite},
		"term.list":             {"list_terms", AccessRead},
		"term.add":              {"add_term", AccessWrite},
		"term.delete":           {"delete_term", AccessWrite},
		"prefs.get":             {"get_pref", AccessRead},
		"prefs.set":             {"set_pref", AccessWrite},
		"sync.conflicts":        {"list_sync_conflicts", AccessRead},
		"sync.resolve_conflict": {"resolve_sync_conflict", AccessWrite},
		"sync.run":              {"run_sync", AccessWrite},
	}
	reg := NewRegistry()
	for name, exp := range want {
		a, ok := reg.Get(name)
		if !ok {
			t.Errorf("action %s is not registered", name)
			continue
		}
		if a.MCPName != exp.mcp {
			t.Errorf("%s: MCPName = %q, want %q", name, a.MCPName, exp.mcp)
		}
		if a.Access != exp.access {
			t.Errorf("%s: Access = %q, want %q", name, a.Access, exp.access)
		}
		if a.Description == "" {
			t.Errorf("%s: empty description", name)
		}
		if _, ok := reg.GetByMCP(exp.mcp); !ok {
			t.Errorf("%s: MCP name %q does not resolve", name, exp.mcp)
		}
	}
}

func TestProtectedPrefsRejected(t *testing.T) {
	st := newOpsStore(t)
	reg := NewRegistry()
	env := &Env{Store: st}
	ctx := context.Background()

	protected := []string{
		"sync.webdav.password",
		"sync.webdav.username",
		"sync.s3.accessKeyId",
		"sync.s3.secretAccessKey",
		"mcp.enabled",
		"mcp.writeEnabled",
		"ai.providers",
		"langtr.key.deepl.key",
		"jrank.easyscholarKey",
		"search.googleBooksKey",
		"capture.pairedClients",
		"custom.api_key",
		"service.token",
		"vendor.secret",
	}
	for _, k := range protected {
		if err := st.SetPref(k, "super-secret-value"); err != nil {
			t.Fatalf("seed pref %s: %v", k, err)
		}
		getRaw, _ := json.Marshal(map[string]any{"key": k})
		if _, err := reg.Execute(ctx, env, "prefs.get", getRaw); !errors.Is(err, ErrForbidden) {
			t.Errorf("prefs.get(%q) error = %v, want ErrForbidden", k, err)
		}
		setRaw, _ := json.Marshal(map[string]any{"key": k, "value": "pwn"})
		if _, err := reg.Execute(ctx, env, "prefs.set", setRaw); !errors.Is(err, ErrForbidden) {
			t.Errorf("prefs.set(%q) error = %v, want ErrForbidden", k, err)
		}
		if got := st.Pref(k, ""); got != "super-secret-value" {
			t.Errorf("protected pref %q was modified to %q", k, got)
		}
	}

	// Non-sensitive preferences (including keyboard shortcuts under keys.*) remain accessible.
	for _, k := range []string{"general.colorScheme", "keys.search", "cite.style"} {
		setRaw, _ := json.Marshal(map[string]any{"key": k, "value": "val"})
		if _, err := reg.Execute(ctx, env, "prefs.set", setRaw); err != nil {
			t.Errorf("prefs.set(%q) unexpected error: %v", k, err)
		}
		getRaw, _ := json.Marshal(map[string]any{"key": k})
		res, err := reg.Execute(ctx, env, "prefs.get", getRaw)
		if err != nil {
			t.Errorf("prefs.get(%q) unexpected error: %v", k, err)
			continue
		}
		m, _ := res.Data.(map[string]any)
		if m["value"] != "val" {
			t.Errorf("prefs.get(%q) = %v, want val", k, m["value"])
		}
	}
}

func TestOpsWriteSerializesWithSuppressOplog(t *testing.T) {
	st := newOpsStore(t)
	reg := NewRegistry()
	env := &Env{Store: st}
	ctx := context.Background()

	inSuppress := make(chan struct{})
	releaseSuppress := make(chan struct{})
	suppressErr := make(chan error, 1)

	go func() {
		suppressErr <- st.SuppressOplog(func() error {
			close(inSuppress)
			<-releaseSuppress
			return nil
		})
	}()

	<-inSuppress

	type createOut struct {
		key string
		err error
	}
	createCh := make(chan createOut, 1)
	go func() {
		raw, _ := json.Marshal(map[string]any{
			"itemType": "journalArticle",
			"title":    "Concurrent Oplog Test",
		})
		res, err := reg.Execute(ctx, env, "item.create", raw)
		if err != nil {
			createCh <- createOut{err: err}
			return
		}
		b, _ := json.Marshal(res.Data)
		var out struct {
			Key string `json:"key"`
		}
		_ = json.Unmarshal(b, &out)
		createCh <- createOut{key: out.Key}
	}()

	// Give the concurrent write goroutine time to block on SuppressOplog.
	time.Sleep(50 * time.Millisecond)
	close(releaseSuppress)

	if err := <-suppressErr; err != nil {
		t.Fatalf("SuppressOplog: %v", err)
	}
	got := <-createCh
	if got.err != nil {
		t.Fatalf("item.create during SuppressOplog: %v", got.err)
	}
	if got.key == "" {
		t.Fatal("expected non-empty created item key")
	}

	entries, err := st.PendingOplog(0)
	if err != nil {
		t.Fatalf("PendingOplog: %v", err)
	}
	found := false
	for _, e := range entries {
		if e.EntityKey == got.key {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("created item %s missing from webdav_oplog after concurrent SuppressOplog (got %d entries)", got.key, len(entries))
	}
}
