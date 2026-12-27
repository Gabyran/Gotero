package app

import (
	"maps"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestZ11WinContractSignatures(t *testing.T) {
	var (
		_ string = prefTabsDragSwitch
		_ string = prefTabsClosePinned
		_ string = prefTabsNewPosition
		_ string = prefWindowsRestoreSession

		_ mainWin = (*mygo.Window)(nil)

		_ func(*App) *windowCore                   = (*App).windows
		_ func(*App) *App                          = (*App).hostApp
		_ func(*App) *App                          = (*App).activeApp
		_ func(*App, func(*App))                   = (*App).eachWindow
		_ func(*App) []*readerTab                  = (*App).allTabs
		_ func(*App, string) *App                  = (*App).forkWindow
		_ func(*App, newWindowOptions) *App        = (*App).openMainWindow
		_ func(*App)                               = (*App).handleMainWindowClosed
		_ func(*App) libTabState                   = (*App).captureLibrary
		_ func(*App, libTabState)                  = (*App).applyLibrary
		_ func(*App, libTabState) *readerTab       = (*App).openLibraryTab
		_ func(*App, *readerTab) *readerTab        = (*App).duplicateLibraryTab
		_ func(*App)                               = (*App).ensureLibraryView
		_ func(*App) bool                          = (*App).libraryViewActive
		_ func(*App, *readerTab) string            = (*App).libraryTabTitle
		_ func(*App) []*readerTab                  = (*App).tabOrder
		_ func(*App, *readerTab, bool)             = (*App).setTabPinned
		_ func(*App, *readerTab) bool              = (*App).tabPinned
		_ func(*App, *readerTab) bool              = (*App).detachTab
		_ func(*App, *readerTab, int)              = (*App).attachTab
		_ func(*App, *readerTab, *App, int)        = (*App).moveTabToWindow
		_ func(*App, *readerTab, *mygo.Point) *App = (*App).moveTabToNewWindow
		_ func(*App, *readerTab)                   = (*App).popoutTab
		_ func(*App, *readerTab, bool)             = (*App).requestCloseTab
		_ func(*App)                               = (*App).reopenLastClosed
		_ func(*App, string, string) string        = (*App).winPref
		_ func(*App, string, string) error         = (*App).setWinPref
		_ func(*App) []int                         = (*App).paneOrder
		_ func(*App, []int)                        = (*App).setPaneOrder
		_ func(*App)                               = (*App).saveWindowSession
		_ func(*App)                               = (*App).restoreWindows
		_ func(*App) int64                         = (*App).nextCloseSeq
		_ func(*App) int64                         = (*App).lastClosedWindowSeq
		_ func(*App) *App                          = (*App).reopenClosedWindow

		_ map[tabKind]func(*App, *readerTab) = tabBodies
		_ []func(*App)                       = quickSearchTrailing
	)

	var wc windowCore
	var activePtr *atomic.Pointer[App] = &wc.active
	_ = activePtr
	_ = wc.host
	_ = wc.apps
	_ = wc.closed
	_ = wc.closeSeq
	_ = wc.nextID
	_ = wc.quitting
	_ = wc.newWin

	var td tabDrag
	_ = td.tab
	_ = td.from

	var rt readerTab
	_ = rt.kind
	_ = rt.pinned
	_ = rt.lib
	_ = rt.item

	var rts readerTabs
	_ = rts.homePinned
	_ = rts.noHome
	_ = rts.homeState
	_ = rts.liveLib

	var cb closedBatch
	_ = cb.seq

	var ws windowSession
	_ = ws.ID
	_ = ws.Conf
	_ = ws.Tabs

	var sw savedWindows
	_ = sw.Next
	_ = sw.MainID
	_ = sw.MainConf
	_ = sw.Windows

	var cw closedWindow
	_ = cw.seq
	_ = cw.session

	if tabReader != "" || tabLibrary != "lib" || tabNote != "note" || tabAdvanced != "adv" {
		t.Fatalf("unexpected tabKind constants: %q %q %q %q", tabReader, tabLibrary, tabNote, tabAdvanced)
	}
}

func TestZ11WinTabBodiesAndQuickSearchTrailingHooks(t *testing.T) {
	prevBodies := maps.Clone(tabBodies)
	prevTrailing := slices.Clone(quickSearchTrailing)
	t.Cleanup(func() {
		clear(tabBodies)
		maps.Copy(tabBodies, prevBodies)
		quickSearchTrailing = prevTrailing
	})

	tabBodies[tabNote] = func(_ *App, tab *readerTab) {
		ui.Text("Standalone Note Body")
	}
	tabBodies[tabAdvanced] = func(_ *App, _ *readerTab) {
		ui.Text("Advanced Search Body")
	}
	quickSearchTrailing = append(quickSearchTrailing, func(_ *App) {
		ui.Button("高级搜索入口")
	})

	env := z11WinNewEnv(t)
	a := env.a
	tt := newV1Tester(t, a.rootView, 1240, 800)
	wp3bSettle(tt, 4)

	if !tt.HasText("高级搜索入口") {
		t.Fatalf("quickSearchTrailing hook did not render in library header: %v", tt.Texts())
	}

	noteTab := &readerTab{
		key:   "note:42",
		title: "Note 42",
		kind:  tabNote,
		item:  42,
	}
	a.attachTab(noteTab, -1)
	a.selectTab(noteTab)
	wp3bSettle(tt, 4)
	if !tt.HasText("Standalone Note Body") {
		t.Fatalf("tabBodies[tabNote] did not render: %v", tt.Texts())
	}

	advTab := &readerTab{
		key:   "adv:1",
		title: "Advanced Search",
		kind:  tabAdvanced,
	}
	a.attachTab(advTab, -1)
	a.selectTab(advTab)
	wp3bSettle(tt, 4)
	if !tt.HasText("Advanced Search Body") {
		t.Fatalf("tabBodies[tabAdvanced] did not render: %v", tt.Texts())
	}
}
