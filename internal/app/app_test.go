package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func (a *App) mainTestView() {
	a.useTheme()
	a.langScope(func() {
		ui.Shortcut(ui.Cmd, ui.KeyK, a.openCommands)
		ui.Shortcut(ui.Cmd, ui.KeyF, a.focusSearch)
		ui.Shortcut(ui.Cmd, ui.KeyO, a.openSelected)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(a.mainBody)
		a.searchModals()
	})
}

func needsWP(t *testing.T, wp, what string) {
	t.Helper()
	t.Skipf("等 %s 合入后再开：%s 目前还是空桩", wp, what)
}

func needsEssWrites(t *testing.T, a *App, id int64) {
	t.Helper()
	if len(a.regularIDs([]int64{id})) == 0 {
		needsWP(t, "WP-4b", "regularIDs")
	}
	if setExtraValue("", "k", "v") == "" {
		needsWP(t, "WP-3d", "setExtraValue / extraValue")
	}
}

func settleApp(a *App) {
	for {
		a.imp.wg.Wait()
		a.imp.mu.Lock()
		n := len(a.imp.queue)
		a.imp.mu.Unlock()
		if n == 0 {
			return
		}
		drainV1UI(a)
	}
}

func stepFrames(tt *ui.Tester, rounds int) {
	for i := 0; i < rounds; i++ {
		tt.Frame()
	}
}

func clickWith(tt *ui.Tester, mods ui.Modifiers, label string) error {
	tt.HoldModifiers(mods)
	defer tt.HoldModifiers(0)
	return tt.Click(label)
}

func shownMenu(tt *ui.Tester) []string {
	var out []string
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleMenuItem {
			out = append(out, n.Name)
		}
	}
	return out
}

func shownMenuGroups(tt *ui.Tester) [][]string {
	var groups [][]string
	var cur []string
	for _, n := range tt.AccessAll() {
		switch n.Role {
		case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			cur = append(cur, n.Name)
		case ui.RoleSeparator:
			if len(cur) > 0 {
				groups = append(groups, cur)
				cur = nil
			}
		}
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}
	return groups
}

func pickMenu(tt *ui.Tester, path ...string) error {
	for _, label := range path {
		var at ui.Rect
		found, off := false, false
		for _, n := range tt.AccessAll() {
			if n.Role == ui.RoleMenuItem && n.Name == label {
				at, found, off = n.Bounds, true, n.Disabled
			}
		}
		if !found {
			return fmt.Errorf("no menu item %q among %v", label, shownMenu(tt))
		}
		if off {
			return fmt.Errorf("menu item %q is disabled", label)
		}
		tt.ClickAt(rectMid(at))
		tt.Frame()
	}
	return nil
}

func menuByLabel(items []*mygo.MenuItem, label string) *mygo.MenuItem {
	for _, it := range items {
		if it.Label == label {
			return it
		}
	}
	return nil
}

func rectMid(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }

func emptyApp(t *testing.T) *App {
	t.Helper()
	a := newV1App(t)
	if err := a.st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a.plugins = host
	a.load()
	return a
}

func putColl(t *testing.T, a *App, key, name string) int64 {
	t.Helper()
	if err := a.st.PutObject(context.Background(), testLib, sync.TypeCollection, &sync.Object{Key: key, Version: 1, Data: map[string]any{"key": key, "name": name}}); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	for _, c := range a.sig().colls.Peek() {
		if c.Name == name {
			return c.ID
		}
	}
	t.Fatalf("collection %q not loaded", name)
	return 0
}

func putBook(t *testing.T, a *App, title, last, date string) connector.Item {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "book", Title: title,
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Tomás", LastName: last}},
		Extra:    map[string]any{"date": date},
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return saved[0]
}

func findItem(t *testing.T, st *store.Store, title string) connector.Item {
	t.Helper()
	items, err := st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Data.Title == title {
			return it
		}
	}
	t.Fatalf("no item titled %q", title)
	return connector.Item{}
}

func testApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 10)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		if err := st.PutObject(ctx, testLib, typ, &sync.Object{Key: key, Version: 3, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put(sync.TypeCollection, "POESIA01", map[string]any{"name": "诗歌", "parentCollection": false})
	put(sync.TypeCollection, "NOVELA01", map[string]any{"name": "小说", "parentCollection": false})
	books := []struct{ key, title, last string }{
		{"ITEMAAAA", "雾中的拱门", "张三"},
		{"ITEMBBBB", "海边的灯塔", "李四"},
		{"ITEMCCCC", "旧城的雨", "王五"},
	}
	for _, b := range books {
		data := map[string]any{"itemType": "book", "title": b.title, "date": "1966",
			"creators":    []any{map[string]any{"creatorType": "author", "lastName": b.last, "firstName": "X"}},
			"collections": []any{}, "dateAdded": "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00"}
		if b.key == "ITEMCCCC" {
			data["collections"] = []any{"POESIA01"}
		}
		put(sync.TypeItem, b.key, data)
	}
	put(sync.TypeItem, "NOTEAAAA", map[string]any{"itemType": "note", "parentItem": "ITEMAAAA", "note": "<p>读完于 2020</p>"})
	put(sync.TypeItem, "ATTAAAAA", map[string]any{"itemType": "attachment", "parentItem": "ITEMAAAA", "linkMode": "imported_file",
		"title": "雾中的拱门.pdf", "contentType": "application/pdf", "filename": "paper.pdf"})
	attDir := filepath.Join(dir, "storage", "ATTAAAAA")
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attDir, "paper.pdf"), testPDFBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", sel: -1, hitSel: -1, cmdSel: -1, plugins: host}
	t.Cleanup(func() {
		a.mu.Lock()
		cur := a.st
		a.mu.Unlock()
		if cur != nil && cur != st {
			_ = cur.Close()
		}
	})
	a.load()
	return a
}

func TestChoosingCollectionLoadsItsItems(t *testing.T) {
	a := testApp(t)
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	var target store.Collection
	for _, row := range a.tree() {
		if row.C.Count > 0 {
			target = row.C
			break
		}
	}
	if target.ID == 0 {
		t.Skip("no collection with items")
	}
	if err := tt.Click(target.Name); err != nil {
		t.Fatal(err)
	}
	if a.sig().cur.Peek().id != target.ID {
		t.Fatalf("scope %v, want collection %d", a.sig().cur.Peek(), target.ID)
	}
	if len(a.sig().items.Peek()) != target.Count {
		t.Fatalf("rows %d, want %d", len(a.sig().items.Peek()), target.Count)
	}
	if !tt.HasText(a.sig().items.Peek()[0].Title) {
		t.Errorf("table did not show %q", a.sig().items.Peek()[0].Title)
	}
}

func TestChoosingRowShowsDetail(t *testing.T) {
	a := testApp(t)
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	if len(a.sig().items.Peek()) < 2 {
		t.Skip("few rows")
	}
	row := a.sig().items.Peek()[1]
	if err := tt.Click(row.Title); err != nil {
		t.Fatal(err)
	}
	if a.sig().detail.Peek() == nil || a.sig().detail.Peek().ID != row.ID {
		t.Fatalf("detail %v, want item %d", a.sig().detail.Peek(), row.ID)
	}
	if tt.HasText("未选择条目") {
		t.Error("empty state still shown")
	}
	if !tt.HasText(row.Title) {
		t.Error("detail title missing")
	}
}

func TestQuickSearchFindsChineseTitle(t *testing.T) {
	a := testApp(t)
	tt := newV1Tester(t, a.panelView, 560, 440)
	tt.Type("雾中的拱门")
	tt.Frame()
	if len(a.hits) == 0 {
		t.Fatalf("no hits for 雾中的拱门, query %q", a.sig().query.Peek())
	}
	if !tt.HasText(a.hits[0].Title) {
		t.Errorf("panel does not show %q", a.hits[0].Title)
	}
}

func TestOpeningPDFRowUsesNativeReader(t *testing.T) {
	needsWP(t, "WP-3a", "openAttachment")
	a := testApp(t)
	idx, want := -1, int64(0)
	for i, r := range a.sig().items.Peek() {
		att, ct, err := a.itemAttachment(r.ID)
		if err == nil && ct == "application/pdf" {
			idx, want = i, att
			break
		}
	}
	if idx < 0 {
		t.Skip("no PDF item in My Library")
	}
	var native []int64
	var system []string
	a.openNative = func(id int64) { native = append(native, id) }
	a.openPath = func(p string) error { system = append(system, p); return nil }
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	title := a.sig().items.Peek()[idx].Title
	if err := tt.Click(title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Cmd, ui.KeyO)
	if len(system) != 0 {
		t.Fatalf("system opener called with %v", system)
	}
	if len(native) == 0 {
		t.Fatal("native reader never opened")
	}
	for _, id := range native {
		if id != want {
			t.Fatalf("opened %d, want attachment %d", id, want)
		}
	}
	native = nil
	at, ok := tt.Find(title)
	if !ok {
		t.Fatalf("no row %q", title)
	}
	tt.ClickCount(rectMid(at), 2)
	if len(native) != 1 || len(system) != 0 {
		t.Fatalf("double click: native %v system %v", native, system)
	}
	a.openSelectedExternal()
	if len(system) != 1 {
		t.Fatalf("explicit system open: %v", system)
	}
}

func TestExpandedRowOpensChildAttachment(t *testing.T) {
	needsWP(t, "WP-4b", "attachmentDisplayName")
	a := testApp(t)
	idx, att := -1, int64(0)
	for i, r := range a.sig().items.Peek() {
		for _, k := range a.kids[r.ID] {
			if c := a.kid[k]; !c.Note && c.ContentType == "application/pdf" && c.Title != "" && c.Title != r.Title {
				idx, att = i, k
				break
			}
		}
		if idx >= 0 {
			break
		}
	}
	if idx < 0 {
		t.Skip("no item with a titled PDF child")
	}
	var native []int64
	a.openNative = func(id int64) { native = append(native, id) }
	a.openPath = func(p string) error { t.Fatalf("system opener called with %s", p); return nil }
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	a.choose(a.sig().items.Peek()[idx].ID)
	a.expandItem(a.sig().items.Peek()[idx].ID)
	tt.Frame()
	title := a.kid[att].Title
	if !tt.HasText(title) {
		t.Fatalf("expanded row does not show attachment %q", title)
	}
	if err := tt.Click(title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sig().selID.Peek() != att || a.focusKid != att {
		t.Fatalf("selected %d, want child %d", a.sig().selID.Peek(), att)
	}
	if a.sig().detail.Peek() == nil || a.sig().detail.Peek().ID != att {
		t.Fatalf("item pane shows %v, want the attachment %d", a.sig().detail.Peek(), att)
	}
	tt.Key(ui.Cmd, ui.KeyO)
	if len(native) != 1 || native[0] != att {
		t.Fatalf("opened %v, want attachment %d", native, att)
	}
}
