//go:build mygo_v0_pending

package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/platform"
)

func TestKeyPrefTakesEffectInLibrary(t *testing.T) {
	a, _ := searchApp(t)
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	tt.Frame()
	if !tt.Focused("快速搜索") {
		t.Fatal("默认的 ⌘⇧K 没有聚焦快速搜索框")
	}
	a.srch.focus = false
	if err := a.st.SetPref("keys.quicksearch", "G"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
	tt.Frame()
	if !tt.Focused("快速搜索") {
		t.Fatal("改成 G 后 ⌘⇧G 没有聚焦快速搜索框")
	}
	a.srch.focus = false
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	tt.Frame()
	if a.srch.focus {
		t.Fatal("旧的 ⌘⇧K 仍然生效")
	}
}

func TestKeyConflictDoesNotFireShadowedCommand(t *testing.T) {
	a, _ := searchApp(t)
	if err := a.st.SetPref("keys.newNote", "K"); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	before := len(a.items)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	tt.Frame()
	if !tt.Focused("快速搜索") {
		t.Fatal("冲突的 ⌘⇧K 没有触发快速搜索")
	}
	if len(a.items) != before {
		t.Fatalf("冲突的 ⌘⇧K 同时新建了条目：%d -> %d", before, len(a.items))
	}
}

func TestSettingsKeysRendersCardsAndKeycaps(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneShortcuts
	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()

	for _, want := range []string{
		"快捷键",
		"点右边的按键，再按一个字母就换好了。",
		"新建笔记",
		"聚焦文库窗格",
		"快速搜索",
		"给选中的条目打标签",
		"复制选定条目的引注到剪贴板",
		"复制选定的条目到剪贴板",
		"恢复默认",
		"O", "L", "K", "B", "A", "C",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
	for _, mod := range keyModCaps(runtime.GOOS) {
		if !tt.HasText(mod) {
			t.Fatalf("missing modifier keycap %q in %v", mod, tt.Texts())
		}
	}
	for _, hidden := range []string{"新建条目", "订阅条目全部标为已读/未读", "灰色的项在本版 gotero 还没有对应功能。"} {
		if tt.HasText(hidden) {
			t.Fatalf("unimplemented entry %q should not be shown", hidden)
		}
	}
}

func TestSettingsKeysRecordConflictReassignAndReset(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneShortcuts
	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()

	if err := tt.Click("修改「快速搜索」快捷键"); err != nil {
		t.Fatalf("click quicksearch keycap: %v", err)
	}
	tt.Frame()
	if !tt.HasText("按一个字母…") {
		t.Fatalf("expected recording prompt: %v", tt.Texts())
	}

	// Pressing B conflicts with addTag.
	tt.Key(0, ui.KeyB)
	tt.Frame()
	if !tt.HasText("按一个字母…") {
		t.Fatalf("expected to stay in recording mode on conflict: %v", tt.Texts())
	}
	if !tt.HasText("刚按的 B 已经给「给选中的条目打标签」用了，换一个字母") {
		t.Fatalf("expected conflict warning: %v", tt.Texts())
	}
	if got := a.keyLetter("quicksearch"); got != "K" {
		t.Fatalf("conflict should not overwrite pref, got %q", got)
	}

	// Pressing free letter G saves it and exits recording.
	tt.Key(0, ui.KeyG)
	tt.Frame()
	if tt.HasText("按一个字母…") {
		t.Fatalf("expected recording mode to end: %v", tt.Texts())
	}
	if got := a.keyLetter("quicksearch"); got != "G" {
		t.Fatalf("quicksearch pref = %q, want G", got)
	}
	if !tt.HasText("G") {
		t.Fatalf("expected updated keycap G in %v", tt.Texts())
	}

	// Pressing Escape cancels recording without changing pref.
	if err := tt.Click("修改「新建笔记」快捷键"); err != nil {
		t.Fatalf("click newNote keycap: %v", err)
	}
	tt.Frame()
	if !tt.HasText("按一个字母…") {
		t.Fatalf("expected recording prompt for newNote: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("按一个字母…") {
		t.Fatalf("escape should cancel recording: %v", tt.Texts())
	}
	if got := a.keyLetter("newNote"); got != "O" {
		t.Fatalf("newNote pref changed after escape: %q", got)
	}

	// Restore defaults resets modified key.
	if err := tt.Click("恢复默认"); err != nil {
		t.Fatalf("click reset: %v", err)
	}
	tt.Frame()
	if got := a.keyLetter("quicksearch"); got != "K" {
		t.Fatalf("quicksearch after reset = %q, want K", got)
	}
}

func TestSettingsKeysPersistedConflictWarning(t *testing.T) {
	a := prefsTestApp(t)
	if err := a.st.SetPref("keys.newNote", "K"); err != nil {
		t.Fatal(err)
	}
	a.set.pane = paneShortcuts
	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()

	for _, want := range []string{"与「快速搜索」冲突", "与「新建笔记」冲突"} {
		if !tt.HasText(want) {
			t.Fatalf("missing conflict desc %q: %v", want, tt.Texts())
		}
	}
}

func TestSettingsKeysEnUSNoChineseResidue(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	a := prefsTestApp(t)
	a.set.pane = paneShortcuts
	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()

	assertNoHan := func(texts []string) {
		t.Helper()
		for _, s := range texts {
			for _, r := range s {
				if unicode.Is(unicode.Han, r) {
					t.Fatalf("en-US shortcuts pane contains Han text: %q", s)
				}
			}
		}
	}
	assertNoHan(tt.Texts())

	if err := tt.Click(trf("修改「%s」快捷键", tr("快速搜索"))); err != nil {
		t.Fatalf("click quicksearch in en-US: %v", err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyB)
	tt.Frame()
	assertNoHan(tt.Texts())
}

func wp3MarginaliaTheme(dark bool) *ui.Theme {
	var th ui.Theme
	if dark {
		th = *ui.DarkTheme()
		th.Dark = true
		th.Background = ui.Hex("#16181c")
		th.Surface = ui.Hex("#22252b")
		th.SurfaceHover = ui.Hex("#2a2d34")
		th.SurfacePressed = ui.Hex("#343841")
		th.Border = ui.Hex("#3a3e47")
		th.Text = ui.Hex("#ecebe6")
		th.TextMuted = ui.Hex("#858a95")
		th.Accent = ui.Hex("#9db8dc")
		th.AccentText = ui.Hex("#0f1a2b")
		th.Danger = ui.Hex("#f08a7b")
		th.Warning = ui.Hex("#e0a458")
		th.Success = ui.Hex("#6dbb88")
		th.Focus = ui.RGBA(157, 184, 220, 0.50)
	} else {
		th = *ui.LightTheme()
		th.Dark = false
		th.Background = ui.Hex("#fbfbf9")
		th.Surface = ui.Hex("#ffffff")
		th.SurfaceHover = ui.Hex("#f4f3ef")
		th.SurfacePressed = ui.Hex("#e8e7e1")
		th.Border = ui.Hex("#dcdad3")
		th.Text = ui.Hex("#111318")
		th.TextMuted = ui.Hex("#7b8291")
		th.Accent = ui.Hex("#1d3557")
		th.AccentText = ui.Hex("#ffffff")
		th.Danger = ui.Hex("#a3271b")
		th.Warning = ui.Hex("#b06a1b")
		th.Success = ui.Hex("#2f7a4b")
		th.Focus = ui.RGBA(29, 53, 87, 0.45)
	}
	return &th
}

func TestSettingsKeysRenderShots(t *testing.T) {
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	render := func(dark bool, name string) {
		a := prefsTestApp(t)
		a.set.pane = paneShortcuts
		rs := a.keyRecState()
		rs.recCmd = "quicksearch"
		rs.conflictCmd = "quicksearch"
		rs.conflictKey = "B"
		rs.conflictOther = "给选中的条目打标签"

		th := wp3MarginaliaTheme(dark)
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(th)
			ui.Row(c).Fill().Background(th.Background).AlignItems(ui.Stretch).Children(func() {
				ui.Box(c).Width(180).FillHeight().Background(marginColor(th)).BorderWidth(0, 1, 0, 0).BorderColor(th.Border).Children(func() {
					ui.Column(c).Padding(10).Gap(2).Children(func() {
						for i, label := range paneNames {
							row := ui.Row(c).Height(32).Padding(0, 8).Radius(8).AlignItems(ui.Center)
							if i == paneShortcuts {
								row.Background(th.Surface).BorderWidth(1).BorderColor(th.Border)
							}
							row.Children(func() {
								ui.Text(c, tr(label)).FontSize(13)
							})
						}
					})
				})
				ui.Scroll(c).Fill().Padding(22, 28, 28, 28).Gap(12).Children(func() {
					a.settingsKeys(c)
				})
			})
		}, 760, 560)
		tt.SetScale(2)
		tt.SetDark(dark)
		tt.Frame()
		img := tt.Image()
		if img == nil {
			t.Fatalf("nil image for %s", name)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	render(false, "wp3-keys-light.png")
	render(true, "wp3-keys-dark.png")
	_ = platform.Darwin
}
