package importer

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gotero/internal/store"
)

const onlineTestKey = "FAKEKEYFIXTURE0001"

type onlineFixture struct {
	userID      int
	read        bool
	files       bool
	groups      map[string]any
	collections [][]map[string]any
	searches    [][]map[string]any
	items       [][]map[string]any
	filesData   map[string][]byte
	fileMD5     map[string]string
	compressed  map[string]bool
	retry429    map[string]int
	retry500    map[string]int
	backoff     map[string]int
	blockPath   string
	nextURL     string
	loopPath    string

	url      string
	mu       sync.Mutex
	methods  []string
	requests map[string]int
	blocked  chan struct{}
	once     sync.Once
}

func (f *onlineFixture) setURL(u string) {
	f.mu.Lock()
	f.url = u
	f.mu.Unlock()
}

func (f *onlineFixture) baseURL() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.url
}

func (f *onlineFixture) access() map[string]any {
	out := map[string]any{"user": map[string]any{"library": f.read, "files": f.files, "write": false}}
	if f.groups != nil {
		out["groups"] = f.groups
	}
	return out
}

func (f *onlineFixture) count(method, path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.methods = append(f.methods, method)
	if f.requests == nil {
		f.requests = map[string]int{}
	}
	f.requests[path]++
}

func (f *onlineFixture) requestCount(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[path]
}

func (f *onlineFixture) allMethods() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.methods...)
}

func (f *onlineFixture) take(m map[string]int, path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := m[path]
	if n > 0 {
		m[path] = n - 1
		return 1
	}
	return 0
}

func (f *onlineFixture) serve(w http.ResponseWriter, r *http.Request) {
	f.count(r.Method, r.URL.Path)
	if r.Method != http.MethodGet {
		http.Error(w, "only GET is allowed", http.StatusMethodNotAllowed)
		return
	}
	path := r.URL.Path
	if f.blockPath != "" && path == f.blockPath {
		f.once.Do(func() {
			if f.blocked != nil {
				close(f.blocked)
			}
		})
		<-r.Context().Done()
		return
	}
	if f.take(f.retry429, path) == 1 {
		w.Header().Set("Retry-After", "0")
		http.Error(w, "slow down", http.StatusTooManyRequests)
		return
	}
	if f.take(f.retry500, path) == 1 {
		http.Error(w, "boom", http.StatusInternalServerError)
		return
	}
	switch {
	case path == "/keys/current":
		writeOnlineJSON(w, map[string]any{"userID": f.userID, "username": "fixture", "access": f.access()})
	case strings.HasSuffix(path, "/items") && strings.Count(path, "/") == 3:
		f.pages(w, r, f.items)
	case strings.HasSuffix(path, "/collections"):
		f.pages(w, r, f.collections)
	case strings.HasSuffix(path, "/searches"):
		f.pages(w, r, f.searches)
	case strings.HasSuffix(path, "/file") && strings.Contains(path, "/items/"):
		key := strings.TrimSuffix(strings.TrimPrefix(path, "/users/"+strconv.Itoa(f.userID)+"/items/"), "/file")
		body, ok := f.filesData[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		sum := f.fileMD5[key]
		if sum == "" {
			s := md5.Sum(body)
			sum = hex.EncodeToString(s[:])
		}
		w.Header().Set("Location", f.baseURL()+"/files/"+key)
		w.Header().Set("Zotero-File-MD5", sum)
		w.Header().Set("Zotero-File-Modification-Time", "1600000000000")
		if f.compressed[key] {
			w.Header().Set("Zotero-File-Compressed", "Yes")
		}
		w.WriteHeader(http.StatusFound)
	case strings.HasPrefix(path, "/files/"):
		key := strings.TrimPrefix(path, "/files/")
		body, ok := f.filesData[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(body)
	default:
		http.NotFound(w, r)
	}
}

func writeOnlineJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (f *onlineFixture) pages(w http.ResponseWriter, r *http.Request, pages [][]map[string]any) {
	idx := 0
	if v := r.URL.Query().Get("page"); v != "" {
		idx, _ = strconv.Atoi(v)
	}
	if idx < 0 || idx >= len(pages) {
		if f.loopPath != "" && r.URL.Path == f.loopPath {
			next := *r.URL
			q := next.Query()
			q.Set("page", strconv.Itoa(idx+1))
			next.RawQuery = q.Encode()
			w.Header().Set("Link", "<"+f.baseURL()+next.String()+`>; rel="next"`)
		}
		writeOnlineJSON(w, []any{})
		return
	}
	total := 0
	for _, p := range pages {
		total += len(p)
	}
	w.Header().Set("Total-Results", strconv.Itoa(total))
	w.Header().Set("Last-Modified-Version", "500")
	next := *r.URL
	q := next.Query()
	switch {
	case f.loopPath != "" && r.URL.Path == f.loopPath:
		q.Set("page", strconv.Itoa(idx+1))
		next.RawQuery = q.Encode()
		w.Header().Set("Link", "<"+f.baseURL()+next.String()+`>; rel="next"`)
	case f.nextURL != "":
		w.Header().Set("Link", "<"+f.nextURL+`>; rel="next"`)
	case idx+1 < len(pages):
		q.Set("page", strconv.Itoa(idx+1))
		next.RawQuery = q.Encode()
		w.Header().Set("Link", "<"+f.baseURL()+next.String()+`>; rel="next"`)
	}
	if f.take(f.backoff, r.URL.Path) == 1 {
		w.Header().Set("Backoff", "1")
	}
	writeOnlineJSON(w, pages[idx])
}

func newOnlineServer(t *testing.T, f *onlineFixture) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	f.setURL(srv.URL)
	t.Cleanup(srv.Close)
	return srv
}

func onlineObject(key, itemType string, data map[string]any) map[string]any {
	full := map[string]any{"key": key, "version": 500, "itemType": itemType}
	for k, v := range data {
		full[k] = v
	}
	return map[string]any{"key": key, "version": 500, "data": full}
}

func onlineCollection(key, name, parent string) map[string]any {
	data := map[string]any{"key": key, "version": 500, "name": name}
	if parent != "" {
		data["parentCollection"] = parent
	}
	return map[string]any{"key": key, "version": 500, "data": data}
}

func onlineMD5(data []byte) string {
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])
}

func onlineFixtureData() *onlineFixture {
	body := []byte("%PDF-1.7 fake attachment payload")
	old := []byte("old snapshot payload")
	hash := onlineMD5(body)
	oldHash := onlineMD5(old)
	f := &onlineFixture{
		userID: 4242,
		read:   true,
		files:  true,
		groups: map[string]any{"all": map[string]any{"read": true}},
		collections: [][]map[string]any{
			{onlineCollection("CLLAAAAA", "甲类", "")},
			{onlineCollection("CLLBBBBB", "乙类", "CLLAAAAA")},
		},
		searches: [][]map[string]any{
			{{
				"key": "SEARCHAA", "version": 500,
				"data": map[string]any{"key": "SEARCHAA", "version": 500, "name": "虚构搜索", "conditions": []any{
					map[string]any{"condition": "title", "operator": "contains", "value": "虚构"},
				}},
			}},
		},
		items: [][]map[string]any{
			{
				onlineObject("KEYAAA22", "book", map[string]any{
					"title": "虚构的书名", "date": "2020",
					"creators":    []any{map[string]any{"creatorType": "author", "firstName": "Ana", "lastName": "Ruiz"}},
					"tags":        []any{map[string]any{"tag": "虚构标签", "type": 0}, map[string]any{"tag": "自动标签", "type": 1}},
					"collections": []any{"CLLAAAAA"},
					"relations":   map[string]any{"dc:relation": "http://example.org/rel"},
					"dateAdded":   "2020-01-02 03:04:05", "dateModified": "2020-02-03 04:05:06",
				}),
				onlineObject("KEYBBB33", "attachment", map[string]any{
					"parentItem": "KEYAAA22", "linkMode": "imported_file", "contentType": "application/pdf",
					"filename": "附件.pdf", "md5": hash, "mtime": 1600000000000,
				}),
				onlineObject("KEYCCC44", "note", map[string]any{
					"parentItem": "KEYAAA22", "note": "<div>虚构笔记内容</div>",
				}),
				onlineObject("KEYDDD55", "annotation", map[string]any{
					"parentItem": "KEYBBB33", "annotationType": "highlight", "annotationText": "虚构批注",
					"annotationColor": "#ffd400", "annotationPageLabel": "3",
					"annotationSortIndex": "00003", "annotationPosition": `{"pageIndex":0}`,
				}),
				onlineObject("KEYEEE66", "book", map[string]any{
					"title": "已删除的书", "deleted": 1,
				}),
			},
			{
				onlineObject("KEYFFF77", "book", map[string]any{
					"title": "第二页的书", "collections": []any{"CLLBBBBB"},
					"creators": []any{map[string]any{"creatorType": "author", "name": "集体作者"}},
				}),
				onlineObject("KEYGGG88", "attachment", map[string]any{
					"parentItem": "KEYEEE66", "linkMode": "imported_file", "contentType": "text/plain",
					"filename": "旧附件.txt", "md5": oldHash, "mtime": 1600000000000, "deleted": 1,
				}),
			},
		},
		filesData: map[string][]byte{"KEYBBB33": body, "KEYGGG88": old},
	}
	return f
}

func onlineDB(t *testing.T, dir string) *store.Store {
	t.Helper()
	st, err := store.OpenRO(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func onlineCount(t *testing.T, st *store.Store, q string, args ...any) int64 {
	t.Helper()
	r, err := st.Query(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() {
		t.Fatal("no rows: " + q)
	}
	return r.Int("n")
}

func onlineValue(t *testing.T, st *store.Store, q string, args ...any) string {
	t.Helper()
	r, err := st.Query(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() {
		t.Fatal("no rows: " + q)
	}
	return r.Str("v")
}

func onlineNoTempLeftovers(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".gotero-") {
			t.Fatalf("temp leftover %q", e.Name())
		}
	}
}

func TestPullOnlineImportsEverything(t *testing.T) {
	f := onlineFixtureData()
	srv := newOnlineServer(t, f)
	dir := t.TempDir()
	var mu sync.Mutex
	var stages []Progress
	res, err := PullOnline(context.Background(), OnlineOptions{
		APIKey:    onlineTestKey,
		BaseURL:   srv.URL,
		DataDir:   dir,
		WithFiles: true,
		Progress: func(p Progress) {
			mu.Lock()
			stages = append(stages, p)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Items != 3 || res.Notes != 1 || res.Annotations != 1 || res.Attachments != 2 {
		t.Fatalf("counts items=%d notes=%d annotations=%d attachments=%d",
			res.Items, res.Notes, res.Annotations, res.Attachments)
	}
	if res.Collections != 2 || res.SavedSearch != 1 {
		t.Fatalf("collections=%d searches=%d", res.Collections, res.SavedSearch)
	}
	if res.Cloned != 2 || res.CloneFailed != 0 {
		t.Fatalf("cloned=%d failed=%d", res.Cloned, res.CloneFailed)
	}
	if !strings.Contains(res.Notice, "群组文库未导入") {
		t.Fatalf("notice %q", res.Notice)
	}

	st := onlineDB(t, dir)
	if n := onlineCount(t, st, `SELECT count(*) AS n FROM items`); n != 7 {
		t.Fatalf("items rows %d", n)
	}
	if n := onlineCount(t, st, `SELECT count(*) AS n FROM collections`); n != 2 {
		t.Fatalf("collections rows %d", n)
	}
	if parent := onlineValue(t, st, `SELECT parent_key AS v FROM collections WHERE key='CLLBBBBB'`); parent != "CLLAAAAA" {
		t.Fatalf("collection parent %q", parent)
	}
	if n := onlineCount(t, st, `SELECT count(*) AS n FROM collection_items`); n != 2 {
		t.Fatalf("collection items %d", n)
	}
	if created := onlineValue(t, st, `SELECT added AS v FROM items WHERE key='KEYAAA22'`); !strings.HasPrefix(created, "2020-01-02") {
		t.Fatalf("dateAdded %q", created)
	}
	if title := onlineValue(t, st, `SELECT val AS v FROM fields WHERE name='title' AND item=(SELECT id FROM items WHERE key='KEYAAA22')`); title != "虚构的书名" {
		t.Fatalf("title %q", title)
	}
	if parent := onlineCount(t, st, `SELECT parent AS n FROM items WHERE key='KEYBBB33'`); parent == 0 {
		t.Fatal("attachment parent id not linked")
	}
	first := onlineValue(t, st, `SELECT first AS v FROM creators WHERE item=(SELECT id FROM items WHERE key='KEYAAA22')`)
	if first != "Ana" {
		t.Fatalf("creator first name %q", first)
	}
	if n := onlineCount(t, st, `SELECT count(*) AS n FROM tags WHERE item=(SELECT id FROM items WHERE key='KEYAAA22')`); n != 2 {
		t.Fatalf("tags %d", n)
	}
	if typ := onlineCount(t, st, `SELECT type AS n FROM tags WHERE name='自动标签'`); typ != 1 {
		t.Fatalf("tag type %d", typ)
	}
	if rel := onlineValue(t, st, `SELECT object AS v FROM relations WHERE predicate='dc:relation'`); rel != "http://example.org/rel" {
		t.Fatalf("relation %q", rel)
	}
	if n := onlineCount(t, st, `SELECT count(*) AS n FROM notes WHERE html LIKE '%虚构笔记内容%'`); n != 1 {
		t.Fatalf("notes %d", n)
	}
	if text := onlineValue(t, st, `SELECT text AS v FROM annotations`); text != "虚构批注" {
		t.Fatalf("annotation text %q", text)
	}
	if color := onlineValue(t, st, `SELECT color AS v FROM annotations`); color != "#ffd400" {
		t.Fatalf("annotation color %q", color)
	}
	if page := onlineValue(t, st, `SELECT page AS v FROM annotations`); page != "3" {
		t.Fatalf("annotation page %q", page)
	}
	if path := onlineValue(t, st, `SELECT path AS v FROM attachments WHERE item=(SELECT id FROM items WHERE key='KEYBBB33')`); path != "storage:附件.pdf" {
		t.Fatalf("attachment path %q", path)
	}
	if n := onlineCount(t, st, `SELECT count(*) AS n FROM saved_search_conditions`); n != 1 {
		t.Fatalf("search conditions %d", n)
	}
	if n := onlineCount(t, st, `SELECT deleted AS n FROM items WHERE key='KEYEEE66'`); n != 1 {
		t.Fatalf("trashed item deleted flag %d", n)
	}
	if v := onlineCount(t, st, `SELECT version AS n FROM sync_library WHERE lib='users/1'`); v != 500 {
		t.Fatalf("library version %d", v)
	}
	if n := onlineCount(t, st, `SELECT count(*) AS n FROM libraries`); n != 1 {
		t.Fatalf("libraries rows %d", n)
	}
	if n := onlineCount(t, st, `SELECT id AS n FROM libraries WHERE type='user'`); n != 1 {
		t.Fatalf("library id %d", n)
	}
	for _, table := range []string{"items", "collections", "saved_searches"} {
		if n := onlineCount(t, st, `SELECT count(*) AS n FROM `+table+` WHERE library<>1`); n != 0 {
			t.Fatalf("%s rows with another library %d", table, n)
		}
	}
	libs, err := st.Libraries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) != 1 || libs[0].ID != 1 || libs[0].Type != "user" {
		t.Fatalf("store libraries %+v", libs)
	}
	items, err := st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 5 {
		t.Fatalf("store items in library 1: %d", len(items))
	}
	if item, err := st.Item(context.Background(), 1, "KEYAAA22"); err != nil || item.Data.Title != "虚构的书名" {
		t.Fatalf("store item %+v %v", item.Data.Title, err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "storage", "KEYBBB33", "附件.pdf")); err != nil || string(got) != string(f.filesData["KEYBBB33"]) {
		t.Fatalf("downloaded file mismatch: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "storage", "KEYGGG88", "旧附件.txt")); err != nil || string(got) != string(f.filesData["KEYGGG88"]) {
		t.Fatalf("trashed attachment not downloaded: %v", err)
	}
	onlineNoTempLeftovers(t, dir)

	if f.requestCount("/users/4242/items") != 2 {
		t.Fatalf("items paging requests %d", f.requestCount("/users/4242/items"))
	}
	if f.requestCount("/users/4242/collections") != 2 {
		t.Fatalf("collections paging requests %d", f.requestCount("/users/4242/collections"))
	}
	for _, m := range f.allMethods() {
		if m != http.MethodGet {
			t.Fatalf("non GET request: %s", m)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	seen := map[string]Progress{}
	for _, p := range stages {
		seen[p.Stage] = p
	}
	for _, stage := range []string{"collections", "searches", "items", "files"} {
		if _, ok := seen[stage]; !ok {
			t.Fatalf("no progress for stage %q: %+v", stage, stages)
		}
	}
	if seen["items"].Total != 7 || seen["items"].Done != 7 {
		t.Fatalf("items progress %+v", seen["items"])
	}
}

func TestPullOnlineMD5MismatchCountsAsFailed(t *testing.T) {
	f := onlineFixtureData()
	f.fileMD5 = map[string]string{"KEYBBB33": strings.Repeat("0", 32)}
	srv := newOnlineServer(t, f)
	dir := t.TempDir()
	res, err := PullOnline(context.Background(), OnlineOptions{APIKey: onlineTestKey, BaseURL: srv.URL, DataDir: dir, WithFiles: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Cloned != 1 || res.CloneFailed != 1 {
		t.Fatalf("cloned=%d failed=%d", res.Cloned, res.CloneFailed)
	}
	if _, err := os.Stat(filepath.Join(dir, "storage", "KEYBBB33", "附件.pdf")); err == nil {
		t.Fatal("file written although md5 did not match")
	}
	if _, err := os.Stat(filepath.Join(dir, "storage", "KEYGGG88", "旧附件.txt")); err != nil {
		t.Fatal("unrelated attachment was skipped:", err)
	}
	onlineNoTempLeftovers(t, dir)
}

func onlineZip(t *testing.T, entries map[string]string, dirs []string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range dirs {
		h := &zip.FileHeader{Name: name, Method: zip.Store}
		h.SetMode(os.ModeDir | 0o755)
		if _, err := zw.CreateHeader(h); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func onlineSnapshotFixture(t *testing.T, zipBytes []byte, itemMD5, headerMD5 string) *onlineFixture {
	t.Helper()
	f := &onlineFixture{
		userID: 4242,
		read:   true,
		files:  true,
		items: [][]map[string]any{{
			onlineObject("SNAPAAA2", "attachment", map[string]any{
				"linkMode": "imported_url", "contentType": "text/html",
				"filename": "快照.html", "md5": itemMD5, "mtime": 1600000000000,
			}),
		}},
		filesData:  map[string][]byte{"SNAPAAA2": zipBytes},
		fileMD5:    map[string]string{"SNAPAAA2": headerMD5},
		compressed: map[string]bool{"SNAPAAA2": true},
	}
	return f
}

func TestPullOnlineUnpacksSnapshotByItemMD5(t *testing.T) {
	entries := map[string]string{
		"快照.html":      "<html>虚构网页</html>",
		"images/a.png": "png bytes",
		"css/site.css": "body{}",
	}
	zipBytes := onlineZip(t, entries, []string{"images/", "css/"})
	mainMD5 := onlineMD5([]byte(entries["快照.html"]))
	f := onlineSnapshotFixture(t, zipBytes, mainMD5, strings.Repeat("0", 32))
	srv := newOnlineServer(t, f)
	dir := t.TempDir()
	res, err := PullOnline(context.Background(), OnlineOptions{APIKey: onlineTestKey, BaseURL: srv.URL, DataDir: dir, WithFiles: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Cloned != 1 || res.CloneFailed != 0 {
		t.Fatalf("cloned=%d failed=%d", res.Cloned, res.CloneFailed)
	}
	base := filepath.Join(dir, "storage", "SNAPAAA2")
	for name, want := range entries {
		got, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(name)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if string(got) != want {
			t.Fatalf("%s content %q", name, got)
		}
	}
	onlineNoTempLeftovers(t, dir)
}

func TestPullOnlineRejectsUnsafeSnapshotPath(t *testing.T) {
	entries := map[string]string{"快照.html": "<html>内容</html>", "../escape.txt": "escaped"}
	zipBytes := onlineZip(t, entries, nil)
	f := onlineSnapshotFixture(t, zipBytes, onlineMD5([]byte(entries["快照.html"])), onlineMD5(zipBytes))
	srv := newOnlineServer(t, f)
	dir := filepath.Join(t.TempDir(), "data")
	res, err := PullOnline(context.Background(), OnlineOptions{APIKey: onlineTestKey, BaseURL: srv.URL, DataDir: dir, WithFiles: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Cloned != 0 || res.CloneFailed != 1 {
		t.Fatalf("cloned=%d failed=%d", res.Cloned, res.CloneFailed)
	}
	if _, err := os.Stat(filepath.Join(dir, "storage", "SNAPAAA2")); err == nil {
		t.Fatal("unsafe snapshot was unpacked")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.txt")); err == nil {
		t.Fatal("zip entry escaped the data dir")
	}
}

func onlineOldLibrary(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gotero.db"), []byte("vieja"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func onlineNoMigrateTemp(t *testing.T, parent string) {
	t.Helper()
	leftovers, err := filepath.Glob(filepath.Join(parent, ".gotero-migrate-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("临时目录没清：%v", leftovers)
	}
}

func onlineNoBackup(t *testing.T, dest string) {
	t.Helper()
	backups, err := filepath.Glob(dest + ".before-migration-*")
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 0 {
		t.Fatalf("不该有备份：%v", backups)
	}
}

func TestPullOnlineRefusesExistingLibrary(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "data")
	onlineOldLibrary(t, dir)
	_, err := PullOnline(context.Background(), OnlineOptions{APIKey: onlineTestKey, BaseURL: "http://127.0.0.1:1", DataDir: dir})
	if !errors.Is(err, ErrLibraryExists) {
		t.Fatalf("err %v", err)
	}
	if raw := mustRead(t, filepath.Join(dir, "gotero.db")); string(raw) != "vieja" {
		t.Fatalf("旧库被动了：%q", raw)
	}
	onlineNoMigrateTemp(t, base)
}

func TestPullOnlineReplaceKeepsBackup(t *testing.T) {
	f := onlineFixtureData()
	srv := newOnlineServer(t, f)
	base := t.TempDir()
	dir := filepath.Join(base, "data")
	onlineOldLibrary(t, dir)
	res, err := PullOnline(context.Background(), OnlineOptions{APIKey: onlineTestKey, BaseURL: srv.URL, DataDir: dir, Replace: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Backup == "" {
		t.Fatal("result backup is empty")
	}
	if filepath.Dir(res.Backup) != base {
		t.Fatalf("backup %q", res.Backup)
	}
	if raw := mustRead(t, filepath.Join(res.Backup, "gotero.db")); string(raw) != "vieja" {
		t.Fatalf("备份内容 %q", raw)
	}
	if raw := mustRead(t, filepath.Join(dir, "gotero.db")); string(raw) == "vieja" {
		t.Fatal("新库没生效")
	}
	st := onlineDB(t, dir)
	if n := onlineCount(t, st, `SELECT count(*) AS n FROM items`); n != 7 {
		t.Fatalf("items rows %d", n)
	}
	onlineNoMigrateTemp(t, base)
}

func TestPullOnlineFailureKeepsOldLibrary(t *testing.T) {
	f := onlineFixtureData()
	f.retry500 = map[string]int{"/users/4242/items": 1000}
	srv := newOnlineServer(t, f)
	base := t.TempDir()
	dir := filepath.Join(base, "data")
	onlineOldLibrary(t, dir)
	var sleeps int
	_, err := PullOnline(context.Background(), OnlineOptions{
		APIKey:  onlineTestKey,
		BaseURL: srv.URL,
		DataDir: dir,
		Replace: true,
		Sleep: func(ctx context.Context, _ time.Duration) error {
			sleeps++
			return ctx.Err()
		},
	})
	if err == nil {
		t.Fatal("pull should fail")
	}
	if sleeps == 0 {
		t.Fatal("expected retry backoff to invoke custom Sleep hook")
	}
	if raw := mustRead(t, filepath.Join(dir, "gotero.db")); string(raw) != "vieja" {
		t.Fatalf("旧库被动了：%q", raw)
	}
	onlineNoMigrateTemp(t, base)
	onlineNoBackup(t, dir)
}
