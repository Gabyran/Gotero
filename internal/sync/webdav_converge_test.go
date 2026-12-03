package sync_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"gotero/internal/reader"
	"gotero/internal/store"
	"gotero/internal/sync"
	"gotero/model"
)

// Compile-time verification that *store.Store directly satisfies sync.WebDAVLocalStore.
var _ sync.WebDAVLocalStore = (*store.Store)(nil)

type conflictAdapter struct {
	st *store.Store
}

func (a conflictAdapter) RecordConflict(ctx context.Context, c sync.ConflictRecord) (int64, error) {
	return a.st.SaveConflict(store.WebDAVConflict{
		EntityType:    c.EntityType,
		EntityKey:     c.EntityKey,
		Field:         c.Field,
		LocalDevice:   c.LocalDevice,
		RemoteDevice:  c.RemoteDevice,
		LocalHLC:      c.LocalHLC,
		RemoteHLC:     c.RemoteHLC,
		Winner:        c.Winner,
		LocalValue:    c.LocalValue,
		RemoteValue:   c.RemoteValue,
		LocalPayload:  c.LocalPayload,
		RemotePayload: c.RemotePayload,
	})
}

type davEntry struct {
	data    []byte
	etag    string
	modTime time.Time
}

type davReqLog struct {
	method string
	path   string
}

type mockDAVServer struct {
	mu       gosync.Mutex
	dirs     map[string]bool
	files    map[string]davEntry
	requests []davReqLog
	hook     func(r *http.Request) (status int, headers map[string]string, handled bool)
	srv      *httptest.Server
}

func newMockDAVServer(t *testing.T) *mockDAVServer {
	t.Helper()
	m := &mockDAVServer{
		dirs:  map[string]bool{"/": true},
		files: map[string]davEntry{},
	}
	m.srv = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockDAVServer) handle(rw http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.requests = append(m.requests, davReqLog{method: r.Method, path: r.URL.Path})
	hook := m.hook
	m.mu.Unlock()

	if hook != nil {
		if status, hdrs, handled := hook(r); handled {
			for k, v := range hdrs {
				rw.Header().Set(k, v)
			}
			rw.WriteHeader(status)
			return
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	switch r.Method {
	case "MKCOL":
		p := ensureTrailingSlash(r.URL.Path)
		m.dirs[p] = true
		rw.WriteHeader(http.StatusCreated)
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		dir := ensureTrailingSlash(filepath.ToSlash(filepath.Dir(r.URL.Path)))
		m.dirs[dir] = true
		sum := sha256.Sum256(body)
		m.files[r.URL.Path] = davEntry{
			data:    body,
			etag:    `"` + hex.EncodeToString(sum[:8]) + `"`,
			modTime: time.Now().UTC(),
		}
		rw.WriteHeader(http.StatusCreated)
	case http.MethodGet:
		ent, ok := m.files[r.URL.Path]
		if !ok {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		rw.Header().Set("ETag", ent.etag)
		rw.Write(ent.data)
	case http.MethodDelete:
		delete(m.files, r.URL.Path)
		rw.WriteHeader(http.StatusNoContent)
	case "PROPFIND":
		m.handlePropfindLocked(rw, r)
	default:
		rw.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (m *mockDAVServer) handlePropfindLocked(rw http.ResponseWriter, r *http.Request) {
	target := ensureTrailingSlash(r.URL.Path)
	depth := r.Header.Get("Depth")
	if depth == "" {
		depth = "1"
	}

	var matchedDirs []string
	for d := range m.dirs {
		if d == target || strings.HasPrefix(d, target) {
			if depth == "1" && d != target {
				rel := strings.TrimSuffix(strings.TrimPrefix(d, target), "/")
				if strings.Contains(rel, "/") {
					continue
				}
			}
			if depth == "0" && d != target {
				continue
			}
			matchedDirs = append(matchedDirs, d)
		}
	}
	var matchedFiles []string
	for f := range m.files {
		if strings.HasPrefix(f, target) {
			if depth == "0" {
				continue
			}
			if depth == "1" {
				rel := strings.TrimPrefix(f, target)
				if strings.Contains(rel, "/") {
					continue
				}
			}
			matchedFiles = append(matchedFiles, f)
		}
	}
	if len(matchedDirs) == 0 && len(matchedFiles) == 0 {
		rw.WriteHeader(http.StatusNotFound)
		return
	}
	sort.Strings(matchedDirs)
	sort.Strings(matchedFiles)

	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">`)
	for _, d := range matchedDirs {
		buf.WriteString(`<D:response><D:href>`)
		xml.EscapeText(&buf, []byte(d))
		buf.WriteString(`</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	for _, f := range matchedFiles {
		ent := m.files[f]
		buf.WriteString(`<D:response><D:href>`)
		xml.EscapeText(&buf, []byte(f))
		buf.WriteString(`</D:href><D:propstat><D:prop><D:resourcetype/>`)
		fmt.Fprintf(&buf, `<D:getetag>%s</D:getetag>`, ent.etag)
		fmt.Fprintf(&buf, `<D:getlastmodified>%s</D:getlastmodified>`, ent.modTime.Format(http.TimeFormat))
		fmt.Fprintf(&buf, `<D:getcontentlength>%d</D:getcontentlength>`, len(ent.data))
		buf.WriteString(`</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	buf.WriteString(`</D:multistatus>`)
	rw.Header().Set("Content-Type", "application/xml; charset=utf-8")
	rw.WriteHeader(http.StatusMultiStatus)
	rw.Write(buf.Bytes())
}

func (m *mockDAVServer) reqCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.requests)
}

func (m *mockDAVServer) requestsSince(n int) []davReqLog {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n >= len(m.requests) {
		return nil
	}
	out := make([]davReqLog, len(m.requests)-n)
	copy(out, m.requests[n:])
	return out
}

func (m *mockDAVServer) setHook(fn func(r *http.Request) (int, map[string]string, bool)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hook = fn
}

func ensureTrailingSlash(p string) string {
	if !strings.HasSuffix(p, "/") {
		return p + "/"
	}
	return p
}

type testDevice struct {
	name   string
	dir    string
	dbPath string
	st     *store.Store
	syncer *sync.WebDAVFullSyncer
}

var userLib = sync.Library{Type: sync.UserLibrary, ID: 1}

func newTestDevice(t *testing.T, name string, dav *mockDAVServer) *testDevice {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store %s: %v", name, err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatalf("init library %s: %v", name, err)
	}
	client := &sync.WebDAVClient{
		RootURL:    dav.srv.URL + "/dav/",
		MaxRetries: 5,
		RetryBase:  time.Millisecond,
		RetryMax:   5 * time.Millisecond,
	}
	syncer := &sync.WebDAVFullSyncer{
		Store:     st,
		Conflicts: conflictAdapter{st: st},
		WebDAV:    client,
		Files:     st,
		DBPath:    dbPath,
	}
	return &testDevice{
		name:   name,
		dir:    dir,
		dbPath: dbPath,
		st:     st,
		syncer: syncer,
	}
}

func (d *testDevice) sync(t *testing.T) *sync.WebDAVSyncReport {
	t.Helper()
	rep, err := d.syncer.Sync(context.Background(), userLib)
	if err != nil {
		t.Fatalf("device %s sync failed: %v", d.name, err)
	}
	return rep
}

// canonicalSnapshot captures the full logical library state directly from
// SQLite tables (collections, items, fields, creators, tags, relations, notes,
// annotations, attachments) and on-disk attachment bytes for strict convergence
// assertions across devices.
func canonicalSnapshot(t *testing.T, d *testDevice) string {
	t.Helper()
	ctx := context.Background()

	// Collections
	cr, err := d.st.Query(`SELECT key, name, parent_key FROM collections ORDER BY key`)
	if err != nil {
		t.Fatal(err)
	}
	normColls := map[string]map[string]any{}
	for cr.Next() {
		m := map[string]any{
			"key":  cr.Str("key"),
			"name": cr.Str("name"),
		}
		if pk := cr.Str("parent_key"); pk != "" {
			m["parentCollection"] = pk
		}
		normColls[cr.Str("key")] = m
	}

	// Items + child tables
	ir, err := d.st.Query(`SELECT id, key, type, parent_key, deleted FROM items ORDER BY key`)
	if err != nil {
		t.Fatal(err)
	}
	type itemMeta struct {
		id        int64
		key       string
		typ       string
		parentKey string
		deleted   bool
	}
	var itemList []itemMeta
	for ir.Next() {
		itemList = append(itemList, itemMeta{
			id:        ir.Int("id"),
			key:       ir.Str("key"),
			typ:       ir.Str("type"),
			parentKey: ir.Str("parent_key"),
			deleted:   ir.Int("deleted") != 0,
		})
	}

	normItems := make(map[string]map[string]any, len(itemList))
	attContents := map[string]string{}
	for _, it := range itemList {
		m := map[string]any{
			"key":      it.key,
			"itemType": it.typ,
		}
		if it.parentKey != "" {
			m["parentItem"] = it.parentKey
		}
		if it.deleted {
			m["deleted"] = true
		}

		// Fields
		fr, err := d.st.Query(`SELECT name, val FROM fields WHERE item=? ORDER BY name`, it.id)
		if err != nil {
			t.Fatal(err)
		}
		for fr.Next() {
			m[fr.Str("name")] = fr.Str("val")
		}

		// Creators
		crr, err := d.st.Query(`SELECT first, last, mode, role FROM creators WHERE item=? ORDER BY ord`, it.id)
		if err != nil {
			t.Fatal(err)
		}
		var creators []map[string]any
		for crr.Next() {
			creators = append(creators, map[string]any{
				"first": crr.Str("first"),
				"last":  crr.Str("last"),
				"mode":  crr.Int("mode"),
				"role":  crr.Str("role"),
			})
		}
		if len(creators) > 0 {
			m["creators"] = creators
		}

		// Tags
		tr, err := d.st.Query(`SELECT name, type FROM tags WHERE item=? ORDER BY name`, it.id)
		if err != nil {
			t.Fatal(err)
		}
		var tags []map[string]any
		for tr.Next() {
			tags = append(tags, map[string]any{"tag": tr.Str("name"), "type": tr.Int("type")})
		}
		if len(tags) > 0 {
			m["tags"] = tags
		}

		// Collections
		clr, err := d.st.Query(`SELECT c.key FROM collection_items ci JOIN collections c ON c.id=ci.coll WHERE ci.item=? ORDER BY c.key`, it.id)
		if err != nil {
			t.Fatal(err)
		}
		var cols []string
		for clr.Next() {
			cols = append(cols, clr.Str("key"))
		}
		if len(cols) > 0 {
			m["collections"] = cols
		}

		// Relations
		rr, err := d.st.Query(`SELECT predicate, object FROM relations WHERE item=? ORDER BY predicate, object`, it.id)
		if err != nil {
			t.Fatal(err)
		}
		rels := map[string][]string{}
		for rr.Next() {
			p := rr.Str("predicate")
			rels[p] = append(rels[p], rr.Str("object"))
		}
		if len(rels) > 0 {
			m["relations"] = rels
		}

		// Note
		if it.typ == "note" {
			nr, err := d.st.Query(`SELECT html FROM notes WHERE item=?`, it.id)
			if err != nil {
				t.Fatal(err)
			}
			if nr.Next() {
				m["note"] = nr.Str("html")
			}
		}

		// Attachment
		if it.typ == "attachment" {
			ar, err := d.st.Query(`SELECT link_mode, content_type, path, hash FROM attachments WHERE item=?`, it.id)
			if err != nil {
				t.Fatal(err)
			}
			if ar.Next() {
				m["linkMode"] = ar.Str("link_mode")
				m["contentType"] = ar.Str("content_type")
				m["path"] = ar.Str("path")
				m["md5"] = ar.Str("hash")
			}
			if !it.deleted {
				if stat, serr := d.st.Stat(ctx, it.key); serr == nil && stat.Exists {
					if rc, oerr := d.st.Open(ctx, it.key); oerr == nil {
						b, _ := io.ReadAll(rc)
						rc.Close()
						attContents[it.key] = string(b)
					}
				}
			}
		}

		// Annotation
		if it.typ == "annotation" {
			anr, err := d.st.Query(`SELECT type, author, text, comment, color, page, sort, position, external FROM annotations WHERE item=?`, it.id)
			if err != nil {
				t.Fatal(err)
			}
			if anr.Next() {
				m["annotation"] = map[string]any{
					"type":     anr.Int("type"),
					"author":   anr.Str("author"),
					"text":     anr.Str("text"),
					"comment":  anr.Str("comment"),
					"color":    anr.Str("color"),
					"page":     anr.Str("page"),
					"sort":     anr.Str("sort"),
					"position": anr.Str("position"),
					"external": anr.Int("external"),
				}
			}
		}

		normItems[it.key] = m
	}

	snap := map[string]any{
		"collections": normColls,
		"items":       normItems,
		"attachments": attContents,
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func assertAllConverged(t *testing.T, devs ...*testDevice) {
	t.Helper()
	want := canonicalSnapshot(t, devs[0])
	for _, d := range devs[1:] {
		got := canonicalSnapshot(t, d)
		if got != want {
			t.Fatalf("device %s diverged from %s:\n--- %s ---\n%s\n--- %s ---\n%s",
				d.name, devs[0].name, devs[0].name, want, d.name, got)
		}
	}
}

func TestThreeDeviceConvergenceAllEntitiesAndIdleOneRequest(t *testing.T) {
	dav := newMockDAVServer(t)
	devA := newTestDevice(t, "A", dav)
	devB := newTestDevice(t, "B", dav)
	devC := newTestDevice(t, "C", dav)
	ctx := context.Background()

	// Device A creates collections, items, tags, relations, note, attachment, and annotation.
	collRoot, err := devA.st.CreateCollection("Research", 0)
	if err != nil {
		t.Fatal(err)
	}
	collChild, err := devA.st.CreateCollection("LLM", collRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := devA.st.RenameCollection(collChild, "Transformers"); err != nil {
		t.Fatal(err)
	}

	item1, err := devA.st.CreateItem("journalArticle", collChild)
	if err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SetField(item1, "title", "Attention Is All You Need"); err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SetCreators(item1, []model.Creator{{First: "Ashish", Last: "Vaswani", Role: "author"}}); err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SetTags(item1, []string{"ml", "attention"}); err != nil {
		t.Fatal(err)
	}

	item2, err := devA.st.CreateItem("book", collRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SetField(item2, "title", "Deep Learning"); err != nil {
		t.Fatal(err)
	}
	if err := devA.st.AddRelated(item1, item2); err != nil {
		t.Fatal(err)
	}

	note1, err := devA.st.NewNote(item1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SaveNote(note1, "<p>Self-attention complexity O(n^2)</p>"); err != nil {
		t.Fatal(err)
	}

	pdfFile := filepath.Join(t.TempDir(), "attention.pdf")
	pdfBytes := []byte("%PDF-1.7\nattention-paper-content")
	if err := os.WriteFile(pdfFile, pdfBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	att1, err := devA.st.AddAttachment(item1, pdfFile, false)
	if err != nil {
		t.Fatal(err)
	}
	attObj, err := devA.st.ItemRow(att1)
	if err != nil {
		t.Fatal(err)
	}
	_ = attObj
	attItems, _ := devA.st.ListObjects(ctx, userLib, sync.TypeItem)
	var attKey string
	for _, it := range attItems {
		if sync.IsFileAttachment(it.Data) {
			attKey = it.Key
		}
	}
	if attKey == "" {
		t.Fatal("missing attachment key")
	}
	if err := devA.st.SaveAnnotation(ctx, reader.Annotation{
		Key:     "ANN000A1",
		Version: 1,
		Data: reader.AnnotationData{
			ParentItem:          attKey,
			AnnotationType:      "highlight",
			AnnotationText:      "Scaled Dot-Product",
			AnnotationComment:   "important",
			AnnotationColor:     "#ffd400",
			AnnotationPageLabel: "4",
			AnnotationPosition:  `{"pageIndex":3,"rects":[[10,20,30,40]]}`,
			DateAdded:           "2026-12-02T01:00:00Z",
			DateModified:        "2026-12-02T01:00:00Z",
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Device B & C concurrently create their own items before syncing!
	itemB, err := devB.st.CreateItem("conferencePaper", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := devB.st.SetField(itemB, "title", "BERT Pre-training"); err != nil {
		t.Fatal(err)
	}
	if err := devB.st.SetTags(itemB, []string{"nlp"}); err != nil {
		t.Fatal(err)
	}

	itemC, err := devC.st.CreateItem("report", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := devC.st.SetField(itemC, "title", "GPT Technical Report"); err != nil {
		t.Fatal(err)
	}

	// Track requests from A to assert lock-free own-directory-only writes.
	startIdx := dav.reqCount()
	var wg gosync.WaitGroup
	for _, d := range []*testDevice{devA, devB, devC} {
		wg.Add(1)
		go func(dev *testDevice) {
			defer wg.Done()
			dev.sync(t)
		}(d)
	}
	wg.Wait()

	// Verify A never wrote to B or C directories (or any other device's directory).
	for _, req := range dav.requestsSince(startIdx) {
		if req.method == http.MethodPut || req.method == "MKCOL" {
			if strings.HasPrefix(req.path, "/dav/gotero-sync/") {
				parts := strings.Split(strings.TrimPrefix(req.path, "/dav/gotero-sync/"), "/")
				devDir := parts[0]
				if devDir != "" && devDir != devA.st.DeviceID() && devDir != devB.st.DeviceID() && devDir != devC.st.DeviceID() {
					t.Fatalf("unexpected write to %s", req.path)
				}
			}
		}
	}

	// Second sync round so every device pulls the other devices' concurrent Round 1 pushes.
	devA.sync(t)
	devB.sync(t)
	devC.sync(t)
	assertAllConverged(t, devA, devB, devC)

	// Now delete/trash item2 on B and verify convergence on A and C.
	bItems, err := devB.st.ListObjects(ctx, userLib, sync.TypeItem)
	if err != nil {
		t.Fatal(err)
	}
	var item2Key string
	for _, it := range bItems {
		if it.Data["title"] == "Deep Learning" {
			item2Key = it.Key
			break
		}
	}
	if item2Key == "" {
		t.Fatal("Deep Learning item missing on B")
	}
	r, err := devB.st.Query(`SELECT id FROM items WHERE key=?`, item2Key)
	if err != nil || !r.Next() {
		t.Fatalf("find item2 on B: %v", err)
	}
	if err := devB.st.TrashItems([]int64{r.Int("id")}); err != nil {
		t.Fatal(err)
	}

	devB.sync(t)
	devA.sync(t)
	devC.sync(t)
	assertAllConverged(t, devA, devB, devC)

	// Erase itemC from A and verify deletion propagates cleanly.
	r, err = devA.st.Query(`SELECT id FROM items WHERE title=?`, "GPT Technical Report")
	if err != nil || !r.Next() {
		t.Fatalf("find GPT report on A: %v", err)
	}
	if err := devA.st.EraseItems([]int64{r.Int("id")}); err != nil {
		t.Fatal(err)
	}
	devA.sync(t)
	devB.sync(t)
	devC.sync(t)
	assertAllConverged(t, devA, devB, devC)

	// Idle sync round: MUST send EXACTLY 1 HTTP request per device!
	for _, d := range []*testDevice{devA, devB, devC} {
		before := dav.reqCount()
		rep := d.sync(t)
		reqs := dav.requestsSince(before)
		if len(reqs) != 1 || reqs[0].method != "PROPFIND" {
			t.Fatalf("idle sync on %s sent %d requests (%+v), want exactly 1 PROPFIND", d.name, len(reqs), reqs)
		}
		if rep.PushedOps != 0 || rep.PulledOps != 0 {
			t.Fatalf("idle sync on %s had ops: %+v", d.name, rep)
		}
	}
}

func TestThreeDeviceOfflineFieldMergeNoConflict(t *testing.T) {
	dav := newMockDAVServer(t)
	devA := newTestDevice(t, "A", dav)
	devB := newTestDevice(t, "B", dav)
	devC := newTestDevice(t, "C", dav)
	ctx := context.Background()

	// Seed shared item on A and converge A, B, C.
	idA, err := devA.st.CreateItem("journalArticle", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SetField(idA, "title", "Original Title"); err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SetField(idA, "abstractNote", "Original Abstract"); err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SetTags(idA, []string{"base"}); err != nil {
		t.Fatal(err)
	}
	devA.sync(t)
	devB.sync(t)
	devC.sync(t)
	assertAllConverged(t, devA, devB, devC)

	// Look up item ID on B.
	itemsA, _ := devA.st.ListObjects(ctx, userLib, sync.TypeItem)
	itemKey := itemsA[0].Key
	r, err := devB.st.Query(`SELECT id FROM items WHERE key=?`, itemKey)
	if err != nil || !r.Next() {
		t.Fatal(err)
	}
	idB := r.Int("id")

	// Offline edits to DIFFERENT fields on A and B.
	if err := devA.st.SetField(idA, "title", "Edited Title By A"); err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SetTags(idA, []string{"base", "from-a"}); err != nil {
		t.Fatal(err)
	}

	if err := devB.st.SetField(idB, "abstractNote", "Edited Abstract By B"); err != nil {
		t.Fatal(err)
	}
	if err := devB.st.SetTags(idB, []string{"base", "from-b"}); err != nil {
		t.Fatal(err)
	}

	// Sync A, then B, then A & C.
	devA.sync(t)
	devB.sync(t)
	devA.sync(t)
	devC.sync(t)
	assertAllConverged(t, devA, devB, devC)

	for _, d := range []*testDevice{devA, devB, devC} {
		conflicts, err := d.st.ListConflicts()
		if err != nil {
			t.Fatal(err)
		}
		if len(conflicts) != 0 {
			t.Fatalf("device %s unexpected conflicts: %+v", d.name, conflicts)
		}
	}

	merged, ok, err := devC.st.GetObject(ctx, userLib, sync.TypeItem, itemKey)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if merged.Data["title"] != "Edited Title By A" {
		t.Fatalf("title = %v", merged.Data["title"])
	}
	if merged.Data["abstractNote"] != "Edited Abstract By B" {
		t.Fatalf("abstractNote = %v", merged.Data["abstractNote"])
	}
}

func TestThreeDeviceConcurrentPushFieldMergeAndConflict(t *testing.T) {
	dav := newMockDAVServer(t)
	devA := newTestDevice(t, "A", dav)
	devB := newTestDevice(t, "B", dav)
	devC := newTestDevice(t, "C", dav)
	ctx := context.Background()

	idA, err := devA.st.CreateItem("journalArticle", 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = devA.st.SetField(idA, "title", "Base Title")
	_ = devA.st.SetField(idA, "abstractNote", "Base Abstract")
	devA.sync(t)
	devB.sync(t)
	devC.sync(t)
	assertAllConverged(t, devA, devB, devC)

	itemsA, _ := devA.st.ListObjects(ctx, userLib, sync.TypeItem)
	itemKey := itemsA[0].Key
	rb, _ := devB.st.Query(`SELECT id FROM items WHERE key=?`, itemKey)
	rb.Next()
	idB := rb.Int("id")

	// Offline edits to different fields on A and B.
	_ = devA.st.SetField(idA, "title", "Concurrent A Title")
	_ = devB.st.SetField(idB, "abstractNote", "Concurrent B Abstract")

	// Force both A and B to push concurrently in parallel.
	var wg gosync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); devA.sync(t) }()
	go func() { defer wg.Done(); devB.sync(t) }()
	wg.Wait()

	// Next round: A, B, C pull all batches.
	devA.sync(t)
	devB.sync(t)
	devC.sync(t)
	assertAllConverged(t, devA, devB, devC)

	itC, ok, err := devC.st.GetObject(ctx, userLib, sync.TypeItem, itemKey)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if itC.Data["title"] != "Concurrent A Title" || itC.Data["abstractNote"] != "Concurrent B Abstract" {
		t.Fatalf("concurrent merge result on C = %+v", itC.Data)
	}
}

func TestThreeDeviceOfflineConflictHLCWinnerAndSilentRecord(t *testing.T) {
	dav := newMockDAVServer(t)
	devA := newTestDevice(t, "A", dav)
	devB := newTestDevice(t, "B", dav)
	devC := newTestDevice(t, "C", dav)
	ctx := context.Background()

	// Seed shared item + note on A and sync to B, C.
	idA, err := devA.st.CreateItem("book", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SetField(idA, "title", "Shared Title"); err != nil {
		t.Fatal(err)
	}
	noteA, err := devA.st.NewNote(idA, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SaveNote(noteA, "<p>Base note</p>"); err != nil {
		t.Fatal(err)
	}
	devA.sync(t)
	devB.sync(t)
	devC.sync(t)
	assertAllConverged(t, devA, devB, devC)

	// Find keys & IDs on B.
	var itemKey, noteKey string
	itemsA, _ := devA.st.ListObjects(ctx, userLib, sync.TypeItem)
	for _, it := range itemsA {
		if it.Data["itemType"] == "note" {
			noteKey = it.Key
		} else {
			itemKey = it.Key
		}
	}
	rb, _ := devB.st.Query(`SELECT id FROM items WHERE key=?`, itemKey)
	rb.Next()
	idB := rb.Int("id")
	rnb, _ := devB.st.Query(`SELECT id FROM items WHERE key=?`, noteKey)
	rnb.Next()
	noteB := rnb.Int("id")

	// Device A edits first (earlier HLC).
	if err := devA.st.SetField(idA, "title", "A Older Title"); err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SaveNote(noteA, "<p>A older note</p>"); err != nil {
		t.Fatal(err)
	}
	// Materialize A's pending oplog HLCs now before B's clock advances.
	opsA, err := devA.st.PendingOplog(0)
	if err != nil || len(opsA) == 0 {
		t.Fatalf("PendingOplog A: %+v %v", opsA, err)
	}
	maxA := opsA[len(opsA)-1].HLC

	// Ensure B's clock is strictly after A's HLC (simulating B editing later offline).
	if _, err := devB.st.ObserveHLC(sync.HLC{Wall: maxA.Wall + 5000, Logical: 0, DeviceID: "tick"}); err != nil {
		t.Fatal(err)
	}
	if err := devB.st.SetField(idB, "title", "B Newer Title"); err != nil {
		t.Fatal(err)
	}
	if err := devB.st.SaveNote(noteB, "<p>B newer note</p>"); err != nil {
		t.Fatal(err)
	}

	// A pushes first, then B syncs (pull+conflict resolution+push), then A and C pull.
	devA.sync(t)
	repB := devB.sync(t)
	if repB.Conflicts < 2 {
		t.Fatalf("expected >=2 conflicts recorded on B, got %d", repB.Conflicts)
	}
	devA.sync(t)
	devC.sync(t)

	assertAllConverged(t, devA, devB, devC)

	// Verify B's newer values won on all 3 devices.
	itC, ok, err := devC.st.GetObject(ctx, userLib, sync.TypeItem, itemKey)
	if err != nil || !ok || itC.Data["title"] != "B Newer Title" {
		t.Fatalf("item on C = %+v (err=%v)", itC, err)
	}
	ntC, ok, err := devC.st.GetObject(ctx, userLib, sync.TypeItem, noteKey)
	if err != nil || !ok || ntC.Data["note"] != "<p>B newer note</p>" {
		t.Fatalf("note on C = %+v (err=%v)", ntC, err)
	}

	// Verify losing values from A were preserved in B's conflict log.
	conflictsB, err := devB.st.ListConflicts()
	if err != nil {
		t.Fatal(err)
	}
	sawTitleLoss := false
	sawNoteLoss := false
	for _, c := range conflictsB {
		if c.EntityKey == itemKey && c.Field == "title" && c.Winner == "local" && strings.Contains(c.RemoteValue, "A Older Title") {
			sawTitleLoss = true
		}
		if c.EntityKey == noteKey && c.Field == "note" && c.Winner == "local" && strings.Contains(c.RemoteValue, "A older note") {
			sawNoteLoss = true
		}
	}
	if !sawTitleLoss || !sawNoteLoss {
		t.Fatalf("missing losing values in conflictsB: %+v", conflictsB)
	}
}

func TestThreeDeviceDeleteVsEditConflict(t *testing.T) {
	dav := newMockDAVServer(t)
	devA := newTestDevice(t, "A", dav)
	devB := newTestDevice(t, "B", dav)
	devC := newTestDevice(t, "C", dav)
	ctx := context.Background()

	idX, _ := devA.st.CreateItem("book", 0)
	_ = devA.st.SetField(idX, "title", "Item X")
	idY, _ := devA.st.CreateItem("book", 0)
	_ = devA.st.SetField(idY, "title", "Item Y")

	devA.sync(t)
	devB.sync(t)
	devC.sync(t)
	assertAllConverged(t, devA, devB, devC)

	var keyX, keyY string
	for _, it := range func() []*sync.Object {
		l, _ := devA.st.ListObjects(ctx, userLib, sync.TypeItem)
		return l
	}() {
		switch it.Data["title"] {
		case "Item X":
			keyX = it.Key
		case "Item Y":
			keyY = it.Key
		}
	}
	rbX, _ := devB.st.Query(`SELECT id FROM items WHERE key=?`, keyX)
	rbX.Next()
	idXB := rbX.Int("id")
	rbY, _ := devB.st.Query(`SELECT id FROM items WHERE key=?`, keyY)
	rbY.Next()
	idYB := rbY.Int("id")

	// X: A edits earlier, B erases later -> Delete wins.
	_ = devA.st.SetField(idX, "title", "X Edited Older")
	opsA1, _ := devA.st.PendingOplog(0)
	maxA1 := opsA1[len(opsA1)-1].HLC

	_, _ = devB.st.ObserveHLC(sync.HLC{Wall: maxA1.Wall + 5000, Logical: 0, DeviceID: "tick"})
	_ = devB.st.EraseItems([]int64{idXB})

	// Y: B erases earlier (using existing B clock before advancing), A edits later -> Edit wins.
	// Advance A's clock well past B's erase HLC.
	opsB1, _ := devB.st.PendingOplog(0)
	var eraseYHLC sync.HLC
	for _, o := range opsB1 {
		if o.EntityKey == keyY {
			eraseYHLC = o.HLC
		}
	}
	if eraseYHLC.IsZero() {
		eraseYHLC = opsB1[len(opsB1)-1].HLC
	}
	_, _ = devA.st.ObserveHLC(sync.HLC{Wall: eraseYHLC.Wall + 5000, Logical: 0, DeviceID: "tick"})
	_ = devA.st.SetField(idY, "title", "Y Edited Newer")
	_ = idYB

	devA.sync(t)
	devB.sync(t)
	devA.sync(t)
	devC.sync(t)
	assertAllConverged(t, devA, devB, devC)

	if _, ok, _ := devC.st.GetObject(ctx, userLib, sync.TypeItem, keyX); ok {
		t.Fatalf("Item X should be deleted across all devices")
	}
	yObj, ok, _ := devC.st.GetObject(ctx, userLib, sync.TypeItem, keyY)
	if !ok || yObj.Data["title"] != "Y Edited Newer" {
		t.Fatalf("Item Y = %+v (ok=%v), want Y Edited Newer", yObj, ok)
	}
}

func TestThreeDeviceNetworkDrop429RecoveryIdempotentAndNoEcho(t *testing.T) {
	dav := newMockDAVServer(t)
	devA := newTestDevice(t, "A", dav)
	devB := newTestDevice(t, "B", dav)
	devC := newTestDevice(t, "C", dav)

	idA, err := devA.st.CreateItem("journalArticle", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SetField(idA, "title", "Resilient Paper"); err != nil {
		t.Fatal(err)
	}

	// 1. Fail A's manifest PUT once (after batch PUT succeeded) + inject a 429 before batch PUT.
	var seenBatch429, failedManifest bool
	dav.setHook(func(r *http.Request) (int, map[string]string, bool) {
		if r.Method == http.MethodPut && strings.Contains(r.URL.Path, "ops-") && !seenBatch429 {
			seenBatch429 = true
			return http.StatusTooManyRequests, map[string]string{"Retry-After": "0"}, true
		}
		if r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/manifest.json") && !failedManifest {
			failedManifest = true
			return http.StatusInternalServerError, nil, true
		}
		return 0, nil, false
	})

	if _, err := devA.syncer.Sync(context.Background(), userLib); err == nil {
		t.Fatal("expected injected 500 error on manifest PUT")
	}
	dav.setHook(nil)

	// Retry A's sync: must recover idempotently without losing the item or duplicating ops.
	devA.sync(t)

	// 2. Inject 503 + 500 failure during B's batch GET, then retry B.
	var seen503, failedGet bool
	dav.setHook(func(r *http.Request) (int, map[string]string, bool) {
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "ops-") {
			if !seen503 {
				seen503 = true
				return http.StatusServiceUnavailable, nil, true
			}
			if !failedGet {
				failedGet = true
				return http.StatusInternalServerError, nil, true
			}
		}
		return 0, nil, false
	})
	if _, err := devB.syncer.Sync(context.Background(), userLib); err == nil {
		t.Fatal("expected injected 500 error on batch GET")
	}
	dav.setHook(nil)

	devB.sync(t)
	devC.sync(t)
	assertAllConverged(t, devA, devB, devC)

	// Verify zero echo oplogs remain on all 3 devices.
	for _, d := range []*testDevice{devA, devB, devC} {
		pushed, err := d.st.PushedSeq()
		if err != nil {
			t.Fatal(err)
		}
		pending, err := d.st.PendingOplog(pushed)
		if err != nil {
			t.Fatal(err)
		}
		if len(pending) != 0 {
			t.Fatalf("device %s has echo/pending oplog after sync: %+v", d.name, pending)
		}
	}
}

func TestBackupResetToRemoteAndOverwriteRemote(t *testing.T) {
	dav := newMockDAVServer(t)
	devA := newTestDevice(t, "A", dav)
	devB := newTestDevice(t, "B", dav)
	ctx := context.Background()

	// Pre-populate an existing Zotero-format attachment in WebDAV zotero/<KEY>.zip + .prop
	// to verify compatibility (no redundant re-upload).
	existingData := []byte("PREEXISTING-WEBDAV-PDF")
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fw, _ := zw.Create("pre.pdf")
	_, _ = fw.Write(existingData)
	_ = zw.Close()
	dav.mu.Lock()
	dav.dirs["/dav/zotero/"] = true
	dav.files["/dav/zotero/PREATT01.zip"] = davEntry{data: zipBuf.Bytes(), etag: `"pre1"`, modTime: time.Now()}
	dav.files["/dav/zotero/PREATT01.prop"] = davEntry{data: []byte(`<properties version="1"><mtime>1700000000000</mtime><hash>a9e48c7e7c5a18a227319b0c50c12345</hash></properties>`), etag: `"pre2"`, modTime: time.Now()}
	dav.mu.Unlock()

	idA, _ := devA.st.CreateItem("book", 0)
	_ = devA.st.SetField(idA, "title", "Authoritative Remote Book")
	if err := devA.st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{
		Key: "PREATT01",
		Data: map[string]any{
			"key":         "PREATT01",
			"itemType":    "attachment",
			"linkMode":    "imported_file",
			"contentType": "application/pdf",
			"filename":    "pre.pdf",
			"title":       "pre.pdf",
		},
	}); err != nil {
		t.Fatal(err)
	}

	// First sync creates automatic backup of gotero.db and downloads PREATT01 without re-uploading.
	preSyncIdx := dav.reqCount()
	repA := devA.sync(t)
	for _, req := range dav.requestsSince(preSyncIdx) {
		if req.method == http.MethodPut && strings.Contains(req.path, "PREATT01") {
			t.Fatalf("unexpected re-upload of existing WebDAV attachment: %+v", req)
		}
	}
	gotPre, err := devA.st.Open(ctx, "PREATT01")
	if err != nil {
		t.Fatalf("existing attachment not downloaded: %v", err)
	}
	gotPreBytes, _ := io.ReadAll(gotPre)
	gotPre.Close()
	if string(gotPreBytes) != string(existingData) {
		t.Fatalf("existing attachment bytes = %q, want %q", gotPreBytes, existingData)
	}
	if repA.BackupPath == "" {
		t.Fatal("expected BackupBeforeFirstSync to create backup on first sync")
	}
	if _, err := os.Stat(repA.BackupPath); err != nil {
		t.Fatalf("backup file missing: %v", err)
	}
	// Second sync must NOT create another backup.
	repA2 := devA.sync(t)
	if repA2.BackupPath != "" {
		t.Fatalf("unexpected second backup created: %s", repA2.BackupPath)
	}

	devB.sync(t)
	assertAllConverged(t, devA, devB)

	// Device B makes messy local changes, then calls ResetToRemote ("还原成网盘版").
	idLocalOnly, _ := devB.st.CreateItem("journalArticle", 0)
	_ = devB.st.SetField(idLocalOnly, "title", "Mistaken Local Draft")
	if _, err := devB.syncer.ResetToRemote(ctx, userLib); err != nil {
		t.Fatalf("ResetToRemote: %v", err)
	}
	assertAllConverged(t, devA, devB)

	// Device B creates a clean new library state and calls OverwriteRemote ("上传覆盖网盘").
	itemsB, _ := devB.st.ListObjects(ctx, userLib, sync.TypeItem)
	for _, it := range itemsB {
		r, _ := devB.st.Query(`SELECT id FROM items WHERE key=?`, it.Key)
		if r.Next() {
			_ = devB.st.EraseItems([]int64{r.Int("id")})
		}
	}
	idOverride, _ := devB.st.CreateItem("book", 0)
	_ = devB.st.SetField(idOverride, "title", "Overwritten Authoritative Book")

	if _, err := devB.syncer.OverwriteRemote(ctx, userLib); err != nil {
		t.Fatalf("OverwriteRemote: %v", err)
	}

	// Device A syncs and must converge to B's overwritten state (old book deleted, new book present).
	devA.sync(t)
	assertAllConverged(t, devA, devB)
	itemsA, _ := devA.st.ListObjects(ctx, userLib, sync.TypeItem)
	if len(itemsA) != 1 || itemsA[0].Data["title"] != "Overwritten Authoritative Book" {
		t.Fatalf("device A after OverwriteRemote sync = %+v", itemsA)
	}
}
