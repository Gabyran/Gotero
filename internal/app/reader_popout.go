package app

import (
	"github.com/egoist/mygo"
	"gotero/internal/i18n"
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
	app     *App
	win     popoutWin
	docking bool
	closing bool
}

func popoutLocalText(zh, en string) string {
	if i18n.Current() == i18n.EnUS {
		return en
	}
	return zh
}

func (a *App) popoutWindows() map[int64]*popoutWindow {
	return a.hostApp().tabs().popouts
}

func (a *App) popoutCount() int {
	return len(a.popoutWindows())
}

func (a *App) popoutWindow(att int64) *popoutWindow {
	if att == 0 {
		return nil
	}
	return a.popoutWindows()[att]
}

func (a *App) syncPopoutRefForTab(tab *readerTab) {
	if a == nil || tab == nil || tab.att == 0 {
		return
	}
	h := a.hostApp()
	if h == nil {
		return
	}
	ts := h.tabs()
	if a == h {
		if ts.popouts != nil {
			delete(ts.popouts, tab.att)
		}
		return
	}
	if ts.popouts == nil {
		ts.popouts = map[int64]*popoutWindow{}
	}
	ts.popouts[tab.att] = &popoutWindow{
		att: tab.att,
		tab: tab,
		app: a,
		win: a.mwin,
	}
}

func (a *App) clearPopoutRefForAtt(att int64) {
	if a == nil || att == 0 {
		return
	}
	if h := a.hostApp(); h != nil && h.tabs().popouts != nil {
		delete(h.tabs().popouts, att)
	}
}

func (a *App) clearPopoutRefsForWindow() {
	if a == nil {
		return
	}
	h := a.hostApp()
	if h == nil || h.tabs().popouts == nil {
		return
	}
	for att, pw := range h.tabs().popouts {
		if pw != nil && pw.app == a {
			delete(h.tabs().popouts, att)
		}
	}
}

func (a *App) nextMRUTab(ts *readerTabs) *readerTab {
	var next *readerTab
	for _, t := range ts.list {
		if t == nil {
			continue
		}
		if next == nil || t.used > next.used {
			next = t
		}
	}
	return next
}

func (a *App) popoutTab(tab *readerTab) {
	if a == nil || tab == nil {
		return
	}
	_ = a.moveTabToNewWindow(tab, nil)
}

func (a *App) dockPopout(att int64) {
	pw := a.popoutWindow(att)
	if pw == nil || pw.tab == nil {
		return
	}
	dst := a.hostApp()
	if !dst.isLiveWindow() {
		dst = a.activeApp()
	}
	a.moveTabToWindow(pw.tab, dst, -1)
}

func (a *App) closeAllPopouts() {
	h := a.hostApp()
	if h == nil || len(h.tabs().popouts) == 0 {
		return
	}
	popouts := h.tabs().popouts
	h.tabs().popouts = nil
	for _, pw := range popouts {
		if pw != nil && pw.app != nil && pw.app != h {
			pw.app.closeAllTabReaders()
		}
	}
}

func (a *App) createPopoutWindow(opts mygo.WindowOptions) popoutWin {
	if fn := a.tabs().newPopoutWin; fn != nil {
		return fn(opts)
	}
	return mygo.NewWindow(opts)
}

func (a *App) popoutView(pw *popoutWindow) {
	if pw == nil {
		return
	}
	if pw.app != nil {
		pw.app.rootView()
		return
	}
	a.rootView()
}
