package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

type testMockDAVEntry struct {
	data    []byte
	etag    string
	modTime time.Time
}

type testMockDAVServer struct {
	mu          gosync.Mutex
	dirs        map[string]bool
	files       map[string]testMockDAVEntry
	wantUser    string
	wantPass    string
	reqCount    int
	failNextPut bool
	srv         *httptest.Server
}

func newTestMockDAVServer(t *testing.T, wantUser, wantPass string) *testMockDAVServer {
	t.Helper()
	m := &testMockDAVServer{
		dirs:     map[string]bool{"/": true, "/dav/": true},
		files:    map[string]testMockDAVEntry{},
		wantUser: wantUser,
		wantPass: wantPass,
	}
	m.srv = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *testMockDAVServer) rootURL() string {
	return m.srv.URL + "/dav/"
}

func (m *testMockDAVServer) ensureSlash(p string) string {
	if !strings.HasSuffix(p, "/") {
		return p + "/"
	}
	return p
}

func (m *testMockDAVServer) handle(rw http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.reqCount++
	wantUser, wantPass := m.wantUser, m.wantPass
	m.mu.Unlock()

	if wantUser != "" || wantPass != "" {
		u, p, ok := r.BasicAuth()
		if !ok || u != wantUser || p != wantPass {
			rw.Header().Set("WWW-Authenticate", `Basic realm="dav"`)
			rw.WriteHeader(http.StatusUnauthorized)
			_, _ = rw.Write([]byte("unauthorized"))
			return
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	switch r.Method {
	case "MKCOL":
		m.dirs[m.ensureSlash(r.URL.Path)] = true
		rw.WriteHeader(http.StatusCreated)
	case http.MethodPut:
		if m.failNextPut {
			m.failNextPut = false
			rw.WriteHeader(http.StatusInternalServerError)
			_, _ = rw.Write([]byte("disk error"))
			return
		}
		body, _ := io.ReadAll(r.Body)
		dir := m.ensureSlash(filepath.ToSlash(filepath.Dir(r.URL.Path)))
		m.dirs[dir] = true
		sum := sha256.Sum256(body)
		m.files[r.URL.Path] = testMockDAVEntry{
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
		_, _ = rw.Write(ent.data)
	case http.MethodDelete:
		delete(m.files, r.URL.Path)
		rw.WriteHeader(http.StatusNoContent)
	case "PROPFIND":
		m.handlePropfindLocked(rw, r)
	default:
		rw.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (m *testMockDAVServer) handlePropfindLocked(rw http.ResponseWriter, r *http.Request) {
	target := m.ensureSlash(r.URL.Path)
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
		_ = xml.EscapeText(&buf, []byte(d))
		buf.WriteString(`</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	for _, f := range matchedFiles {
		ent := m.files[f]
		buf.WriteString(`<D:response><D:href>`)
		_ = xml.EscapeText(&buf, []byte(f))
		buf.WriteString(`</D:href><D:propstat><D:prop><D:resourcetype/>`)
		fmt.Fprintf(&buf, `<D:getetag>%s</D:getetag>`, ent.etag)
		fmt.Fprintf(&buf, `<D:getlastmodified>%s</D:getlastmodified>`, ent.modTime.Format(http.TimeFormat))
		fmt.Fprintf(&buf, `<D:getcontentlength>%d</D:getcontentlength>`, len(ent.data))
		buf.WriteString(`</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	buf.WriteString(`</D:multistatus>`)
	rw.Header().Set("Content-Type", "application/xml; charset=utf-8")
	rw.WriteHeader(http.StatusMultiStatus)
	_, _ = rw.Write(buf.Bytes())
}

func newWebDAVSyncTestApp(t *testing.T, dav *testMockDAVServer) *App {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)

	a := &App{
		dir:     dir,
		st:      st,
		sort:    "title",
		sel:     -1,
		row:     -1,
		hitSel:  -1,
		cmdSel:  -1,
		plugins: host,
	}
	a.load()
	if dav != nil {
		a.ConfigureWebDAVSync(WebDAVSyncOptions{
			MockURL:    dav.rootURL(),
			HTTPClient: dav.srv.Client(),
		})
	}
	return a
}

func webdavWaitIdle(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		a.imp.wg.Wait()
		drainV1UI(a)
		if tt != nil {
			tt.Frame()
		}
		a.webdavSync.mu.Lock()
		busy := a.webdavSync.busy
		a.webdavSync.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("webdav operation did not finish in time")
}

func webdavSettingsTester(t *testing.T, a *App, w, h float32) *ui.Tester {
	t.Helper()
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(8)).Children(a.webdavSettingsPane)
			})
		})
	}, w, h)
	tt.Frame()
	return tt
}

func newPeerSyncDevice(t *testing.T, dav *testMockDAVServer, user, pass string) (*store.Store, string, *sync.WebDAVFullSyncer) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	client := &sync.WebDAVClient{
		RootURL:    dav.rootURL(),
		Username:   user,
		Password:   pass,
		HTTP:       dav.srv.Client(),
		MaxRetries: 2,
		RetryBase:  time.Millisecond,
		RetryMax:   5 * time.Millisecond,
	}
	syncer := NewStoreWebDAVSyncer(st, dbPath, client)
	return st, dir, syncer
}

func putSyncItem(t *testing.T, st *store.Store, key, title string) {
	t.Helper()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	err := st.PutObject(context.Background(), lib, sync.TypeItem, &sync.Object{
		Key:    key,
		Synced: false,
		Data: map[string]any{
			"key":          key,
			"itemType":     "book",
			"title":        title,
			"date":         "2026",
			"dateAdded":    "2026-01-01 00:00:00",
			"dateModified": "2026-01-01 00:00:00",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWebDAVSyncPaneNoZoteroLoginAndDefaultPrefs(t *testing.T) {
	a := newWebDAVSyncTestApp(t, nil)

	if a.webdavEnabled() {
		t.Fatal("sync.webdav.enabled should default to false")
	}
	if got := a.webdavIntervalSec(); got != 300 {
		t.Fatalf("sync.webdav.intervalSec default = %d, want 300", got)
	}

	tt := webdavSettingsTester(t, a, 880, 960)

	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"同步",
		"网盘",
		"在这台电脑上同步",
		"网盘地址",
		"验证连接",
		"立即同步",
		"自动同步",
		"恢复与强制覆盖",
	} {
		if !tt.HasText(want) {
			t.Fatalf("sync settings pane missing %q in texts:\n%s", want, texts)
		}
	}

	if err := tt.Click("恢复与强制覆盖"); err != nil {
		t.Fatalf("expand danger card: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"还原成网盘版…", "上传覆盖网盘…"} {
		if !tt.HasText(want) {
			t.Fatalf("expanded danger card missing %q in texts:\n%s", want, strings.Join(tt.Texts(), "\n"))
		}
	}

	for _, forbidden := range []string{
		"api.zotero.org",
		"zotero.org 账号",
		"Zotero 账号",
		"登录 Zotero",
		"HLC",
		"oplog",
		"PROPFIND",
	} {
		if strings.Contains(texts, forbidden) {
			t.Fatalf("sync settings pane must not expose %q in texts:\n%s", forbidden, texts)
		}
	}
}

func TestWebDAVSyncVerifyFirstConnectWizardAndFullSync(t *testing.T) {
	const (
		davUser = "researcher@example.com"
		davPass = "nutstore-app-secret-9876"
	)
	dav := newTestMockDAVServer(t, davUser, davPass)

	peerSt, peerDir, peerSyncer := newPeerSyncDevice(t, dav, davUser, davPass)
	putSyncItem(t, peerSt, "BOOKREM1", "远端坚果云同步专著")
	attKey := "ATTREM01"
	attBytes := makeAppTestPDF(t)
	attDir := filepath.Join(peerDir, "storage", attKey)
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	attFile := filepath.Join(attDir, "remote.pdf")
	if err := os.WriteFile(attFile, attBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(attFile)
	if err != nil {
		t.Fatal(err)
	}
	err = peerSt.PutObject(context.Background(), sync.Library{Type: sync.UserLibrary, ID: 1}, sync.TypeItem, &sync.Object{
		Key:    attKey,
		Synced: false,
		Data: map[string]any{
			"key":          attKey,
			"itemType":     "attachment",
			"parentItem":   "BOOKREM1",
			"linkMode":     "imported_file",
			"title":        "远端附件.pdf",
			"contentType":  "application/pdf",
			"filename":     "remote.pdf",
			"mtime":        fi.ModTime().UnixMilli(),
			"dateAdded":    "2026-01-01 00:00:00",
			"dateModified": "2026-01-01 00:00:00",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := peerSyncer.Sync(context.Background(), sync.Library{Type: sync.UserLibrary, ID: 1}); err != nil {
		t.Fatalf("peer initial sync: %v", err)
	}

	a := newWebDAVSyncTestApp(t, dav)
	putSyncItem(t, a.st, "BOOKLOC1", "本地既有研究笔记")
	a.refreshLibrary(0)

	tt := webdavSettingsTester(t, a, 900, 1200)

	if err := tt.Click("输入用户名"); err != nil {
		t.Fatal(err)
	}
	tt.Type(davUser)
	if err := tt.Click("输入应用密码"); err != nil {
		t.Fatal(err)
	}
	tt.Type("wrong-pass")
	if err := tt.Click("验证连接"); err != nil {
		t.Fatal(err)
	}
	webdavWaitIdle(t, a, tt)
	if !tt.HasText("连接失败：认证失败：请检查用户名与应用密码是否正确（HTTP 401）") {
		t.Fatalf("expected 401 auth error, got texts: %v", tt.Texts())
	}

	if err := tt.Click("输入应用密码"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(davPass)
	if err := tt.Click("验证连接"); err != nil {
		t.Fatal(err)
	}
	webdavWaitIdle(t, a, tt)

	if !tt.HasText("连接成功，网盘可正常读写（检测到网盘中已有同步数据）") {
		t.Fatalf("expected verify ok with remote data hint, got: %v", tt.Texts())
	}
	if !tt.HasText("首次连接向导") || !tt.HasText("首次连接前会自动备份本地文库（gotero.db），原备份文件会保留在数据目录中。请选择首次同步方式：") {
		t.Fatalf("first-connection wizard missing: %v", tt.Texts())
	}
	for _, opt := range []string{"双向合并同步", "以网盘为准还原", "上传覆盖网盘"} {
		if !tt.HasText(opt) {
			t.Fatalf("wizard missing option %q: %v", opt, tt.Texts())
		}
	}

	if err := tt.Click("在这台电脑上同步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.webdavEnabled() {
		t.Fatal("expected sync.webdav.enabled = true")
	}

	if err := tt.Click("开始首次同步"); err != nil {
		t.Fatal(err)
	}
	webdavWaitIdle(t, a, tt)

	backups, err := filepath.Glob(filepath.Join(a.dir, "gotero.db.pre-webdav-*.bak"))
	if err != nil || len(backups) == 0 {
		t.Fatalf("expected pre-webdav backup in %s, got %v (err=%v)", a.dir, backups, err)
	}

	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	if _, ok, err := a.st.GetObject(context.Background(), lib, sync.TypeItem, "BOOKREM1"); err != nil || !ok {
		t.Fatalf("remote book not pulled: ok=%v err=%v", ok, err)
	}
	if _, ok, err := a.st.GetObject(context.Background(), lib, sync.TypeItem, "BOOKLOC1"); err != nil || !ok {
		t.Fatalf("local book missing after merge: ok=%v err=%v", ok, err)
	}
	stat, err := a.st.Stat(context.Background(), attKey)
	if err != nil || !stat.Exists {
		t.Fatalf("remote attachment file not downloaded: stat=%+v err=%v", stat, err)
	}

	if _, err := peerSyncer.Sync(context.Background(), lib); err != nil {
		t.Fatalf("peer follow-up sync: %v", err)
	}
	if _, ok, err := peerSt.GetObject(context.Background(), lib, sync.TypeItem, "BOOKLOC1"); err != nil || !ok {
		t.Fatalf("peer did not receive local book: ok=%v err=%v", ok, err)
	}

	putSyncItem(t, peerSt, "BOOKREM2", "第二批同步论文")
	if _, err := peerSyncer.Sync(context.Background(), lib); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("立即同步"); err != nil {
		t.Fatal(err)
	}
	webdavWaitIdle(t, a, tt)

	if _, ok, err := a.st.GetObject(context.Background(), lib, sync.TypeItem, "BOOKREM2"); err != nil || !ok {
		t.Fatalf("BOOKREM2 not pulled on 立即同步: ok=%v err=%v", ok, err)
	}
	if tt.HasText("首次连接向导") {
		t.Fatalf("wizard should not reappear after initialization: %v", tt.Texts())
	}
	if !strings.Contains(a.st.Pref(prefWebDAVLastSummary, ""), "上传") || !strings.Contains(a.st.Pref(prefWebDAVLastSummary, ""), "附件") {
		t.Fatalf("unexpected sync summary: %q", a.st.Pref(prefWebDAVLastSummary, ""))
	}
}

func TestWebDAVSyncConflictInspectAndResolveUI(t *testing.T) {
	dav := newTestMockDAVServer(t, "dav-user", "dav-app-pass-01")
	a := newWebDAVSyncTestApp(t, dav)
	putSyncItem(t, a.st, "CONFITEM", "保留的新标题")

	cid, err := a.st.SaveConflict(store.WebDAVConflict{
		EntityType:    sync.OpEntityItem,
		EntityKey:     "CONFITEM",
		Field:         "title",
		LocalDevice:   "dev-local",
		RemoteDevice:  "dev-remote",
		Winner:        "remote",
		LocalValue:    `"被覆盖的旧标题"`,
		RemoteValue:   `"保留的新标题"`,
		LocalPayload:  `{"title":"被覆盖的旧标题","date":"2024"}`,
		RemotePayload: `{"title":"保留的新标题","date":"2025"}`,
	})
	if err != nil {
		t.Fatal(err)
	}

	tt := webdavSettingsTester(t, a, 900, 1100)

	if !tt.HasText("有 1 处改动要你看一下") {
		t.Fatalf("conflict count header missing: %v", tt.Texts())
	}
	if err := tt.Click("查看…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("未采用的值（这台电脑原内容）：被覆盖的旧标题") {
		t.Fatalf("losing value not displayed: %v", tt.Texts())
	}
	if !tt.HasText("当前保留的值（网盘较新内容）：保留的新标题") {
		t.Fatalf("winning value not displayed: %v", tt.Texts())
	}

	if err := tt.Click("查看详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("条目标识：CONFITEM") {
		t.Fatalf("expanded conflict detail missing key: %v", tt.Texts())
	}
	if err := tt.Click("复制未采用的值"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "被覆盖的旧标题" {
		t.Fatalf("clipboard = %q, want 被覆盖的旧标题", got)
	}

	if err := tt.Click("标记已处理"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	unresolved, err := a.st.ListUnresolvedConflicts()
	if err != nil {
		t.Fatal(err)
	}
	if len(unresolved) != 0 {
		t.Fatalf("expected 0 unresolved conflicts after resolving %d, got %d", cid, len(unresolved))
	}
	if !tt.HasText("当前没有未处理的同步冲突。") {
		t.Fatalf("empty conflict hint not shown after resolving: %v", tt.Texts())
	}
}

func TestWebDAVSyncHighRiskOperationsRequireSecondConfirm(t *testing.T) {
	const (
		user = "u"
		pass = "p"
	)
	dav := newTestMockDAVServer(t, user, pass)
	peerSt, _, peerSyncer := newPeerSyncDevice(t, dav, user, pass)
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}

	putSyncItem(t, peerSt, "REMONLY1", "网盘权威条目")
	if _, err := peerSyncer.Sync(context.Background(), lib); err != nil {
		t.Fatal(err)
	}

	a := newWebDAVSyncTestApp(t, dav)
	_ = a.st.SetPref(prefWebDAVEnabled, "true")
	_ = a.st.SetPref(prefWebDAVURL, dav.rootURL())
	_ = a.st.SetPref(prefWebDAVUsername, user)
	_ = a.st.SetPref(prefWebDAVPassword, pass)
	a.webdavMarkFirstSyncDone(dav.rootURL())

	putSyncItem(t, a.st, "LOCONLY1", "仅本机临时条目")

	tt := webdavSettingsTester(t, a, 900, 1200)

	if err := tt.Click("恢复与强制覆盖"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("还原成网盘版…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.webdavSync.askResetRemote || !tt.HasText("确认还原成网盘版？") {
		t.Fatalf("reset confirm dialog did not open: %v", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok, _ := a.st.GetObject(context.Background(), lib, sync.TypeItem, "LOCONLY1"); !ok {
		t.Fatal("LOCONLY1 deleted despite canceling ResetToRemote")
	}

	if err := tt.Click("还原成网盘版…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("确认还原成网盘版"); err != nil {
		t.Fatal(err)
	}
	webdavWaitIdle(t, a, tt)

	if _, ok, _ := a.st.GetObject(context.Background(), lib, sync.TypeItem, "LOCONLY1"); ok {
		t.Fatal("LOCONLY1 should have been wiped by ResetToRemote")
	}
	if _, ok, _ := a.st.GetObject(context.Background(), lib, sync.TypeItem, "REMONLY1"); !ok {
		t.Fatal("REMONLY1 should have been restored from remote")
	}

	putSyncItem(t, peerSt, "REMONLY2", "将被覆盖的远端条目")
	if _, err := peerSyncer.Sync(context.Background(), lib); err != nil {
		t.Fatal(err)
	}
	_ = a.st.DeleteObject(context.Background(), lib, sync.TypeItem, "REMONLY1")
	putSyncItem(t, a.st, "LOCAUTH1", "本机权威覆盖条目")

	if err := tt.Click("上传覆盖网盘…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.webdavSync.askOverwriteRemote || !tt.HasText("确认上传覆盖网盘？") {
		t.Fatalf("overwrite confirm dialog did not open: %v", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := peerSyncer.Sync(context.Background(), lib); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := peerSt.GetObject(context.Background(), lib, sync.TypeItem, "REMONLY2"); !ok {
		t.Fatal("REMONLY2 deleted on remote despite canceling OverwriteRemote")
	}

	if err := tt.Click("上传覆盖网盘…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("确认上传覆盖网盘"); err != nil {
		t.Fatal(err)
	}
	webdavWaitIdle(t, a, tt)

	if _, err := peerSyncer.Sync(context.Background(), lib); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := peerSt.GetObject(context.Background(), lib, sync.TypeItem, "LOCAUTH1"); !ok {
		t.Fatal("peer did not receive LOCAUTH1 after OverwriteRemote")
	}
	if _, ok, _ := peerSt.GetObject(context.Background(), lib, sync.TypeItem, "REMONLY2"); ok {
		t.Fatal("REMONLY2 should have been deleted on peer after OverwriteRemote")
	}
}

func TestWebDAVSyncPasswordNeverLeaksIntoLogsOrErrors(t *testing.T) {
	secret := "nutstore" + "-pass-" + "9911!"
	const user = "alice@example.com"

	dav := newTestMockDAVServer(t, user, "different-server-pass")
	a := newWebDAVSyncTestApp(t, dav)

	urlWithCreds := strings.Replace(dav.rootURL(), "http://", "http://"+user+":"+secret+"@", 1)
	_ = a.st.SetPref(prefWebDAVEnabled, "true")
	_ = a.st.SetPref(prefWebDAVURL, urlWithCreds)
	_ = a.st.SetPref(prefWebDAVUsername, user)
	_ = a.st.SetPref(prefWebDAVPassword, secret)

	tt := webdavSettingsTester(t, a, 900, 1000)

	if err := tt.Click("验证连接"); err != nil {
		t.Fatal(err)
	}
	webdavWaitIdle(t, a, tt)

	rawErr := fmt.Errorf("request http://%s:%s@127.0.0.1/dav failed with pass=%s", user, secret, secret)
	formatted := a.webdavFormatError(rawErr)
	redacted := a.webdavRedact(rawErr.Error())

	allOut := formatted + "\n" + redacted + "\n" + strings.Join(tt.Texts(), "\n")
	if strings.Contains(allOut, secret) {
		t.Fatalf("password leaked in diagnostic logs or UI:\n%s", allOut)
	}
	encoded := strings.ReplaceAll(secret, "!", "%21")
	if strings.Contains(allOut, encoded) {
		t.Fatalf("URL-encoded password leaked in logs:\n%s", allOut)
	}
}

func TestWebDAVLoadStateStripsEmbeddedURLCredentials(t *testing.T) {
	secret := "nutstore" + "-pass-" + "9911!"
	const user = "alice@example.com"

	dav := newTestMockDAVServer(t, user, secret)
	urlWithCreds := strings.Replace(dav.rootURL(), "http://", "http://"+user+":"+secret+"@", 1)

	a := newWebDAVSyncTestApp(t, dav)
	_ = a.st.SetPref(prefWebDAVURL, urlWithCreds)
	_ = a.st.SetPref(prefWebDAVUsername, "")
	_ = a.st.SetPref(prefWebDAVPassword, "")
	a.webdavLoadState()

	if a.webdavSync.urlInput != dav.rootURL() {
		t.Fatalf("urlInput = %q, want %q", a.webdavSync.urlInput, dav.rootURL())
	}
	if a.webdavSync.userInput != user || a.webdavSync.passInput != secret {
		t.Fatalf("extracted creds = (%q, %q), want (%q, %q)", a.webdavSync.userInput, a.webdavSync.passInput, user, secret)
	}
	if got := a.st.Pref(prefWebDAVURL, ""); got != urlWithCreds {
		t.Fatalf("load must not mutate stored prefWebDAVURL: got %q, want %q", got, urlWithCreds)
	}

	b := newWebDAVSyncTestApp(t, dav)
	_ = b.st.SetPref(prefWebDAVURL, urlWithCreds)
	_ = b.st.SetPref(prefWebDAVUsername, "explicit-user")
	_ = b.st.SetPref(prefWebDAVPassword, "explicit-pass")
	b.webdavLoadState()

	if b.webdavSync.urlInput != dav.rootURL() {
		t.Fatalf("urlInput with explicit creds = %q, want %q", b.webdavSync.urlInput, dav.rootURL())
	}
	if b.webdavSync.userInput != "explicit-user" || b.webdavSync.passInput != "explicit-pass" {
		t.Fatalf("explicit creds overwritten: (%q, %q)", b.webdavSync.userInput, b.webdavSync.passInput)
	}
}

func TestWebDAVSyncSchedulerLifecycle(t *testing.T) {
	user := "dav-user"
	pass := "dav-" + "app-" + "02"
	dav := newTestMockDAVServer(t, user, pass)
	peerSt, _, peerSyncer := newPeerSyncDevice(t, dav, user, pass)
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}

	a := newWebDAVSyncTestApp(t, dav)
	_ = a.st.SetPref(prefWebDAVEnabled, "false")
	_ = a.st.SetPref(prefWebDAVURL, dav.rootURL())
	_ = a.st.SetPref(prefWebDAVUsername, user)
	_ = a.st.SetPref(prefWebDAVPassword, pass)
	_ = a.st.SetPref(prefWebDAVAuto, "true")
	_ = a.st.SetPref(prefWebDAVIntervalSec, "10")
	a.webdavMarkFirstSyncDone(dav.rootURL())

	putSyncItem(t, peerSt, "AUTOSYNC", "自动同步条目")
	if _, err := peerSyncer.Sync(context.Background(), lib); err != nil {
		t.Fatal(err)
	}

	stopCh := make(chan struct{})
	a.webdavAutoTick(stopCh)
	a.webdavSyncNow()
	webdavWaitIdle(t, a, nil)
	if _, ok, _ := a.st.GetObject(context.Background(), lib, sync.TypeItem, "AUTOSYNC"); ok {
		t.Fatal("should not sync while sync.webdav.enabled is false")
	}

	_ = a.st.SetPref(prefWebDAVEnabled, "true")
	a.webdavAutoTick(stopCh)
	webdavWaitIdle(t, a, nil)
	if _, ok, _ := a.st.GetObject(context.Background(), lib, sync.TypeItem, "AUTOSYNC"); !ok {
		t.Fatal("expected AUTOSYNC to be pulled on auto tick when enabled")
	}

	a.startWebDAVSync()
	a.startWebDAVSync()
	a.wakeWebDAVSyncScheduler()
	a.stopWebDAVSync()
	a.stopWebDAVSync()
}
