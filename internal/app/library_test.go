package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

var testLib = sync.Library{Type: sync.UserLibrary, ID: 1}

type libFixture struct {
	t    *testing.T
	dir  string
	a    *App
	tt   *ui.Tester
	coll map[string]int64
	item map[string]int64
}

func newLibFixture(t *testing.T) *libFixture {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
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
	put(sync.TypeCollection, "POESIA01", map[string]any{"name": "Poesía", "parentCollection": false})
	put(sync.TypeCollection, "NOVELA01", map[string]any{"name": "Novela", "parentCollection": false})
	put(sync.TypeCollection, "POSGUE01", map[string]any{"name": "Posguerra", "parentCollection": "POESIA01"})
	books := []struct{ key, title, last string }{
		{"ITEMAAAA", "Arco de la niebla", "Casal"},
		{"ITEMBBBB", "Bajo la niebla", "Berrío"},
		{"ITEMCCCC", "Cantos de la orilla", "Peñalba"},
		{"ITEMDDDD", "Discurso de la lluvia", "Elguera"},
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
	put(sync.TypeItem, "NOTEAAAA", map[string]any{"itemType": "note", "parentItem": "ITEMAAAA", "note": "<p>Leído en 2020</p>"})
	put(sync.TypeItem, "ATTAAAAA", map[string]any{"itemType": "attachment", "parentItem": "ITEMAAAA", "linkMode": "imported_file",
		"title": "Arco de la niebla.pdf", "contentType": "application/pdf", "filename": "arde.pdf"})
	os.MkdirAll(filepath.Join(dir, "storage", "ATTAAAAA"), 0o755)
	os.WriteFile(filepath.Join(dir, "storage", "ATTAAAAA", "arde.pdf"), []byte("%PDF-1.4"), 0o644)
	st.Close()
	f := &libFixture{t: t, dir: dir}
	f.open()
	return f
}

func (f *libFixture) open() {
	t := f.t
	t.Helper()
	st, err := store.Open(filepath.Join(f.dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	f.a = &App{dir: f.dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	f.a.load()
	f.tt = newV1Tester(t, f.a.mainTestView, 1240, 780)
	f.tt.Frame()
	f.coll, f.item = map[string]int64{}, map[string]int64{}
	r, err := st.Query(`SELECT id, key FROM collections`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		f.coll[r.Str("key")] = r.Int("id")
	}
	r, err = st.Query(`SELECT id, key FROM items`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		f.item[r.Str("key")] = r.Int("id")
	}
}

func (f *libFixture) reopen() {
	f.a.st.Close()
	f.open()
}

func (f *libFixture) click(s string) {
	f.t.Helper()
	if err := f.tt.Click(s); err != nil {
		f.t.Fatalf("click %q: %v; texts %v", s, err, f.tt.Texts())
	}
}

func (f *libFixture) clickWith(mods ui.Modifiers, s string) {
	f.t.Helper()
	if err := clickWith(f.tt, mods, s); err != nil {
		f.t.Fatalf("click %q: %v", s, err)
	}
}

func (f *libFixture) rightClickLibraryRoot() {
	f.t.Helper()
	tree, ok := f.tt.Find("分类")
	if !ok {
		f.t.Fatal("no sidebar tree")
	}
	f.tt.RightClickAt(ui.Point{X: tree.X + 30, Y: tree.Y + 12})
	f.tt.Frame()
}

func (f *libFixture) rightClick(s string) {
	f.t.Helper()
	if err := f.tt.RightClick(s); err != nil {
		f.t.Fatalf("right click %q: %v", s, err)
	}
	f.tt.Frame()
}

func (f *libFixture) keys(keys ...ui.Key) {
	for _, k := range keys {
		f.tt.Key(0, k)
		f.tt.Frame()
	}
}

func (f *libFixture) query(q string, args ...any) []string {
	f.t.Helper()
	r, err := f.a.st.Query(q, args...)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for r.Next() {
		out = append(out, r.Str("v"))
	}
	return out
}

func (f *libFixture) collItems(key string) []string {
	return f.query(`SELECT i.key AS v FROM collection_items ci JOIN items i ON i.id=ci.item JOIN collections c ON c.id=ci.coll WHERE c.key=? ORDER BY i.key`, key)
}

func (f *libFixture) deleted() []string {
	return f.query(`SELECT key AS v FROM items WHERE deleted=1 ORDER BY key`)
}

func (f *libFixture) unsynced() []string {
	return f.query(`SELECT key AS v FROM sync_object WHERE synced=0 ORDER BY key`)
}

func (f *libFixture) find(s string) ui.Rect {
	f.t.Helper()
	r, ok := f.tt.Find(s)
	if !ok {
		f.t.Fatalf("no %q", s)
	}
	return r
}

func (f *libFixture) drag(from, to string) {
	f.t.Helper()
	dst := f.find(to)
	f.dragTo(from, dst.X+10, dst.Y+dst.H/2)
}

func (f *libFixture) dragTo(from string, tx, ty float32) {
	f.t.Helper()
	src := f.find(from)
	x, y := src.X+src.W/2, src.Y+src.H/2
	f.tt.Press(ui.Point{X: x, Y: y}, 0)
	for i := 1; i <= 6; i++ {
		f.tt.MoveTo(ui.Point{X: x + (tx-x)*float32(i)/6, Y: y + (ty-y)*float32(i)/6})
	}
	f.tt.Release(ui.Point{X: tx, Y: ty})
	f.tt.Frame()
}

func TestLibraryNewRenameMoveDeleteCollection(t *testing.T) {
	f := newLibFixture(t)
	f.rightClickLibraryRoot()
	f.click("新建分类…")
	if !f.tt.HasText("创建到：我的文库") {
		t.Fatalf("dialog texts %v", f.tt.Texts())
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type("Ensayo")
	f.click("创建分类")
	if !f.tt.HasText("Ensayo") {
		t.Fatalf("sidebar missing new collection: %v", f.tt.Texts())
	}

	f.rightClick("Novela")
	f.click("新建子分类…")
	if !f.tt.HasText("创建到：Novela") {
		t.Fatalf("subcollection dialog %v", f.tt.Texts())
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type("Realismo")
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()

	f.reopen()
	if got := f.query(`SELECT c.name AS v FROM collections c JOIN collections p ON p.id=c.parent WHERE p.key='NOVELA01'`); !slices.Equal(got, []string{"Realismo"}) {
		t.Fatalf("subcollection %v", got)
	}
	f.a.lv().navOpen.Add(navKey(f.coll["NOVELA01"]))
	f.tt.Frame()
	f.rightClick("Realismo")
	f.click("重命名")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type("Naturalismo")
	f.click("重命名")
	f.rightClick("Naturalismo")
	if err := pickMenu(f.tt, "移动到", "我的文库"); err != nil {
		t.Fatalf("move to top: %v", err)
	}
	f.tt.Frame()
	f.reopen()
	if got := f.query(`SELECT name AS v FROM collections WHERE parent=0 ORDER BY name`); !slices.Equal(got, []string{"Ensayo", "Naturalismo", "Novela", "Poesía"}) {
		t.Fatalf("after rename and move to top %v", got)
	}
	f.rightClick("Naturalismo")
	if err := pickMenu(f.tt, "移动到", "Novela"); err != nil {
		t.Fatalf("move into Novela: %v", err)
	}
	f.tt.Frame()
	f.reopen()
	if got := f.query(`SELECT c.name AS v FROM collections c JOIN collections p ON p.id=c.parent WHERE p.key='NOVELA01'`); !slices.Equal(got, []string{"Naturalismo"}) {
		t.Fatalf("after move into Novela %v", got)
	}

	f.rightClick("Ensayo")
	f.click("删除分类…")
	if !f.tt.HasText("您确定要删除 1 个分类吗？\n这些分类中的条目不会被删除。") && !f.tt.HasText("删除分类") {
		t.Fatalf("delete alert %v", f.tt.Texts())
	}
	f.click("删除")
	if f.tt.HasText("Ensayo") {
		t.Fatal("deleted collection still shown")
	}
	f.reopen()
	if got := f.query(`SELECT name AS v FROM collections WHERE name='Ensayo'`); len(got) != 0 {
		t.Fatalf("collection kept %v", got)
	}
	if n := len(f.query(`SELECT key AS v FROM sync_object WHERE type='collection' AND synced=0`)); n != 1 {
		t.Fatalf("unsynced collections %d", n)
	}
}

func navKey(id int64) string { return fmt.Sprintf("coll:%d", id) }

func TestLibraryDeleteCollectionWithItems(t *testing.T) {
	f := newLibFixture(t)
	f.rightClick("Poesía")
	f.click("删除分类和条目…")
	if !f.tt.HasText("您确定要删除 1 个分类并删除其中所有条目吗？") {
		t.Fatalf("alert %v", f.tt.Texts())
	}
	f.click("删除")
	f.reopen()
	if got := f.deleted(); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Fatalf("trashed %v", got)
	}
	if got := f.query(`SELECT key AS v FROM collections ORDER BY key`); !slices.Equal(got, []string{"NOVELA01"}) {
		t.Fatalf("collections %v", got)
	}
	if got := f.query(`SELECT key AS v FROM sync_deleted WHERE type='collection' ORDER BY key`); !slices.Equal(got, []string{"POESIA01", "POSGUE01"}) {
		t.Fatalf("deleted log %v", got)
	}
}

func TestLibraryDragItemsAndCollections(t *testing.T) {
	f := newLibFixture(t)
	f.click("Arco de la niebla")
	f.clickWith(ui.Cmd, "Bajo la niebla")
	if f.a.lib.chosen.Len() != 2 || !f.a.libMultiOn() {
		t.Fatalf("multi select %d %v", f.a.lib.chosen.Len(), f.tt.Texts())
	}
	needsWP(t, "WP-4b", "navDrop / rowDrop / tableDrop")
	f.drag("Bajo la niebla", "Novela")
	if got := f.collItems("NOVELA01"); !slices.Equal(got, []string{"ITEMAAAA", "ITEMBBBB"}) {
		t.Fatalf("dropped into Novela %v", got)
	}
	f.drag("Discurso de la lluvia", "Poesía")
	f.reopen()
	if got := f.collItems("POESIA01"); !slices.Equal(got, []string{"ITEMCCCC", "ITEMDDDD"}) {
		t.Fatalf("dropped into Poesía %v", got)
	}
	if got := f.collItems("NOVELA01"); !slices.Equal(got, []string{"ITEMAAAA", "ITEMBBBB"}) {
		t.Fatalf("Novela after reload %v", got)
	}
	if got := f.unsynced(); !slices.Equal(got, []string{"ITEMAAAA", "ITEMBBBB", "ITEMDDDD"}) {
		t.Fatalf("unsynced %v", got)
	}

	f.drag("Novela", "Poesía")
	f.reopen()
	if got := f.query(`SELECT p.key AS v FROM collections c JOIN collections p ON p.id=c.parent WHERE c.key='NOVELA01'`); !slices.Equal(got, []string{"POESIA01"}) {
		t.Fatalf("Novela parent %v", got)
	}
	f.a.lv().navOpen.Add(navKey(f.coll["POESIA01"]))
	f.tt.Frame()
	poesia, novela := f.find("Poesía"), f.find("Novela")
	f.dragTo("Novela", poesia.X+10, poesia.Y+poesia.H/2-(novela.Y-poesia.Y))
	f.reopen()
	if got := f.query(`SELECT parent AS v FROM collections WHERE key='NOVELA01'`); !slices.Equal(got, []string{"0"}) {
		t.Fatalf("Novela back to top %v", got)
	}

	f.click("Bajo la niebla")
	f.drag("Bajo la niebla", "回收站")
	f.reopen()
	if got := f.deleted(); !slices.Equal(got, []string{"ITEMBBBB"}) {
		t.Fatalf("dragged to trash %v", got)
	}
}

func TestLibraryDeleteKeyRules(t *testing.T) {
	f := newLibFixture(t)
	f.click("Poesía")
	f.click("Cantos de la orilla")
	f.tt.Key(0, ui.KeyBackspace)
	if !f.tt.HasText("您确定要从分类中移除所选的条目吗？") {
		t.Fatalf("remove alert %v", f.tt.Texts())
	}
	f.click("移除")
	f.reopen()
	if got := f.collItems("POESIA01"); len(got) != 0 {
		t.Fatalf("still in collection %v", got)
	}
	if got := f.deleted(); len(got) != 0 {
		t.Fatalf("trashed by remove %v", got)
	}

	f.click("Arco de la niebla")
	f.tt.Key(0, ui.KeyBackspace)
	if !f.tt.HasText("您确定要将选中的条目移动到回收站吗？") {
		t.Fatalf("trash alert %v", f.tt.Texts())
	}
	f.click("确定")
	f.reopen()
	if got := f.deleted(); !slices.Equal(got, []string{"ATTAAAAA", "ITEMAAAA", "NOTEAAAA"}) {
		t.Fatalf("trashed with children %v", got)
	}
	if f.tt.HasText("Arco de la niebla") {
		t.Fatal("trashed item still listed")
	}

	f.a.st.AddToCollection(f.coll["NOVELA01"], []int64{f.item["ITEMBBBB"]})
	f.reopen()
	f.click("Novela")
	f.click("Bajo la niebla")
	f.tt.Key(ui.Cmd, ui.KeyBackspace)
	f.click("确定")
	f.reopen()
	if got := f.deleted(); !slices.Contains(got, "ITEMBBBB") {
		t.Fatalf("cmd-backspace in collection %v", got)
	}
}

func TestLibraryTrashView(t *testing.T) {
	f := newLibFixture(t)
	f.a.st.TrashItems([]int64{f.item["ITEMAAAA"], f.item["ITEMBBBB"], f.item["ITEMCCCC"]})
	f.reopen()
	f.click("回收站")
	if !f.tt.HasText("Arco de la niebla") || f.tt.HasText("Discurso de la lluvia") || !f.tt.HasText("清空回收站") {
		t.Fatalf("trash view %v", f.tt.Texts())
	}
	if len(f.a.kids[f.item["ITEMAAAA"]]) != 2 {
		t.Fatalf("trashed children %v", f.a.kids[f.item["ITEMAAAA"]])
	}
	f.rightClick("Arco de la niebla")
	f.click("还原到文库中")
	f.reopen()
	if got := f.deleted(); !slices.Equal(got, []string{"ITEMBBBB", "ITEMCCCC"}) {
		t.Fatalf("after restore %v", got)
	}

	f.click("回收站")
	f.click("Bajo la niebla")
	f.tt.Key(0, ui.KeyBackspace)
	if !f.tt.HasText("您确定要删除所选的条目吗？此操作无法撤销。") {
		t.Fatalf("erase alert %v", f.tt.Texts())
	}
	f.click("确定")
	f.reopen()
	if got := f.query(`SELECT key AS v FROM items WHERE key='ITEMBBBB'`); len(got) != 0 {
		t.Fatal("erased item kept")
	}
	if got := f.query(`SELECT key AS v FROM sync_deleted WHERE type='item'`); !slices.Equal(got, []string{"ITEMBBBB"}) {
		t.Fatalf("deleted log %v", got)
	}

	f.click("回收站")
	f.click("清空回收站")
	f.click("确定")
	f.reopen()
	if got := f.deleted(); len(got) != 0 {
		t.Fatalf("trash not emptied %v", got)
	}
	if f.a.sig().counts.Peek().trash != 0 {
		t.Fatalf("trash count %d", f.a.sig().counts.Peek().trash)
	}
}

func TestLibraryNewItem(t *testing.T) {
	f := newLibFixture(t)
	needsWP(t, "WP-2b", "typeName")
	f.click("Poesía")
	f.click("新建条目")
	for _, want := range []string{"图书", "期刊文章", "更多"} {
		if !f.tt.HasText(want) {
			t.Fatalf("new item menu missing %q: %v", want, f.tt.Texts())
		}
	}
	f.click("期刊文章")
	if f.a.sig().detail.Peek() == nil || f.a.sig().detail.Peek().Type != "journalArticle" {
		t.Fatalf("new item not selected: %+v", f.a.sig().detail.Peek())
	}
	id := f.a.sig().selID.Peek()
	f.reopen()
	got := f.query(`SELECT i.type AS v FROM items i JOIN collection_items ci ON ci.item=i.id JOIN collections c ON c.id=ci.coll WHERE c.key='POESIA01' AND i.id=?`, id)
	if !slices.Equal(got, []string{"journalArticle"}) {
		t.Fatalf("new item in collection %v", got)
	}
	if got := f.query(`SELECT json AS v FROM sync_object WHERE synced=0 AND type='item'`); len(got) != 1 || !strings.Contains(got[0], `"POESIA01"`) {
		t.Fatalf("new item json %v", got)
	}

	f.click("新建条目")
	f.click("更多")
	f.click("信件")
	if f.a.sig().detail.Peek() == nil || f.a.sig().detail.Peek().Type != "letter" || f.a.sig().cur.Peek().id != store.CollAll {
		t.Fatalf("letter %+v %v", f.a.sig().detail.Peek(), f.a.sig().cur.Peek())
	}
}

func TestLibraryAttachAndReveal(t *testing.T) {
	f := newLibFixture(t)
	src := filepath.Join(t.TempDir(), "carta.pdf")
	os.WriteFile(src, []byte("%PDF-1.4"), 0o644)
	f.a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return []string{src}, nil }
	var shown string
	f.a.imp.reveal = func(p string) { shown = p }
	needsWP(t, "WP-2b", "menuCfg")
	f.click("Bajo la niebla")
	f.rightClick("Bajo la niebla")
	f.click("添加附件")
	f.click("附加文件…")
	settleApp(f.a)
	f.tt.Frame()
	f.rightClick("Bajo la niebla")
	f.click("添加附件")
	f.click("附加文件链接…")
	settleApp(f.a)
	f.reopen()
	got := f.query(`SELECT a.link_mode AS v FROM attachments a JOIN items p ON p.id=a.parent WHERE p.key='ITEMBBBB' ORDER BY a.link_mode`)
	if !slices.Equal(got, []string{"imported_file", "linked_file"}) {
		t.Fatalf("attachments %v", got)
	}
	f.a.imp.reveal = func(p string) { shown = p }
	f.rightClick("Arco de la niebla")
	f.click(revealLabel())
	if filepath.Base(shown) != "arde.pdf" {
		t.Fatalf("revealed %q", shown)
	}
}
