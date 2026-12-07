package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTabManagerSearchByTitleAndAuthor(t *testing.T) {
	a, ids := tabsApp(t, 3)
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	for _, tab := range ts.list {
		if strings.TrimSpace(tab.author) == "" {
			t.Fatalf("tab %d has no author", tab.att)
		}
	}
	ts.mgr.query = "Libro 2"
	rows := a.tabManagerRows()
	var tabs int
	for _, r := range rows {
		if r.kind == mgrRowTab {
			tabs++
			if !strings.Contains(r.tab.title, "Libro 2") {
				t.Fatalf("search returned %q", r.tab.title)
			}
		}
	}
	if tabs != 1 {
		t.Fatalf("title search returned %d tabs", tabs)
	}
	ts.mgr.query = ts.list[0].author
	if got := len(a.tabManagerRows()); got != len(ts.list) {
		t.Fatalf("author search returned %d rows, want %d", got, len(ts.list))
	}
	ts.mgr.query = "不存在的标题"
	if rows := a.tabManagerRows(); len(rows) != 0 {
		t.Fatalf("unmatched search returned %d rows", len(rows))
	}
}

func TestTabManagerBatchClose(t *testing.T) {
	a, ids := tabsApp(t, 3)
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	ts.mgr.picked = map[int64]bool{ids[0]: true, ids[2]: true}
	tt := newV1Tester(t, a.tabManagerView, 720, 560)
	wp3bSettle(tt, 3)
	if !tt.HasText("已选 2 个") {
		t.Fatalf("selection count missing: %v", tt.Texts())
	}
	if err := tt.Click("关闭选中"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if len(ts.list) != 1 || ts.list[0].att != ids[1] {
		t.Fatalf("tabs after batch close: %v", tabAtts(ts))
	}
	if len(ts.recent) != 2 {
		t.Fatalf("recent closed = %d, want 2", len(ts.recent))
	}
	if len(ts.mgr.picked) != 0 {
		t.Fatal("selection was kept after closing")
	}
}

func TestTabManagerSelectionCreatesGroup(t *testing.T) {
	a, ids := tabsApp(t, 3)
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	ts.mgr.picked = map[int64]bool{ids[1]: true, ids[2]: true}
	tt := newV1Tester(t, a.tabManagerView, 720, 560)
	wp3bSettle(tt, 3)
	if err := tt.Click("新建组"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if len(ts.groups) != 1 {
		t.Fatalf("groups = %d", len(ts.groups))
	}
	if got := len(a.tabGroupMembers(ts.groups[0].ID)); got != 2 {
		t.Fatalf("group has %d tabs", got)
	}
	if ts.list[1].group == "" || ts.list[2].group == "" {
		t.Fatalf("selected tabs were not grouped: %v", tabAtts(ts))
	}
}

func TestTabManagerRestoresRecentlyClosed(t *testing.T) {
	a, ids := tabsApp(t, 2)
	ts := a.tabs()
	a.openTab(ids[0])
	a.openTab(ids[1])
	a.closeTab(ts.list[0])
	if len(ts.recent) != 1 {
		t.Fatalf("recent closed = %d", len(ts.recent))
	}
	tt := newV1Tester(t, a.tabManagerView, 720, 560)
	wp3bSettle(tt, 3)
	if !tt.HasText("最近关闭") {
		t.Fatalf("recent section missing: %v", tt.Texts())
	}
	if err := tt.Click("找回"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 6)
	if len(ts.list) != 2 {
		t.Fatalf("tab not reopened: %v", tabAtts(ts))
	}
	if len(ts.recent) != 0 {
		t.Fatal("reopened tab is still in the recent list")
	}
}

func TestRecentClosedKeepsTwentyNewest(t *testing.T) {
	a, _ := tabsApp(t, 1)
	ts := a.tabs()
	for i := int64(1); i <= 25; i++ {
		a.pushRecentClosed([]closedTab{{att: i, key: "K" + string(rune('A'+i)), title: "t"}})
	}
	if len(ts.recent) != maxRecentClosed {
		t.Fatalf("recent = %d, want %d", len(ts.recent), maxRecentClosed)
	}
	if ts.recent[0].att != 6 || ts.recent[len(ts.recent)-1].att != 25 {
		t.Fatalf("recent order: first %d last %d", ts.recent[0].att, ts.recent[len(ts.recent)-1].att)
	}
	a.pushRecentClosed([]closedTab{{att: 10, title: "again"}})
	if len(ts.recent) != maxRecentClosed {
		t.Fatalf("recent grew to %d", len(ts.recent))
	}
	if ts.recent[len(ts.recent)-1].att != 10 {
		t.Fatal("reclosed tab did not move to the newest slot")
	}
	if got := len(a.tabManagerRecent()); got != maxRecentClosed {
		t.Fatalf("manager shows %d recent tabs", got)
	}
}

func TestTabManagerScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_TAB_SHOTS") == "" {
		t.Skip("set GOTERO_TAB_SHOTS=1 to write screenshots")
	}
	a, ids := tabsApp(t, 4)
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	g := a.addTabsToNewGroup([]*readerTab{ts.list[1], ts.list[2]})
	a.renameTabGroup(g.ID, "文献综述")
	a.closeTab(ts.list[3])
	if err := a.st.SetPref(prefTabsPlacement, "left"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rail := newV1Tester(t, a.rootView, 1100, 800)
	wp3bSettle(rail, 5)
	wp3bWriteShot(t, rail, filepath.Join(dir, "tab-rail-vertical.png"))
	if !rail.HasText("文献综述") {
		t.Fatalf("rail screenshot lacks the group: %v", rail.Texts())
	}
	groupRect, ok := rail.Find("文献综述")
	if !ok || groupRect.X > 220 {
		t.Fatalf("group header is not in the left rail: %+v %v", groupRect, ok)
	}
	if _, ok := rail.Find(tabName(2)); !ok {
		t.Fatal("rail screenshot lacks a grouped tab")
	}
	t.Logf("rail group header at %+v, window 1100x800", groupRect)
	ts.mgr.picked = map[int64]bool{ids[0]: true}
	mgr := newV1Tester(t, a.tabManagerView, 720, 560)
	wp3bSettle(mgr, 4)
	wp3bWriteShot(t, mgr, filepath.Join(dir, "tab-manager.png"))
	if !mgr.HasText("最近关闭") {
		t.Fatalf("manager screenshot lacks sections: %v", mgr.Texts())
	}
	if r, ok := mgr.Find("最近关闭"); !ok || r.Y < 200 {
		t.Fatalf("recent section missing from the manager body: %+v %v", r, ok)
	} else {
		t.Logf("manager recent section at %+v, window 720x560", r)
	}
	if r, ok := mgr.Find("关闭选中"); !ok || r.W < 10 {
		t.Fatalf("batch close button missing: %+v %v", r, ok)
	}
	for _, name := range []string{"tab-rail-vertical.png", "tab-manager.png"} {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err != nil || fi.Size() < 1000 {
			t.Fatalf("screenshot %s missing or tiny: %v %v", name, fi, err)
		}
	}
}

func TestTabManagerAddsSelectionToExistingGroup(t *testing.T) {
	a, ids := tabsApp(t, 3)
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	g := a.addTabToNewGroup(ts.list[0])
	a.renameTabGroup(g.ID, "已存在的组")
	ts.mgr.picked = map[int64]bool{ids[1]: true}
	tt := newV1Tester(t, a.tabManagerView, 720, 560)
	wp3bSettle(tt, 3)
	if err := tt.Click("加入组"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if got := len(a.tabGroupMembers(g.ID)); got != 2 {
		t.Fatalf("group members = %d, want 2", got)
	}
	if ts.list[1].group != g.ID {
		t.Fatalf("picked tab was not added: %v", tabAtts(ts))
	}
	ts.mgr.picked = map[int64]bool{ids[1]: true}
	ts.mgr.bump()
	tt.Frame()
	if err := tt.Click("移出组"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if got := len(a.tabGroupMembers(g.ID)); got != 1 {
		t.Fatalf("group members after removal = %d", got)
	}
}

func TestTabManagerRowClickSwitches(t *testing.T) {
	a, ids := tabsApp(t, 3)
	ts := a.tabs()
	a.openTab(ids[0])
	a.openTab(ids[1])
	a.openTab(ids[2])
	tt := newV1Tester(t, a.tabManagerView, 720, 560)
	wp3bSettle(tt, 3)
	r, ok := tt.Find(tabName(1))
	if !ok {
		t.Fatal("row missing")
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	wp3bSettle(tt, 3)
	if ts.cur == nil || ts.cur.att != ids[0] {
		t.Fatalf("row click selected %v", ts.cur)
	}
}
