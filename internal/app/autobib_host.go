//go:build mygo_v0_pending

package app

import "gotero/internal/autobib"

func (a *App) startAutoBib() {
	if a.st == nil {
		return
	}
	a.autobib = autobib.NewRunner(a.st, func(assigned int, results []autobib.Result) {
		a.onUI(func() { a.autobibResults(assigned, results) })
	})
	a.autobib.Start()
}

func (a *App) stopAutoBib() {
	if a.autobib != nil {
		a.autobib.Stop()
	}
}
