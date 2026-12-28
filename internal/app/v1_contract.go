package app

import (
	"gotero/internal/store"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type libCounts struct {
	all, trash, unfiled, dup int
}

type appSignals struct {
	nav       *ui.Signal[string]
	sideW     *ui.Signal[float32]
	detailW   *ui.Signal[float32]
	cur       *ui.Signal[scope]
	colls     *ui.Signal[[]store.Collection]
	tags      *ui.Signal[[]string]
	counts    *ui.Signal[libCounts]
	items     *ui.Signal[[]store.Row]
	selID     *ui.Signal[int64]
	detail    *ui.Signal[*store.Detail]
	query     *ui.Signal[string]
	cmdQuery  *ui.Signal[string]
	status    *ui.Signal[string]
	connMsg   *ui.Signal[string]
	updateRev *ui.Signal[int]
	langRev   *ui.Signal[int]
	lookRev   *ui.Signal[int]
	prefsRev  *ui.Signal[int]
}

func (a *App) sig() *appSignals {
	var shared *appSignals
	if wc := a.wcore.Load(); wc != nil && wc.host != nil && wc.host != a {
		shared = wc.host.sig()
	}
	a.sigOnce.Do(func() {
		connMsg := ui.NewSignal("")
		updateRev := ui.NewSignal(0)
		langRev := ui.NewSignal(0)
		lookRev := ui.NewSignal(0)
		prefsRev := ui.NewSignal(0)
		if shared != nil {
			connMsg = shared.connMsg
			updateRev = shared.updateRev
			langRev = shared.langRev
			lookRev = shared.lookRev
			prefsRev = shared.prefsRev
		}
		a.sigs = &appSignals{
			nav:       ui.NewSignal("lib"),
			sideW:     ui.NewSignal[float32](sidebarDefaultW),
			detailW:   ui.NewSignal[float32](380),
			cur:       ui.NewSignal(scope{}),
			colls:     ui.NewSignalFunc[[]store.Collection](nil, nil),
			tags:      ui.NewSignalFunc[[]string](nil, nil),
			counts:    ui.NewSignal(libCounts{}),
			items:     ui.NewSignalFunc[[]store.Row](nil, nil),
			selID:     ui.NewSignal[int64](0),
			detail:    ui.NewSignalFunc[*store.Detail](nil, nil),
			query:     ui.NewSignal(""),
			cmdQuery:  ui.NewSignal(""),
			status:    ui.NewSignal(""),
			connMsg:   connMsg,
			updateRev: updateRev,
			langRev:   langRev,
			lookRev:   lookRev,
			prefsRev:  prefsRev,
		}
	})
	return a.sigs
}

func (a *App) syncUI(fn func()) {
	if a.startupLoading.Load() {
		fn()
		return
	}
	if w := a.windowPtr(); w != nil {
		w.Update(fn)
		return
	}
	if !a.isLiveWindow() {
		if act := a.activeApp(); act != nil {
			if w := act.windowPtr(); w != nil {
				w.Update(fn)
				return
			}
		}
	}
	if mw := a.migWindowPtr(); mw != nil {
		mw.Update(fn)
		return
	}
	if mygo.App.IsReady() {
		mygo.RunOnMain(fn)
		return
	}
	fn()
}

func bumpRev(rev *ui.Signal[int]) {
	rev.Set(rev.Peek() + 1)
}

func (a *App) restyle() {
	bumpRev(a.sig().lookRev)
}

func (a *App) prefsChanged() {
	bumpRev(a.sig().prefsRev)
}

func (a *App) useTheme() {
	c := ui.Current()
	ui.Watch(a.sig().lookRev.Get, func(int, int) {
		c.SetThemes(a.styledTheme(ui.LightTheme()), a.styledTheme(ui.DarkTheme()))
	})
}

func (a *App) langScope(fn func()) {
	ui.DynamicOn(a.sig().langRev.Get, func(int) { fn() })
}
