package app

import (
	"slices"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func menuPos(menu []string, label string) int {
	for i, str := range menu {
		if str == label {
			return i
		}
	}
	return -1
}

func wp2bInspectItemMenu(t *testing.T, f *wp2bLibFixture, id int64) []string {
	t.Helper()
	if m := f.tt.Menu(); len(m) > 0 {
		return m
	}
	probe := ui.NewTester(func() {
		f.a.useTheme()
		f.a.langScope(func() {
			ui.Box().Style(s.Width(100), s.Height(100)).
				Label("menu-target").
				ContextMenu(func(m *ui.Menu) { wp2bHarnessItemMenu(f.a, m, id) })
		})
	}, 200, 200)
	defer func() {
		assertTesterClean(t, probe)
		probe.Close()
	}()
	probe.Frame()
	if err := probe.RightClick("menu-target"); err != nil {
		t.Fatal(err)
	}
	out := slices.Clone(probe.Menu())
	probe.CloseMenu()
	return out
}

func TestItemMenuConfigDefaults(t *testing.T) {
	f := newWP2BLibFixture(t)
	f.click("Bajo la niebla")
	menu := wp2bInspectItemMenu(t, f, f.item["ITEMBBBB"])
	if menuPos(menu, "复制引文") < 0 || menuPos(menu, "添加到分类") < 0 {
		t.Fatalf("menu %v", menu)
	}
	if menuPos(menu, "添加到分类") > menuPos(menu, "复制引文") {
		t.Fatalf("default order off: %v", menu)
	}
	if f.a.menuEntryHidden("复制引文") {
		t.Fatal("fresh config hides an item")
	}
	order := f.a.menuCfg().order
	if !equalStrings(order, itemMenuDefaults) {
		t.Fatalf("default order %v", order)
	}
}

func equalStrings(a, b []string) bool {
	return slices.Equal(a, b)
}

func TestItemMenuConfigHideAndOrder(t *testing.T) {
	f := newWP2BLibFixture(t)
	f.click("Bajo la niebla")
	_ = wp2bInspectItemMenu(t, f, f.item["ITEMBBBB"])
	f.a.setMenuItemHidden("复制引文", true)
	from := slices.Index(f.a.menuCfg().order, "复制参考文献")
	if from < 0 {
		t.Fatal("no bibliography entry")
	}
	f.a.menuMoveEntry(from, 0)
	menu := wp2bInspectItemMenu(t, f, f.item["ITEMBBBB"])
	if menuPos(menu, "复制引文") >= 0 {
		t.Fatalf("hidden item still shown: %v", menu)
	}
	first := -1
	for i, str := range menu {
		if str != "-" {
			first = i
			break
		}
	}
	if first < 0 || menu[first] != "复制参考文献" {
		t.Fatalf("order not applied: %v", menu)
	}
}

func TestItemMenuConfigPersists(t *testing.T) {
	f := newWP2BLibFixture(t)
	f.a.setMenuItemHidden("创建条目副本", true)
	f.a.menuMoveEntry(slices.Index(f.a.menuCfg().order, "复制引文"), 2)
	want := f.a.menuCfg().order
	f.reopen()
	got := f.a.menuCfg().order
	if !equalStrings(got, want) {
		t.Fatalf("order after reopen %v, want %v", got, want)
	}
	if !f.a.menuEntryHidden("创建条目副本") {
		t.Fatal("hidden entry lost")
	}
	f.click("Bajo la niebla")
	menu := wp2bInspectItemMenu(t, f, f.item["ITEMBBBB"])
	if menuPos(menu, "创建条目副本") >= 0 {
		t.Fatalf("hidden entry shown after reopen: %v", menu)
	}
}

func TestItemMenuConfigFallback(t *testing.T) {
	f := newWP2BLibFixture(t)
	if err := f.a.st.SetPref(prefItemMenuCfg, "{oops"); err != nil {
		t.Fatal(err)
	}
	f.a.mencfg = itemMenuConfigState{}
	if got := f.a.menuCfg().order; !equalStrings(got, itemMenuDefaults) {
		t.Fatalf("broken pref gave %v", got)
	}
	if err := f.a.st.SetPref(prefItemMenuCfg, `{"order":["复制引文","不在菜单里"],"hidden":["也没有"]}`); err != nil {
		t.Fatal(err)
	}
	f.a.mencfg = itemMenuConfigState{}
	order := f.a.menuCfg().order
	if slices.Index(order, "复制引文") > slices.Index(order, "复制参考文献") {
		t.Fatalf("stored order lost: %v", order)
	}
	if len(order) != len(itemMenuDefaults)+1 {
		t.Fatalf("merged order %d entries: %v", len(order), order)
	}
	if !f.a.menuEntryHidden("也没有") {
		t.Fatal("unknown hidden entry dropped")
	}
}

func TestItemMenuReset(t *testing.T) {
	f := newWP2BLibFixture(t)
	f.a.setMenuItemHidden("复制引文", true)
	f.a.menuMoveEntry(slices.Index(f.a.menuCfg().order, "生成条目报告…"), 0)
	f.a.resetItemMenu()
	if got := f.a.menuCfg().order; !equalStrings(got, itemMenuDefaults) {
		t.Fatalf("reset order %v", got)
	}
	if f.a.menuEntryHidden("复制引文") {
		t.Fatal("reset kept the hidden entry")
	}
	if raw := f.a.st.Pref(prefItemMenuCfg, ""); strings.TrimSpace(raw) != "" {
		t.Fatalf("reset left the pref %q", raw)
	}
	f.a.mencfg = itemMenuConfigState{}
	if !f.a.menuCfg().hidden[""] && len(f.a.menuCfg().hidden) != 0 {
		t.Fatalf("reset hidden %v", f.a.menuCfg().hidden)
	}
}

func TestMergeMenuOrder(t *testing.T) {
	defaults := []string{"a", "b", "c", "d"}
	stored := []string{"c", "a"}
	got := mergeMenuOrder(defaults, stored)
	want := []string{"c", "a", "b", "d"}
	if !equalStrings(got, want) {
		t.Fatalf("merge %v, want %v", got, want)
	}
	if got := mergeMenuOrder(defaults, nil); !equalStrings(got, defaults) {
		t.Fatalf("empty merge %v", got)
	}
	got = mergeMenuOrder(defaults, []string{"d", "c", "b", "a"})
	if !equalStrings(got, []string{"d", "c", "b", "a"}) {
		t.Fatalf("reversed merge %v", got)
	}
}

func TestItemMenuOrderKeepsSeparators(t *testing.T) {
	f := newWP2BLibFixture(t)
	f.click("Bajo la niebla")
	menu := wp2bInspectItemMenu(t, f, f.item["ITEMBBBB"])
	if len(menu) == 0 {
		t.Fatal("empty menu")
	}
	if menu[0] == "-" {
		t.Fatalf("leading separator: %v", menu)
	}
	if menu[len(menu)-1] == "-" {
		t.Fatalf("trailing separator: %v", menu)
	}
	for i := 1; i < len(menu); i++ {
		if menu[i] == "-" && menu[i-1] == "-" {
			t.Fatalf("double separator at %d: %v", i, menu)
		}
	}
}

func TestMenuItemKeepsHiddenOutOfMenu(t *testing.T) {
	f := newWP2BLibFixture(t)
	f.click("Bajo la niebla")
	before := len(wp2bInspectItemMenu(t, f, f.item["ITEMBBBB"]))
	f.a.setMenuItemHidden("复制引文", true)
	after := wp2bInspectItemMenu(t, f, f.item["ITEMBBBB"])
	if len(after) >= before {
		t.Fatalf("menu length %d after hiding one", len(after))
	}
	if menuPos(after, "复制引文") >= 0 {
		t.Fatalf("hidden item shown: %v", after)
	}
}
