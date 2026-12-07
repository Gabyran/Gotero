//go:build mygo_v0_pending

package app

import (
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
)

func splitPrefsApp(t *testing.T, a *App) *App {
	t.Helper()
	b := &App{dir: a.dir, st: a.st, sort: "title", nav: "lib", sel: -1, row: -1, hitSel: -1, cmdSel: -1, sideW: 220, detailW: 380, plugins: a.plugins}
	b.load()
	return b
}

func splitPrefNumber(t *testing.T, a *App, key string) (float32, bool) {
	t.Helper()
	raw := a.st.Pref(key, "")
	if raw == "" {
		return 0, false
	}
	n, err := strconv.ParseFloat(raw, 32)
	if err != nil {
		t.Fatalf("pref %s = %q: %v", key, raw, err)
	}
	return float32(n), true
}

func splitFirstPane(t *testing.T, a *App, stacked bool) float32 {
	t.Helper()
	tt := ui.NewTester(a.view, 1240, 780)
	table, ok := tt.Find("条目")
	if !ok {
		t.Fatal("no items table")
	}
	div := layoutDivider(t, tt)
	if stacked {
		return div.Y - table.Y
	}
	return div.X - table.X
}
