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

func TestTrayIconGoPageRender(t *testing.T) {
	raw := trayIcon()
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode(trayIcon()): %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 36 || b.Dy() != 36 {
		t.Fatalf("trayIcon size = %dx%d, want 36x36", b.Dx(), b.Dy())
	}
	alphaAt := func(x, y int) uint8 {
		_, _, _, a := img.At(x, y).RGBA()
		return uint8(a >> 8)
	}
	// Outer margin and bottom-right dog-ear cut must be transparent.
	for _, pt := range [][2]int{{0, 0}, {35, 0}, {0, 35}, {31, 31}, {29, 29}} {
		if a := alphaAt(pt[0], pt[1]); a != 0 {
			t.Errorf("corner/cut pixel (%d,%d) alpha = %d, want 0", pt[0], pt[1], a)
		}
	}
	// Solid paper body and interior counters must be opaque.
	for _, pt := range [][2]int{{12, 8}, {11, 18}, {23, 18}, {26, 10}, {10, 27}} {
		if a := alphaAt(pt[0], pt[1]); a < 240 {
			t.Errorf("solid body pixel (%d,%d) alpha = %d, want >= 240", pt[0], pt[1], a)
		}
	}
	// Knocked-out G stroke, o ring, and dog-ear crease must be clear.
	for _, pt := range [][2]int{{8, 16}, {15, 16}, {26, 18}, {23, 29}} {
		if a := alphaAt(pt[0], pt[1]); a > 40 {
			t.Errorf("knockout pixel (%d,%d) alpha = %d, want <= 40", pt[0], pt[1], a)
		}
	}
	// Supersampling must produce intermediate anti-aliased edge pixels.
	semi := 0
	for y := 0; y < 36; y++ {
		for x := 0; x < 36; x++ {
			if a := alphaAt(x, y); a > 0 && a < 255 {
				semi++
			}
		}
	}
	if semi < 40 {
		t.Errorf("expected anti-aliased edge pixels, got only %d", semi)
	}
}
