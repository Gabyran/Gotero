package app

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSettingsKitSwitchRowToggles(t *testing.T) {
	a := &App{}
	on := ui.NewSignal(false)
	var got []bool
	tt := newV1Tester(t, func() {
		a.settingsHead("常规", "文件、附件和杂项")
		a.settingsCap("文件处理", nil)
		a.settingsCard(func() {
			a.settingsSwitchRow("自动检索元数据", "导入 PDF 时去查", on, func(v bool) { got = append(got, v) })
			a.settingsRowSep()
			a.settingsRow("说明行", "", nil)
		})
	}, 760, 560)
	tt.Frame()
	for _, want := range []string{"常规", "文件处理", "自动检索元数据", "导入 PDF 时去查", "说明行"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("自动检索元数据"); err != nil {
		t.Fatalf("click label: %v", err)
	}
	tt.Frame()
	if !on.Peek() || len(got) != 1 || !got[0] {
		t.Fatalf("after label click on=%v changes=%v", on.Peek(), got)
	}
	info, ok := tt.AccessByRole(ui.RoleSwitch, "自动检索元数据")
	if !ok {
		t.Fatal("settingsSwitchRow did not emit RoleSwitch")
	}
	tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
	tt.Frame()
	if on.Peek() || len(got) != 2 || got[1] {
		t.Fatalf("after switch click on=%v changes=%v", on.Peek(), got)
	}
}

func TestSettingsKitHelpersAndMarginColor(t *testing.T) {
	if got := marginColor(ui.LightTheme()); got != s.Hex("#f3f2ee") {
		t.Fatalf("light marginColor = %v", got)
	}
	if got := marginColor(ui.DarkTheme()); got != s.Hex("#1c1e23") {
		t.Fatalf("dark marginColor = %v", got)
	}

	a := &App{}
	sw := ui.NewSignal(true)
	tt := newV1Tester(t, func() {
		a.settingsHead("标题", "副标题说明")
		a.settingsCap("分组", func() {
			ui.Text("16 个").Style(s.FontSize(12))
		})
		a.settingsCard(func() {
			a.settingsRow("行标签", "行说明", func() {
				ui.Text("右侧控件")
			})
			a.settingsRowSep()
			a.settingsSwitchRow("开关行", "", sw, nil)
			a.settingsRowSep()
			a.settingsStackRow("堆叠行", "上方标签", func() {
				ui.Text("下方内容")
			})
		})
	}, 600, 400)
	tt.Frame()

	for _, want := range []string{"标题", "副标题说明", "分组", "16 个", "行标签", "行说明", "右侧控件", "开关行", "堆叠行", "上方标签", "下方内容"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in kit render: %v", want, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "开关行"); !ok {
		t.Fatal("settingsSwitchRow did not emit RoleSwitch")
	}
}
