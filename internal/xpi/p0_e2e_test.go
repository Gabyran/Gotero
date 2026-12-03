package xpi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func installRealE2EPlugin(t *testing.T, name string, lib Library) (*Manager, PluginInfo, *fakeUI) {
	t.Helper()
	path := filepath.Join(xpiDir(t), name, "plugin.xpi")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("%s 未下载 (%s)", name, path)
	}
	m := newMenuManager(t, lib)
	ui := &fakeUI{confirm: true}
	m.SetUI(ui)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	info, err := m.Install(ctx, path)
	if err != nil {
		t.Fatalf("install %s: %v", name, err)
	}
	if info.State != stateRunning {
		t.Fatalf("%s state = %q, err = %q, missing = %v", name, info.State, info.Err, info.Missing)
	}
	return m, info, ui
}

func findMenuNode(nodes []MenuNode, match func(MenuNode) bool) (MenuNode, bool) {
	for _, n := range nodes {
		if match(n) {
			return n, true
		}
		if sub, ok := findMenuNode(n.Children, match); ok {
			return sub, true
		}
	}
	return MenuNode{}, false
}

func matchViewNode(n *ViewNode, match func(*ViewNode) bool) (*ViewNode, bool) {
	if n == nil {
		return nil, false
	}
	if match(n) {
		return n, true
	}
	for i := range n.Children {
		if got, ok := matchViewNode(&n.Children[i], match); ok {
			return got, true
		}
	}
	return nil, false
}

func setPluginPref(t *testing.T, p *Plugin, key string, val any) {
	t.Helper()
	b, err := json.Marshal(val)
	if err != nil {
		t.Fatalf("marshal pref %s: %v", key, err)
	}
	code := fmt.Sprintf(`Zotero.Prefs.set(%q, %s, false); "ok"`, key, string(b))
	if got := evalString(t, p, code); got != "ok" {
		t.Fatalf("set pref %s = %s", key, got)
	}
}

func dumpDiag(t *testing.T, name string, p *Plugin) {
	t.Helper()
	t.Logf("%s missing: %v", name, p.Missing())
	t.Logf("%s logs: %v", name, lastLogs(p, 20))
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", desc)
}

func waitUntilOk(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}

func TestP0E2EMarkDBConnect(t *testing.T) {
	st := openTestStore(t)
	itemID := addItem(t, st, 1, "MDBC0001", "journalArticle", "Markdown Connect E2E")
	lib := NewStoreLibrary(st, 1)

	vault := t.TempDir()
	notePath := filepath.Join(vault, "@paper.md")
	if err := os.WriteFile(notePath, []byte("zotkey: MDBC0001\n\n# Reading Notes\n"), 0o644); err != nil {
		t.Fatalf("write note: %v", err)
	}

	m, info, _ := installRealE2EPlugin(t, "markdb-connect", lib)
	p, ok := m.Plugin(info.ID)
	if !ok {
		t.Fatal("plugin not running")
	}

	panes := m.PrefPanes(info.ID)
	if len(panes) == 0 {
		t.Fatalf("markdb-connect registered no pref panes")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	v, err := m.OpenPane(ctx, info.ID, panes[0].ID)
	if err != nil {
		t.Fatalf("open pane: %v", err)
	}
	snap, err := v.Snapshot(ctx)
	if err != nil {
		v.Close(ctx)
		t.Fatalf("snapshot pane: %v", err)
	}
	dirInput, ok := matchViewNode(snap, func(n *ViewNode) bool {
		return n.Attrs["id"] == "zotero-prefpane-mdbc-sourcedir"
	})
	if !ok {
		v.Close(ctx)
		t.Fatalf("sourcedir input not found in pane")
	}
	if err := v.SetValue(ctx, dirInput.ID, vault, false); err != nil {
		v.Close(ctx)
		t.Fatalf("set sourcedir in pane: %v", err)
	}
	v.Close(ctx)

	setPluginPref(t, p, "mdbc.matchstrategy", "zotitemkey")
	setPluginPref(t, p, "mdbc.zotkeyregexp", `zotkey:\s*([A-Z0-9]+)`)

	toolsMenus := m.Menus(ctx, "tools", Selection{LibraryID: 1})
	pm, ok := menuByPlugin(toolsMenus, info.ID)
	if !ok {
		dumpDiag(t, "markdb-connect", p)
		t.Fatalf("no tools menu for markdb-connect: %+v", toolsMenus)
	}
	syncNode, ok := findMenuNode(pm.Nodes, func(n MenuNode) bool {
		return n.Type == "item" && (strings.Contains(strings.ToLower(n.Label), "sync") || strings.Contains(n.ID, "sync"))
	})
	if !ok {
		dumpDiag(t, "markdb-connect", p)
		t.Fatalf("sync menu item not found in %+v", pm.Nodes)
	}
	if err := m.InvokeMenu(ctx, info.ID, syncNode.ID, Selection{LibraryID: 1}); err != nil {
		dumpDiag(t, "markdb-connect", p)
		t.Fatalf("invoke sync menu: %v", err)
	}

	if !waitUntilOk(2*time.Second, func() bool {
		d, ok := lib.Item(itemID)
		if !ok {
			return false
		}
		for _, tag := range d.Tags {
			if tag == "ObsCite" {
				return true
			}
		}
		return false
	}) {
		dumpDiag(t, "markdb-connect", p)
		t.Fatalf("timeout waiting for ObsCite tag on item")
	}

	itemMenus := m.Menus(ctx, "item", Selection{ItemIDs: []int64{itemID}, LibraryID: 1})
	im, ok := menuByPlugin(itemMenus, info.ID)
	if !ok || len(im.Nodes) == 0 {
		t.Errorf("expected item menu after sync match, got %+v", itemMenus)
	}
	dumpDiag(t, "markdb-connect", p)
}

func TestP0E2EAttanger(t *testing.T) {
	st := openTestStore(t)
	itemID := addItem(t, st, 1, "ATTN0001", "journalArticle", "Attanger E2E Paper")
	lib := NewStoreLibrary(st, 1)

	srcDir := t.TempDir()
	samplePath := filepath.Join(srcDir, "e2e-note.txt")
	if err := os.WriteFile(samplePath, []byte("attanger sample attachment"), 0o644); err != nil {
		t.Fatalf("write sample file: %v", err)
	}

	m, info, _ := installRealE2EPlugin(t, "attanger", lib)
	p, ok := m.Plugin(info.ID)
	if !ok {
		t.Fatal("plugin not running")
	}

	panes := m.PrefPanes(info.ID)
	if len(panes) == 0 {
		t.Fatalf("attanger registered no pref panes")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	v, err := m.OpenPane(ctx, info.ID, panes[0].ID)
	if err != nil {
		t.Fatalf("open pane: %v", err)
	}
	snap, err := v.Snapshot(ctx)
	if err != nil {
		v.Close(ctx)
		t.Fatalf("snapshot pane: %v", err)
	}
	if snap.Tag == "" {
		v.Close(ctx)
		t.Fatal("empty pane snapshot")
	}
	v.Close(ctx)

	setPluginPref(t, p, "zoteroattanger.sourceDir", srcDir)
	setPluginPref(t, p, "zoteroattanger.workMode", "stored")
	setPluginPref(t, p, "zoteroattanger.attachType", "stored")
	setPluginPref(t, p, "zoteroattanger.deleteSourceAfterImport", false)

	itemMenus := m.Menus(ctx, "item", Selection{ItemIDs: []int64{itemID}, LibraryID: 1})
	pm, ok := menuByPlugin(itemMenus, info.ID)
	if !ok {
		dumpDiag(t, "attanger", p)
		t.Fatalf("no item menu for attanger: %+v", itemMenus)
	}
	attachNode, ok := findMenuNode(pm.Nodes, func(n MenuNode) bool {
		return n.ID == "attanger-attach-new-file"
	})
	if !ok {
		dumpDiag(t, "attanger", p)
		t.Fatalf("attanger-attach-new-file not found in %+v", pm.Nodes)
	}
	if err := m.InvokeMenu(ctx, info.ID, attachNode.ID, Selection{ItemIDs: []int64{itemID}, LibraryID: 1}); err != nil {
		dumpDiag(t, "attanger", p)
		t.Fatalf("invoke attach menu: %v", err)
	}

	var attID int64
	if !waitUntilOk(5*time.Second, func() bool {
		for _, id := range lib.ItemIDs() {
			if id == itemID {
				continue
			}
			rec, ok := lib.ItemRecord(id)
			if ok && rec.ItemType == "attachment" && rec.ParentID == itemID {
				attID = id
				return true
			}
		}
		return false
	}) {
		dumpDiag(t, "attanger", p)
		t.Fatalf("timeout waiting for child attachment imported by attanger")
	}
	attData, ok := lib.Item(attID)
	if !ok {
		t.Fatalf("imported attachment %d missing from library", attID)
	}
	if attData.Fields["title"] != "e2e-note.txt" {
		t.Errorf("attachment title = %q, want %q", attData.Fields["title"], "e2e-note.txt")
	}
	dumpDiag(t, "attanger", p)
}

func TestP0E2EPDF2ZH(t *testing.T) {
	var mu sync.Mutex
	var reqBodies []map[string]any
	var downloadHits int
	fakePDF := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/translate":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			mu.Lock()
			reqBodies = append(reqBodies, body)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"success","fileList":["paper-mono.pdf"]}`))
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/translatedFile/"):
			mu.Lock()
			downloadHits++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write(fakePDF)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	st := openTestStore(t)
	itemID := addItem(t, st, 1, "P2ZH0001", "journalArticle", "PDF2ZH E2E Paper")
	srcPDF := filepath.Join(t.TempDir(), "paper.pdf")
	if err := os.WriteFile(srcPDF, fakePDF, 0o644); err != nil {
		t.Fatalf("write pdf: %v", err)
	}
	if _, err := st.AddAttachment(itemID, srcPDF, false); err != nil {
		t.Fatalf("add attachment: %v", err)
	}
	lib := NewStoreLibrary(st, 1)

	m, info, ui := installRealE2EPlugin(t, "pdf2zh", lib)
	p, ok := m.Plugin(info.ID)
	if !ok {
		t.Fatal("plugin not running")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	waitUntil(t, 5*time.Second, "pdf2zh pref pane & menu", func() bool {
		return len(m.PrefPanes(info.ID)) > 0 && len(m.Menus(ctx, "item", Selection{ItemIDs: []int64{itemID}, LibraryID: 1})) > 0
	})

	panes := m.PrefPanes(info.ID)
	v, err := m.OpenPane(ctx, info.ID, panes[0].ID)
	if err != nil {
		t.Fatalf("open pane: %v", err)
	}
	snap, err := v.Snapshot(ctx)
	if err != nil {
		v.Close(ctx)
		t.Fatalf("snapshot pane: %v", err)
	}
	serverInput, ok := matchViewNode(snap, func(n *ViewNode) bool {
		return n.Attrs["id"] == "zotero-prefpane-pdf2zh-new_serverip"
	})
	if !ok {
		v.Close(ctx)
		t.Fatalf("new_serverip input not found in pane")
	}
	if err := v.SetValue(ctx, serverInput.ID, srv.URL, false); err != nil {
		v.Close(ctx)
		t.Fatalf("set serverip: %v", err)
	}
	v.Close(ctx)

	itemMenus := m.Menus(ctx, "item", Selection{ItemIDs: []int64{itemID}, LibraryID: 1})
	pm, ok := menuByPlugin(itemMenus, info.ID)
	if !ok {
		t.Fatalf("no item menu for pdf2zh: %+v", itemMenus)
	}
	transNode, ok := findMenuNode(pm.Nodes, func(n MenuNode) bool {
		return n.ID == "zotero-itemmenu-translate-pdf"
	})
	if !ok {
		t.Fatalf("zotero-itemmenu-translate-pdf not found in %+v", pm.Nodes)
	}
	if err := m.InvokeMenu(ctx, info.ID, transNode.ID, Selection{ItemIDs: []int64{itemID}, LibraryID: 1}); err != nil {
		t.Fatalf("invoke translate-pdf: %v", err)
	}

	waitUntil(t, 5*time.Second, "pdf2zh /translate request or error alert", func() bool {
		mu.Lock()
		hits := len(reqBodies)
		mu.Unlock()
		if hits > 0 && downloadHits > 0 {
			count := 0
			for _, id := range lib.ItemIDs() {
				if rec, ok := lib.ItemRecord(id); ok && rec.ItemType == "attachment" && rec.ParentID == itemID {
					count++
				}
			}
			return count >= 2
		}
		_, _, _, alerts := ui.snapshot()
		return len(alerts) > 0
	})

	_, _, _, alerts := ui.snapshot()
	dumpDiag(t, "pdf2zh", p)
	mu.Lock()
	defer mu.Unlock()
	if len(reqBodies) == 0 {
		t.Fatalf("pdf2zh did not send POST /translate; alerts=%v", alerts)
	}
	if reqBodies[0]["fileName"] != "paper.pdf" {
		t.Errorf("request fileName = %v, want paper.pdf", reqBodies[0]["fileName"])
	}
}

func TestP0E2ETranslate(t *testing.T) {
	var mu sync.Mutex
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/translate" {
			raw, _ := io.ReadAll(r.Body)
			mu.Lock()
			_ = json.Unmarshal(raw, &gotBody)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"translatedText":"测试翻译标题"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	st := openTestStore(t)
	itemID := addItem(t, st, 1, "TRNS0001", "journalArticle", "Hello World Paper")
	lib := NewStoreLibrary(st, 1)

	m, info, _ := installRealE2EPlugin(t, "translate", lib)
	p, ok := m.Plugin(info.ID)
	if !ok {
		t.Fatal("plugin not running")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	panes := m.PrefPanes(info.ID)
	if len(panes) == 0 {
		t.Fatalf("translate registered no pref panes")
	}
	v, err := m.OpenPane(ctx, info.ID, panes[0].ID)
	if err != nil {
		t.Fatalf("open pane: %v", err)
	}
	snap, err := v.Snapshot(ctx)
	if err != nil {
		v.Close(ctx)
		t.Fatalf("snapshot pane: %v", err)
	}
	if snap.Tag == "" {
		v.Close(ctx)
		t.Fatal("empty pane snapshot")
	}
	v.Close(ctx)

	setPluginPref(t, p, "ZoteroPDFTranslate.translateSource", "libretranslate")
	setPluginPref(t, p, "ZoteroPDFTranslate.libretranslate.endpoint", srv.URL)
	setPluginPref(t, p, "ZoteroPDFTranslate.targetLanguage", "zh-CN")

	var pm PluginMenu
	if !waitUntilOk(1500*time.Millisecond, func() bool {
		menus := m.Menus(ctx, "item", Selection{ItemIDs: []int64{itemID}, LibraryID: 1})
		var found bool
		pm, found = menuByPlugin(menus, info.ID)
		return found && len(pm.Nodes) > 0
	}) {
		loadErr := evalPromiseJSON(t, p, `Zotero.PDFTranslate.hooks.onMainWindowLoad(Zotero.getMainWindow())`)
		t.Logf("translate onMainWindowLoad result: %s", loadErr)
		dumpDiag(t, "translate", p)
		t.Fatalf("timeout waiting for translate item menu (onMainWindowLoad=%s)", loadErr)
	}

	transNode, ok := findMenuNode(pm.Nodes, func(n MenuNode) bool {
		return strings.Contains(n.ID, "translate-title") || strings.Contains(strings.ToLower(n.Label), "title") || strings.Contains(n.Label, "标题")
	})
	if !ok {
		dumpDiag(t, "translate", p)
		t.Fatalf("translate title menu not found in %+v", pm.Nodes)
	}
	if err := m.InvokeMenu(ctx, info.ID, transNode.ID, Selection{ItemIDs: []int64{itemID}, LibraryID: 1}); err != nil {
		dumpDiag(t, "translate", p)
		t.Fatalf("invoke translate title: %v", err)
	}

	if !waitUntilOk(5*time.Second, func() bool {
		d, ok := lib.Item(itemID)
		return ok && strings.Contains(d.Fields["extra"], "测试翻译标题")
	}) {
		dumpDiag(t, "translate", p)
		t.Fatalf("timeout waiting for titleTranslation in extra field")
	}

	mu.Lock()
	defer mu.Unlock()
	if gotBody == nil || gotBody["q"] != "Hello World Paper" {
		t.Errorf("request body = %v, want q='Hello World Paper'", gotBody)
	}
	dumpDiag(t, "translate", p)
}

func TestP0E2EJasminum(t *testing.T) {
	st := openTestStore(t)
	itemID := addItem(t, st, 1, "JASM0001", "journalArticle", "中文测试文献")
	if err := st.EditItem(itemID, func(data map[string]any) error {
		data["creators"] = []any{
			map[string]any{"creatorType": "author", "firstName": "三", "lastName": "张"},
		}
		return nil
	}); err != nil {
		t.Fatalf("set creators: %v", err)
	}
	lib := NewStoreLibrary(st, 1)

	m, info, _ := installRealE2EPlugin(t, "jasminum", lib)
	p, ok := m.Plugin(info.ID)
	if !ok {
		t.Fatal("plugin not running")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Wait briefly for un-awaited async onStartup() to settle or abort.
	waitUntilOk(800*time.Millisecond, func() bool {
		return len(m.PrefPanes(info.ID)) > 0 && len(m.Menus(ctx, "item", Selection{ItemIDs: []int64{itemID}, LibraryID: 1})) > 0
	})

	panes := m.PrefPanes(info.ID)
	menus := m.Menus(ctx, "item", Selection{ItemIDs: []int64{itemID}, LibraryID: 1})
	dumpDiag(t, "jasminum", p)

	if len(panes) == 0 {
		t.Fatalf("jasminum registered 0 pref panes (onStartup aborted)")
	}
	pm, ok := menuByPlugin(menus, info.ID)
	if !ok || len(pm.Nodes) == 0 {
		t.Fatalf("jasminum registered no item menu: %+v", menus)
	}
	mergeNode, ok := findMenuNode(pm.Nodes, func(n MenuNode) bool {
		return strings.Contains(n.Label, "合并") || strings.Contains(strings.ToLower(n.Label), "merge")
	})
	if !ok {
		t.Fatalf("jasminum mergeName menu not found in %+v", pm.Nodes)
	}
	if err := m.InvokeMenu(ctx, info.ID, mergeNode.ID, Selection{ItemIDs: []int64{itemID}, LibraryID: 1}); err != nil {
		t.Fatalf("invoke mergeName: %v", err)
	}
	waitUntil(t, 3*time.Second, "creator merged to 张三", func() bool {
		raw, err := st.ItemData(itemID)
		if err != nil {
			return false
		}
		cs, _ := raw["creators"].([]any)
		if len(cs) == 0 {
			return false
		}
		first, _ := cs[0].(map[string]any)
		return first["name"] == "张三" || first["lastName"] == "张三"
	})
}
