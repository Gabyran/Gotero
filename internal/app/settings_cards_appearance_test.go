//go:build mygo_v0_pending

package app

import (
	"os"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
)

func TestSettingsCardsAppearanceLayoutAndControls(t *testing.T) {
	a := prefsTestApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	a.loadStyles()

	var applied []mygo.ThemeSource
	a.set.applyTheme = func(src mygo.ThemeSource) {
		applied = append(applied, src)
	}
	a.set.pane = paneAppearance

	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()

	for _, want := range []string{
		"外观",
		"改了马上生效，下面的预览跟着变。",
		"配色方案",
		"主题色",
		"按钮、选中行和开关用这个颜色",
		"墨蓝", "黛青", "松绿", "赭石", "紫檀", "石墨",
		"条目列表",
		"行高",
		"字号",
		"Attention Is All You Need",
		"百年孤独",
		"条目右栏顶部的按钮",
		"预览",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing appearance text %q: %v", want, tt.Texts())
		}
	}

	if err := tt.Click("深色"); err != nil {
		t.Fatalf("click color scheme: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref(prefColorScheme, ""); got != "dark" {
		t.Fatalf("color scheme pref = %q, want dark", got)
	}
	if len(applied) != 1 || applied[0] != mygo.ThemeDark {
		t.Fatalf("applied themes = %v, want [dark]", applied)
	}

	if err := tt.Click("黛青"); err != nil {
		t.Fatalf("click preset 黛青: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref(prefAccent, ""); got != "#2f5d62" {
		t.Fatalf("accent pref = %q, want #2f5d62", got)
	}

	if err := tt.Click("自选主题色"); err != nil {
		t.Fatalf("click custom accent swatch: %v", err)
	}
	tt.Frame()
	if err := tt.Click("自选主题色色值"); err != nil {
		t.Fatalf("click custom accent input: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("#db2777")
	tt.Frame()
	if got := a.st.Pref(prefAccent, ""); got != "#db2777" {
		t.Fatalf("custom accent pref = %q, want #db2777", got)
	}

	if err := tt.Click("宽松"); err != nil {
		t.Fatalf("click density 宽松: %v", err)
	}
	tt.Frame()
	if got := a.st.Pref(prefUIDensity, ""); got != densityRoomy {
		t.Fatalf("density pref = %q, want %q", got, densityRoomy)
	}

	// Scroll down to interact with quick-action checkboxes.
	tt.Scroll(420, 420, 0, 400)
	settle(tt, 2)
	if _, ok := tt.AccessByRole(ui.RoleCheckBox, "复制引用"); !ok {
		t.Fatalf("expected RoleCheckBox for 复制引用")
	}
	if err := tt.Click("复制引用"); err != nil {
		t.Fatalf("click quick action 复制引用: %v", err)
	}
	tt.Frame()
	if a.quickActionOn("cite") {
		t.Fatal("quick action cite should be turned off after clicking label")
	}
}

func TestSettingsCardsAppearanceEnUSNoHan(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	a := prefsTestApp(t)
	_ = a.st.SetPref(prefUILanguage, i18n.EnUS)
	a.set.pane = paneAppearance

	tt := ui.NewTester(a.settingsView, 760, 760)
	tt.Frame()
	for _, s := range tt.Texts() {
		for _, r := range s {
			if r >= 0x4e00 && r <= 0x9fff {
				t.Fatalf("unexpected Han character in en-US appearance pane: %q", s)
			}
		}
	}
}

func TestWP11Screenshots(t *testing.T) {
	if os.Getenv("GOTERO_WP11_SHOTS") == "" {
		t.Skip("set GOTERO_WP11_SHOTS=1 to write WP-11 verification screenshots")
	}
	outDir := uxShotsOutDir(t)

	a := prefsTestApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	a.loadStyles()
	a.set.pane = paneAppearance

	tt := uxNewTester(a.settingsView, 760, 560)
	settle(tt, 2)
	uxWriteShot(t, tt, outDir, "wp11-appearance-light.png")

	tt.Scroll(420, 420, 0, 260)
	settle(tt, 2)
	uxWriteShot(t, tt, outDir, "wp11-appearance-light-low.png")

	tt.Scroll(420, 420, 0, -260)
	tt.SetDark(true)
	settle(tt, 2)
	uxWriteShot(t, tt, outDir, "wp11-appearance-dark.png")

	tt.Scroll(420, 420, 0, 260)
	settle(tt, 2)
	uxWriteShot(t, tt, outDir, "wp11-appearance-dark-low.png")
}
