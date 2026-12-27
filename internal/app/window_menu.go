package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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

var (
	winMenuLook   = s.Of(s.Height(24), s.Padding(0, spaceGroup), s.Radius(5), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true), hoverFade(s.Background(marginStyle.Fill)))
	winMenuOpened = s.Background(marginStyle.FillStrong)
)

func (a *App) windowTitleMenuBar() {
	c := ui.Current()
	if !a.showWindowMenuBar() {
		return
	}
	bar := c.TitleBar()
	height := s.Height(func() float32 { return max(bar.Get().Height, 30) })
	topItems := a.ensureMenuBar().Items()
	open := make([]*ui.Signal[bool], len(topItems))
	for i := range open {
		open[i] = ui.NewSignal(false)
	}
	a.winMenuOpen = make([]bool, len(topItems))
	a.tabs().initSigs()
	ui.Watch(func() bool {
		a.tabs().revSig.Get()
		a.biRev().Get()
		if tab := a.tabs().cur; tab != nil {
			if tab.flow != nil {
				fsg := tab.flow.sig()
				fsg.focusSearch.Get()
				fsg.commentKey.Get()
				fsg.active.Get()
				if tab.flow.searchEl != nil {
					_ = tab.flow.searchEl.Focused()
				}
				_ = tab.flow.popCommentEl.Focused()
				_ = tab.flow.cardCommentEl.Focused()
			}
			return a.readerTabTypingMask(tab) != 0 || a.isReaderTyping()
		}
		return false
	}, func(_, _ bool) {
		c.Post(a.syncEditMenu)
	})

	ui.Row().Style(height, s.Gap(spaceTight), s.Align(s.Center), s.Background(marginStyle.Margin), s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Padding(0, b.Right+spaceGroup, 0, b.Left+spaceGroup)
	})).DragWindow().Label(tr("主菜单栏")).Children(func() {
		ui.Row().Style(height, s.Gap(spaceTight), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			for idx, top := range topItems {
				if top == nil || !top.IsVisible() || len(top.Submenu) == 0 {
					continue
				}
				label := a.popoverMenuLabel(top)
				hover := ui.NewSignal(false)
				b := ui.ButtonBase().Key("win-menu-"+strconv.Itoa(idx)).Label(label).Style(winMenuLook, s.Dynamic(func() s.Attr {
					if open[idx].Get() {
						return winMenuOpened
					}
					return s.Attr{}
				}))
				b.OnHover(func(in bool) {
					hover.Set(in)
					if !in || open[idx].Peek() {
						return
					}
					for i, o := range open {
						if i != idx && o.Peek() {
							o.Set(false)
							open[idx].Set(true)
							return
						}
					}
				})
				b.Children(func() {
					ui.Text(label).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(func() s.Color {
						if open[idx].Get() || hover.Get() {
							return marginStyle.Ink
						}
						return marginStyle.InkSecondary
					}))
				})
				b.PopoverMenuButton(func(menu *ui.Menu) {
					a.syncEditMenu()
					if items := a.ensureMenuBar().Items(); idx < len(items) && items[idx] != nil {
						a.populatePopoverMenuItems(menu, items[idx].Submenu)
					}
				}, ui.PopoverMenuButtonOptions{Open: open[idx]})
				ui.Watch(open[idx].Get, func(on, _ bool) {
					if idx < len(a.winMenuOpen) {
						a.winMenuOpen[idx] = on
					}
				})
			}
		})
		ui.Spacer()
		ui.Row().Style(height, s.Align(s.Center), s.Gap(spaceTight), s.NoShrink(true)).Children(func() {
			a.updatePill()
			a.windowSettingsButton()
		})
	})
}

var winSettingsLook = s.Of(s.Width(28), s.Radius(6), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true), s.TextColor(s.Palette.TextMuted),
	hoverFade(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text)))

func (a *App) windowSettingsButton() {
	label := tr("设置")
	tip := label + " (" + platform.Shortcut(a.menuTargetOS(), platform.ModCmd, ",") + ")"
	btnH := float32(26)
	if a.showWindowMenuBar() {
		btnH = 24
	}
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key("window-settings-btn").Style(winSettingsLook, s.Height(btnH)).Label(label).Tooltip(tip).OnHover(hovered.Set)
	b.Children(func() {
		icons.Animated("settings", icons.AnimOptions{
			Size:    15,
			Hovered: hovered.Get,
			ColorFunc: func() s.Color {
				if hovered.Get() {
					return s.Palette.Text
				}
				return s.Palette.TextMuted
			},
		})
	})
	b.OnClick(a.triggerSettings)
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
	item.OnClick(func() {
		switch it.Type {
		case mygo.MenuItemCheckbox:
			it.SetChecked(!it.IsChecked())
		case mygo.MenuItemRadio:
			it.SetChecked(true)
		}
		a.invokePopoverMenuItem(it)
	})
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
		if a.mwin != nil {
			a.mwin.Close()
		} else if a.win != nil {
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
