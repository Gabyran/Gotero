//go:build mygo_v0_pending

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsAppearancePage(t *testing.T) {
	a, tt := settingsTester(t)
	if err := tt.Click("外观"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("主题色") || !tt.HasText("行高") || !tt.HasText("字号") || !tt.HasText("条目右栏顶部的按钮") {
		t.Fatalf("appearance page texts %v", tt.Texts())
	}
	if !tt.HasText("百年孤独") {
		t.Fatalf("no live preview: %v", tt.Texts())
	}
	if err := tt.Click("黛青"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefAccent, ""); got != "#2f5d62" {
		t.Fatalf("accent pref %q", got)
	}
	if err := tt.Click("宽松"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefUIDensity, ""); got != densityRoomy {
		t.Fatalf("density pref %q", got)
	}
	if a.viewSpacing() != viewSpacingRoomy {
		t.Fatalf("spacing %v", a.viewSpacing())
	}
	if err := tt.Click("复制引用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.quickActionOn("cite") {
		t.Fatal("sidebar button not turned off")
	}
}

func TestSettingsAppearanceCustomColor(t *testing.T) {
	a, tt := settingsTester(t)
	if err := tt.Click("外观"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("自选主题色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("自选主题色色值"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("#db2777")
	tt.Frame()
	if got := a.st.Pref(prefAccent, ""); got != "#db2777" {
		t.Fatalf("custom accent %q", got)
	}
}

func TestSettingsMenuPage(t *testing.T) {
	a, tt := settingsTester(t)
	if err := tt.Click("菜单管理"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("右键菜单预览") || !tt.HasText("复制引文") || !tt.HasText("添加到分类") {
		t.Fatalf("menu page texts %v", tt.Texts())
	}
	reveal := revealKey()
	if err := tt.Click(reveal); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.menuEntryHidden(reveal) {
		t.Fatalf("checkbox did not hide: %v", tt.Texts())
	}
	if err := tt.Click("恢复默认"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.menuEntryHidden(reveal) {
		t.Fatal("reset did not show the entry again")
	}
}

func TestSettingsMenuDragReorders(t *testing.T) {
	a, tt := settingsTester(t)
	if err := tt.Click("菜单管理"); err != nil {
		t.Fatal(err)
	}
	before := append([]string(nil), a.menuCfg().order...)
	src, ok := tt.Find("拖动第 1 项")
	if !ok {
		t.Fatal("no drag handle")
	}
	dst, ok := tt.Find(before[2])
	if !ok {
		t.Fatalf("no row %q", before[2])
	}
	x, y := src.X+src.W/2, src.Y+src.H/2
	tt.Press(x, y)
	for i := 1; i <= 6; i++ {
		tt.Move(x, y+(dst.Y+dst.H/2-y)*float32(i)/6)
	}
	tt.Release(x, dst.Y+dst.H/2)
	settle(tt, 4)
	after := a.menuCfg().order
	if after[0] == before[0] {
		t.Fatalf("drag did not reorder: %v", after[:5])
	}
	if after[2] != before[0] {
		t.Fatalf("moved entry at %d: %v", menuIndexOf(after, before[0]), after[:5])
	}
}

func TestMenuSettingsSeenLabels(t *testing.T) {
	f := newLibFixture(t)
	f.click("Bajo la niebla")
	f.rightClick("Bajo la niebla")
	f.tt.CloseMenu()
	seen := f.a.menuCfg().seen
	if menuIndexOf(seen, "复制引文") < 0 {
		t.Fatalf("seen labels %v", seen)
	}
	for _, l := range seen {
		if l == "-" || l == "" {
			t.Fatalf("separator recorded as %q", l)
		}
	}
}
