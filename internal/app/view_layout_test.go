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

func layoutDivider(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	for _, name := range []string{"Divider", "分隔条"} {
		if r, ok := tt.Find(name); ok {
			return r
		}
	}
	t.Fatal("no splitter in the window")
	return ui.Rect{}
}

func dragLayoutDivider(t *testing.T, tt *ui.Tester, dx, dy float32) {
	t.Helper()
	r := layoutDivider(t, tt)
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	tt.Move(x+dx, y+dy)
	tt.Frame()
	tt.Release(x+dx, y+dy)
	tt.Frame()
}

func restoreSplitSizes(t *testing.T) {
	old, stacked := splitPct, splitStackedPct
	t.Cleanup(func() { splitPct, splitStackedPct = old, stacked })
}
