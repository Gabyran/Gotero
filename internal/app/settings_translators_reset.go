//go:build mygo_v0_pending

package app

import (
	"fmt"
	"os"
	"path/filepath"

	"gotero/internal/translate"
)

func resetBundledTranslators(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("translate: %w", err)
	}
	return installBundledTranslators(dir)
}

func (a *App) resetBundledTranslatorsNow() (int, error) {
	dir := filepath.Join(a.dir, "translators")
	if err := resetBundledTranslators(dir); err != nil {
		return 0, err
	}
	if repo := a.translatorRepo(); repo != nil {
		if err := repo.Reload(); err != nil {
			return 0, err
		}
		return repo.Len(), nil
	}
	repo, err := translate.OpenRepo(dir)
	if err != nil {
		return 0, err
	}
	a.setTranslatorRepo(repo)
	return repo.Len(), nil
}

func (a *App) resetTranslators() {
	a.set.trBusy = true
	a.set.trMsg = ""
	a.bg(func() {
		n, err := a.resetBundledTranslatorsNow()
		if a.set.trRan != nil {
			a.set.trRan()
		}
		a.onUI(func() {
			a.set.trBusy = false
			if err != nil {
				a.set.trMsg = err.Error()
			} else {
				a.set.trMsg = fmt.Sprintf("%d 条识别规则", n)
			}
			if a.set.trDone != nil {
				a.set.trDone()
			}
			if a.settingsWin != nil {
				a.settingsWin.Invalidate()
			}
		})
	})
}
