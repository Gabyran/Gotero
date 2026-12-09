package app

import (
	"path/filepath"
	"strings"
)

func styleRepoEntryLabel() string {
	return styleRepoText("在线获取更多样式…", "Get Additional Styles…")
}

func (a *App) openStylesPage() {
	a.openStyleRepo()
}

func (a *App) handleOpenFile(path string) {
	if !strings.EqualFold(filepath.Ext(path), ".csl") {
		return
	}
	if err := a.installStyleFromPath(path); err != nil {
		a.setStatus(err.Error())
	}
}
