// WP-4b 的占位：只给 Wave 1 的基础文件过编译用。
// WP-4b 把自己的文件迁到 MyGo 1.0、去掉 mygo_v0_pending 标签时，整个删掉本文件。

package app

import (
	"context"
	"github.com/egoist/mygo"
	"gotero/internal/store"
	"gotero/internal/translate"
	"sync"
)

type bgGroup struct{}

type createBibState struct{}

type createParentState struct{}

type debugMenuRefs struct{}

type debugOutput struct{}

type findPDFState struct{}

type fulltextState struct{}

type importState struct {
	wg    bgGroup
	mu    sync.Mutex
	queue []func()
}

type migrateState struct {
	totalItems int
}

type rtfScanState struct{}

func (a *App) bg(f func()) {
	a.imp.wg.Add(1)
	go func() {
		defer a.imp.wg.Done()
		f()
	}()
}

func (a *App) cancelFindPDF() {}

func (a *App) cancelMigrationAndWait() {}

func (a *App) cleanPrintDir() {}

func (a *App) debugWindow() *mygo.Window {
	a.dbgWinMu.Lock()
	defer a.dbgWinMu.Unlock()
	return a.debugWin
}

func (a *App) filePathOf(att int64) (_r0 string, _r1 error) { return }

func (a *App) helpMenuItems() (_r0 []*mygo.MenuItem) { return }

func (a *App) libraryItemCount() (_r0 int) { return }

func (a *App) onUI(f func()) {
	if a.win != nil {
		a.win.Update(f)
		return
	}
	a.imp.mu.Lock()
	a.imp.queue = append(a.imp.queue, f)
	a.imp.mu.Unlock()
}

func (a *App) openAbout() {}

func (a *App) saveTranslatedInto(ctx context.Context, items []translate.Item, collName string) (_r0 int, _r1 error) {
	return
}

func (a *App) savedSearchRows() (_r0 []store.Row, _r1 error) { return }

func (a *App) toolsMenuItems() (_r0 []*mygo.MenuItem) { return }

func appVersion() string { return mygo.App.Version() }

func (g *bgGroup) Add(delta int) {}

func (g *bgGroup) Done() {}

func (d *debugOutput) setDataDir(dir string) {}

type fullTextStore struct {
	*store.Store
	app *App
}
