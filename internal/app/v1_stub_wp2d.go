// WP-2d 的占位：只给 Wave 1 的基础文件过编译用。
// WP-2d 把自己的文件迁到 MyGo 1.0、去掉 mygo_v0_pending 标签时，整个删掉本文件。

package app

import (
	"gotero/internal/importer"
	"gotero/internal/store"
)

var detectExternalAI = importer.DetectExternalAI

type aiSettingsState struct{}

type heatState struct{}

type ocrDialogState struct{}

type ocrJob struct{}

type ocrSettingsState struct{}

type pdf2zhDialogState struct{}

type pdf2zhJob struct{}

type pdf2zhSettingsState struct{}

type webdavSyncState struct{}

func (a *App) citedAutoLookup(rows []store.Row) {}

func (a *App) jrankAutoLookup(rows []store.Row) {}

func (a *App) startAutoBib() {}

func (a *App) startCitationCounts() {}

func (a *App) startJournalRank() {}

func (a *App) startWebDAVSync() {}

func (a *App) stopAutoBib() {}

func (a *App) stopCitationCounts() {}

func (a *App) stopJournalRank() {}

func (a *App) stopWebDAVSync() {}

func (a *App) useAIIconDir() {}

func (a *App) webdavEnabled() (_r0 bool) { return }

func (a *App) webdavLoadState() {}

func (a *App) webdavSyncNow() {}
