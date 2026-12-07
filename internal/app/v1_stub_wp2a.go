// WP-2a 的占位：只给 Wave 1 的基础文件过编译用。
// WP-2a 把自己的文件迁到 MyGo 1.0、去掉 mygo_v0_pending 标签时，整个删掉本文件。

package app

import (
	"github.com/egoist/mygo"
	"gotero/internal/store"
)

const densityComfortable = "comfortable"

const densityCompact = "compact"

const dupName = "重复条目"

const libName = "我的文库"

const sidebarDefaultW float32 = 212

const trashName = "回收站"

const unfiledName = "未分类条目"

type editMenuRefs struct{}

type essState struct{}

type fileMenuRefs struct{}

type layoutState struct{}

type libColumn struct{}

type libState struct{}

type mergeState struct{}

type paneState struct{}

type progressState struct{}

type searchState struct {
	scopeMatch map[int64]bool
	advWin     *mygo.Window
}

type viewOptions struct {
	recursive bool
	density   string
}

func (a *App) applySearchKeys() {}

func (a *App) backfillProgress() {}

func (a *App) choose(id int64) {}

func (a *App) clearFilter() {}

func (a *App) clearSelection() {}

func (a *App) closePanel() {
	if a.panel != nil {
		a.panel.Close()
		a.panel = nil
	}
}

func (a *App) editMenuItems() (_r0 []*mygo.MenuItem) { return }

func (a *App) emptyExpiredTrash() {}

func (a *App) fileMenuItems() (_r0 []*mygo.MenuItem) { return }

func (a *App) isDuplicates() (_r0 bool) { return }

func (a *App) loadChildren() {}

func (a *App) loadColumns() {}

func (a *App) loadDupGroups() {}

func (a *App) loadLayout() {}

func (a *App) loadPaneSections() {}

func (a *App) loadRowExtras(rows []store.Row) {}

func (a *App) loadSearch() {}

func (a *App) loadSort() {}

func (a *App) loadTableLayout() {}

func (a *App) loadViewGroups() {}

func (a *App) loadViewOptions() {}

func (a *App) openCommands() {}

func (a *App) rearrangeToolsMenu(items []*mygo.MenuItem) (_r0 []*mygo.MenuItem) { return }

func (a *App) rearrangeViewMenu(items []*mygo.MenuItem) (_r0 []*mygo.MenuItem) { return }

func (a *App) rebuildCreatorSummaries() {}

func (a *App) refreshDupCount() (_r0 <-chan struct{}) { return }

func (a *App) refreshLibrary(keep int64) {}

func (a *App) runFilter() {}

func (a *App) runSearch() {}

func (a *App) setFontSize(v string) {}

func (a *App) setItems(rows []store.Row) { a.sig().items.Set(rows) }

func (a *App) setUIDensity(density string) {}

func (a *App) sortRows(rows []store.Row) {}

func (a *App) togglePanel() {}

func (a *App) viewFontScale() float32 { return 1 }

func (a *App) viewFontSize() float32 { return 12.5 }

func (a *App) viewSpacing() float32 { return 3 }

func (a *App) visibleColumns() (_r0 []libColumn) { return }

func menuSetEnabled(it *mygo.MenuItem, on bool) {
	if it != nil && it.IsEnabled() != on {
		it.SetEnabled(on)
	}
}

func sortByType(rows []store.Row, desc bool) {}
