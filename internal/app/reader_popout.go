package app

import (
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/icons"
)

type popoutWin interface {
	Show()
	Focus()
	Close()
	SetTitle(string)
	OnClosed(func()) func()
}

type popoutWindow struct {
	att     int64
	tab     *readerTab
	win     popoutWin
	docking bool
	closing bool
}

type popoutBodyMode struct {
	kind string
	key  string
}

func popoutLocalText(zh, en string) string {
	if i18n.Current() == i18n.EnUS {
		return en
	}
	return zh
}

func (a *App) popoutWindows() map[int64]*popoutWindow {
	return a.tabs().popouts
}

func (a *App) popoutCount() int {
	return len(a.tabs().popouts)
}

func (a *App) popoutWindow(att int64) *popoutWindow {
	if att == 0 {
		return nil
	}
	return a.tabs().popouts[att]
}

func (a *App) createPopoutWindow(opts mygo.WindowOptions) popoutWin {
	if fn := a.tabs().newPopoutWin; fn != nil {
		return fn(opts)
	}
	return mygo.NewWindow(opts)
}

func (a *App) focusPopout(att int64, find string) bool {
	pw := a.popoutWindow(att)
	if pw == nil {
		return false
	}
	if pw.win != nil {
		pw.win.Show()
		pw.win.Focus()
	}
	if strings.TrimSpace(find) != "" {
		a.findInTab(pw.tab, find)
	}
	return true
}

func (a *App) nextMRUTab(ts *readerTabs) *readerTab {
	var next *readerTab
	for _, t := range ts.list {
		if next == nil || t.used > next.used {
			next = t
		}
	}
	return next
}

func (a *App) popoutTab(tab *readerTab) {
	if tab == nil || tab.att == 0 {
		return
	}
	ts := a.tabs()
	if a.focusPopout(tab.att, "") {
		if idx := a.tabIndex(tab); idx >= 0 {
			ts.list = append(ts.list[:idx:idx], ts.list[idx+1:]...)
			if ts.cur == tab {
				ts.cur = nil
				a.selectTab(a.nextMRUTab(ts))
			} else {
				a.saveTabSession()
				a.bumpTabs()
			}
		}
		return
	}
	if !tab.loaded() {
		if err := a.loadTab(tab); err != nil {
			a.setStatus(tr("阅读器打不开：") + err.Error())
			return
		}
		a.markTabOpened(tab)
	}
	if tab.r != nil {
		tab.r.setFocusCanvas(true)
		tab.r.setSuspended(false)
		if tab.page > 0 {
			tab.r.openPage = clampInt(tab.page, 0, max(0, tab.r.pages-1))
			tab.page = 0
		}
	} else {
		tab.page = 0
	}
	if idx := a.tabIndex(tab); idx >= 0 {
		ts.list = append(ts.list[:idx:idx], ts.list[idx+1:]...)
	}

	title := strings.TrimSpace(tab.title)
	if title == "" {
		title = tab.key
	}
	if title == "" {
		title = "Gotero"
	}
	if ts.popouts == nil {
		ts.popouts = map[int64]*popoutWindow{}
	}
	pw := &popoutWindow{att: tab.att, tab: tab}
	ts.popouts[tab.att] = pw

	if ts.cur == tab {
		a.heatLeave()
		ts.cur = nil
		a.selectTab(a.nextMRUTab(ts))
	} else {
		a.syncFileMenu()
		a.saveTabSession()
		a.bumpTabs()
	}

	win := a.createPopoutWindow(mygo.WindowOptions{
		Title:     title,
		Width:     1040,
		Height:    760,
		MinWidth:  640,
		MinHeight: 460,
		Content:   ui.View(func() { a.popoutView(pw) }),
	})
	pw.win = win
	if win != nil {
		win.OnClosed(func() {
			a.handlePopoutClosed(pw)
		})
		win.Show()
		win.Focus()
	}
	a.bumpTabs()
}

func (a *App) dockPopout(att int64) {
	ts := a.tabs()
	pw := a.popoutWindow(att)
	if pw == nil {
		return
	}
	pw.docking = true
	if ts.popouts != nil && ts.popouts[att] == pw {
		delete(ts.popouts, att)
	}
	tab := pw.tab
	if tab != nil {
		if tab.r != nil {
			tab.r.saveState()
			tab.r.setSuspended(false)
		}
		if tab.flow != nil {
			tab.flow.saveState()
		}
		if tab.group != "" && a.tabGroupByID(tab.group) == nil {
			tab.group = ""
		}
		if a.tabIndex(tab) < 0 {
			ts.list = append(ts.list, tab)
		}
	}
	if pw.win != nil {
		pw.win.Close()
	}
	if tab != nil {
		a.selectTab(tab)
	} else {
		a.saveTabSession()
		a.bumpTabs()
	}
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
}

func (a *App) handlePopoutClosed(pw *popoutWindow) {
	if pw == nil || pw.docking || pw.closing {
		return
	}
	pw.closing = true
	ts := a.tabs()
	if ts.popouts != nil && ts.popouts[pw.att] == pw {
		delete(ts.popouts, pw.att)
	}
	if tab := pw.tab; tab != nil {
		if tab.openedOnce {
			a.pluginReaderChanged(tab.att, "close")
		}
		tab.closeReader()
	}
	a.releaseLimit()
	a.scheduleFreeOSMemory()
	a.bumpTabs()
}

func (a *App) closeAllPopouts() {
	ts := a.tabs()
	if len(ts.popouts) == 0 {
		return
	}
	list := make([]*popoutWindow, 0, len(ts.popouts))
	for _, pw := range ts.popouts {
		list = append(list, pw)
	}
	ts.popouts = nil
	for _, pw := range list {
		if pw == nil {
			continue
		}
		pw.closing = true
		if pw.tab != nil {
			if pw.tab.openedOnce {
				a.pluginReaderChanged(pw.tab.att, "close")
			}
			pw.tab.closeReader()
		}
		if pw.win != nil {
			pw.win.Close()
		}
	}
}

func (a *App) popoutBodyModeFor(pw *popoutWindow) popoutBodyMode {
	if pw == nil || pw.tab == nil || pw.closing {
		return popoutBodyMode{}
	}
	tab := pw.tab
	if tab.flow != nil {
		return popoutBodyMode{kind: "flow", key: tab.key}
	}
	if tab.bi != nil && tab.bi.mode != biModePDF {
		return popoutBodyMode{kind: "bi", key: tab.key}
	}
	if tab.r != nil {
		return popoutBodyMode{kind: "pdf", key: tab.key}
	}
	return popoutBodyMode{}
}

func (a *App) popoutHeaderBar(pw *popoutWindow) {
	dockLabel := popoutLocalText("移回主窗口", "Dock to Main Window")
	titleMemo := ui.NewMemo(func() string {
		a.tabs().revSig.Get()
		if pw.tab != nil {
			return pw.tab.title
		}
		return ""
	})
	ui.Row().Label(popoutLocalText("独立阅读窗口栏", "Pop-out Reader Bar")).Style(
		s.Height(36), s.Padding(0, 12), s.Gap(8), s.Align(s.Center),
		s.Background(s.Palette.Surface),
	).Children(func() {
		ui.Icon(icons.Get("file-text")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Text(titleMemo.Get).Style(s.FontSize(12), s.SingleLine(true), s.Grow(1), s.Shrink(1))
		ui.ButtonBase().Key("popout-dock").
			Label(dockLabel).
			Tooltip(dockLabel).
			Style(
				s.Height(26), s.Padding(0, 10), s.Radius(6), s.Gap(5), s.Align(s.Center),
				s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				hoverFade(s.Background(s.Palette.SurfaceHover)),
			).
			OnClick(func() {
				a.dockPopout(pw.att)
			}).
			Children(func() {
				ui.Icon(icons.Get("panel-left")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				ui.Text(dockLabel).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.SingleLine(true))
			})
	})
}

func (a *App) popoutView(pw *popoutWindow) {
	if pw == nil || pw.tab == nil {
		return
	}
	ts := a.tabs()
	ts.initSigs()
	a.useTheme()
	a.langScope(func() {
		ui.Shortcut(ui.Cmd, ui.KeyW, func() {
			if pw.win != nil {
				pw.win.Close()
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			a.popoutHeaderBar(pw)
			ui.Divider()
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
				ui.DynamicOn(func() popoutBodyMode {
					ts.revSig.Get()
					a.sig().prefsRev.Get()
					a.biRev().Get()
					return a.popoutBodyModeFor(pw)
				}, func(mode popoutBodyMode) {
					tab := pw.tab
					if tab == nil || pw.closing {
						return
					}
					switch mode.kind {
					case "flow":
						if tab.flow != nil {
							ui.Column().Key(tab.key).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
								tab.flow.view()
							})
							a.styleInstallDialog()
						}
					case "bi":
						if tab.bi != nil {
							ui.Column().Key(tab.key+"#bi").Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), biViewTransition).Children(func() {
								tab.bi.view()
							})
							a.styleInstallDialog()
						}
					case "pdf":
						if tab.r != nil {
							tab.r.setSuspended(false)
							tab.r.shortcuts()
							ui.Column().Key(tab.key).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), biViewTransition).Children(func() {
								tab.r.view()
							})
							a.styleInstallDialog()
						}
					}
				})
			})
		})
	})
}
