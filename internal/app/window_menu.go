//go:build mygo_v0_pending

package app

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/platform"
)

func (a *App) showWindowMenuBar() bool {
	return a.menuTargetOS() != platform.Darwin
}

func (a *App) ensureMenuBar() *mygo.Menu {
	if a.menuBar == nil {
		a.nativeOnlyMenu = nil
		a.menuBar = mygo.NewMenu(a.menuBarItems())
		a.syncNativeMenus()
	}
	return a.menuBar
}

// windowTitleMenuBar renders the Zotero 7-style integrated title + horizontal
// menu bar row on Windows and Linux (Row 1 above the dedicated tab strip).
func (a *App) windowTitleMenuBar(c *ui.Context) {
	if !a.showWindowMenuBar() {
		return
	}
	t := c.Theme()
	m := margin(t)
	bar := c.TitleBar()
	h := max(bar.Height, 30)
	topItems := a.ensureMenuBar().Items()
	if len(a.winMenuOpen) < len(topItems) {
		grown := make([]bool, len(topItems))
		copy(grown, a.winMenuOpen)
		a.winMenuOpen = grown
	}
	anyOpen := slices.Contains(a.winMenuOpen[:len(topItems)], true)

	ui.Row(c).Height(h).Padding(0, bar.Right+10, 0, bar.Left+8).Gap(4).AlignItems(ui.Center).
		Background(m.Margin).DragWindow().Label(tr("主菜单栏")).Children(func() {
		ui.Row(c).Height(h).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
			for i, top := range topItems {
				if top == nil || !top.IsVisible() || len(top.Submenu) == 0 {
					continue
				}
				idx := i
				subItems := top.Submenu
				label := a.popoverMenuLabel(top)
				b := ui.ButtonBase(c.Key("win-menu-"+strconv.Itoa(idx))).Height(24).Padding(0, 9).Radius(5).
					Justify(ui.Center).AlignItems(ui.Center).Shrink(0).Label(label)
				hovered := b.Hovered()
				if anyOpen && !a.winMenuOpen[idx] && hovered {
					a.winMenuOpen[idx] = true
				}
				opened := a.winMenuOpen[idx]
				textCol := m.InkSecondary
				switch {
				case opened:
					b.Background(m.FillStrong)
					textCol = m.Ink
				case hovered:
					b.Background(m.Fill)
					textCol = m.Ink
				}
				hoverFade(b, opened || hovered)
				b.Children(func() {
					ui.Text(c, label).FontSize(12).TextColor(textCol).SingleLine()
				})
				b.PopoverMenuButton(func(menu *ui.Menu) {
					a.populatePopoverMenuItems(menu, subItems)
				}, ui.PopoverMenuButtonOptions{
					Open: &a.winMenuOpen[idx],
				})
			}
		})
		ui.Spacer(c)
		ui.Row(c).Height(h).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
			a.updatePill(c)
			a.windowSettingsButton(c)
		})
	})
}

func (a *App) windowSettingsButton(c *ui.Context) {
	t := c.Theme()
	m := margin(t)
	label := tr("设置")
	tip := label + " (" + platform.Shortcut(a.menuTargetOS(), platform.ModCmd, ",") + ")"
	btnH := float32(26)
	if a.showWindowMenuBar() {
		btnH = 24
	}
	b := ui.ButtonBase(c.Key("window-settings-btn")).Size(28, btnH).Radius(6).
		Justify(ui.Center).AlignItems(ui.Center).Shrink(0).
		Label(label).Tooltip(tip)
	hovered := b.Hovered()
	iconCol := t.TextMuted
	if hovered {
		b.Background(m.Fill)
		iconCol = t.Text
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Icon(c, icons.Get("settings")).FontSize(15).TextColor(iconCol)
	})
	if b.Clicked() {
		a.triggerSettings()
	}
}

func (a *App) populatePopoverMenuItems(m *ui.Menu, items []*mygo.MenuItem) {
	hasItem := false
	pendingSep := false
	for _, it := range items {
		if it == nil || !it.IsVisible() {
			continue
		}
		if it.Type == mygo.MenuItemSeparator {
			if hasItem {
				pendingSep = true
			}
			continue
		}
		if !a.canRenderInPopoverMenu(it) {
			continue
		}
		if pendingSep {
			m.Separator()
			pendingSep = false
		}
		hasItem = true
		a.addPopoverMenuItem(m, it)
	}
}

func (a *App) canRenderInPopoverMenu(it *mygo.MenuItem) bool {
	if it == nil || !it.IsVisible() || it.Type == mygo.MenuItemSeparator {
		return false
	}
	if len(it.Submenu) > 0 {
		for _, child := range it.Submenu {
			if a.canRenderInPopoverMenu(child) {
				return true
			}
		}
		return false
	}
	switch it.Role {
	case mygo.RoleUndo, mygo.RoleRedo, mygo.RoleCut, mygo.RoleCopy,
		mygo.RolePaste, mygo.RolePasteAndMatchStyle, mygo.RoleDelete, mygo.RoleSelectAll,
		mygo.RoleServices, mygo.RoleHide, mygo.RoleHideOthers, mygo.RoleUnhide,
		mygo.RoleFront, mygo.RoleAbout:
		return false
	}
	return a.popoverMenuLabel(it) != ""
}

func (a *App) popoverMenuLabel(it *mygo.MenuItem) string {
	switch it.Role {
	case mygo.RoleMinimize:
		return tr("最小化")
	case mygo.RoleZoom:
		if a.win != nil && a.win.IsMaximized() {
			return tr("还原窗口")
		}
		return tr("最大化")
	case mygo.RoleClose:
		return tr("关闭窗口")
	case mygo.RoleToggleFullScreen:
		return tr("全屏")
	case mygo.RoleQuit:
		return tr("退出")
	}
	return it.Label
}

func (a *App) addPopoverMenuItem(m *ui.Menu, it *mygo.MenuItem) {
	label := a.popoverMenuLabel(it)
	if len(it.Submenu) > 0 {
		sub := m.Submenu(label, func(sm *ui.Menu) {
			a.populatePopoverMenuItems(sm, it.Submenu)
		})
		if it.ID != "" {
			sub.ID(it.ID)
		}
		if !it.IsEnabled() {
			sub.Disabled(true)
		}
		return
	}
	item := m.Item(label)
	if it.ID != "" {
		item.ID(it.ID)
	}
	if !it.IsEnabled() {
		item.Disabled(true)
	}
	switch it.Type {
	case mygo.MenuItemCheckbox:
		item.Checked(it.IsChecked())
	case mygo.MenuItemRadio:
		item.Radio(it.IsChecked())
	}
	if mods, key, ok := parseMenuAccelerator(it.Accelerator); ok {
		item.Shortcut(mods, key)
	}
	if item.Chosen() {
		switch it.Type {
		case mygo.MenuItemCheckbox:
			it.SetChecked(!it.IsChecked())
		case mygo.MenuItemRadio:
			it.SetChecked(true)
		}
		a.invokePopoverMenuItem(it)
	}
}

func (a *App) invokePopoverMenuItem(it *mygo.MenuItem) {
	if it.Click != nil {
		it.Click(it, a.win)
		return
	}
	switch it.Role {
	case mygo.RoleMinimize:
		if a.win != nil {
			a.win.Minimize()
		}
	case mygo.RoleZoom:
		if a.win != nil {
			if a.win.IsMaximized() {
				a.win.Unmaximize()
			} else {
				a.win.Maximize()
			}
		}
	case mygo.RoleClose:
		if a.win != nil {
			a.win.Close()
		}
	case mygo.RoleToggleFullScreen:
		if a.win != nil {
			a.win.SetFullScreen(!a.win.IsFullScreen())
		}
	case mygo.RoleQuit:
		mygo.App.Quit()
	}
}

func parseMenuAccelerator(acc string) (ui.Modifiers, ui.Key, bool) {
	acc = strings.TrimSpace(acc)
	if acc == "" {
		return 0, 0, false
	}
	parts := strings.Split(acc, "+")
	var mods ui.Modifiers
	var keyToken string
	for i, raw := range parts {
		p := strings.TrimSpace(raw)
		if p == "" {
			if i == len(parts)-1 {
				keyToken = "+"
			}
			continue
		}
		if i < len(parts)-1 {
			switch strings.ToLower(p) {
			case "cmdorctrl", "commandorcontrol":
				mods |= ui.Cmd
			case "cmd", "command", "super", "meta":
				mods |= ui.Super
			case "ctrl", "control":
				mods |= ui.Ctrl
			case "shift":
				mods |= ui.Shift
			case "alt", "option":
				mods |= ui.Alt
			default:
				return 0, 0, false
			}
			continue
		}
		keyToken = p
	}
	if keyToken == "" {
		return 0, 0, false
	}
	upper := strings.ToUpper(keyToken)
	if k, ok := keyLetters[upper]; ok {
		return mods, k, true
	}
	switch upper {
	case "PLUS", "+":
		return mods, ui.KeyEqual, true
	case "MINUS":
		return mods, ui.KeyMinus, true
	case "TAB":
		return mods, ui.KeyTab, true
	case "ENTER", "RETURN":
		return mods, ui.KeyEnter, true
	case "ESC", "ESCAPE":
		return mods, ui.KeyEscape, true
	case "SPACE":
		return mods, ui.KeySpace, true
	case "BACKSPACE":
		return mods, ui.KeyBackspace, true
	case "DELETE", "DEL":
		return mods, ui.KeyDelete, true
	case "LEFT":
		return mods, ui.KeyLeft, true
	case "RIGHT":
		return mods, ui.KeyRight, true
	case "UP":
		return mods, ui.KeyUp, true
	case "DOWN":
		return mods, ui.KeyDown, true
	case "F1":
		return mods, ui.KeyF1, true
	case "F2":
		return mods, ui.KeyF2, true
	case "F3":
		return mods, ui.KeyF3, true
	case "F4":
		return mods, ui.KeyF4, true
	case "F5":
		return mods, ui.KeyF5, true
	case "F6":
		return mods, ui.KeyF6, true
	case "F7":
		return mods, ui.KeyF7, true
	case "F8":
		return mods, ui.KeyF8, true
	case "F9":
		return mods, ui.KeyF9, true
	case "F10":
		return mods, ui.KeyF10, true
	case "F11":
		return mods, ui.KeyF11, true
	case "F12":
		return mods, ui.KeyF12, true
	}
	return 0, 0, false
}
