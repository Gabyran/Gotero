package app

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/platform"
)

func (a *App) showWindowMenuButton() bool {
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

func (a *App) windowMenuButton(c *ui.Context) {
	if !a.showWindowMenuButton() {
		return
	}
	t := c.Theme()
	m := margin(t)
	label := tr("主菜单")
	b := ui.ButtonBase(c.Key("window-menu-btn")).Size(28, 26).Radius(6).
		Justify(ui.Center).AlignItems(ui.Center).Shrink(0).
		Label(label).Tooltip(label)
	active := a.windowMenuOpen || b.Hovered()
	iconCol := t.TextMuted
	if active {
		b.Background(m.Fill)
		iconCol = t.Text
	}
	hoverFade(b, active)
	b.Children(func() {
		ui.Icon(c, icons.Get("menu")).FontSize(15).TextColor(iconCol)
	})
	b.PopoverMenuButton(a.buildWindowPopoverMenu, ui.PopoverMenuButtonOptions{
		Open: &a.windowMenuOpen,
	})
}

func (a *App) windowSettingsButton(c *ui.Context) {
	t := c.Theme()
	m := margin(t)
	label := tr("设置")
	tip := label + " (" + platform.Shortcut(a.menuTargetOS(), platform.ModCmd, ",") + ")"
	b := ui.ButtonBase(c.Key("window-settings-btn")).Size(28, 26).Radius(6).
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

func (a *App) buildWindowPopoverMenu(m *ui.Menu) {
	items := a.ensureMenuBar().Items()
	a.populatePopoverMenuItems(m, items)
	m.Separator()
	if m.Item(tr("设置…")).ID("window-menu-settings").Shortcut(ui.Cmd, ui.KeyComma).Chosen() {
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
