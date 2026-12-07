//go:build mygo_v0_pending

package app

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
)

func TestShowMenuBarIconPrefAndSettingsUI(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	a := prefsTestApp(t)
	if !a.showMenuBarIcon() {
		t.Fatal("showMenuBarIcon should default to true")
	}

	a.set.pane = paneGeneral
	tt := ui.NewTester(a.settingsView, 640, 1400)
	tt.Frame()
	if !tt.HasText("显示状态栏图标") {
		t.Fatalf("settings general missing menu bar icon toggle; texts=%v", tt.Texts())
	}

	info, ok := tt.AccessByRole(ui.RoleSwitch, "显示状态栏图标")
	if !ok {
		t.Fatalf("missing switch for 显示状态栏图标")
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Frame()
	if a.showMenuBarIcon() {
		t.Fatal("expected showMenuBarIcon to be false after toggling off")
	}
	if got := a.st.Pref(prefShowMenuBarIcon, ""); got != "false" {
		t.Fatalf("pref %s = %q, want %q", prefShowMenuBarIcon, got, "false")
	}

	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Frame()
	if !a.showMenuBarIcon() {
		t.Fatal("expected showMenuBarIcon to be true after toggling back on")
	}
	if got := a.st.Pref(prefShowMenuBarIcon, ""); got != "true" {
		t.Fatalf("pref %s = %q, want %q", prefShowMenuBarIcon, got, "true")
	}

	// Simulate user Command-dragging the status item off the menu bar.
	a.onTrayVisibilityChanged(false)
	if a.showMenuBarIcon() {
		t.Fatal("expected onTrayVisibilityChanged(false) to persist hidden state")
	}

	// Programmatic updates while traySyncing is true must not overwrite pref.
	a.traySyncing = true
	a.onTrayVisibilityChanged(true)
	a.traySyncing = false
	if a.showMenuBarIcon() {
		t.Fatal("expected traySyncing to suppress programmatic KVO feedback")
	}
}

func TestPanelFlyoutOptionsFallbackWithoutTray(t *testing.T) {
	a := prefsTestApp(t)
	if a.trayUsable() {
		t.Fatal("nil tray should not be usable")
	}
	if _, ok := a.panelFlyoutOptions(560, 440, ui.View(a.panelView)); ok {
		t.Fatal("expected panelFlyoutOptions to return ok=false when both tray and win are nil")
	}
}
