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

		menuBtn, ok := tt.Find("主菜单")
		if !ok {
			t.Fatal("Windows main window should render 主菜单 button")
		}
		settingsBtn, ok := tt.Find("设置")
		if !ok {
			t.Fatal("Windows main window should render 设置 button")
		}
		libTab, ok := tt.Find("我的文库")
		if !ok {
			t.Fatal("missing 我的文库 tab")
		}
		if menuBtn.X >= libTab.X {
			t.Fatalf("主菜单 button (x=%.1f) should sit before 我的文库 tab (x=%.1f)", menuBtn.X, libTab.X)
		}
		if settingsBtn.X <= libTab.X+libTab.W {
			t.Fatalf("设置 button (x=%.1f) should sit on the right side of the tab strip", settingsBtn.X)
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

		// Clicking 主菜单 opens the full application menu popover.
		if err := tt.Click("主菜单"); err != nil {
			t.Fatalf("click 主菜单: %v", err)
		}
		settle(tt, 3)
		for _, want := range []string{"文件", "编辑", "视图", "前往", "工具", "窗口", "帮助", "设置…"} {
			if !tt.HasText(want) {
				t.Fatalf("主菜单 popover missing %q; texts=%v", want, tt.Texts())
			}
		}

		// Choosing top-level 设置… inside 主菜单 opens Settings.
		if err := tt.Click("设置…"); err != nil {
			t.Fatalf("click 设置… in 主菜单: %v", err)
		}
		settle(tt, 2)
		if settingsOpened != 3 {
			t.Fatalf("after choosing 设置… from 主菜单, settingsOpened = %d, want 3", settingsOpened)
		}
	})

	t.Run("linux", func(t *testing.T) {
		a, _, _ := uxFixtureApp(t)
		a.menuOS = platform.Linux
		tt := ui.NewTester(a.rootView, 1400, 800)
		settle(tt, 3)
		if _, ok := tt.Find("主菜单"); !ok {
			t.Fatal("Linux main window should render 主菜单 button")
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
		if _, ok := tt.Find("主菜单"); ok {
			t.Fatal("macOS main window should not render redundant 主菜单 button")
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

	if _, ok := tt.Find("主菜单"); !ok {
		t.Fatal("PDF reader view should keep 主菜单 button on Windows")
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

	if err := tt.Click("主菜单"); err != nil {
		t.Fatalf("click 主菜单 in reader view: %v", err)
	}
	settle(tt, 3)
	if !tt.HasText("文件") || !tt.HasText("视图") || !tt.HasText("设置…") {
		t.Fatalf("主菜单 popover in reader view missing expected items; texts=%v", tt.Texts())
	}
}

func TestVerticalTabsMenuAndSettingsButtons(t *testing.T) {
	a, _, _ := uxFixtureApp(t)
	a.menuOS = platform.Windows
	settingsOpened := 0
	a.openSettingsFn = func() { settingsOpened++ }

	// Vertical tabs expanded (TitleBar.Height == 0 in headless tester).
	if err := a.st.SetPref(prefTabsPlacement, "left"); err != nil {
		t.Fatal(err)
	}
	a.setBoolPref(prefTabsCollapsed, false)
	tt := ui.NewTester(a.rootView, 1400, 800)
	settle(tt, 3)
	if _, ok := tt.Find("主菜单"); !ok {
		t.Fatal("vertical tabs expanded should expose 主菜单")
	}
	if _, ok := tt.Find("设置"); !ok {
		t.Fatal("vertical tabs expanded should expose 设置")
	}

	// Vertical tabs collapsed.
	a.setBoolPref(prefTabsCollapsed, true)
	settle(tt, 3)
	if _, ok := tt.Find("主菜单"); !ok {
		t.Fatal("vertical tabs collapsed should expose 主菜单")
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click 设置 in collapsed vertical rail: %v", err)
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
