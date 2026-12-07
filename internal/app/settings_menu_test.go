//go:build mygo_v0_pending

package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
)

func TestSettingsMenusPaneCardRows(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneMenus
	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()

	for _, want := range []string{
		"菜单管理",
		"决定在条目上点右键时出现哪些项。拖左边的把手调顺序。",
		"打开和查看",
		"笔记和附件",
		"复制和导出",
		"整理",
		"期刊与被引",
		"阅读状态",
		"维护",
		"右键菜单预览",
		"恢复默认",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in menu settings texts: %v", want, tt.Texts())
		}
	}

	reveal := revealKey()
	if err := tt.Click(reveal); err != nil {
		t.Fatalf("click label: %v", err)
	}
	tt.Frame()
	if !a.menuEntryHidden(reveal) {
		t.Fatal("clicking label did not hide menu entry")
	}
	if raw := a.st.Pref(prefItemMenuCfg, ""); !strings.Contains(raw, reveal) {
		t.Fatalf("hidden menu item not persisted to pref: %q", raw)
	}

	if err := tt.Click("添加笔记"); err != nil {
		t.Fatalf("click 添加笔记: %v", err)
	}
	tt.Frame()
	if !a.menuEntryHidden("添加笔记") {
		t.Fatal("clicking 添加笔记 did not hide menu entry")
	}

	if err := tt.Click("恢复默认"); err != nil {
		t.Fatalf("click reset: %v", err)
	}
	tt.Frame()
	if a.menuEntryHidden(reveal) || a.menuEntryHidden("添加笔记") {
		t.Fatal("reset did not restore hidden menu entries")
	}
}

func TestSettingsMenusDragHandleInsideRow(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneMenus
	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()

	before := append([]string(nil), a.menuCfg().order...)
	src, ok := tt.Find("拖动第 1 项")
	if !ok {
		t.Fatal("missing drag handle")
	}
	lbl, ok := tt.Find(before[0])
	if !ok {
		t.Fatalf("missing first row label %q", before[0])
	}
	// Handle must sit inside the same row on the left, not above the row.
	if src.X >= lbl.X {
		t.Fatalf("drag handle X=%v not left of label X=%v", src.X, lbl.X)
	}
	if src.Y+src.H < lbl.Y || src.Y > lbl.Y+lbl.H {
		t.Fatalf("drag handle Y=[%v,%v] outside row label Y=[%v,%v]", src.Y, src.Y+src.H, lbl.Y, lbl.Y+lbl.H)
	}

	dst, ok := tt.Find(before[2])
	if !ok {
		t.Fatalf("missing target row %q", before[2])
	}
	x, y := src.X+src.W/2, src.Y+src.H/2
	tt.Press(x, y)
	for i := 1; i <= 6; i++ {
		tt.Move(x, y+(dst.Y+dst.H/2-y)*float32(i)/6)
	}
	tt.Release(x, dst.Y+dst.H/2)
	settle(tt, 4)
	after := a.menuCfg().order
	if after[2] != before[0] {
		t.Fatalf("drag did not move %q to index 2: %v", before[0], after[:5])
	}
}

func TestSettingsMenusEnUSNoChinese(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	a := prefsTestApp(t)
	_ = a.st.SetPref(prefUILanguage, i18n.EnUS)
	a.set.pane = paneMenus
	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()

	for _, want := range []string{
		"Menu Manager",
		"Choose which items appear in the item context menu. Drag the left handle to reorder.",
		"Open & View",
		"Notes & Attachments",
		"Copy & Export",
		"Context Menu Preview",
		"Restore Defaults",
	} {
		if !tt.HasText(want) {
			t.Fatalf("en-US missing %q in %v", want, tt.Texts())
		}
	}
	for _, s := range tt.Texts() {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				t.Fatalf("en-US menu pane contains Han text: %q", s)
			}
		}
	}
}

func TestSettingsMenusScreenshots(t *testing.T) {
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeShot := func(name string, dark bool) {
		a := prefsTestApp(t)
		a.set.pane = paneMenus
		a.setMenuItemHidden("复制引用键", true)
		tt := ui.NewTesterWith(a.settingsView, 760, 560, ui.TesterOptions{Dark: dark})
		tt.SetScale(2)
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
	writeShot("wp4-menus-light.png", false)
	writeShot("wp4-menus-dark.png", true)
}

func TestSettingsMenusPreviewUsesRealSubmenus(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneMenus
	tt := ui.NewTester(a.settingsView, 980, 640)
	tt.SetScale(2)
	tt.Frame()
	for _, want := range []string{"阅读进度 ›", "导出 ›", "更新数据 ›"} {
		if !tt.HasText(want) {
			t.Fatalf("preview missing %q: %v", want, tt.Texts())
		}
	}
	for _, gone := range []string{"期刊与被引 ›", "维护 ›", "阅读状态 ›"} {
		if tt.HasText(gone) {
			t.Fatalf("preview still shows settings group %q as a submenu", gone)
		}
	}
	p7WriteShot(t, tt, "p7-menu-settings-preview.png")
}
