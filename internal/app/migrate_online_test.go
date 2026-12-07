//go:build mygo_v0_pending

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/importer"
)

const migrateStubKey = "MIGRATEKEY0000000000000"

type migrateOnlineStub struct {
	key     string
	files   bool
	groups  map[string]any
	block   string
	blocked chan struct{}
	once    sync.Once

	mu     sync.Mutex
	keys   []string
	paths  []string
	url    string
	server *httptest.Server
}

func newMigrateOnlineStub(t *testing.T, f *migrateOnlineStub) string {
	t.Helper()
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	f.url = f.server.URL
	return f.url
}

func (f *migrateOnlineStub) record(r *http.Request) {
	f.mu.Lock()
	f.keys = append(f.keys, r.Header.Get("Zotero-API-Key"))
	f.paths = append(f.paths, r.URL.Path)
	f.mu.Unlock()
}

func (f *migrateOnlineStub) seenPaths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

func (f *migrateOnlineStub) serve(w http.ResponseWriter, r *http.Request) {
	f.record(r)
	if f.block != "" && strings.HasSuffix(r.URL.Path, f.block) {
		f.once.Do(func() {
			if f.blocked != nil {
				close(f.blocked)
			}
		})
		<-r.Context().Done()
		return
	}
	switch {
	case r.URL.Path == "/keys/current":
		if r.Header.Get("Zotero-API-Key") != f.key {
			http.Error(w, "invalid key", http.StatusForbidden)
			return
		}
		access := map[string]any{"user": map[string]any{"library": true, "files": f.files, "write": false}}
		if f.groups != nil {
			access["groups"] = f.groups
		}
		stubJSON(w, map[string]any{"userID": 4242, "username": "stub", "access": access})
	case strings.HasSuffix(r.URL.Path, "/collections"):
		stubPage(w, []any{map[string]any{"key": "CLLAAAAA", "version": 500, "data": map[string]any{
			"key": "CLLAAAAA", "version": 500, "name": "虚构在线分类",
		}}})
	case strings.HasSuffix(r.URL.Path, "/searches"):
		stubPage(w, []any{})
	case r.URL.Path == "/users/4242/items":
		stubPage(w, []any{map[string]any{"key": "KEYAAA22", "version": 500, "data": map[string]any{
			"key": "KEYAAA22", "version": 500, "itemType": "book", "title": "虚构的在线书名", "date": "2021",
			"creators": []any{map[string]any{"creatorType": "author", "firstName": "Eva", "lastName": "Mora"}},
		}}})
	default:
		http.NotFound(w, r)
	}
}

func stubJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func stubPage(w http.ResponseWriter, objs []any) {
	w.Header().Set("Last-Modified-Version", "500")
	w.Header().Set("Total-Results", fmt.Sprint(len(objs)))
	stubJSON(w, objs)
}

func useMigrateOnline(t *testing.T, base string) {
	t.Helper()
	old := migrateOnlineBaseURL
	migrateOnlineBaseURL = base
	t.Cleanup(func() { migrateOnlineBaseURL = old })
}

func onlineMigrationApp(t *testing.T) *App {
	t.Helper()
	a := migrationApp(t)
	a.mig.online = true
	a.mig.apiKey = migrateStubKey
	a.mig.withFiles = true
	return a
}

func prefsContain(t *testing.T, a *App, needle string) bool {
	t.Helper()
	r, err := a.st.Query(`SELECT k, v FROM prefs`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		if strings.Contains(r.Str("k"), needle) || strings.Contains(r.Str("v"), needle) {
			return true
		}
	}
	return false
}

func TestMigrateOnlineSuccess(t *testing.T) {
	f := &migrateOnlineStub{key: migrateStubKey, groups: map[string]any{"all": map[string]any{"read": true}}}
	useMigrateOnline(t, newMigrateOnlineStub(t, f))
	a := onlineMigrationApp(t)
	a.mig.totalItems = 0
	a.migStart()
	waitMigration(t, a)
	if a.mig.errMsg != "" {
		t.Fatalf("online migration failed: %s", a.mig.errMsg)
	}
	res := a.mig.result
	if res == nil || res.Items != 1 {
		t.Fatalf("result %+v", res)
	}
	if !strings.Contains(res.Notice, "群组文库未导入") {
		t.Fatalf("notice %q", res.Notice)
	}
	if res.Backup != "" {
		if _, err := os.Stat(res.Backup); !os.IsNotExist(err) {
			t.Fatalf("empty library backup kept at %s", res.Backup)
		}
	}
	items, err := a.st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Data.Title != "虚构的在线书名" {
		t.Fatalf("items %+v", items)
	}
	a.reload()
	if len(a.items) != 1 {
		t.Fatalf("view rows %+v", a.items)
	}
	if prefsContain(t, a, migrateStubKey) {
		t.Fatal("api key was written to prefs")
	}
	for _, p := range f.seenPaths() {
		if strings.Contains(p, migrateStubKey) {
			t.Fatalf("api key leaked in request path %q", p)
		}
	}

	tt := ui.NewTester(a.migrateView, 560, 420)
	tt.Frame()
	if !tt.HasText("迁移完成") || !tt.HasText(res.Notice) {
		t.Fatalf("done view %v", tt.Texts())
	}
}

func TestMigrateOnlineReplacePreservesLocalPrefsAndExtensions(t *testing.T) {
	f := &migrateOnlineStub{key: migrateStubKey}
	useMigrateOnline(t, newMigrateOnlineStub(t, f))
	a := onlineMigrationApp(t)
	addBook(t, a, "Old Book", "Autora", "1998")
	if err := a.st.SetPref("langtr.key.deepl.key", "deepl-online-keep"); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(prefWebDAVURL, "https://dav.example.com/gotero/"); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(prefCapturePairedClients, `[{"id":"c1"}]`); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(a.dir, "extensions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.dir, "extensions", "demo.xpi"), []byte("online-demo-xpi"), 0o644); err != nil {
		t.Fatal(err)
	}

	a.mig.totalItems = a.libraryItemCount()
	a.migStart()
	waitMigration(t, a)
	if a.mig.errMsg != "" {
		t.Fatalf("online migration failed: %s", a.mig.errMsg)
	}
	if got := a.st.Pref("langtr.key.deepl.key", ""); got != "deepl-online-keep" {
		t.Errorf("deepl key lost: %q", got)
	}
	if got := a.st.Pref(prefWebDAVURL, ""); got != "https://dav.example.com/gotero/" {
		t.Errorf("webdav url lost: %q", got)
	}
	if got := a.st.Pref(prefCapturePairedClients, ""); got != `[{"id":"c1"}]` {
		t.Errorf("paired clients lost: %q", got)
	}
	if prefsContain(t, a, migrateStubKey) {
		t.Fatal("zotero api key leaked into prefs")
	}
	if raw, err := os.ReadFile(filepath.Join(a.dir, "extensions", "demo.xpi")); err != nil || string(raw) != "online-demo-xpi" {
		t.Errorf("extensions/demo.xpi not preserved: err=%v raw=%q", err, string(raw))
	}
	if a.mig.result == nil || a.mig.result.Backup == "" {
		t.Fatal("expected backup path for non-empty library")
	}
	if _, err := os.Stat(filepath.Join(a.mig.result.Backup, "extensions", "demo.xpi")); err != nil {
		t.Errorf("backup missing extensions/demo.xpi: %v", err)
	}
}

func TestMigrateOnlineTerminology(t *testing.T) {
	if got := onlineStageLabel("searches"); got != "读取已保存搜索" {
		t.Errorf("searches label = %q, want 读取已保存搜索", got)
	}
	if got := onlineErrorText(context.Canceled); !strings.Contains(got, "文库") || strings.Contains(got, "书库") {
		t.Errorf("canceled error = %q, should use 文库 per ADR-0005", got)
	}
	if got := onlineErrorText(importer.ErrOnlineNoReadAccess); !strings.Contains(got, "文库") || strings.Contains(got, "书库") {
		t.Errorf("no-read error = %q, should use 文库 per ADR-0005", got)
	}
}
