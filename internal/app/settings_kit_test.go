package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsKitSwitchRowToggles(t *testing.T) {
	a := &App{}
	on := false
	changes := 0
	tt := ui.NewTester(func(c *ui.Context) {
		a.settingsHead(c, "常规", "文件、附件和杂项")
		a.settingsCap(c, "文件处理", nil)
		a.settingsCard(c, func() {
			if a.settingsSwitchRow(c, "kit-a", "自动检索元数据", "导入 PDF 时去查", &on) {
				changes++
			}
			a.settingsRowSep(c)
			a.settingsRow(c, "说明行", "", nil)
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
	if !on || changes != 1 {
		t.Fatalf("after label click on=%v changes=%d", on, changes)
	}
}
