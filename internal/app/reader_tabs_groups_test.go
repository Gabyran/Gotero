package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func tabByAtt(t *testing.T, ts *readerTabs, att int64) *readerTab {
	t.Helper()
	for _, tab := range ts.list {
		if tab.att == att {
			return tab
		}
	}
	t.Fatalf("tab %d not open", att)
	return nil
}

func tabGroupOf(t *testing.T, ts *readerTabs, att int64) string {
	t.Helper()
	return tabByAtt(t, ts, att).group
}

func TestTabGroupMembersStayAdjacent(t *testing.T) {
	a, ids := tabsApp(t, 4)
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	g := a.addTabToNewGroup(ts.list[0])
	a.addTabToGroup(ts.list[2], g.ID)
	if got := tabAtts(ts); got[0] != ids[0] || got[1] != ids[2] || got[2] != ids[1] || got[3] != ids[3] {
		t.Fatalf("order after grouping = %v", got)
	}
	a.moveTab(ts.list[2], 1)
	if got := tabAtts(ts); got[0] != ids[0] || got[1] != ids[2] {
		t.Fatalf("ungrouped tab was inserted inside the group: %v", got)
	}
	if tabGroupOf(t, ts, ids[0]) != tabGroupOf(t, ts, ids[2]) {
		t.Fatal("group members lost their group")
	}
}

func TestTabGroupReorderByDraggingTab(t *testing.T) {
	a, ids := tabsApp(t, 3)
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	g := a.addTabsToNewGroup(ts.list[1:])
	if len(a.tabGroupMembers(g.ID)) != 2 {
		t.Fatalf("group has %d tabs", len(a.tabGroupMembers(g.ID)))
	}
	a.moveTab(ts.list[1], 0)
	if got := tabAtts(ts); got[0] != ids[1] || got[1] != ids[2] || got[2] != ids[0] {
		t.Fatalf("group block did not move to the front: %v", got)
	}
}

func TestTabGroupRenameCollapseRemove(t *testing.T) {
	a, ids := tabsApp(t, 3)
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	g := a.addTabToNewGroup(ts.list[0])
	a.addTabToGroup(ts.list[1], g.ID)
	a.renameTabGroup(g.ID, "第一章")
	if g.Name != "第一章" {
		t.Fatalf("group name = %q", g.Name)
	}
	a.toggleTabGroup(g.ID)
	if !g.Collapsed {
		t.Fatal("group did not collapse")
	}
	a.removeTabFromGroup(ts.list[0])
	if ts.list[0].group != "" || len(a.tabGroupMembers(g.ID)) != 1 {
		t.Fatalf("remove from group failed: %v", tabAtts(ts))
	}
	a.removeTabFromGroup(ts.list[1])
	if a.tabGroupByID(g.ID) != nil {
		t.Fatal("empty group was kept")
	}
}

func TestCloseTabGroupClosesMembersAndRemembersThem(t *testing.T) {
	a, ids := tabsApp(t, 4)
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	g := a.addTabsToNewGroup([]*readerTab{ts.list[0], ts.list[1]})
	a.addTabToGroup(ts.list[2], g.ID)
	keep := ts.list[3]
	a.closeTabGroup(g.ID)
	if len(ts.list) != 1 || ts.list[0] != keep {
		t.Fatalf("open tabs after closing group: %v", tabAtts(ts))
	}
	if a.tabGroupByID(g.ID) != nil {
		t.Fatal("closed group still exists")
	}
	if len(ts.recent) != 3 {
		t.Fatalf("recent closed = %d, want 3", len(ts.recent))
	}
	for _, c := range ts.recent {
		if c.group != g.ID || c.groupName != g.Name {
			t.Fatalf("closed entry lost group: %+v", c)
		}
	}
	if ts.cur != keep {
		t.Fatal("closing the active group did not select the remaining tab")
	}
}

func TestTabGroupSessionRestore(t *testing.T) {
	dir := t.TempDir()
	a, ids := sessionApp(t, dir, 3)
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	g := a.addTabsToNewGroup([]*readerTab{ts.list[1], ts.list[2]})
	a.renameTabGroup(g.ID, "文献综述")
	a.toggleTabGroup(g.ID)
	a.selectTab(ts.list[0])
	a.saveTabSession()
	a.closeAllTabs()

	b := openSessionApp(t, dir)
	bs := b.tabs()
	if len(bs.groups) != 1 {
		t.Fatalf("restored %d groups", len(bs.groups))
	}
	bg := bs.groups[0]
	if bg.ID != g.ID || bg.Name != "文献综述" || !bg.Collapsed {
		t.Fatalf("group restored as %+v", bg)
	}
	if len(bs.list) != 3 {
		t.Fatalf("restored %d tabs", len(bs.list))
	}
	grouped := 0
	for _, tab := range bs.list {
		if tab.group == bg.ID {
			grouped++
		}
	}
	if grouped != 2 {
		t.Fatalf("restored %d grouped tabs", grouped)
	}
	if bs.list[1].group != bg.ID || bs.list[2].group != bg.ID {
		t.Fatalf("group members not adjacent after restore: %v", tabAtts(bs))
	}
	if bs.cur == nil || bs.cur.att != ids[0] {
		t.Fatalf("current tab = %+v", bs.cur)
	}
}

func TestVerticalTabRailLayoutAndCollapse(t *testing.T) {
	a, ids := tabsApp(t, 3)
	if err := a.st.SetPref(prefTabsPlacement, "left"); err != nil {
		t.Fatal(err)
	}
	a.openTab(ids[0])
	a.openTab(ids[1])
	g := a.addTabToNewGroup(a.tabs().list[0])
	a.renameTabGroup(g.ID, "古诗")
	tt := newV1Tester(t, a.rootView, 1100, 800)
	wp3bSettle(tt, 6)
	if _, ok := tt.Find("标签列"); !ok {
		t.Fatalf("vertical rail missing: %v", tt.Texts())
	}
	for _, want := range []string{libName, tabName(1), tabName(2), "古诗"} {
		if !tt.HasText(want) {
			t.Fatalf("rail missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("收起标签列"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if !a.st.PrefBool(prefTabsCollapsed, false) {
		t.Fatal("collapse preference not saved")
	}
	if _, ok := tt.Find("展开标签列"); !ok {
		t.Fatal("collapsed rail has no expand button")
	}
	if tt.HasText("关闭标签页") {
		t.Fatal("collapsed rail still shows the close buttons of open tabs")
	}
	if err := tt.Click("展开标签列"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if !tt.HasText(tabName(1)) {
		t.Fatal("expand did not bring tab titles back")
	}
}

func TestVerticalTabRailClickAndDrag(t *testing.T) {
	a, ids := tabsApp(t, 3)
	if err := a.st.SetPref(prefTabsPlacement, "left"); err != nil {
		t.Fatal(err)
	}
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	tt := newV1Tester(t, a.rootView, 1100, 800)
	wp3bSettle(tt, 6)
	if err := tt.Click(tabName(1)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ts.cur != ts.list[0] {
		t.Fatal("rail click did not switch tab")
	}
	from, ok := tt.Find(tabName(3))
	if !ok {
		t.Fatal("no third tab")
	}
	to, ok := tt.Find(tabName(1))
	if !ok {
		t.Fatal("no first tab")
	}
	x0, y0 := from.X+from.W/2, from.Y+from.H/2
	x1, y1 := to.X+to.W/2, to.Y+to.H/2
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	for i := 1; i <= 8; i++ {
		f := float32(i) / 8
		tt.MoveTo(ui.Point{X: x0 + (x1-x0)*f, Y: y0 + (y1-y0)*f})
	}
	tt.Release(ui.Point{X: x1, Y: y1})
	wp3bSettle(tt, 3)
	if got := tabAtts(ts); got[0] != ids[2] {
		t.Fatalf("rail drag did not reorder: %v", got)
	}
	if _, ok := tt.Find("关闭标签页"); !ok {
		t.Fatal("rail tab has no close button")
	}
}

func TestVerticalTabRailGroupCollapseHidesMembers(t *testing.T) {
	a, ids := tabsApp(t, 3)
	if err := a.st.SetPref(prefTabsPlacement, "left"); err != nil {
		t.Fatal(err)
	}
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	g := a.addTabsToNewGroup([]*readerTab{ts.list[0], ts.list[1]})
	a.renameTabGroup(g.ID, "甲组")
	tt := newV1Tester(t, a.rootView, 1100, 800)
	wp3bSettle(tt, 4)
	if !tt.HasText("甲组") {
		t.Fatalf("group header missing: %v", tt.Texts())
	}
	a.toggleTabGroup(g.ID)
	wp3bSettle(tt, 4)
	if tt.HasText(tabName(1)) || tt.HasText(tabName(2)) {
		t.Fatal("collapsed group still shows its tabs")
	}
	if !tt.HasText(tabName(3)) {
		t.Fatal("collapsed group hid other tabs")
	}
	if _, ok := tt.Find("展开标签组"); !ok {
		t.Fatal("collapsed group has no expand control")
	}
}

func TestTabPlacementPreferenceAndSettingsRow(t *testing.T) {
	a := prefsTestApp(t)
	if a.tabsVertical() {
		t.Fatal("tabs are vertical by default")
	}
	if err := a.st.SetPref(prefTabsPlacement, "left"); err != nil {
		t.Fatal(err)
	}
	if !a.tabsVertical() {
		t.Fatal("left placement preference not read")
	}
	a.set.pane = paneReader
	tt := newV1Tester(t, a.settingsView, 760, 900)
	tt.Frame()
	if !tt.HasText("标签页放在") {
		t.Fatalf("settings has no tab placement row: %v", tt.Texts())
	}
	if !tt.HasText("左侧竖排时收成一列图标") {
		t.Fatalf("settings has no collapse toggle: %v", tt.Texts())
	}
}

func TestVerticalTabRailMiddleClickCloses(t *testing.T) {
	a, ids := tabsApp(t, 2)
	if err := a.st.SetPref(prefTabsPlacement, "left"); err != nil {
		t.Fatal(err)
	}
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	tt := newV1Tester(t, a.rootView, 1100, 800)
	wp3bSettle(tt, 4)
	r, ok := tt.Find(tabName(1))
	if !ok {
		t.Fatal("no first tab in the rail")
	}
	pt := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.PressButton(pt, 2, 1)
	tt.Frame()
	tt.CancelPress()
	tt.Frame()
	if len(ts.list) != 2 {
		t.Fatalf("canceled middle-click closed tab: %v", tabAtts(ts))
	}

	// Press middle, move outside, release -> must NOT close tab.
	tt.PressButton(pt, 2, 1)
	tt.Frame()
	out := ui.Point{X: pt.X + 300, Y: pt.Y + 200}
	tt.MoveTo(out)
	tt.Frame()
	tt.ReleaseButton(out, 2)
	tt.Frame()
	if len(ts.list) != 2 {
		t.Fatalf("middle-click released outside closed tab: %v", tabAtts(ts))
	}

	// Normal middle click inside tab -> closes tab.
	r, ok = tt.Find(tabName(1))
	if !ok {
		t.Fatal("tab 1 vanished")
	}
	pt = ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.PressButton(pt, 2, 1)
	tt.Frame()
	tt.ReleaseButton(pt, 2)
	wp3bSettle(tt, 4)
	if len(ts.list) != 1 || ts.list[0].att != ids[1] {
		t.Fatalf("middle click closed the wrong tab: %v", tabAtts(ts))
	}
	if len(ts.recent) != 1 || ts.recent[0].att != ids[0] {
		t.Fatalf("middle closed tab not in the recent list: %+v", ts.recent)
	}
}
