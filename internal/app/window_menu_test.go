//go:build mygo_v0_pending

package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/platform"
)

func TestMenuAttachmentPlatformIsolation(t *testing.T) {
	for _, tc := range []struct {
		os      string
		wantApp bool
		wantWin bool
	}{
		{platform.Darwin, true, false},
		{platform.Windows, false, true},
		{platform.Linux, false, true},
	} {
		t.Run(tc.os, func(t *testing.T) {
			a, _ := freshApp(t)
			a.menuOS = tc.os
			var appMenu, winMenu *mygo.Menu
			a.setAppMenuFn = func(m *mygo.Menu) { appMenu = m }
			a.setWinMenuFn = func(m *mygo.Menu) { winMenu = m }

			a.menu()

			if (appMenu != nil) != tc.wantApp {
				t.Fatalf("%s: appMenu set = %v, want %v", tc.os, appMenu != nil, tc.wantApp)
			}
			if (winMenu != nil) != tc.wantWin {
				t.Fatalf("%s: winMenu set = %v, want %v", tc.os, winMenu != nil, tc.wantWin)
			}
			if a.menuBar == nil {
				t.Fatalf("%s: expected a.menuBar to be built", tc.os)
			}
		})
	}
}

func TestMenuBarDesktopLayoutWindowsAndLinux(t *testing.T) {
	for _, goos := range []string{platform.Windows, platform.Linux} {
		t.Run(goos, func(t *testing.T) {
			a, _ := freshApp(t)
			a.menuOS = goos
			bar := a.menuBarItems()
			got := make([]string, 0, len(bar))
			for _, it := range bar {
				got = append(got, it.Label)
			}
			want := []string{"文件", "编辑", "视图", "前往", "工具", "窗口", "帮助"}
			if !slices.Equal(got, want) {
				t.Fatalf("%s top menus = %v, want %v", goos, got, want)
			}
			file := bar[0].Submenu
			if menuItemByLabel(file, "设置…") == nil {
				t.Fatalf("%s: 设置… missing from 文件 menu", goos)
			}
			hasQuit := false
			for _, it := range file {
				if it.Role == mygo.RoleQuit {
					hasQuit = true
					break
				}
			}
			if !hasQuit {
				t.Fatalf("%s: RoleQuit missing from 文件 menu", goos)
			}
			help := bar[len(bar)-1].Submenu
			if menuItemByLabel(help, "关于 gotero") == nil {
				t.Fatalf("%s: 关于 gotero missing from 帮助 menu", goos)
			}
		})
	}
}

func TestMainWindowChromeMenuAndSettingsButtons(t *testing.T) {
	t.Run("windows", func(t *testing.T) {
		a, _, _ := uxFixtureApp(t)
		a.menuOS = platform.Windows
		settingsOpened := 0
		a.openSettingsFn = func() { settingsOpened++ }

		tt := ui.NewTester(a.rootView, 1400, 800)
		settle(tt, 4)

		menuBarRect, ok := tt.Find("主菜单栏")
		if !ok {
			t.Fatal("Windows main window should render 主菜单栏 row")
		}
		tabStripRect, ok := tt.Find("标签栏")
		if !ok {
			t.Fatal("Windows main window should render 标签栏 row")
		}
		if menuBarRect.Y >= tabStripRect.Y {
			t.Fatalf("主菜单栏 (y=%.1f) should sit above 标签栏 (y=%.1f)", menuBarRect.Y, tabStripRect.Y)
		}
		for _, topLabel := range []string{"文件", "编辑", "视图", "前往", "工具", "窗口", "帮助"} {
			r, ok := tt.Find(topLabel)
			if !ok {
				t.Fatalf("Windows 主菜单栏 missing %q", topLabel)
			}
			if r.Y < menuBarRect.Y || r.Y >= tabStripRect.Y {
				t.Fatalf("menu trigger %q (y=%.1f) should sit inside 主菜单栏 [%.1f, %.1f)", topLabel, r.Y, menuBarRect.Y, tabStripRect.Y)
			}
		}
		settingsBtn, ok := tt.Find("设置")
		if !ok {
			t.Fatal("Windows main window should render 设置 button")
		}
		if settingsBtn.Y >= tabStripRect.Y {
			t.Fatalf("设置 button (y=%.1f) should sit in Row 1 titlebar above 标签栏 (y=%.1f)", settingsBtn.Y, tabStripRect.Y)
		}

		// Clicking 设置 gear icon opens Settings.
		if err := tt.Click("设置"); err != nil {
			t.Fatalf("click 设置: %v", err)
		}
		settle(tt, 2)
		if settingsOpened != 1 {
			t.Fatalf("settingsOpened = %d, want 1", settingsOpened)
		}

		// CmdOrCtrl+, shortcut opens Settings.
		tt.Key(ui.Cmd, ui.KeyComma)
		settle(tt, 2)
		if settingsOpened != 2 {
			t.Fatalf("after Cmd+, settingsOpened = %d, want 2", settingsOpened)
		}

		// Clicking 文件 directly opens 1-level File dropdown (no extra hamburger layer).
		if err := tt.Click("文件"); err != nil {
			t.Fatalf("click 文件: %v", err)
		}
		settle(tt, 3)
		for _, want := range []string{"新建条目", "导入…", "从 Zotero 迁移…", "导出文库…", "设置…", "退出"} {
			if !tt.HasText(want) {
				t.Fatalf("文件 dropdown missing %q; texts=%v", want, tt.Texts())
			}
		}

		// Choosing 设置… directly from 文件 dropdown opens Settings.
		if err := tt.Click("设置…"); err != nil {
			t.Fatalf("click 设置… in 文件 menu: %v", err)
		}
		settle(tt, 2)
		if settingsOpened != 3 {
			t.Fatalf("after choosing 设置… from 文件 menu, settingsOpened = %d, want 3", settingsOpened)
		}

		// Clicking 工具 opens Tools dropdown.
		if err := tt.Click("工具"); err != nil {
			t.Fatalf("click 工具: %v", err)
		}
		settle(tt, 3)
		for _, want := range []string{"插件…", "管理附件", "RTF 扫描", "重建索引"} {
			if !tt.HasText(want) {
				t.Fatalf("工具 dropdown missing %q; texts=%v", want, tt.Texts())
			}
		}
	})

	t.Run("linux", func(t *testing.T) {
		a, _, _ := uxFixtureApp(t)
		a.menuOS = platform.Linux
		tt := ui.NewTester(a.rootView, 1400, 800)
		settle(tt, 3)
		if _, ok := tt.Find("主菜单栏"); !ok {
			t.Fatal("Linux main window should render 主菜单栏")
		}
		if _, ok := tt.Find("文件"); !ok {
			t.Fatal("Linux main window should render 文件 trigger")
		}
		if _, ok := tt.Find("设置"); !ok {
			t.Fatal("Linux main window should render 设置 button")
		}
	})

	t.Run("darwin", func(t *testing.T) {
		a, _, _ := uxFixtureApp(t)
		a.menuOS = platform.Darwin
		settingsOpened := 0
		a.openSettingsFn = func() { settingsOpened++ }

		tt := ui.NewTester(a.rootView, 1400, 800)
		settle(tt, 3)
		if _, ok := tt.Find("主菜单栏"); ok {
			t.Fatal("macOS main window should not render in-window 主菜单栏")
		}
		if _, ok := tt.Find("设置"); !ok {
			t.Fatal("macOS main window should render 设置 button")
		}
		if err := tt.Click("设置"); err != nil {
			t.Fatalf("click 设置 on darwin: %v", err)
		}
		settle(tt, 2)
		if settingsOpened != 1 {
			t.Fatalf("settingsOpened = %d, want 1", settingsOpened)
		}
	})
}

func TestReaderViewKeepsMenuAndSettingsButtons(t *testing.T) {
	a, atts := tabsApp(t, 1)
	a.menuOS = platform.Windows
	settingsOpened := 0
	a.openSettingsFn = func() { settingsOpened++ }

	a.openTab(atts[0])
	if a.activeReader() == nil {
		t.Fatal("expected active PDF reader")
	}

	tt := ui.NewTester(a.rootView, 1400, 800)
	settle(tt, 4)

	if _, ok := tt.Find("主菜单栏"); !ok {
		t.Fatal("PDF reader view should keep 主菜单栏 on Windows")
	}
	if _, ok := tt.Find("文件"); !ok {
		t.Fatal("PDF reader view should keep 文件 trigger on Windows")
	}
	if _, ok := tt.Find("设置"); !ok {
		t.Fatal("PDF reader view should keep 设置 button")
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click 设置 in reader view: %v", err)
	}
	settle(tt, 2)
	if settingsOpened != 1 {
		t.Fatalf("settingsOpened = %d, want 1", settingsOpened)
	}

	if err := tt.Click("视图"); err != nil {
		t.Fatalf("click 视图 in reader view: %v", err)
	}
	settle(tt, 3)
	if !tt.HasText("放大") || !tt.HasText("手形工具") {
		t.Fatalf("视图 dropdown in reader view missing reader items; texts=%v", tt.Texts())
	}
}

func TestVerticalTabsMenuAndSettingsButtons(t *testing.T) {
	a, _, _ := uxFixtureApp(t)
	a.menuOS = platform.Windows
	settingsOpened := 0
	a.openSettingsFn = func() { settingsOpened++ }

	if err := a.st.SetPref(prefTabsPlacement, "left"); err != nil {
		t.Fatal(err)
	}
	a.setBoolPref(prefTabsCollapsed, false)
	tt := ui.NewTester(a.rootView, 1400, 800)
	settle(tt, 3)
	if _, ok := tt.Find("主菜单栏"); !ok {
		t.Fatal("vertical tabs mode should keep 主菜单栏 on Windows")
	}
	if _, ok := tt.Find("文件"); !ok {
		t.Fatal("vertical tabs mode should expose 文件 menu")
	}
	if _, ok := tt.Find("设置"); !ok {
		t.Fatal("vertical tabs mode should expose 设置 button")
	}

	// Vertical tabs collapsed also retains Row 1 menubar and settings.
	a.setBoolPref(prefTabsCollapsed, true)
	settle(tt, 3)
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click 设置 in collapsed vertical rail mode: %v", err)
	}
	settle(tt, 2)
	if settingsOpened != 1 {
		t.Fatalf("settingsOpened = %d, want 1", settingsOpened)
	}
}

func TestParseMenuAccelerator(t *testing.T) {
	cases := []struct {
		in   string
		mods ui.Modifiers
		key  ui.Key
		ok   bool
	}{
		{"CmdOrCtrl+,", ui.Cmd, ui.KeyComma, true},
		{"CmdOrCtrl+Shift+I", ui.Cmd | ui.Shift, ui.KeyI, true},
		{"CmdOrCtrl+Shift+Alt+I", ui.Cmd | ui.Shift | ui.Alt, ui.KeyI, true},
		{"CmdOrCtrl+Plus", ui.Cmd, ui.KeyEqual, true},
		{"CmdOrCtrl+-", ui.Cmd, ui.KeyMinus, true},
		{"CmdOrCtrl+0", ui.Cmd, ui.Key0, true},
		{"F11", 0, ui.KeyF11, true},
		{"", 0, 0, false},
	}
	for _, tc := range cases {
		mods, key, ok := parseMenuAccelerator(tc.in)
		if ok != tc.ok || mods != tc.mods || key != tc.key {
			t.Errorf("parseMenuAccelerator(%q) = (%v, %v, %v), want (%v, %v, %v)",
				tc.in, mods, key, ok, tc.mods, tc.key, tc.ok)
		}
	}
}
