package app

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
)

func st2cKeysView(a *App) func() {
	return func() {
		a.bindKeyShortcuts()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			a.quickSearchBar()
			a.sidebar()
		})
	}
}

func TestKeyPrefTakesEffectInLibrary(t *testing.T) {
	a := st2cApp(t)
	tt := newV1Tester(t, st2cKeysView(a), 600, 400)
	st2cSettle(tt, 2)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	tt.Frame()
	if a.sv().input == nil || !a.sv().input.Focused() {
		t.Fatal("默认的 ⌘⇧K 没有触发快速搜索")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
	tt.Frame()
	if !a.set.libraryPane.Focused() {
		t.Fatal("默认的 ⌘⇧L 没有聚焦文库窗格")
	}
	if a.sv().input.Focused() {
		t.Fatal("切到文库窗格后快速搜索框仍保持焦点")
	}
	a.setKeyPref("quicksearch", "G")
	st2cSettle(tt, 2)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyG)
	tt.Frame()
	if !a.sv().input.Focused() {
		t.Fatal("改成 G 后 ⌘⇧G 没有触发快速搜索")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
	tt.Frame()
	st2cSettle(tt, 2)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	tt.Frame()
	if a.sv().input.Focused() {
		t.Fatal("旧的 ⌘⇧K 仍然生效")
	}
}

func TestKeyConflictDoesNotFireShadowedCommand(t *testing.T) {
	a := st2cApp(t)
	a.setKeyPref("newNote", "K")
	tt := newV1Tester(t, st2cKeysView(a), 600, 400)
	st2cSettle(tt, 2)
	before, err := a.st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	st2cSettle(tt, 2)
	if a.sv().input == nil || !a.sv().input.Focused() {
		t.Fatal("冲突的 ⌘⇧K 没有触发快速搜索")
	}
	after, err := a.st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("冲突的 ⌘⇧K 同时新建了条目：%d -> %d", len(before), len(after))
	}
}

func TestSettingsKeysRendersCardsAndKeycaps(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneShortcuts
	tt := newV1Tester(t, a.settingsView, 760, 560)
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
	tt := newV1Tester(t, a.settingsView, 760, 560)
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
	tt := newV1Tester(t, a.settingsView, 760, 560)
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
	tt := newV1Tester(t, a.settingsView, 760, 560)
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

func TestSettingsKeysRenderShots(t *testing.T) {
	dir := filepath.Join("..", "..", "screenshots")
	for _, shot := range []struct {
		dark bool
		name string
	}{{false, "wp3-keys-light.png"}, {true, "wp3-keys-dark.png"}} {
		a := prefsTestApp(t)
		a.set.pane = paneShortcuts
		rs := a.keyRecState()
		rs.recCmd.Set("quicksearch")
		rs.conflict.Set(keyConflict{cmd: "quicksearch", key: "B", other: "给选中的条目打标签"})
		tt := newV1Tester(t, a.settingsView, 760, 560)
		tt.SetScale(2)
		tt.SetDark(shot.dark)
		st2cShot(t, tt, dir, shot.name)
	}
}
