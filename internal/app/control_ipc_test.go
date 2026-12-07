package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"gotero/internal/autobib"
	"gotero/internal/control"
	"gotero/internal/ops"
	"gotero/internal/translate/native/search/gbooksisbn"
)

func TestControlIPCLibraryAndDetailHotReload(t *testing.T) {
	a := testApp(t)
	a.startControlServer()
	t.Cleanup(a.stopControlServer)

	// Select ITEMAAAA so we can verify detail cache invalidation + reload.
	var itemAIdx = -1
	for i, row := range a.sig().items.Peek() {
		if row.Title == "雾中的拱门" {
			itemAIdx = i
			break
		}
	}
	if itemAIdx < 0 {
		t.Fatalf("ITEMAAAA not found in initial items: %+v", a.sig().items.Peek())
	}
	a.selectItem(itemAIdx)
	selectedID := a.sig().selID.Peek()
	if d := a.sig().detail.Peek(); d == nil || d.Title != "雾中的拱门" {
		t.Fatalf("unexpected initial detail: %+v", d)
	}

	ctx := context.Background()
	cli, ok := control.Discover(ctx, a.dir)
	if !ok || cli == nil {
		t.Fatalf("control.Discover(%q) failed", a.dir)
	}

	// 1. item.create -> hot-reloads a.sig().items while preserving current selection.
	createRes, err := cli.Exec(ctx, "item.create", json.RawMessage(`{
		"itemType": "journalArticle",
		"title": "热重载新建论文",
		"creators": [{"creatorType": "author", "lastName": "赵", "firstName": "六"}]
	}`), 0)
	if err != nil {
		t.Fatalf("item.create via control IPC: %v", err)
	}
	var created struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(createRes.Data, &created); err != nil || created.Key == "" {
		t.Fatalf("decode item.create response: err=%v raw=%s", err, createRes.Data)
	}
	a.settle()

	foundNewItem := false
	for _, row := range a.sig().items.Peek() {
		if row.Title == "热重载新建论文" {
			foundNewItem = true
			break
		}
	}
	if !foundNewItem {
		t.Fatalf("a.items did not hot-reload after item.create: %+v", a.sig().items.Peek())
	}
	if a.sig().selID.Peek() != selectedID {
		t.Fatalf("selection lost after item.create: got %d, want %d", a.sig().selID.Peek(), selectedID)
	}

	// 2. collection.create -> hot-reloads a.sig().colls.
	if _, err := cli.Exec(ctx, "collection.create", json.RawMessage(`{"name": "热重载新分类"}`), 0); err != nil {
		t.Fatalf("collection.create via control IPC: %v", err)
	}
	a.settle()

	foundColl := false
	for _, c := range a.sig().colls.Peek() {
		if c.Name == "热重载新分类" {
			foundColl = true
			break
		}
	}
	if !foundColl {
		t.Fatalf("a.colls did not hot-reload after collection.create: %+v", a.sig().colls.Peek())
	}

	// 3. tag.add -> hot-reloads a.sig().tags AND forces fresh a.sig().detail for selected item.
	if _, err := cli.Exec(ctx, "tag.add", json.RawMessage(`{
		"itemKeys": ["ITEMAAAA"],
		"tags": ["热重载标签"]
	}`), 0); err != nil {
		t.Fatalf("tag.add via control IPC: %v", err)
	}
	a.settle()

	if !slices.Contains(a.sig().tags.Peek(), "热重载标签") {
		t.Fatalf("a.tags did not hot-reload after tag.add: %v", a.sig().tags.Peek())
	}
	if d := a.sig().detail.Peek(); d == nil || !slices.Contains(d.Tags, "热重载标签") {
		t.Fatalf("a.detail.Tags did not hot-reload after tag.add: %+v", d)
	}

	// 4. item.update -> hot-reloads both a.sig().items and a.sig().detail.Title.
	if _, err := cli.Exec(ctx, "item.update", json.RawMessage(`{
		"key": "ITEMAAAA",
		"fields": {"title": "雾中的拱门（热重载修订版）"}
	}`), 0); err != nil {
		t.Fatalf("item.update via control IPC: %v", err)
	}
	a.settle()

	foundUpdatedTitle := false
	for _, row := range a.sig().items.Peek() {
		if row.ID == selectedID && row.Title == "雾中的拱门（热重载修订版）" {
			foundUpdatedTitle = true
			break
		}
	}
	if !foundUpdatedTitle {
		t.Fatalf("a.items did not hot-reload updated title: %+v", a.sig().items.Peek())
	}
	if d := a.sig().detail.Peek(); d == nil || d.Title != "雾中的拱门（热重载修订版）" {
		t.Fatalf("a.detail did not hot-reload updated title: %+v", d)
	}

	// 5. stopControlServer -> Discover returns false and control.json is cleaned up.
	a.stopControlServer()
	if _, ok := control.Discover(ctx, a.dir); ok {
		t.Fatal("control.Discover still returned true after stopControlServer()")
	}
	if _, err := os.Stat(filepath.Join(a.dir, "control.json")); !os.IsNotExist(err) {
		t.Fatalf("control.json still exists or unexpected stat error: %v", err)
	}
}

func TestControlIPCReaderAnnotationsAndPDFRewrittenHotReload(t *testing.T) {
	a := testApp(t)
	t.Cleanup(a.closeAllTabs)

	attID, err := a.st.ItemIDByKey(1, "ATTAAAAA")
	if err != nil || attID == 0 {
		t.Fatalf("lookup ATTAAAAA: id=%d err=%v", attID, err)
	}
	a.openAttachment(attID, "application/pdf")
	if len(a.tabs().list) == 0 {
		t.Fatal("expected reader tab to open for ATTAAAAA")
	}
	tab := a.tabs().list[0]
	a.selectTab(tab)
	if tab.r == nil {
		t.Fatal("expected nativeReader loaded on tab")
	}
	if len(tab.r.annots) != 0 {
		t.Fatalf("expected 0 initial annotations, got %d", len(tab.r.annots))
	}

	a.startControlServer()
	t.Cleanup(a.stopControlServer)

	ctx := context.Background()
	cli, ok := control.Discover(ctx, a.dir)
	if !ok {
		t.Fatal("control.Discover failed")
	}

	// 1. annotation.create -> AnnotationsKeys triggers tab.r.loadAnnotations().
	if _, err := cli.Exec(ctx, "annotation.create", json.RawMessage(`{
		"attachmentKey": "ATTAAAAA",
		"type": "highlight",
		"text": "热重载高亮",
		"comment": "来自控制通道的批注",
		"position": {"pageIndex": 0, "rects": [[72, 700, 200, 716]]}
	}`), 0); err != nil {
		t.Fatalf("annotation.create via control IPC: %v", err)
	}
	a.settle()

	if len(tab.r.annots) != 1 || tab.r.annots[0].Comment != "来自控制通道的批注" {
		t.Fatalf("open reader tab did not hot-reload annotations: %+v", tab.r.annots)
	}

	// 2. pdf.outline.apply -> PDFRewrittenKeys triggers tab.r.reopenDocument().
	if _, err := cli.Exec(ctx, "pdf.outline.apply", json.RawMessage(`{
		"key": "ATTAAAAA",
		"items": [{"title": "第一章 热重载目录", "page": 1, "depth": 0}]
	}`), 0); err != nil {
		t.Fatalf("pdf.outline.apply via control IPC: %v", err)
	}
	a.settle()

	if len(tab.r.outline) != 1 || tab.r.outline[0].Title != "第一章 热重载目录" {
		t.Fatalf("open reader tab did not reopen rewritten PDF outline: %+v", tab.r.outline)
	}
	if len(tab.r.annots) != 1 {
		t.Fatalf("open reader tab lost annotations after reopenDocument: %+v", tab.r.annots)
	}
}

func TestControlIPCPrefsAndSyncGuard(t *testing.T) {
	a := testApp(t)
	var appliedThemes []mygo.ThemeSource
	a.set.applyTheme = func(src mygo.ThemeSource) {
		appliedThemes = append(appliedThemes, src)
	}
	t.Cleanup(func() {
		gbooksisbn.APIKey = nil
	})

	a.startControlServer()
	t.Cleanup(a.stopControlServer)

	ctx := context.Background()
	cli, ok := control.Discover(ctx, a.dir)
	if !ok {
		t.Fatal("control.Discover failed")
	}

	if _, err := cli.Exec(ctx, "prefs.set", json.RawMessage(`{
		"key": "search.googleBooksKey",
		"value": "ipc-gb-key"
	}`), 0); !errors.Is(err, ops.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for protected googleBooksKey, got: %v", err)
	}
	if _, err := cli.Exec(ctx, "prefs.set", json.RawMessage(`{
		"key": "general.colorScheme",
		"value": "dark"
	}`), 0); err != nil {
		t.Fatalf("prefs.set colorScheme: %v", err)
	}
	a.settle()

	if !slices.Contains(appliedThemes, mygo.ThemeDark) {
		t.Fatalf("applyColorScheme did not hot-reload dark theme: %v", appliedThemes)
	}

	// sync.run when WebDAV is disabled returns a friendly explanation instead of crashing or silently claiming completion.
	_, err := cli.Exec(ctx, "sync.run", json.RawMessage(`{}`), 0)
	if err == nil || !strings.Contains(err.Error(), "WebDAV") {
		t.Fatalf("expected friendly WebDAV explanation error, got: %v", err)
	}
}

func TestControlIPCAutoBibKick(t *testing.T) {
	a := testApp(t)
	a.startAutoBib()
	t.Cleanup(a.stopAutoBib)

	bibPath := filepath.Join(t.TempDir(), "refs.bib")
	if err := autobib.Save(a.st, []autobib.Target{{
		ID:        "t1",
		Path:      bibPath,
		Format:    autobib.FormatBibTeX,
		LibraryID: 1,
		ScopeName: "我的文库",
	}}); err != nil {
		t.Fatal(err)
	}

	// Trigger AutoBibDirty directly via applyOpsChanges; Kick() should write bibPath promptly without waiting for the 5s quiet window.
	a.applyOpsChanges(ops.ChangeSet{AutoBibDirty: true})
	a.settle()

	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(bibPath); err == nil && strings.Contains(string(raw), "雾中的拱门") {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("autobib target %s was not immediately written after AutoBibDirty kick", bibPath)
}

func TestControlIPCDetachForMigrationNoRace(t *testing.T) {
	a := testApp(t)
	a.startControlServer()
	t.Cleanup(a.stopControlServer)

	ctx := context.Background()
	cli, ok := control.Discover(ctx, a.dir)
	if !ok {
		t.Fatal("control.Discover failed")
	}

	// Hammer control IPC while detaching for migration to verify zero data race on a.st / a.ctrl.
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		for {
			select {
			case <-stopCh:
				return
			default:
				_, _ = cli.Exec(ctx, "library.stats", json.RawMessage(`{}`), 0)
			}
		}
	}()

	time.Sleep(20 * time.Millisecond)
	if err := a.detachForMigration(); err != nil {
		t.Fatalf("detachForMigration: %v", err)
	}
	close(stopCh)
	<-doneCh

	if _, alive := control.Discover(ctx, a.dir); alive {
		t.Fatal("control server must not remain discoverable after detachForMigration")
	}

	if err := a.reopenAfterMigration(); err != nil {
		t.Fatalf("reopenAfterMigration: %v", err)
	}
	a.startControlServer()
	cli2, ok := control.Discover(ctx, a.dir)
	if !ok {
		t.Fatal("control.Discover failed after reopenAfterMigration")
	}
	if _, err := cli2.Exec(ctx, "library.stats", json.RawMessage(`{}`), 0); err != nil {
		t.Fatalf("library.stats after reopen: %v", err)
	}
}
