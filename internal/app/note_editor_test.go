package app

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/note"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

const (
	childHTML = `<div data-schema-version="9"><h1>第一条笔记</h1>` + "\n<p>时间与<strong>空间</strong></p>\n</div>"
	tableHTML = `<div data-schema-version="9"><table><tbody><tr><td colspan="2">表格笔记</td></tr></tbody></table></div>`
)

var noteLib = sync.Library{Type: sync.UserLibrary, ID: 1}

func noteTestApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "gotero.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := st.PutObject(ctx, noteLib, typ, &sync.Object{Key: key, Version: 4, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	date := "2024-01-01 00:00:00"
	put(sync.TypeCollection, "COLL0001", map[string]any{"name": "拉美小说"})
	put(sync.TypeItem, "BOOK0001", map[string]any{"itemType": "book", "title": "La casa de los espejos", "dateAdded": date, "dateModified": date, "collections": []any{"COLL0001"}})
	put(sync.TypeItem, "BOOK0002", map[string]any{"itemType": "book", "title": "Ficciones", "dateAdded": date, "dateModified": date})
	put(sync.TypeItem, "NOTE0001", map[string]any{"itemType": "note", "parentItem": "BOOK0001", "note": childHTML, "dateAdded": date, "dateModified": date})
	put(sync.TypeItem, "NOTE0002", map[string]any{"itemType": "note", "note": tableHTML, "dateAdded": date, "dateModified": date})
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.sig().nav.Set("lib")
	a.sig().sideW.Set(220)
	t.Cleanup(a.closeAllTabs)
	a.load()
	return a, path
}

func itemIDByKey(t *testing.T, a *App, key string) int64 {
	t.Helper()
	r, err := a.st.Query(`SELECT id FROM items WHERE key=?`, key)
	if err != nil || !r.Next() {
		t.Fatalf("item %s: %v", key, err)
	}
	return r.Int("id")
}

func storedNote(t *testing.T, a *App, id int64) string {
	t.Helper()
	n, err := a.st.Note(id)
	if err != nil {
		t.Fatal(err)
	}
	return n.HTML
}

func unsynced(t *testing.T, a *App) []string {
	t.Helper()
	keys, err := a.st.UnsyncedKeys(context.Background(), noteLib, sync.TypeItem)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func frames(tt *ui.Tester, n int) {
	for i := 0; i < n; i++ {
		tt.Frame()
	}
}

func TestItemPaneNoteRowOpensEditor(t *testing.T) {
	a, _ := noteTestApp(t)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 1400)
	if err := tt.Click("La casa de los espejos"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if a.ned != nil {
		t.Fatal("editor open for a regular item")
	}
	if !tt.HasText("第一条笔记") {
		t.Fatalf("item pane lacks the note row: %v", tt.Texts())
	}
	if err := tt.Click("第一条笔记"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	child := itemIDByKey(t, a, "NOTE0001")
	if a.ned == nil || a.ned.id != child || a.focusKid != child {
		t.Fatalf("editor %+v focus %d, want note %d", a.ned, a.focusKid, child)
	}
	if err := tt.Click("La casa de los espejos"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if a.ned != nil || a.focusKid != 0 {
		t.Error("returning to the parent keeps the editor")
	}
}

func TestTypingSavesAfterASecond(t *testing.T) {
	a, path := noteTestApp(t)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 900)
	book, child := itemIDByKey(t, a, "BOOK0001"), itemIDByKey(t, a, "NOTE0001")
	a.expandItem(book)
	a.openChildNote(child)
	frames(tt, 2)
	a.ned.focusEditor()
	frames(tt, 2)
	tt.Key(ui.Cmd, ui.KeyUp)
	tt.Type("新的")
	tt.Frame()
	if got := storedNote(t, a, child); got != childHTML {
		t.Fatal("saved before the pause")
	}
	tt.Advance(500 * time.Millisecond)
	tt.Type("开头")
	tt.Advance(700 * time.Millisecond)
	if got := storedNote(t, a, child); got != childHTML {
		t.Fatal("saved while still typing")
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	got := storedNote(t, a, child)
	if !strings.Contains(got, "<h1>新的开头第一条笔记</h1>") || !strings.Contains(got, "<strong>空间</strong>") || !strings.HasPrefix(got, `<div data-schema-version="9">`) {
		t.Fatalf("saved %q", got)
	}
	if keys := unsynced(t, a); len(keys) != 1 || keys[0] != "NOTE0001" {
		t.Errorf("pending sync %v", keys)
	}
	if a.kid[child].Title != "新的开头第一条笔记" {
		t.Errorf("list title %q", a.kid[child].Title)
	}
	if !tt.HasText("新的开头第一条笔记") {
		t.Error("table row keeps the old title")
	}
	a.st.Close()
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a.st = st
	t.Cleanup(func() {
		a.closeAllTabs()
		st.Close()
	})
	if again := storedNote(t, a, child); again != got {
		t.Fatalf("reloaded %q", again)
	}
	r, _ := st.Query(`SELECT title, modified FROM items WHERE id=?`, child)
	if !r.Next() || r.Str("title") != "新的开头第一条笔记" || r.Str("modified") == "2024-01-01 00:00:00" {
		t.Errorf("item row title %q modified %q", r.Str("title"), r.Str("modified"))
	}
	if n := note.Parse(got); n.ReadOnly {
		t.Error("saved note reopens read-only")
	}
}

func editorDocEnd(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		tt.Key(ui.Cmd, ui.KeyDown)
		return
	}
	tt.Key(ui.Cmd, ui.KeyEnd)
}

func editorDocStart(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		tt.Key(ui.Cmd, ui.KeyUp)
		return
	}
	tt.Key(ui.Cmd, ui.KeyHome)
}

func editorSelectToEnd(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		tt.Key(ui.Cmd|ui.Shift, ui.KeyRight)
		return
	}
	tt.Key(ui.Shift, ui.KeyEnd)
}

func TestToolbarFormatsSelection(t *testing.T) {
	a, _ := noteTestApp(t)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 900)
	child := itemIDByKey(t, a, "NOTE0001")
	a.expandItem(itemIDByKey(t, a, "BOOK0001"))
	a.openChildNote(child)
	frames(tt, 2)
	if a.ned == nil {
		t.Fatal("editor did not open")
	}
	a.ned.focusEditor()
	frames(tt, 2)
	editorDocEnd(t, tt)
	tt.Type("x2")
	tt.Key(ui.Shift, ui.KeyLeft)
	for _, label := range []string{"上标", "斜体"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	editorDocStart(t, tt)
	editorSelectToEnd(t, tt)
	if err := tt.Click("有序列表"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(1100 * time.Millisecond)
	tt.Frame()
	got := storedNote(t, a, child)
	for _, want := range []string{"x<em><sup>2</sup></em>", "<ol>\n<li>\n第一条笔记\n</li>\n</ol>"} {
		if !strings.Contains(got, want) {
			t.Errorf("saved note lacks %q:\n%s", want, got)
		}
	}
	if err := tt.Click("清除格式"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(1100 * time.Millisecond)
	tt.Frame()
	if got := storedNote(t, a, child); !strings.Contains(got, "<li>\n第一条笔记\n</li>") {
		t.Errorf("clearing formats dropped the list:\n%s", got)
	}
}

func TestNewStandaloneNote(t *testing.T) {
	a, _ := noteTestApp(t)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 900)
	frames(tt, 2)
	before := len(a.sig().items.Peek())
	if err := tt.Click("新建笔记"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if err := tt.Click("新建独立笔记"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	items := a.sig().items.Peek()
	d := a.sig().detail.Peek()
	if len(items) != before+1 || a.ned == nil || d == nil || d.Type != "note" || a.ned.id != a.sig().selID.Peek() {
		t.Fatalf("rows %d (was %d), editor %+v", len(items), before, a.ned)
	}
	id := a.ned.id
	tt.Type("灵感")
	tt.Advance(1100 * time.Millisecond)
	tt.Frame()
	if got := storedNote(t, a, id); got != `<div data-schema-version="9"><p>灵感</p>`+"\n</div>" {
		t.Fatalf("saved %q", got)
	}
	items = a.sig().items.Peek()
	if !tt.HasText("灵感") || items[a.index[id]].Title != "灵感" {
		t.Errorf("list row title %q", items[a.index[id]].Title)
	}
	a.reload()
	items = a.sig().items.Peek()
	if i, ok := a.index[id]; !ok || items[i].Title != "灵感" || items[i].Type != "note" {
		t.Error("standalone note missing from the reloaded list")
	}
}

func TestNewStandaloneNoteInCollection(t *testing.T) {
	a, _ := noteTestApp(t)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 900)
	frames(tt, 2)
	if err := tt.Click("拉美小说"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	a.addNote(false)
	frames(tt, 2)
	id := a.ned.id
	if _, ok := a.index[id]; !ok {
		t.Fatal("new note not listed in the collection")
	}
	r, _ := a.st.Query(`SELECT count(*) AS n FROM collection_items ci JOIN collections c ON c.id=ci.coll WHERE c.key='COLL0001' AND ci.item=?`, id)
	if !r.Next() || r.Int("n") != 1 {
		t.Error("note not filed in the collection")
	}
}

func TestShortcutAddsChildNote(t *testing.T) {
	a, _ := noteTestApp(t)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 900)
	book := itemIDByKey(t, a, "BOOK0002")
	if err := tt.Click("Ficciones"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyO)
	frames(tt, 3)
	if a.ned == nil || a.ned.parent != book || a.focusKid != a.ned.id || len(a.kids[book]) != 1 {
		t.Fatalf("editor %+v kids %v", a.ned, a.kids[book])
	}
	if !tt.Focused("笔记") {
		t.Error("editor not focused")
	}
	id := a.ned.id
	tt.Type("关于博尔赫斯")
	tt.Advance(1100 * time.Millisecond)
	tt.Frame()
	if a.kid[id].Title != "关于博尔赫斯" || !tt.HasText("关于博尔赫斯") {
		t.Errorf("child row title %q", a.kid[id].Title)
	}
	if got := storedNote(t, a, id); !strings.Contains(got, "<p>关于博尔赫斯</p>") {
		t.Errorf("saved %q", got)
	}
	if err := tt.Click("Ficciones"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	d := a.sig().detail.Peek()
	if d == nil || len(d.Notes) != 1 || d.Notes[0].Title != "关于博尔赫斯" {
		t.Fatalf("parent notes %+v", d)
	}
	rows := len(a.sig().items.Peek())
	a.sig().selID.Set(0)
	a.sig().detail.Set(nil)
	a.addNote(true)
	if len(a.sig().items.Peek()) != rows || len(a.kids[book]) != 1 || !strings.Contains(a.status, "先选择") {
		t.Error("child note created without a parent")
	}
}

func TestUnsupportedNoteStaysUntouched(t *testing.T) {
	a, _ := noteTestApp(t)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 900)
	frames(tt, 2)
	if err := tt.Click("表格笔记"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if a.ned == nil || !a.ned.note.ReadOnly || !tt.HasText("只读") || tt.HasText("加粗") {
		t.Fatalf("editor %+v texts %v", a.ned, tt.Texts())
	}
	a.ned.focusEditor()
	frames(tt, 2)
	tt.Type("改动")
	tt.Advance(1100 * time.Millisecond)
	if err := tt.Click("Ficciones"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := storedNote(t, a, itemIDByKey(t, a, "NOTE0002")); got != tableHTML {
		t.Fatalf("read-only note rewritten: %s", got)
	}
	if keys := unsynced(t, a); len(keys) != 0 {
		t.Errorf("pending sync %v", keys)
	}
}

func TestReadOnlyNoteCanUnlockToEdit(t *testing.T) {
	a, _ := noteTestApp(t)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 900)
	frames(tt, 2)
	if err := tt.Click("表格笔记"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if a.ned == nil || !a.ned.note.ReadOnly || !tt.HasText("转为可编辑") {
		t.Fatalf("expected read-only banner with 转为可编辑, got texts=%v", tt.Texts())
	}
	if err := tt.Click("转为可编辑"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if a.ned.note.ReadOnly || !tt.HasText("加粗") {
		t.Fatalf("note should now be editable; readOnly=%v texts=%v", a.ned.note.ReadOnly, tt.Texts())
	}
	tt.Advance(1100 * time.Millisecond)
	tt.Frame()
	if got := storedNote(t, a, itemIDByKey(t, a, "NOTE0002")); got != tableHTML {
		t.Fatalf("unlocking without editing should not write: %s", got)
	}
	editorDocEnd(t, tt)
	tt.Type("已改")
	tt.Advance(1100 * time.Millisecond)
	tt.Frame()
	if got := storedNote(t, a, itemIDByKey(t, a, "NOTE0002")); !strings.Contains(got, "已改") {
		t.Fatalf("edited unlocked note was not saved: %s", got)
	}
}

func TestLinkCommandInEditor(t *testing.T) {
	a, _ := noteTestApp(t)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 900)
	child := itemIDByKey(t, a, "NOTE0001")
	a.expandItem(itemIDByKey(t, a, "BOOK0001"))
	a.openChildNote(child)
	frames(tt, 2)
	if a.ned == nil {
		t.Fatal("editor did not open")
	}
	a.ned.focusEditor()
	frames(tt, 2)
	tt.Key(ui.Cmd, ui.KeyDown)
	tt.Key(ui.Shift|ui.Alt, ui.KeyLeft)
	tt.Key(ui.Cmd, ui.KeyK)
	frames(tt, 2)
	if !a.ned.linkOpen || a.panel != nil {
		t.Fatalf("⌘K in the editor: link %v, palette %v", a.ned.linkOpen, a.panel != nil)
	}
	a.ned.closeLinkPopover()
	a.ned.focusEditor()
	frames(tt, 3)
	a.openCommands()
	frames(tt, 2)
	if !a.ned.linkOpen || a.panel != nil {
		t.Fatal("menu ⌘K in the editor opened the palette")
	}
	tt.Type("https://example.org/a")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(1100 * time.Millisecond)
	tt.Frame()
	if got := storedNote(t, a, child); !strings.Contains(got, `<a href="https://example.org/a" rel="noopener noreferrer nofollow">`) {
		t.Fatalf("saved %s", got)
	}
}
