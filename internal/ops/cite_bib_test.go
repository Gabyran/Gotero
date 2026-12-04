package ops

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/store"
	"gotero/internal/sync"
)

const opsTestLib = 1

// newOpsStore creates an isolated store with a single user library.
func newOpsStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(?, 'user', 0)`, opsTestLib); err != nil {
		t.Fatal(err)
	}
	return st
}

// opsPutItem writes a sync-backed item so ItemData/Items/Build see it.
func opsPutItem(t *testing.T, st *store.Store, key, itemType, title string, extra map[string]any) int64 {
	t.Helper()
	data := map[string]any{
		"itemType":     itemType,
		"title":        title,
		"dateAdded":    "2024-01-01T00:00:00Z",
		"dateModified": "2024-01-02T00:00:00Z",
	}
	for k, v := range extra {
		data[k] = v
	}
	obj := &sync.Object{Key: key, Version: 1, Synced: true, Data: data}
	if err := st.PutObject(context.Background(), sync.Library{Type: sync.UserLibrary, ID: opsTestLib}, sync.TypeItem, obj); err != nil {
		t.Fatal(err)
	}
	id, err := st.ItemIDByKey(opsTestLib, key)
	if err != nil || id == 0 {
		t.Fatalf("item %s not persisted: id=%d err=%v", key, id, err)
	}
	return id
}

func opsExec(t *testing.T, st *store.Store, q string, args ...any) {
	t.Helper()
	if err := st.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// opsAddAttachment links a PDF file to parentID so ResolveAttachment/Detail work.
func opsAddAttachment(t *testing.T, st *store.Store, key string, parentID int64, file string) int64 {
	t.Helper()
	id := opsPutItem(t, st, key, "attachment", filepath.Base(file), map[string]any{
		"linkMode":    "imported_file",
		"contentType": "application/pdf",
		"filename":    filepath.Base(file),
		"parentItem":  "",
	})
	opsExec(t, st, `UPDATE items SET parent=? WHERE id=?`, parentID, id)
	opsExec(t, st, `INSERT OR REPLACE INTO attachments(item, parent, link_mode, content_type, path)
		VALUES(?,?,0,'application/pdf',?)`, id, parentID, "storage:"+filepath.Base(file))
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	dest := st.StoragePath(key, filepath.Base(file))
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return id
}

// opsAddAnnotation inserts a highlight annotation under the attachment.
func opsAddAnnotation(t *testing.T, st *store.Store, key string, attachmentID int64, text, comment string) {
	t.Helper()
	id := opsPutItem(t, st, key, "annotation", "", nil)
	opsExec(t, st, `UPDATE items SET parent=? WHERE id=?`, attachmentID, id)
	opsExec(t, st, `INSERT OR REPLACE INTO annotations(item, parent, type, author, text, comment, color, page, sort, position, external)
		VALUES(?,?,1,'','',?,'#ffd400','12','00001','{"pageIndex":0,"rects":[]}',0)`,
		id, attachmentID, comment)
	opsExec(t, st, `UPDATE annotations SET text=? WHERE item=?`, text, id)
}

func opsRun(t *testing.T, st *store.Store, name, raw string) (Result, error) {
	t.Helper()
	reg := NewRegistry()
	return reg.Execute(context.Background(), &Env{Store: st, LibraryID: opsTestLib}, name, json.RawMessage(raw))
}

func TestCitationKeyGetAndAssign(t *testing.T) {
	st := newOpsStore(t)
	opsPutItem(t, st, "BOOK0001", "book", "Deep Learning", map[string]any{
		"creators": []any{map[string]any{"lastName": "Goodfellow", "creatorType": "author", "firstName": "Ian"}},
		"date":     "2016",
	})

	res, err := opsRun(t, st, "citekey.get", `{"key":"BOOK0001"}`)
	if err != nil {
		t.Fatalf("citekey.get: %v", err)
	}
	out := res.Data.(citekeyGetOutput)
	if out.Key != "BOOK0001" || out.CitationKey != "" {
		t.Fatalf("unexpected: %+v", out)
	}
	if !res.Changes.IsEmpty() {
		t.Fatalf("missing key must not report changes: %+v", res.Changes)
	}

	res, err = opsRun(t, st, "citekey.get", `{"key":"BOOK0001","assignIfMissing":true}`)
	if err != nil {
		t.Fatalf("citekey.get assign: %v", err)
	}
	out = res.Data.(citekeyGetOutput)
	if out.CitationKey == "" {
		t.Fatalf("expected an assigned citation key, got %+v", out)
	}
	if !res.Changes.AutoBibDirty || len(res.Changes.ItemKeys) != 1 || res.Changes.ItemKeys[0] != "BOOK0001" {
		t.Fatalf("unexpected changes: %+v", res.Changes)
	}

	res, err = opsRun(t, st, "citekey.assign", `{}`)
	if err != nil {
		t.Fatalf("citekey.assign: %v", err)
	}
	if got := res.Data.(map[string]any)["assigned"]; got != 0 {
		t.Fatalf("assigned = %v, want 0 (idempotent)", got)
	}
	if !res.Changes.AutoBibDirty || !res.Changes.LibraryDirty {
		t.Fatalf("assign must set LibraryDirty+AutoBibDirty: %+v", res.Changes)
	}

	// MCP name must resolve to the same action.
	reg := NewRegistry()
	if _, ok := reg.GetByMCP("get_citation_key"); !ok {
		t.Fatal("get_citation_key not registered")
	}
	if _, err := opsRun(t, st, "citekey.get", `{"key":"NOPE0000"}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown key: %v", err)
	}
}

func TestBibExportWritesFile(t *testing.T) {
	st := newOpsStore(t)
	opsPutItem(t, st, "BOOK0002", "book", "El otoño del patriarca", map[string]any{
		"creators": []any{map[string]any{"lastName": "García Márquez", "creatorType": "author", "firstName": "Gabriel"}},
		"date":     "1975",
	})
	dir := t.TempDir()
	out := filepath.Join(dir, "library.bib")

	res, err := opsRun(t, st, "bib.export", `{"out":`+strconvQuote(out)+`}`)
	if err != nil {
		t.Fatalf("bib.export: %v", err)
	}
	data := res.Data.(bibExportOutput)
	if data.Path != out || data.Count != 1 {
		t.Fatalf("unexpected export result: %+v", data)
	}
	if !res.Changes.AutoBibDirty {
		t.Fatalf("bib.export must set AutoBibDirty: %+v", res.Changes)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "El otoño del patriarca") {
		t.Fatalf("bib file missing title:\n%s", raw)
	}

	// Unknown collection surfaces as not found.
	if _, err := opsRun(t, st, "bib.export", `{"out":`+strconvQuote(out)+`,"collection":"nope"}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown collection: %v", err)
	}
	if _, err := opsRun(t, st, "bib.export", `{"format":"ris","out":`+strconvQuote(out)+`}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bad format: %v", err)
	}
	if _, err := opsRun(t, st, "bib.export", `{}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing out: %v", err)
	}
}

func TestMDExportAnnotations(t *testing.T) {
	st := newOpsStore(t)
	itemID := opsPutItem(t, st, "BOOK0003", "book", "Cien años de soledad", map[string]any{
		"creators": []any{map[string]any{"lastName": "García Márquez", "creatorType": "author", "firstName": "Gabriel"}},
		"date":     "1967",
	})
	pdf := filepath.Join(t.TempDir(), "paper.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.7 fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	attID := opsAddAttachment(t, st, "ATT0003X", itemID, pdf)
	opsAddAnnotation(t, st, "ANNO0003", attID, "macondo", "注意这句")

	dir := t.TempDir()
	res, err := opsRun(t, st, "md.export", `{"key":"BOOK0003","dir":`+strconvQuote(dir)+`}`)
	if err != nil {
		t.Fatalf("md.export: %v", err)
	}
	out := res.Data.(mdExportOutput)
	if out.Path == "" || out.Annotations != 1 {
		t.Fatalf("unexpected: %+v", out)
	}
	raw, err := os.ReadFile(out.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "macondo") || !strings.Contains(string(raw), "注意这句") {
		t.Fatalf("markdown missing annotation:\n%s", raw)
	}

	// No annotations -> empty path, no error.
	plain := opsPutItem(t, st, "BOOK0004", "book", "Sin notas", nil)
	_ = plain
	res, err = opsRun(t, st, "md.export", `{"key":"BOOK0004","dir":`+strconvQuote(dir)+`}`)
	if err != nil {
		t.Fatalf("md.export without annotations: %v", err)
	}
	if got := res.Data.(mdExportOutput); got.Path != "" || got.Annotations != 0 {
		t.Fatalf("expected empty result, got %+v", got)
	}
}

func TestCiteStylesListsBundled(t *testing.T) {
	st := newOpsStore(t)
	res, err := opsRun(t, st, "cite.styles", `{}`)
	if err != nil {
		t.Fatalf("cite.styles: %v", err)
	}
	styles := res.Data.(map[string]any)["styles"].([]map[string]any)
	if len(styles) == 0 {
		t.Fatal("expected bundled styles even with an empty styles table")
	}
	var apa bool
	for _, s := range styles {
		if strings.Contains(s["id"].(string), "/apa") {
			apa = true
		}
	}
	if !apa {
		t.Fatalf("APA style missing from %d styles", len(styles))
	}
}

func TestCiteFormatCitationAndBibliography(t *testing.T) {
	st := newOpsStore(t)
	opsPutItem(t, st, "BOOK0005", "book", "Deep Learning", map[string]any{
		"creators":  []any{map[string]any{"lastName": "Goodfellow", "creatorType": "author", "firstName": "Ian"}},
		"date":      "2016",
		"publisher": "MIT Press",
	})

	res, err := opsRun(t, st, "cite.format", `{"keys":["BOOK0005"],"style":"http://www.zotero.org/styles/apa","mode":"citation","locale":"en-US"}`)
	if err != nil {
		t.Fatalf("cite.format citation: %v", err)
	}
	cit := res.Data.(map[string]any)
	if cit["mode"] != "citation" || cit["style"] == "" {
		t.Fatalf("unexpected citation output: %+v", cit)
	}
	if text, _ := cit["text"].(string); !strings.Contains(text, "Goodfellow") {
		t.Fatalf("citation text = %q", text)
	}

	res, err = opsRun(t, st, "cite.format", `{"keys":["BOOK0005"],"style":"http://www.zotero.org/styles/apa","mode":"bibliography","locale":"en-US"}`)
	if err != nil {
		t.Fatalf("cite.format bibliography: %v", err)
	}
	bib := res.Data.(map[string]any)
	if text, _ := bib["text"].(string); !strings.Contains(text, "Deep Learning") {
		t.Fatalf("bibliography text = %q", text)
	}
	if html, _ := bib["html"].(string); !strings.Contains(html, "csl-entry") {
		t.Fatalf("bibliography html = %q", html)
	}

	if _, err := opsRun(t, st, "cite.format", `{"keys":[],"mode":"citation"}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty keys: %v", err)
	}
	if _, err := opsRun(t, st, "cite.format", `{"keys":["BOOK0005"],"style":"nope","mode":"citation"}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown style: %v", err)
	}
}

// strconvQuote quotes a JSON string argument.
func strconvQuote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func TestBibExportCollectionScope(t *testing.T) {
	st := newOpsStore(t)
	ctx := context.Background()
	if err := st.PutObject(ctx, sync.Library{Type: sync.UserLibrary, ID: opsTestLib}, sync.TypeCollection,
		&sync.Object{Key: "COLL0001", Version: 1, Data: map[string]any{"key": "COLL0001", "name": "Poesía"}}); err != nil {
		t.Fatal(err)
	}
	opsPutItem(t, st, "BOOK0006", "book", "Poema interior", map[string]any{
		"creators":    []any{map[string]any{"lastName": "Elguera", "creatorType": "author"}},
		"date":        "1986",
		"collections": []any{"COLL0001"},
	})
	opsPutItem(t, st, "BOOK0007", "book", "Fuera de la colección", map[string]any{
		"creators": []any{map[string]any{"lastName": "Otro", "creatorType": "author"}},
		"date":     "2001",
	})

	out := filepath.Join(t.TempDir(), "poesia.bib")
	// Resolve by display name, not key.
	res, err := opsRun(t, st, "bib.export", `{"out":`+strconvQuote(out)+`,"collection":"Poesía"}`)
	if err != nil {
		t.Fatalf("bib.export by name: %v", err)
	}
	data := res.Data.(bibExportOutput)
	if data.Count != 1 {
		t.Fatalf("collection scope exported %d entries, want 1", data.Count)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "Poema interior") || strings.Contains(string(raw), "Fuera de la colección") {
		t.Fatalf("collection filter not applied:\n%s", raw)
	}

	// Resolve by key too.
	res, err = opsRun(t, st, "bib.export", `{"out":`+strconvQuote(out)+`,"collection":"COLL0001","format":"biblatex"}`)
	if err != nil {
		t.Fatalf("bib.export by key: %v", err)
	}
	if got := res.Data.(bibExportOutput).Count; got != 1 {
		t.Fatalf("key scope exported %d entries", got)
	}
}
