package app

import (
	"path/filepath"

	"github.com/egoist/mygo"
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
			a.prefsChanged()
			close(a.repoReady)
		})
	})
}

func (a *App) setTranslatorRepo(repo *translate.Repo) {
	h := a.hostApp()
	h.repoMu.Lock()
	h.repo = repo
	h.repoMu.Unlock()
}

func (a *App) translatorRepo() *translate.Repo {
	h := a.hostApp()
	h.repoMu.Lock()
	defer h.repoMu.Unlock()
	return h.repo
}

func (a *App) onMainReady(f func()) {
	if w := a.windowPtr(); w != nil {
		w.Update(f)
		return
	}
	if act := a.activeApp(); act != nil {
		if w := act.windowPtr(); w != nil {
			w.Update(f)
			return
		}
	}
	if mw := a.migWindowPtr(); mw != nil {
		mw.Update(f)
		return
	}
	if mygo.App.IsReady() {
		go mygo.RunOnMain(f)
		return
	}
	f()
}
