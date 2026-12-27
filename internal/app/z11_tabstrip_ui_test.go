package app

import (
	"fmt"
	"slices"
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
)

func z11TabStripHasCloseInside(tt *ui.Tester, box ui.Rect) bool {
	for _, info := range tt.AccessAll() {
		if info.Name != "关闭标签页" && info.Name != "Close Tab" {
			continue
		}
		cx := info.Bounds.X + info.Bounds.W/2
		cy := info.Bounds.Y + info.Bounds.H/2
		if cx >= box.X && cx <= box.X+box.W && cy >= box.Y && cy <= box.Y+box.H {
			return true
		}
	}
	return false
}

func z11TabStripHasStaticTextInside(tt *ui.Tester, box ui.Rect, text string) bool {
	for _, info := range tt.AccessAll() {
		if info.Role != ui.RoleText || info.Name != text {
			continue
		}
		cx := info.Bounds.X + info.Bounds.W/2
		cy := info.Bounds.Y + info.Bounds.H/2
		if cx >= box.X && cx <= box.X+box.W && cy >= box.Y && cy <= box.Y+box.H {
			return true
		}
	}
	return false
}

func z11TabStripMenuAccess(tt *ui.Tester, name string) (ui.AccessInfo, bool) {
	for _, info := range tt.AccessAll() {
		if (info.Role == ui.RoleMenuItem || info.Role == ui.RoleMenuItemCheckBox || info.Role == ui.RoleMenuItemRadio) && info.Name == name {
			return info, true
		}
	}
	return ui.AccessInfo{}, false
}

func z11TabStripHasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func TestZ11TabStripPinnedVisualsAccessibilityAndOrdering(t *testing.T) {
	env := z11TabStripNewEnv(t)
	a := env.a
	a.openTab(env.atts[0])
	a.openTab(env.atts[1])
	tab0, tab1 := a.tabs().list[0], a.tabs().list[1]
	a.setTabPinned(tab1, true)
	a.selectTab(tab0)

	tt := newV1Tester(t, a.rootView, 1240, 800)
	wp3bSettle(tt, 5)

	homeRect, ok := tt.Find("我的文库")
	if !ok {
		t.Fatal("missing pinned home library tab")
	}
	pinRect, ok := tt.Find(tab1.title)
	if !ok {
		t.Fatalf("missing pinned reader tab %q by Label", tab1.title)
	}
	unpinRect, ok := tt.Find(tab0.title)
	if !ok {
		t.Fatalf("missing unpinned reader tab %q", tab0.title)
	}

	if homeRect.W != 36 {
		t.Fatalf("pinned home tab width = %.1f, want 36", homeRect.W)
	}
	if pinRect.W != 36 {
		t.Fatalf("pinned reader tab width = %.1f, want 36", pinRect.W)
	}
	if unpinRect.W < 96 {
		t.Fatalf("unpinned reader tab width = %.1f, want >= 96", unpinRect.W)
	}
	if !(homeRect.X < pinRect.X && pinRect.X < unpinRect.X) {
		t.Fatalf("horizontal order mismatch: home.X=%.1f pin.X=%.1f unpin.X=%.1f", homeRect.X, pinRect.X, unpinRect.X)
	}
	if z11TabStripHasStaticTextInside(tt, pinRect, tab1.title) {
		t.Fatalf("pinned tab must render icon only without visible title text %q", tab1.title)
	}
	if !z11TabStripHasStaticTextInside(tt, unpinRect, tab0.title) {
		t.Fatalf("unpinned tab must render visible title text %q", tab0.title)
	}
	acc, ok := tt.AccessNamed(tab1.title)
	if !ok || acc.Name != tab1.title || acc.Description != tab1.title {
		t.Fatalf("pinned tab accessibility = %+v (ok=%v), want Name and Description = %q", acc, ok, tab1.title)
	}
	if z11TabStripHasCloseInside(tt, pinRect) {
		t.Fatal("pinned reader tab must not have a close button")
	}
	if z11TabStripHasCloseInside(tt, homeRect) {
		t.Fatal("pinned home tab must not have a close button")
	}
	if !z11TabStripHasCloseInside(tt, unpinRect) {
		t.Fatal("unpinned reader tab must keep its close button")
	}

	a.setTabPinned(nil, false)
	wp3bSettle(tt, 4)

	homeRect2, ok := tt.Find("我的文库")
	if !ok {
		t.Fatal("missing unpinned home tab")
	}
	pinRect2, ok := tt.Find(tab1.title)
	if !ok {
		t.Fatal("missing pinned reader tab after unpinning home")
	}
	if !(pinRect2.X < homeRect2.X && homeRect2.W > 36) {
		t.Fatalf("unpinned home must follow pinned reader tab and expand: pin.X=%.1f home=%+v", pinRect2.X, homeRect2)
	}

	rows := a.tabManagerRows()
	var mgrTabs []*readerTab
	for _, r := range rows {
		if r.kind == mgrRowTab {
			mgrTabs = append(mgrTabs, r.tab)
		}
	}
	wantOrder := a.tabOrder()
	if !slices.Equal(mgrTabs, wantOrder) {
		t.Fatalf("tabManagerRows order = %+v, want tabOrder %+v", mgrTabs, wantOrder)
	}

	if err := a.st.SetPref(prefTabsPlacement, "left"); err != nil {
		t.Fatal(err)
	}
	a.prefsChanged()
	wp3bSettle(tt, 5)

	railPin, ok := tt.Find(tab1.title)
	if !ok {
		t.Fatal("missing pinned reader tab in vertical rail")
	}
	railHome, ok := tt.Find("我的文库")
	if !ok {
		t.Fatal("missing unpinned home tab in vertical rail")
	}
	railUnpin, ok := tt.Find(tab0.title)
	if !ok {
		t.Fatal("missing unpinned reader tab in vertical rail")
	}
	if !(railPin.Y < railHome.Y && railHome.Y < railUnpin.Y) {
		t.Fatalf("vertical rail order mismatch vs tabOrder(): pin.Y=%.1f home.Y=%.1f unpin.Y=%.1f",
			railPin.Y, railHome.Y, railUnpin.Y)
	}
}

func TestZ11TabStripContextMenuPinDuplicateMoveWindowCloseAndReopen(t *testing.T) {
	prevLocale := i18n.Requested()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() { i18n.SetLocale(prevLocale) })

	env := z11TabStripNewEnv(t)
	a := env.a
	a.openTab(env.atts[0])
	a.openTab(env.atts[1])
	a.openTab(env.atts[2])
	tab0, tab1, tab2 := a.tabs().list[0], a.tabs().list[1], a.tabs().list[2]

	tt := newV1Tester(t, a.rootView, 1240, 800)
	wp3bSettle(tt, 4)

	tabMenuOpen(t, tt, tab1.title)
	if reopenInfo, ok := z11TabStripMenuAccess(tt, "重新打开已关闭的标签页"); !ok || !reopenInfo.Disabled {
		t.Fatalf("expected 重新打开已关闭的标签页 to be disabled when nothing closed, got ok=%v info=%+v", ok, reopenInfo)
	}
	if dupInfo, ok := z11TabStripMenuAccess(tt, "复制标签页"); !ok || !dupInfo.Disabled {
		t.Fatalf("expected 复制标签页 to be disabled on reader tab, got ok=%v info=%+v", ok, dupInfo)
	}
	if _, ok := z11TabStripMenuAccess(tt, "移到窗口"); ok {
		t.Fatal("移到窗口 submenu must not appear when only one window exists")
	}
	closePopoverMenu(tt)

	tabMenuOpen(t, tt, tab0.title)
	if err := tt.Click("固定标签页"); err != nil {
		t.Fatalf("click 固定标签页: %v", err)
	}
	wp3bSettle(tt, 3)
	if !a.tabPinned(tab0) {
		t.Fatal("tab0 was not pinned via context menu")
	}

	tabMenuOpen(t, tt, tab1.title)
	if err := tt.Click("关闭其他标签页"); err != nil {
		t.Fatalf("click 关闭其他标签页: %v", err)
	}
	wp3bSettle(tt, 3)
	if !slices.Equal(tabAtts(a.tabs()), []int64{env.atts[0], env.atts[1]}) {
		t.Fatalf("closeOtherTabs must preserve pinned tab0 and keep tab1: got %v", tabAtts(a.tabs()))
	}

	a.openTab(env.atts[2])
	tab2 = a.tabs().list[2]
	wp3bSettle(tt, 3)

	tabMenuOpen(t, tt, "我的文库")
	if dupLib, ok := z11TabStripMenuAccess(tt, "复制标签页"); !ok || dupLib.Disabled {
		t.Fatalf("expected 复制标签页 enabled on library tab, got ok=%v info=%+v", ok, dupLib)
	}
	if err := tt.Click("复制标签页"); err != nil {
		t.Fatalf("click 复制标签页 on home library tab: %v", err)
	}
	wp3bSettle(tt, 3)
	var extraLib *readerTab
	for _, tItem := range a.tabs().list {
		if tItem.kind == tabLibrary {
			extraLib = tItem
			break
		}
	}
	if extraLib == nil {
		t.Fatalf("duplicate library tab was not created: %+v", a.tabs().list)
	}

	tabMenuOpen(t, tt, "我的文库")
	if err := tt.Click("关闭右侧标签页"); err != nil {
		t.Fatalf("click 关闭右侧标签页: %v", err)
	}
	wp3bSettle(tt, 3)
	if len(a.tabs().list) != 1 || a.tabs().list[0] != tab0 {
		t.Fatalf("closeTabsToRight from home must preserve pinned tab0 and close unpinned tabs: got %+v", a.tabs().list)
	}

	a.openTab(env.atts[1])
	a.openTab(env.atts[2])
	tab1 = a.tabs().list[1]
	tab2 = a.tabs().list[2]
	wp3bSettle(tt, 3)

	betaState := libTabState{Nav: fmt.Sprintf("coll:%d", env.colls["TSCOLBET"])}
	b := a.openMainWindow(newWindowOptions{Library: &betaState})
	wp3bSettle(tt, 2)

	tabMenuOpen(t, tt, tab1.title)
	if _, ok := z11TabStripMenuAccess(tt, "移到窗口"); !ok {
		t.Fatalf("missing 移到窗口 submenu with 2 live windows: %v", tt.Texts())
	}
	if err := tt.Click("移到窗口"); err != nil {
		t.Fatalf("open 移到窗口 submenu: %v", err)
	}
	wp3bSettle(tt, 2)
	if err := tt.Click("Beta"); err != nil {
		t.Fatalf("click target window Beta in 移到窗口 submenu: %v", err)
	}
	wp3bSettle(tt, 3)
	if len(b.tabs().list) != 1 || b.tabs().list[0] != tab1 {
		t.Fatalf("tab1 did not migrate to window B: b.list=%+v", b.tabs().list)
	}
	if a.tabIndex(tab1) >= 0 {
		t.Fatal("tab1 still present in window A after migration")
	}

	a.tabs().closed = nil
	a.windows().mu.Lock()
	a.windows().closed = nil
	a.windows().mu.Unlock()

	a.requestCloseTab(tab2, false)
	wp3bSettle(tt, 2)
	(*env.created)[0].Close()
	wp3bSettle(tt, 2)
	if len(a.windows().apps) != 1 {
		t.Fatalf("expected 1 window after closing B, got %d", len(a.windows().apps))
	}

	tabMenuOpen(t, tt, tab0.title)
	if _, ok := z11TabStripMenuAccess(tt, "重新打开已关闭的窗口"); !ok {
		t.Fatalf("expected 重新打开已关闭的窗口 when window closed more recently than tab: %v", tt.Texts())
	}
	if err := tt.Click("重新打开已关闭的窗口"); err != nil {
		t.Fatalf("click 重新打开已关闭的窗口: %v", err)
	}
	wp3bSettle(tt, 3)
	if len(a.windows().apps) != 2 {
		t.Fatalf("reopenLastClosed did not restore closed window B first: apps=%d", len(a.windows().apps))
	}

	tabMenuOpen(t, tt, tab0.title)
	if _, ok := z11TabStripMenuAccess(tt, "重新打开已关闭的标签页"); !ok {
		t.Fatalf("expected 重新打开已关闭的标签页 for earlier closed tab2: %v", tt.Texts())
	}
	if err := tt.Click("重新打开已关闭的标签页"); err != nil {
		t.Fatalf("click 重新打开已关闭的标签页: %v", err)
	}
	wp3bSettle(tt, 3)
	if !slices.Contains(tabAtts(a.tabs()), env.atts[2]) {
		t.Fatalf("second reopenLastClosed did not restore tab2: %v", tabAtts(a.tabs()))
	}

	tabMenuOpen(t, tt, tab0.title)
	if err := tt.Click("取消固定标签页"); err != nil {
		t.Fatalf("click 取消固定标签页: %v", err)
	}
	wp3bSettle(tt, 3)
	if a.tabPinned(tab0) {
		t.Fatal("tab0 remained pinned after clicking 取消固定标签页")
	}

	cat := i18n.CatalogFor(i18n.EnUS)
	for _, k := range []string{"移到窗口", "关闭右侧标签页", "复制标签页", "固定标签页", "取消固定标签页", "移到新窗口", "重新打开已关闭的窗口", "重新打开已关闭的标签页"} {
		got := cat.T(k)
		if !cat.Has(k) || z11TabStripHasHan(got) {
			t.Fatalf("en-US missing or untranslated key %q => %q", k, got)
		}
	}
}
