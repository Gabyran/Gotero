//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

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
	a := &App{dir: dir, st: st, sort: "title", nav: "lib", sideW: 220, sel: -1, hitSel: -1, cmdSel: -1, plugins: host}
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
	tt := ui.NewTester(a.view, 1240, 780)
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
	if a.cur.id != target.ID {
		t.Fatalf("scope %v, want collection %d", a.cur, target.ID)
	}
	if len(a.items) != target.Count {
		t.Fatalf("rows %d, want %d", len(a.items), target.Count)
	}
	if !tt.HasText(a.items[0].Title) {
		t.Errorf("table did not show %q", a.items[0].Title)
	}
}

func TestChoosingRowShowsDetail(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1240, 780)
	if len(a.items) < 2 {
		t.Skip("few rows")
	}
	row := a.items[1]
	if err := tt.Click(row.Title); err != nil {
		t.Fatal(err)
	}
	if a.detail == nil || a.detail.ID != row.ID {
		t.Fatalf("detail %v, want item %d", a.detail, row.ID)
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
	tt := ui.NewTester(a.panelView, 560, 440)
	tt.Type("雾中的拱门")
	tt.Frame()
	if len(a.hits) == 0 {
		t.Fatalf("no hits for 雾中的拱门, query %q", a.query)
	}
	if !tt.HasText(a.hits[0].Title) {
		t.Errorf("panel does not show %q", a.hits[0].Title)
	}
}

func TestOpeningPDFRowUsesNativeReader(t *testing.T) {
	a := testApp(t)
	idx, want := -1, int64(0)
	for i, r := range a.items {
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
	tt := ui.NewTester(a.view, 1240, 780)
	a.sel = idx
	a.selectItem(idx)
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
	title := a.items[idx].Title
	if err := tt.Click(title); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(title); err != nil {
		t.Fatal(err)
	}
	if len(native) != 1 || len(system) != 0 {
		t.Fatalf("double click: native %v system %v", native, system)
	}
	a.openSelectedExternal()
	if len(system) != 1 {
		t.Fatalf("explicit system open: %v", system)
	}
}

func TestExpandedRowOpensChildAttachment(t *testing.T) {
	a := testApp(t)
	idx, att := -1, int64(0)
	for i, r := range a.items {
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
	tt := ui.NewTester(a.view, 1240, 780)
	a.selectItem(idx)
	a.rows.Open.Add(a.items[idx].ID)
	tt.Frame()
	tt.Frame()
	title := a.kid[att].Title
	if !tt.HasText(title) {
		t.Fatalf("expanded row does not show attachment %q", title)
	}
	a.rows.List.ScrollIntoView(a.rowOf(att))
	tt.Frame()
	if err := tt.Click(title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selID != att || a.focusKid != att {
		t.Fatalf("selected %d, want child %d", a.selID, att)
	}
	if a.detail == nil || a.detail.ID != att {
		t.Fatalf("item pane shows %v, want the attachment %d", a.detail, att)
	}
	tt.Key(ui.Cmd, ui.KeyO)
	if len(native) != 1 || native[0] != att {
		t.Fatalf("opened %v, want attachment %d", native, att)
	}
}
