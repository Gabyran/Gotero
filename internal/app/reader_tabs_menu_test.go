package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
)

func tabMenuOpen(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.RightClick(label); err != nil {
		t.Fatalf("right click %s: %v", label, err)
	}
	wp3bSettle(tt, 2)
}

func menuHas(t *testing.T, tt *ui.Tester, label string) bool {
	t.Helper()
	if tt.HasText(label) {
		return true
	}
	_, ok := tt.Find(label)
	return ok
}

func sessionAppAt(t *testing.T, dir string, st *store.Store) *App {
	t.Helper()
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.sig().nav.Set("lib")
	a.sig().sideW.Set(220)
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		return demoReaderFor(t, st, tab.key, 12, nil), nil
	}
	t.Cleanup(a.closeAllTabs)
	a.load()
	return a
}

func openSessionApp(t *testing.T, dir string) *App {
	t.Helper()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return sessionAppAt(t, dir, st)
}

func sessionApp(t *testing.T, dir string, n int) (*App, []int64) {
	t.Helper()
	path := filepath.Join(dir, "gotero.db")
	st := fixtureStore(t, path, n)
	t.Cleanup(func() { st.Close() })
	a := sessionAppAt(t, dir, st)
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		return demoReaderFor(t, st, tab.key, 12, nil), nil
	}
	t.Cleanup(a.closeAllTabs)
	for i := 1; i <= n; i++ {
		file := filepath.Join(dir, "storage", fmt.Sprintf("ATT%05d", i), fmt.Sprintf("libro%d.pdf", i))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("%PDF-1.4"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var ids []int64
	for i := 1; i <= n; i++ {
		ids = append(ids, itemID(t, a.st, fmt.Sprintf("ATT%05d", i)))
	}
	return a, ids
}

func TestTabSessionSavesAndRestores(t *testing.T) {
	if !wp3aActive() {
		needsWP(t, "WP-3a", "nativeReader")
	}
	dir := t.TempDir()
	a, ids := sessionApp(t, dir, 3)
	ts := a.tabs()
	tt := newV1Tester(t, a.rootView, 1240, 800)
	pages := []int{3, 5, 7}
	for i, id := range ids {
		a.openTab(id)
		wp3bSettle(tt, 4)
		ts.list[i].r.jumpTo(pages[i])
		wp3bSettle(tt, 3)
	}
	a.selectTab(ts.list[1])
	wp3bSettle(tt, 3)
	if got := ts.list[1].r.currentPage(); got != 5 {
		t.Fatalf("page before quitting %d", got)
	}
	a.closeAllTabs()

	b := openSessionApp(t, dir)
	bs := b.tabs()
	if len(bs.list) != 3 {
		t.Fatalf("restored %d tabs", len(bs.list))
	}
	if bs.cur == nil || bs.cur.att != ids[1] {
		t.Fatalf("current tab not restored: %+v", bs.cur)
	}
	if bs.cur.r != nil || b.tabPainted {
		t.Fatal("restore opened the file before the first frame")
	}
	ttb := newV1Tester(t, b.rootView, 1240, 800)
	wp3bSettle(ttb, 6)
	if !b.tabPainted {
		t.Fatal("the placeholder was never painted")
	}
	if bs.cur.r == nil {
		t.Fatal("current tab never opened")
	}
	if got := bs.cur.r.currentPage(); got != 5 {
		t.Fatalf("current page %d, want the last page read (5)", got)
	}
	for _, tab := range bs.list {
		if tab.att != ids[1] && tab.r != nil {
			t.Fatalf("inactive tab %d opened its file", tab.att)
		}
	}
	b.selectTab(bs.list[2])
	wp3bSettle(ttb, 4)
	if got := bs.list[2].r.currentPage(); got != 7 {
		t.Fatalf("lazy tab restored page %d, want 7", got)
	}
}

func TestTabSessionSkipsMissingAttachments(t *testing.T) {
	dir := t.TempDir()
	a, ids := sessionApp(t, dir, 3)
	for _, id := range ids {
		a.openTab(id)
	}
	a.saveTabSession()

	if err := a.st.Exec(`UPDATE items SET deleted=1 WHERE id=?`, ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "storage", "ATT00003", "libro3.pdf")); err != nil {
		t.Fatal(err)
	}
	b := openSessionApp(t, dir)
	bs := b.tabs()
	ttb := newV1Tester(t, b.rootView, 1240, 800)
	wp3bSettle(ttb, 6)
	if len(bs.list) != 1 || bs.list[0].att != ids[1] {
		t.Fatalf("restored tabs %+v", bs.list)
	}
}

func TestTabContextMenuOperations(t *testing.T) {
	a, ids := tabsApp(t, 3)
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	tt := newV1Tester(t, a.rootView, 1240, 800)
	wp3bSettle(tt, 4)

	tabMenuOpen(t, tt, tabName(2))
	for _, want := range []string{"在文库中显示", "移动标签", "标签组", "关闭", "关闭其他标签页", "重新打开已关闭的标签页"} {
		if !menuHas(t, tt, want) {
			t.Fatalf("menu missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("标签组"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if err := tt.Click("加入新组"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if len(ts.groups) != 1 || ts.list[1].group == "" {
		t.Fatalf("group not created from menu: %+v", ts.groups)
	}

	tabMenuOpen(t, tt, tabName(2))
	if err := tt.Click("关闭其他标签页"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if len(ts.list) != 1 || ts.list[0].att != ids[1] {
		t.Fatalf("close others kept %v", tabAtts(ts))
	}

	tabMenuOpen(t, tt, tabName(2))
	if err := tt.Click("重新打开已关闭的标签页"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 4)
	if len(ts.list) != 3 {
		t.Fatalf("undo close restored %d tabs, want 3", len(ts.list))
	}
}
