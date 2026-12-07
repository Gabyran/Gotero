package app

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func layoutMenuItem(t *testing.T, a *App, label string) *mygo.MenuItem {
	t.Helper()
	for _, top := range a.viewMenu() {
		if top.Label != "布局" {
			continue
		}
		for _, it := range top.Submenu {
			if it.Label == label {
				return it
			}
		}
	}
	t.Fatalf("视图菜单 lacks 布局 > %s", label)
	return nil
}

func chooseLayoutItem(t *testing.T, a *App, tt *ui.Tester, label string) {
	t.Helper()
	it := layoutMenuItem(t, a, label)
	it.Checked = !it.Checked
	if it.Click != nil {
		it.Click(it, nil)
	}
	tt.Frame()
}

func restoreLayoutPrefs(t *testing.T, a *App) {
	t.Helper()
	t.Cleanup(func() {
		for _, key := range []string{prefLayoutCollections, prefLayoutItem, prefLayoutTags} {
			if err := a.st.SetPref(key, "true"); err != nil {
				t.Errorf("restore %s: %v", key, err)
			}
		}
		if err := a.st.SetPref(prefLayoutMode, layoutStandard); err != nil {
			t.Errorf("restore %s: %v", prefLayoutMode, err)
		}
	})
}

func allDividers(tt *ui.Tester) []ui.Rect {
	var out []ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Name == "Divider" || info.Name == "分隔条" {
			out = append(out, info.Bounds)
		}
	}
	return out
}

func sidebarDivider(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	divs := allDividers(tt)
	if len(divs) == 0 {
		t.Fatal("no sidebar splitter in the window")
	}
	// Leftmost vertical divider belongs to the collections/tags sidebar.
	best := divs[0]
	for _, r := range divs[1:] {
		if r.X < best.X {
			best = r
		}
	}
	return best
}

func layoutDivider(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	divs := allDividers(tt)
	if len(divs) == 0 {
		t.Fatal("no splitter in the window")
	}
	if len(divs) == 1 {
		return divs[0]
	}
	// Rightmost / inner divider belongs to the items/detail split.
	best := divs[0]
	for _, r := range divs[1:] {
		if r.X > best.X || (r.X == best.X && r.W > best.W) {
			best = r
		}
	}
	return best
}

func dragLayoutDivider(t *testing.T, tt *ui.Tester, dx, dy float32) {
	t.Helper()
	r := layoutDivider(t, tt)
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + dx, Y: y + dy})
	tt.Frame()
	tt.Release(ui.Point{X: x + dx, Y: y + dy})
	tt.Frame()
}

func dragSidebarDivider(t *testing.T, tt *ui.Tester, dx float32) {
	t.Helper()
	r := sidebarDivider(t, tt)
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + dx, Y: y})
	tt.Frame()
	tt.Release(ui.Point{X: x + dx, Y: y})
	tt.Frame()
}

func restoreSplitSizes(t *testing.T) {
	old, stacked := splitPct, splitStackedPct
	t.Cleanup(func() { splitPct, splitStackedPct = old, stacked })
}

func TestSidebarWidthDragClampResetAndPersist(t *testing.T) {
	restoreSplitSizes(t)
	a := testApp(t)
	a.sig().sideW.Set(sidebarDefaultW)
	tt := newV1Tester(t, a.mainTestView, 1400, 800)
	stepFrames(tt, 3)

	before := sidebarDivider(t, tt)
	if before.X < sidebarDefaultW-10 || before.X > sidebarDefaultW+10 {
		t.Fatalf("initial sidebar divider X=%v, want around %v", before.X, sidebarDefaultW)
	}

	// Drag right to widen the sidebar.
	dragSidebarDivider(t, tt, 80)
	stepFrames(tt, 3)
	wider := sidebarDivider(t, tt)
	if wider.X <= before.X+50 {
		t.Fatalf("dragging right did not widen sidebar: before=%v after=%v sideW=%v", before.X, wider.X, a.sig().sideW.Peek())
	}

	// Drag far right: should clamp to sidebarMaxW.
	dragSidebarDivider(t, tt, 600)
	stepFrames(tt, 3)
	if a.sig().sideW.Peek() > sidebarMaxW+1 {
		t.Fatalf("sidebar exceeded max width: sideW=%v max=%v", a.sig().sideW.Peek(), sidebarMaxW)
	}

	// Drag far left: should clamp to sidebarMinW.
	dragSidebarDivider(t, tt, -600)
	stepFrames(tt, 3)
	if a.sig().sideW.Peek() < sidebarMinW-1 {
		t.Fatalf("sidebar went below min width: sideW=%v min=%v", a.sig().sideW.Peek(), sidebarMinW)
	}

	// Drag to a custom width and verify persistence in prefs & reload on a fresh App.
	dragSidebarDivider(t, tt, 120)
	stepFrames(tt, 4)
	savedW := a.sig().sideW.Peek()
	if savedW <= sidebarMinW+60 {
		t.Fatalf("unexpected custom sideW=%v", savedW)
	}
	gotPref, ok := splitPrefNumber(t, a, prefSidebarWidth)
	if !ok || gotPref < savedW-1 || gotPref > savedW+1 {
		t.Fatalf("persisted pref %s = (%v, %v), want ~%v", prefSidebarWidth, gotPref, ok, savedW)
	}

	reloaded := splitPrefsApp(t, a)
	if reloaded.sig().sideW.Peek() < savedW-1 || reloaded.sig().sideW.Peek() > savedW+1 {
		t.Fatalf("reloaded sideW = %v, want ~%v", reloaded.sig().sideW.Peek(), savedW)
	}

	// Double-click divider resets to sidebarDefaultW.
	r := sidebarDivider(t, tt)
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	tt.ClickCount(ui.Point{X: cx, Y: cy}, 2)
	stepFrames(tt, 3)
	if a.sig().sideW.Peek() < sidebarDefaultW-1 || a.sig().sideW.Peek() > sidebarDefaultW+1 {
		t.Fatalf("double click did not reset sidebar width: sideW=%v want=%v", a.sig().sideW.Peek(), sidebarDefaultW)
	}

	// Works in stacked layout and with item pane hidden.
	a.setLayoutStacked(true)
	stepFrames(tt, 3)
	dragSidebarDivider(t, tt, 50)
	stepFrames(tt, 3)
	if a.sig().sideW.Peek() <= sidebarDefaultW+25 {
		t.Fatalf("stacked layout sidebar drag failed: sideW=%v", a.sig().sideW.Peek())
	}

	a.toggleItemPane()
	stepFrames(tt, 3)
	dragSidebarDivider(t, tt, -40)
	stepFrames(tt, 3)
	if a.sig().sideW.Peek() >= sidebarDefaultW+40 {
		t.Fatalf("no-item-pane sidebar drag failed: sideW=%v", a.sig().sideW.Peek())
	}
}
