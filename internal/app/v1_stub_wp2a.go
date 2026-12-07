// WP-2a 的跨 WP 占位存根（由 PRD-0011 WP-1b 自动扩展）。
// WP-2a 将所属文件迁至 MyGo 1.0 并移除 //go:build mygo_v0_pending 时，整个删掉本文件。

package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
	"gotero/model"
	"time"
)

const colsPref = "table.columns"
const densityComfortable = "comfortable"
const densityCompact = "compact"
const dupName = "重复条目"
const essRatingKind = "rating"
const essStatusKind = "status"
const libName = "我的文库"
const noteFontSizeDefault = 14
const panelSearchPlaceholder = "搜索条目、笔记、批注"
const prefGoogleBooksKey = "search.googleBooksKey"
const prefSplitPct = "layout.splitPct"
const prefUIDensity = "uiDensity"
const progressKind = "progress"
const progressTotal = 1000
const sidebarDefaultW float32 = 212
const trashName = "回收站"
const unfiledName = "未分类条目"
const viewSpacingCompact = 5 / 2
const viewSpacingWide = 3

type command struct {
	ID  string
	Run func()
}

type editMenuRefs struct{}

type essState struct {
	statusOpen bool
	statusFor  int64
}

type fileMenuRefs struct{}

type layoutState struct {
	collections bool
	item        bool
	tags        bool
}

type libColumn struct {
	ID       string
	Title    string
	Label    string
	Width    float32
	MinWidth float32
	Sortable bool
	Fixed    bool
	Kind     string
	Field    string
}

type libState struct {
	chosen any
	later  []func()
}

type mergeState struct{}

type paneState struct {
	scroll *ui.ScrollState
}

type progressState struct{}

type quickMode struct {
	id    string
	label string
}

type scopeTag struct {
	name  string
	color string
	in    bool
	count int
	pin   bool
	path  string
}

type searchState struct {
	text          string
	focus         bool
	seq           int
	match         map[int64]bool
	scopeMatch    map[int64]bool
	tags          map[string]bool
	showAuto      bool
	allTags       bool
	colors        []store.TagColor
	itemTags      map[int64][]store.ItemTag
	shown         []scopeTag
	saved         []store.SavedSearch
	renaming      bool
	renameKey     string
	renameName    string
	deleting      bool
	deleteKey     string
	adv           advState
	advWin        *mygo.Window
	tagOp         tagselState
	tp            tagPanelState
	debounceAfter func(time.Duration, func()) *time.Timer
	findFn        func([]store.Condition, store.FindOptions) (*store.Result, error)
}

type treeRow struct {
	C     store.Collection
	Depth int
}

type viewOptions struct {
	recursive bool
	density   string
	fontSize  string
}

var defaultColumnIDs []string
var libColumnDefs []libColumn
var quickModes []quickMode
var sectionIcons map[int]string
var splitPct float32
var splitStackedPct float32

func cleanDOI(_p0 string) (_r0 string) { return }

func columnByID(_p0 string) (_r0 libColumn, _r1 bool) { return }

func columnSortable(_p0 libColumn) (_r0 bool) { return }

func containsFold(_p0 string, _p1 string) (_r0 bool) { return }

func creatorSummary(_p0 []model.Creator) (_r0 string) { return }

func displayDate(_p0 string) (_r0 string) { return }

func fieldLinkButton(_p1 *ui.Theme, _p2 string, _p3 string, _p4 string, _p5 func(string)) {}

func humanDate(_p0 string) (_r0 string) { return }

func menuSetEnabled(it *mygo.MenuItem, on bool) {
	if it != nil && it.IsEnabled() != on {
		it.SetEnabled(on)
	}
}

func navColl(_p0 string) (_r0 int64) { return }

func openableFieldLink(_p0 string, _p1 string) (_r0 string) { return }

func rowYear(_p0 string) (_r0 string) { return }

func sortByType(_p0 []store.Row, _p1 bool) {}

func truncate(_p0 string, _p1 int) (_r0 string) { return }

func (_r *App) addTo(_p0 int64, _p1 []int64) {}

func (_r *App) afterBuild(_p0 func()) {}

func (_r *App) applySearchKeys() {}

func (_r *App) ask(_p0 string, _p1 []int64, _p2 int64) {}

func (_r *App) attIcon(_p1 *ui.Theme, _p2 string, _p3 bool) {}

func (_r *App) backfillProgress() {}

func (_r *App) choose(_p0 int64) {}

func (_r *App) chosenIDs() (_r0 []int64) { return }

func (_r *App) clearFilter() {}

func (_r *App) clearSelection() {}

func (a *App) closePanel() {
	if a.panel != nil {
		a.panel.Close()
		a.panel = nil
	}
}

func (_r *App) cmdView() {}

func (_r *App) collMenu(_p0 *ui.Menu, _p1 int64, _p2 func(int64) bool, _p3 func(int64)) {}

func (_r *App) collName(_p0 int64) (_r0 string) { return }

func (_r *App) collsWithAll(_p0 []int64) (_r0 map[int64]bool) { return }

func (_r *App) columnByID(_p0 string) (_r0 libColumn, _r1 bool) { return }

func (_r *App) columnExtra(_p0 int64) (_r0 store.RowExtra) { return }

func (_r *App) columnVisible(_p0 string) (_r0 bool) { return }

func (_r *App) commands() (_r0 []command) { return }

func (_r *App) densityMenu() (_r0 []*mygo.MenuItem) { return }

func (_r *App) dimmed(_p0 int64) (_r0 bool) { return }

func (_r *App) dropHiddenSubSort() {}

func (_r *App) dupCount() (_r0 int) { return }

func (_r *App) editMenuItems() (_r0 []*mygo.MenuItem) { return }

func (_r *App) emptyExpiredTrash() {}

func (_r *App) fileMenuItems() (_r0 []*mygo.MenuItem) { return }

func (_r *App) fontSizeMenu() (_r0 []*mygo.MenuItem) { return }

func (_r *App) goNav(_p0 string) {}

func (_r *App) hasColl(_p0 int64) (_r0 bool) { return }

func (_r *App) inTrash() (_r0 bool) { return }

func (_r *App) isDuplicates() (_r0 bool) { return }

func (_r *App) isRegular(_p0 int64) (_r0 bool) { return }

func (_r *App) itemMenu(_p0 *ui.Menu, _p1 int64) {}

func (_r *App) layoutMenu() (_r0 []*mygo.MenuItem) { return }

func (_r *App) libMulti() (_r0 bool) { return }

func (_r *App) libraryViewMenu() (_r0 []*mygo.MenuItem) { return }

func (_r *App) loadChildren() {}

func (_r *App) loadColumns() {}

func (_r *App) loadDupGroups() {}

func (_r *App) loadItemTags() {}

func (_r *App) loadLayout() {}

func (_r *App) loadPaneSections() {}

func (_r *App) loadRowExtras(_p0 []store.Row) {}

func (_r *App) loadSaved() {}

func (_r *App) loadSearch() {}

func (_r *App) loadSort() {}

func (_r *App) loadTableLayout() {}

func (_r *App) loadViewGroups() {}

func (_r *App) loadViewOptions() {}

func (_r *App) mergePane() (_r0 bool) { return }

func (_r *App) newCollection(_p0 int64, _p1 []int64) {}

func (_r *App) noteEditorFontSize() (_r0 float32) { return }

func (_r *App) noteFontSizeMenu() (_r0 []*mygo.MenuItem) { return }

func (_r *App) onlineURLFor(_p0 int64) (_r0 string) { return }

func (_r *App) openCommands() {}

func (_r *App) openOnline(_p0 int64) {}

func (_r *App) paneSection(_p0 ui.Element, _p1 string, _p2 string) {}

func (_r *App) paneSectionsReset() {}

func (_r *App) paneTail(_p1 ui.Element) {}

func (_r *App) panelFlyoutOptions(_p0 int, _p1 int, _p2 mygo.Content) (_r0 mygo.FlyoutOptions, _r1 bool) {
	return
}

func (_r *App) panelView() {}

func (_r *App) positionRowInList(_p0 store.Row) (_r0 int) { return }

func (_r *App) progressTitleEnabled() (_r0 bool) { return }

func (_r *App) quickSearchBar() {}

func (_r *App) rearrangeToolsMenu(_p0 []*mygo.MenuItem) (_r0 []*mygo.MenuItem) { return }

func (_r *App) rearrangeViewMenu(_p0 []*mygo.MenuItem) (_r0 []*mygo.MenuItem) { return }

func (_r *App) rebuildCreatorSummaries() {}

func (_r *App) refreshDupCount() (_r0 <-chan struct{}) { return }

func (_r *App) refreshLibrary(_p0 int64) {}

func (_r *App) refreshTags() {}

func (_r *App) restore(_p0 []int64) {}

func (_r *App) rowOf(_p0 int64) (_r0 int) { return }

func (_r *App) runFilter() {}

func (_r *App) runLater() {}

func (_r *App) runSearch() {}

func (_r *App) saveColumns() {}

func (_r *App) saveTableLayout() {}

func (_r *App) sectionNav(_p1 *ui.Theme, _p2 ui.Element) {}

func (_r *App) setFontSize(_p0 string) {}

func (a *App) setItems(rows []store.Row) { a.sig().items.Set(rows) }

func (_r *App) setPaneOpen(_p0 int, _p1 bool) {}

func (_r *App) setProgressTitleEnabled(_p0 bool) {}

func (_r *App) setQuickMode(_p0 string) {}

func (_r *App) setTagPref(_p0 string, _p1 *bool, _p2 bool) {}

func (_r *App) setUIDensity(_p0 string) {}

func (_r *App) showItemInLibrary(_p0 int64) {}

func (_r *App) showWindowMenuBar() (_r0 bool) { return }

func (_r *App) sortKeyFor(_p0 string) (_r0 string) { return }

func (_r *App) sortRows(_p0 []store.Row) {}

func (_r *App) statusbar() {}

func (_r *App) syncFileMenu() {}

func (_r *App) tabProgressLine(_p1 *ui.Theme, _p2 int64) {}

func (_r *App) targetIDs(_p0 int64) (_r0 []int64) { return }

func (_r *App) toggleColumn(_p0 string) {}

func (_r *App) togglePanel() {}

func (_r *App) toggleTagSelector() {}

func (_r *App) topIDs(_p0 []int64) (_r0 []int64) { return }

func (_r *App) trashAutoEmptyDays() (_r0 int) { return }

func (_r *App) tree() (_r0 []treeRow) { return }

func (_r *App) view() {}

func (a *App) viewFontScale() float32 { return 1 }

func (a *App) viewFontSize() float32 { return 12.5 }

func (_r *App) viewMenuChanged() {}

func (a *App) viewSpacing() float32 { return 3 }

func (_r *App) visibleColumns() (_r0 []libColumn) { return }

func (_r *App) windowSettingsButton() {}

func (_r *App) windowTitleMenuBar() {}

func (_r *flowReader) progressPermille(_p0 flowPos) (_r0 int) { return }

func (_r *flowReader) progressSaved(_p0 *flowPos) {}

func (_r *nativeReader) progressSaved(_p0 savedView) {}
