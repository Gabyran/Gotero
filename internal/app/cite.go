//go:build mygo_v0_pending

package app

func (a *App) copyCitation(bibliography bool) {
	a.quickCopy(!bibliography)
}
