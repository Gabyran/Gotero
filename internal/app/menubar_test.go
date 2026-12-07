package app

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo"
)

func TestMenuBarMacLayout(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS 菜单栏")
	}
	needsWP(t, "WP-4b", "helpMenuItems")
	a := newV1App(t)
	bar := a.menuBarItems()
	app, file, edit, help := bar[0], bar[1], bar[2], bar[7]
	if menuByLabel(app.Submenu, "设置…") == nil {
		t.Fatal("设置… 应在应用菜单里")
	}
	if menuByLabel(file.Submenu, "设置…") != nil {
		t.Fatal("设置… 不该留在文件菜单")
	}
	if menuByLabel(app.Submenu, "关于 gotero") == nil || menuByLabel(help.Submenu, "关于 gotero") != nil {
		t.Fatal("关于 gotero 只该出现在应用菜单")
	}
	prev := false
	for _, it := range edit.Submenu {
		sep := it.Type == mygo.MenuItemSeparator
		if sep && prev {
			t.Fatal("编辑菜单里有连续分隔线")
		}
		prev = sep
	}
}

func TestReaderOnlyMenusFollowActiveReader(t *testing.T) {
	needsWP(t, "WP-4b", "helpMenuItems")
	a := newV1App(t)
	a.nativeOnlyMenu = nil
	a.menuBarItems()
	if len(a.nativeOnlyMenu) == 0 {
		t.Fatal("没有登记仅阅读器可用的菜单项")
	}
	a.syncNativeMenus()
	for _, it := range a.nativeOnlyMenu {
		if it.IsEnabled() {
			t.Fatalf("%q 没有打开阅读器时应置灰", it.Label)
		}
	}
}
