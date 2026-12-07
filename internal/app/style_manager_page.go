//go:build mygo_v0_pending

package app

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

const styleRepoURL = "https://www.zotero.org/styles/"

func (a *App) openStylesPage() {
	open := mygo.Shell.OpenExternal
	if a.openURL != nil {
		open = a.openURL
	}
	if err := open(styleRepoURL); err != nil {
		a.setStatus(err.Error())
	}
}

func (a *App) handleOpenFile(path string) {
	if !strings.EqualFold(filepath.Ext(path), ".csl") {
		return
	}
	if err := a.installStyleFromPath(path); err != nil {
		a.setStatus(err.Error())
	}
}
