package app

import (
	"path/filepath"

	"gotero/internal/translate"
)

func (a *App) startTranslators() {
	dir := filepath.Join(a.dir, "translators")
	a.repoReady = make(chan struct{})
	a.bg(func() {
		if err := installBundledTranslators(dir); err != nil {
			a.logf("translate: %v", err)
			a.onUI(func() { a.setStatus("识别规则加载失败：" + err.Error()) })
		}
		repo, err := translate.OpenRepo(dir)
		if err != nil {
			a.logf("translate: %v", err)
		}
		a.onMainReady(func() {
			a.setTranslatorRepo(repo)
			if a.settingsWin != nil {
				a.settingsWin.Invalidate()
			}
			close(a.repoReady)
		})
	})
}

func (a *App) setTranslatorRepo(repo *translate.Repo) {
	a.repoMu.Lock()
	a.repo = repo
	a.repoMu.Unlock()
}

func (a *App) translatorRepo() *translate.Repo {
	a.repoMu.Lock()
	defer a.repoMu.Unlock()
	return a.repo
}

func (a *App) onMainReady(f func()) {
	if a.win == nil {
		f()
		return
	}
	a.win.Update(f)
}
