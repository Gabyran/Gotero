package app

func (a *App) copyCitation(bibliography bool) {
	a.quickCopy(!bibliography)
}
