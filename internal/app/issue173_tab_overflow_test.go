package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/platform"
)

func tabRectCompactInside(r ui.Rect, winW float32) bool {
	return r.W >= 88 && r.W <= 110 && r.H >= 20 && r.X >= -0.5 && r.X+r.W <= winW+0.5
}

func ctrlRectInside(r ui.Rect, winW float32) bool {
	return r.W >= 16 && r.H >= 16 && r.X >= -0.5 && r.X+r.W <= winW+0.5
}

func TestTabBarCompactsManyTabsBeforeOverflow(t *testing.T) {
	const winW float32 = 1135
	a, ids := tabsApp(t, 8)
	a.menuOS = platform.Windows
	ts := a.tabs()
	tt := newV1Tester(t, a.rootView, winW, 800)
	for _, id := range ids {
		a.openTab(id)
	}
	wp3bSettle(tt, 10)

	for i := 1; i <= 8; i++ {
		r, ok := tt.Find(tabName(i))
		if !ok || r.X < -0.5 || r.X+r.W > winW+0.5 {
			t.Fatalf("tab %d not visible inside window: ok=%v rect=%+v", i, ok, r)
		}
		if r.W >= 200 || r.W < 90 {
			t.Fatalf("tab %d width = %.1f, want compact width in [90, 200)", i, r.W)
		}
	}
	for _, label := range []string{"向左滚动标签页", "向右滚动标签页", "所有标签页"} {
		if r, ok := tt.Find(label); ok && r.W > 0 && r.H > 0 {
			t.Fatalf("unexpected overflow control %q shown while 8 compact tabs fit: %+v", label, r)
		}
	}
	if err := tt.Click(tabName(1)); err != nil {
		t.Fatalf("click compact first tab: %v", err)
	}
	wp3bSettle(tt, 4)
	if ts.cur != ts.list[0] {
		t.Fatalf("cur after clicking first compact tab = %v, want %v", ts.cur, ts.list[0])
	}
	if err := tt.Click(tabName(8)); err != nil {
		t.Fatalf("click compact 8th tab: %v", err)
	}
	wp3bSettle(tt, 4)
	if ts.cur != ts.list[7] {
		t.Fatalf("cur after clicking 8th compact tab = %v, want %v", ts.cur, ts.list[7])
	}
}

func TestTabBarOverflowWheelScrollsAndSwitchesHiddenTabs(t *testing.T) {
	const winW float32 = 1135
	a, ids := tabsApp(t, 16)
	a.menuOS = platform.Windows
	ts := a.tabs()
	tt := newV1Tester(t, a.rootView, winW, 800)
	for _, id := range ids {
		a.openTab(id)
	}
	wp3bSettle(tt, 10)

	tt.Key(ui.Cmd, ui.Key2)
	wp3bSettle(tt, 8)
	if ts.cur != ts.list[0] {
		t.Fatalf("cur = %v, want first tab", ts.cur)
	}

	libRect, ok := tt.Find("我的文库")
	if !ok || !ctrlRectInside(libRect, winW) {
		t.Fatalf("pinned library tab out of bounds: ok=%v rect=%+v", ok, libRect)
	}

	firstRect, ok := tt.Find(tabName(1))
	if !ok || !tabRectCompactInside(firstRect, winW) {
		t.Fatalf("first tab not compactly visible after Cmd+2: ok=%v rect=%+v", ok, firstRect)
	}

	if rLast, ok := tt.Find(tabName(16)); ok && tabRectCompactInside(rLast, winW) {
		t.Fatalf("expected 16th tab to overflow off-screen when scrolled left, got %+v", rLast)
	}

	for _, label := range []string{"向左滚动标签页", "向右滚动标签页", "所有标签页"} {
		r, ok := tt.Find(label)
		if !ok || !ctrlRectInside(r, winW) {
			t.Fatalf("overflow control %q missing or outside window: ok=%v rect=%+v", label, ok, r)
		}
	}

	wheelPt := firstRect.Center()
	for range 12 {
		tt.SendScroll(wheelPt, ui.ScrollEvent{DY: 240})
	}
	wp3bSettle(tt, 6)

	lastRect, ok := tt.Find(tabName(16))
	if !ok || !tabRectCompactInside(lastRect, winW) {
		t.Fatalf("16th tab not scrolled into view by vertical mouse wheel: ok=%v rect=%+v", ok, lastRect)
	}
	if err := tt.Click(tabName(16)); err != nil {
		t.Fatalf("click 16th tab after wheel scroll: %v", err)
	}
	wp3bSettle(tt, 6)
	if ts.cur != ts.list[15] {
		t.Fatalf("cur after clicking 16th tab = %v, want %v", ts.cur, ts.list[15])
	}

	libRectAfter, ok := tt.Find("我的文库")
	if !ok || !ctrlRectInside(libRectAfter, winW) {
		t.Fatalf("library tab did not stay pinned when scrolled right: ok=%v rect=%+v", ok, libRectAfter)
	}

	trackpadPt := lastRect.Center()
	for range 12 {
		tt.Scroll(trackpadPt, -240, 0)
	}
	wp3bSettle(tt, 6)

	firstAfter, ok := tt.Find(tabName(1))
	if !ok || !tabRectCompactInside(firstAfter, winW) {
		t.Fatalf("first tab not scrolled back into view by horizontal scroll: ok=%v rect=%+v", ok, firstAfter)
	}
	if err := tt.Click(tabName(1)); err != nil {
		t.Fatalf("click first tab after horizontal scroll: %v", err)
	}
	wp3bSettle(tt, 6)
	if ts.cur != ts.list[0] {
		t.Fatalf("cur after clicking first tab = %v, want %v", ts.cur, ts.list[0])
	}
}

func TestTabBarOverflowArrowsAndAllTabsMenu(t *testing.T) {
	const winW float32 = 1135
	a, ids := tabsApp(t, 16)
	a.menuOS = platform.Windows
	ts := a.tabs()
	tt := newV1Tester(t, a.rootView, winW, 800)
	for _, id := range ids {
		a.openTab(id)
	}
	wp3bSettle(tt, 10)

	tt.Key(ui.Cmd, ui.Key2)
	wp3bSettle(tt, 8)

	for range 10 {
		if err := tt.Click("向右滚动标签页"); err != nil {
			t.Fatalf("click scroll right arrow: %v", err)
		}
		tt.Frame()
		if r, ok := tt.Find(tabName(16)); ok && tabRectCompactInside(r, winW) {
			break
		}
	}
	wp3bSettle(tt, 4)

	lastRect, ok := tt.Find(tabName(16))
	if !ok || !tabRectCompactInside(lastRect, winW) {
		t.Fatalf("16th tab not brought into view by right arrow: ok=%v rect=%+v", ok, lastRect)
	}

	for range 10 {
		if err := tt.Click("向左滚动标签页"); err != nil {
			t.Fatalf("click scroll left arrow: %v", err)
		}
		tt.Frame()
		if r, ok := tt.Find(tabName(1)); ok && tabRectCompactInside(r, winW) {
			break
		}
	}
	wp3bSettle(tt, 4)

	firstRect, ok := tt.Find(tabName(1))
	if !ok || !tabRectCompactInside(firstRect, winW) {
		t.Fatalf("first tab not brought back into view by left arrow: ok=%v rect=%+v", ok, firstRect)
	}

	if err := tt.Click("所有标签页"); err != nil {
		t.Fatalf("open all-tabs overflow menu: %v", err)
	}
	wp3bSettle(tt, 4)

	if !tt.HasText("标签页管理器") {
		t.Fatalf("all-tabs menu missing 标签页管理器 entry; texts=%v", tt.Texts())
	}
	if err := tt.Click(tabName(16)); err != nil {
		t.Fatalf("pick hidden 16th tab from all-tabs menu: %v", err)
	}
	wp3bSettle(tt, 8)
	if ts.cur != ts.list[15] {
		t.Fatalf("cur after picking 16th tab from menu = %v, want %v", ts.cur, ts.list[15])
	}
	lastAfterMenu, ok := tt.Find(tabName(16))
	if !ok || !tabRectCompactInside(lastAfterMenu, winW) {
		t.Fatalf("16th tab not auto-scrolled into view after menu selection: ok=%v rect=%+v", ok, lastAfterMenu)
	}
}

func TestTabBarOverflowMacOSKeepsSettingsAndAutoScrollsActiveTab(t *testing.T) {
	const winW float32 = 1000
	a, ids := tabsApp(t, 14)
	a.menuOS = platform.Darwin
	settingsOpened := 0
	a.openSettingsFn = func() { settingsOpened++ }
	ts := a.tabs()
	tt := newV1Tester(t, a.rootView, winW, 800)
	for _, id := range ids {
		a.openTab(id)
	}
	wp3bSettle(tt, 10)

	settingsRect, ok := tt.Find("设置")
	if !ok || !ctrlRectInside(settingsRect, winW) {
		t.Fatalf("macOS settings button pushed out of window by overflowing tabs: ok=%v rect=%+v", ok, settingsRect)
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click settings button with overflowing tabs: %v", err)
	}
	tt.Frame()
	if settingsOpened != 1 {
		t.Fatalf("settingsOpened = %d, want 1", settingsOpened)
	}

	lastRect, ok := tt.Find(tabName(14))
	if !ok || !tabRectCompactInside(lastRect, winW) {
		t.Fatalf("newly opened 14th tab not auto-scrolled into view: ok=%v rect=%+v", ok, lastRect)
	}

	tt.Key(ui.Cmd, ui.Key2)
	wp3bSettle(tt, 8)
	if ts.cur != ts.list[0] {
		t.Fatalf("Cmd+2 did not select first tab")
	}
	firstRect, ok := tt.Find(tabName(1))
	if !ok || !tabRectCompactInside(firstRect, winW) {
		t.Fatalf("first tab not auto-scrolled into view on Cmd+2: ok=%v rect=%+v", ok, firstRect)
	}

	tt.Key(ui.Cmd, ui.Key9)
	wp3bSettle(tt, 8)
	if ts.cur != ts.list[13] {
		t.Fatalf("Cmd+9 did not select 14th tab")
	}
	lastAgain, ok := tt.Find(tabName(14))
	if !ok || !tabRectCompactInside(lastAgain, winW) {
		t.Fatalf("14th tab not auto-scrolled into view on Cmd+9: ok=%v rect=%+v", ok, lastAgain)
	}
}

func TestTabBarNoOverflowHidesScrollControls(t *testing.T) {
	a, ids := tabsApp(t, 2)
	a.menuOS = platform.Windows
	tt := newV1Tester(t, a.rootView, 1240, 800)
	for _, id := range ids {
		a.openTab(id)
	}
	wp3bSettle(tt, 8)

	for i := 1; i <= 2; i++ {
		r, ok := tt.Find(tabName(i))
		if !ok || r.W < 205 {
			t.Fatalf("few tabs should keep full width, got ok=%v rect=%+v", ok, r)
		}
	}
	for _, label := range []string{"向左滚动标签页", "向右滚动标签页", "所有标签页"} {
		if r, ok := tt.Find(label); ok && r.W > 0 && r.H > 0 {
			t.Fatalf("unexpected overflow control %q shown without overflow: %+v", label, r)
		}
	}
}
