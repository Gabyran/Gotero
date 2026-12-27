package app

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
)

type libTabState struct {
	Nav      string   `json:"nav"`
	Tag      string   `json:"tag,omitempty"`
	Query    string   `json:"query,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Selected int64    `json:"selected,omitempty"`
}

var libTabSeq atomic.Int64

func nextLibTabKey() string {
	return "lib:" + strconv.FormatInt(libTabSeq.Add(1), 10)
}

func cloneLibTabState(s libTabState) libTabState {
	s.Tags = slices.Clone(s.Tags)
	return s
}

func isDefaultLibTabState(s libTabState) bool {
	return (s.Nav == "" || s.Nav == "lib") && s.Tag == "" && s.Query == "" && len(s.Tags) == 0 && s.Selected == 0
}

func (ts *readerTabs) ensureDefaultHomePin(isFirst bool) {
	if !ts.homePinInit {
		ts.homePinInit = true
		ts.homePinned = isFirst
	}
}

func (a *App) captureLiveLibrary() libTabState {
	if a == nil {
		return libTabState{Nav: "lib"}
	}
	sg := a.sig()
	nav := sg.nav.Peek()
	if nav == "" {
		nav = "lib"
	}
	cur := sg.cur.Peek()
	tag := ""
	if cur.kind == "tag" {
		tag = cur.name
	}
	var tags []string
	for name, on := range a.srch.tags {
		if on && name != "" {
			tags = append(tags, name)
		}
	}
	sort.Strings(tags)
	return libTabState{
		Nav:      nav,
		Tag:      tag,
		Query:    a.srch.text,
		Tags:     tags,
		Selected: sg.selID.Peek(),
	}
}

func (a *App) captureLibrary() libTabState {
	if a == nil {
		return libTabState{Nav: "lib"}
	}
	if a.libraryViewActive() {
		return a.captureLiveLibrary()
	}
	ts := a.tabs()
	if ts.liveLib != nil && ts.liveLib.lib != nil {
		return cloneLibTabState(*ts.liveLib.lib)
	}
	if ts.homeState.Nav != "" || ts.homeState.Tag != "" || ts.homeState.Query != "" || len(ts.homeState.Tags) > 0 || ts.homeState.Selected != 0 {
		return cloneLibTabState(ts.homeState)
	}
	return a.captureLiveLibrary()
}

func (a *App) resolveLibNav(nav string) string {
	nav = strings.TrimSpace(nav)
	switch {
	case nav == "" || nav == "lib" || nav == "duplicates" || nav == "unfiled" || nav == "trash":
		if nav == "" {
			return "lib"
		}
		return nav
	case strings.HasPrefix(nav, "coll:"):
		id := navColl(nav)
		if id > 0 && a.hasColl(id) {
			return nav
		}
		return "lib"
	case strings.HasPrefix(nav, "search:"):
		if a.savedByNav(nav) != nil {
			return nav
		}
		return "lib"
	default:
		return "lib"
	}
}

func (a *App) applyLibrary(s libTabState) {
	if a == nil || a.st == nil {
		return
	}
	a.flushNote()
	nav := a.resolveLibNav(s.Nav)
	a.goNav(nav)
	if s.Tag != "" {
		a.selectScope("tag", 0, s.Tag)
	}
	if s.Selected != 0 {
		a.choose(s.Selected)
	}
	a.setQuickText(s.Query)
	if len(s.Tags) > 0 {
		m := make(map[string]bool, len(s.Tags))
		for _, tg := range s.Tags {
			if tg != "" {
				m[tg] = true
			}
		}
		a.srch.tags = m
	} else {
		a.srch.tags = nil
	}
	a.runFilter()

	ts := a.tabs()
	applied := cloneLibTabState(s)
	applied.Nav = nav
	if ts.cur != nil && ts.cur.kind == tabLibrary {
		if ts.cur.lib == nil {
			cp := applied
			ts.cur.lib = &cp
		} else {
			*ts.cur.lib = applied
		}
		ts.cur.title = a.libStateTitle(applied)
	} else if ts.cur == nil && !ts.noHome {
		ts.homeState = applied
	}
}

func (a *App) libStateTitle(s libTabState) string {
	if s.Tag != "" {
		return s.Tag
	}
	nav := a.resolveLibNav(s.Nav)
	switch nav {
	case "lib":
		return tr(libName)
	case "duplicates":
		return tr(dupName)
	case "unfiled":
		return tr(unfiledName)
	case "trash":
		return tr(trashName)
	}
	if strings.HasPrefix(nav, "coll:") {
		return a.collName(navColl(nav))
	}
	if strings.HasPrefix(nav, "search:") {
		if ss := a.savedByNav(nav); ss != nil {
			return ss.Name
		}
	}
	return tr(libName)
}

func (a *App) libraryTabTitle(tab *readerTab) string {
	if a == nil {
		return tr(libName)
	}
	ts := a.tabs()
	if tab == nil {
		if ts.cur == nil && !ts.noHome {
			return a.libStateTitle(a.captureLiveLibrary())
		}
		if ts.homeState.Nav != "" || ts.homeState.Tag != "" {
			return a.libStateTitle(ts.homeState)
		}
		return tr(libName)
	}
	if tab.kind != tabLibrary {
		return tab.title
	}
	if ts.cur == tab {
		return a.libStateTitle(a.captureLiveLibrary())
	}
	if tab.lib != nil {
		return a.libStateTitle(*tab.lib)
	}
	if tab.title != "" {
		return tab.title
	}
	return tr(libName)
}

func (a *App) syncActiveLibraryTabMeta() {
	if a == nil {
		return
	}
	ts := a.tabs()
	if ts.cur != nil && ts.cur.kind == tabLibrary {
		if ts.liveLib != ts.cur {
			return
		}
		snap := a.captureLiveLibrary()
		if ts.cur.lib == nil {
			ts.cur.lib = &snap
		} else {
			*ts.cur.lib = snap
		}
		title := a.libStateTitle(snap)
		if ts.cur.title != title {
			ts.cur.title = title
			a.setMainWindowTitle(title)
			a.bumpTabs()
		}
	} else if ts.cur == nil && !ts.noHome {
		if ts.liveLib != nil || ts.homePending {
			return
		}
		ts.homeState.Nav = a.sig().nav.Peek()
		if cur := a.sig().cur.Peek(); cur.kind == "tag" {
			ts.homeState.Tag = cur.name
		} else {
			ts.homeState.Tag = ""
		}
	}
}

func (a *App) libraryViewActive() bool {
	if a == nil || a.st == nil {
		return false
	}
	ts := a.tabs()
	if ts.cur == nil {
		return !ts.noHome
	}
	return ts.cur.kind == tabLibrary
}

func (a *App) ensureLibraryView() {
	if a == nil || a.st == nil {
		return
	}
	if a.colOn == nil {
		a.loadSecondaryLibrary()
	}
	if a.libraryViewActive() {
		if a.libDirty {
			a.libDirty = false
			a.refreshLibraryLocal(a.sig().selID.Peek())
		}
		return
	}
	ts := a.tabs()
	if !ts.noHome {
		a.selectTab(nil)
		return
	}
	for _, t := range ts.list {
		if t != nil && t.kind == tabLibrary {
			a.selectTab(t)
			return
		}
	}
	a.selectTab(nil)
}

func (a *App) openLibraryTab(state libTabState) *readerTab {
	if a == nil {
		return nil
	}
	if target := a.liveTargetApp(); target != nil && target != a {
		t := target.openLibraryTab(state)
		target.focusMainWindow()
		return t
	}
	cp := cloneLibTabState(state)
	if cp.Nav == "" {
		cp.Nav = "lib"
	}
	tab := &readerTab{
		key:   nextLibTabKey(),
		kind:  tabLibrary,
		lib:   &cp,
		title: a.libStateTitle(cp),
	}
	a.insertNewTab(tab)
	a.selectTab(tab)
	return tab
}

func (a *App) duplicateLibraryTab(tab *readerTab) *readerTab {
	if a == nil {
		return nil
	}
	ts := a.tabs()
	var st libTabState
	if tab == nil {
		if ts.cur == nil && !ts.noHome {
			st = a.captureLiveLibrary()
			ts.homeState = cloneLibTabState(st)
		} else {
			st = cloneLibTabState(ts.homeState)
		}
	} else {
		if tab.kind != tabLibrary {
			return nil
		}
		if ts.cur == tab {
			st = a.captureLiveLibrary()
			if tab.lib == nil {
				cp := cloneLibTabState(st)
				tab.lib = &cp
			} else {
				*tab.lib = cloneLibTabState(st)
			}
		} else if tab.lib != nil {
			st = cloneLibTabState(*tab.lib)
		} else {
			st = libTabState{Nav: "lib"}
		}
	}
	return a.openLibraryTab(st)
}

func (a *App) tabPinned(tab *readerTab) bool {
	if a == nil {
		return false
	}
	ts := a.tabs()
	ts.ensureDefaultHomePin(a == a.hostApp() && a.winID == "")
	if tab == nil {
		return !ts.noHome && ts.homePinned
	}
	return tab.pinned
}

func (a *App) pinnedTabCount() int {
	n := 0
	for _, t := range a.tabs().list {
		if t != nil && t.pinned {
			n++
		}
	}
	return n
}

func (a *App) sortPinnedTabsFirst() {
	ts := a.tabs()
	if len(ts.list) <= 1 {
		return
	}
	out := make([]*readerTab, 0, len(ts.list))
	for _, t := range ts.list {
		if t != nil && t.pinned {
			out = append(out, t)
		}
	}
	for _, t := range ts.list {
		if t != nil && !t.pinned {
			out = append(out, t)
		}
	}
	ts.list = out
}

func (a *App) setTabPinned(tab *readerTab, on bool) {
	if a == nil {
		return
	}
	ts := a.tabs()
	ts.ensureDefaultHomePin(a == a.hostApp() && a.winID == "")
	if tab == nil {
		if ts.noHome || ts.homePinned == on {
			return
		}
		ts.homePinned = on
		a.saveTabSession()
		a.bumpTabs()
		return
	}
	idx := a.tabIndex(tab)
	if idx < 0 {
		tab.pinned = on
		return
	}
	if tab.pinned == on {
		return
	}
	list := append(ts.list[:idx:idx], ts.list[idx+1:]...)
	pCount := 0
	for _, t := range list {
		if t != nil && t.pinned {
			pCount++
		}
	}
	tab.pinned = on
	if on && tab.group != "" {
		tab.group = ""
	}
	list = append(list[:pCount], append([]*readerTab{tab}, list[pCount:]...)...)
	ts.list = list
	a.normalizeTabGroups()
	a.sortPinnedTabsFirst()
	a.saveTabSession()
	a.bumpTabs()
}

func (a *App) tabOrder() []*readerTab {
	if a == nil {
		return nil
	}
	ts := a.tabs()
	ts.ensureDefaultHomePin(a == a.hostApp() && a.winID == "")
	out := make([]*readerTab, 0, len(ts.list)+1)
	if !ts.noHome && ts.homePinned {
		out = append(out, nil)
	}
	for _, t := range ts.list {
		if t != nil && t.pinned {
			out = append(out, t)
		}
	}
	if !ts.noHome && !ts.homePinned {
		out = append(out, nil)
	}
	for _, t := range ts.list {
		if t != nil && !t.pinned {
			out = append(out, t)
		}
	}
	return out
}

func (a *App) insertNewTab(tab *readerTab) {
	if a == nil || tab == nil {
		return
	}
	ts := a.tabs()
	pos := strings.TrimSpace(a.winPref(prefTabsNewPosition, "end"))
	if pos == "afterCurrent" || pos == "after" || pos == "next" {
		at := a.pinnedTabCount()
		if ts.cur != nil {
			if i := a.tabIndex(ts.cur); i >= 0 {
				at = max(at, i+1)
			}
		}
		at = clampInt(at, a.pinnedTabCount(), len(ts.list))
		ts.list = append(ts.list[:at], append([]*readerTab{tab}, ts.list[at:]...)...)
		return
	}
	ts.list = append(ts.list, tab)
}

func (a *App) ownerWindowOfTab(tab *readerTab) *App {
	if tab == nil {
		return a
	}
	if a != nil && a.tabIndex(tab) >= 0 {
		return a
	}
	var found *App
	a.eachWindow(func(w *App) {
		if found == nil && w.tabIndex(tab) >= 0 {
			found = w
		}
	})
	return found
}

func (a *App) findAttachmentTab(att int64) (*App, *readerTab) {
	if a == nil || att == 0 {
		return nil, nil
	}
	for _, t := range a.tabs().list {
		if t != nil && t.kind == tabReader && t.att == att {
			return a, t
		}
	}
	var owner *App
	var found *readerTab
	a.eachWindow(func(w *App) {
		if found != nil || w == a {
			return
		}
		for _, t := range w.tabs().list {
			if t != nil && t.kind == tabReader && t.att == att {
				owner = w
				found = t
				return
			}
		}
	})
	return owner, found
}

func (a *App) detachTab(tab *readerTab) bool {
	if a == nil || tab == nil {
		return false
	}
	ts := a.tabs()
	idx := a.tabIndex(tab)
	if idx < 0 {
		return false
	}
	wasCur := ts.cur == tab
	if wasCur && tab.kind == tabLibrary {
		a.flushNote()
		snap := a.captureLiveLibrary()
		if tab.lib == nil {
			tab.lib = &snap
		} else {
			*tab.lib = snap
		}
		tab.title = a.libStateTitle(snap)
	}
	if tab.r != nil {
		page := tab.r.currentPage()
		if tab.r.layout == nil {
			switch {
			case tab.r.openPage > 0:
				page = tab.r.openPage
			case tab.r.pending != nil && tab.r.pending.page > 0:
				page = tab.r.pending.page
			case tab.page > 0:
				page = tab.page
			}
		}
		tab.page = page
	}
	if wasCur {
		a.heatLeave()
	}
	tab.closeReader()
	tab.group = ""
	if ts.liveLib == tab {
		ts.liveLib = nil
	}
	ts.list = append(ts.list[:idx:idx], ts.list[idx+1:]...)
	a.normalizeTabGroups()

	if ts.noHome && len(ts.list) == 0 {
		ts.cur = nil
		a.releaseLimit()
		a.skipClosedRecord = true
		a.closeWindowSelf()
		return true
	}
	if wasCur {
		ts.cur = nil
		a.selectTab(a.nextMRUTab(ts))
	} else {
		a.releaseLimit()
		a.saveTabSession()
		a.bumpTabs()
	}
	return true
}

func (a *App) attachTab(tab *readerTab, index int) {
	if a == nil || tab == nil {
		return
	}
	ts := a.tabs()
	if existing := a.tabIndex(tab); existing >= 0 {
		if index >= 0 {
			a.moveTab(tab, index)
		}
		return
	}
	if tab.group != "" && a.tabGroupByID(tab.group) == nil {
		tab.group = ""
	}
	if index < 0 || index > len(ts.list) {
		index = len(ts.list)
	}
	pCount := a.pinnedTabCount()
	if tab.pinned {
		index = clampInt(index, 0, pCount)
	} else {
		index = clampInt(index, pCount, len(ts.list))
	}
	ts.list = append(ts.list[:index], append([]*readerTab{tab}, ts.list[index:]...)...)
	a.normalizeTabGroups()
	a.sortPinnedTabsFirst()
	a.saveTabSession()
	a.bumpTabs()
}

func (a *App) moveTabToWindow(tab *readerTab, dst *App, index int) {
	if a == nil || tab == nil || dst == nil {
		return
	}
	src := a.ownerWindowOfTab(tab)
	if src == nil {
		dst.attachTab(tab, index)
		dst.selectTab(tab)
		dst.focusMainWindow()
		return
	}
	if src == dst {
		if index < 0 {
			index = len(dst.tabs().list) - 1
		}
		dst.moveTab(tab, index)
		dst.selectTab(tab)
		dst.focusMainWindow()
		return
	}
	if !src.detachTab(tab) {
		return
	}
	dst.attachTab(tab, index)
	dst.selectTab(tab)
	dst.syncPopoutRefForTab(tab)
	dst.focusMainWindow()
}

func (a *App) moveTabToNewWindow(tab *readerTab, at *mygo.Point) *App {
	if a == nil {
		return nil
	}
	if tab == nil {
		st := a.captureLibrary()
		if !a.tabs().noHome && len(a.tabs().list) > 0 {
			a.requestCloseTab(nil, false)
		}
		return a.openMainWindow(newWindowOptions{Library: &st, At: at})
	}
	src := a.ownerWindowOfTab(tab)
	if src != nil && src.tabs().noHome && len(src.tabs().list) == 1 && src.tabs().list[0] == tab {
		src.selectTab(tab)
		src.focusMainWindow()
		return src
	}
	if src != nil {
		if !src.detachTab(tab) {
			return nil
		}
	}
	dst := a.openMainWindow(newWindowOptions{
		Tabs:   []*readerTab{tab},
		NoHome: true,
		At:     at,
	})
	if dst != nil {
		dst.syncPopoutRefForTab(tab)
	}
	return dst
}

func (a *App) requestCloseTab(tab *readerTab, viaShortcut bool) {
	if a == nil {
		return
	}
	if viaShortcut && a.tabPinned(tab) {
		if !prefBool(a.winPref(prefTabsClosePinned, "false"), false) {
			return
		}
	}
	if tab == nil {
		a.closeHomeLibraryTab()
		return
	}
	a.closeTab(tab)
}

func (a *App) closeHomeLibraryTab() {
	ts := a.tabs()
	if ts.noHome {
		return
	}
	if ts.cur == nil {
		a.flushNote()
		ts.homeState = a.captureLiveLibrary()
	}
	entry := closedTab{
		kind:   tabLibrary,
		noHome: true,
		pinned: ts.homePinned,
		title:  a.libraryTabTitle(nil),
	}
	snap := cloneLibTabState(ts.homeState)
	entry.lib = &snap

	if len(ts.list) == 0 {
		wc := a.windows()
		wc.mu.Lock()
		multiWin := len(wc.apps) > 1
		wc.mu.Unlock()
		if multiWin {
			ws := a.buildWindowSession()
			seq := a.nextCloseSeq()
			wc.mu.Lock()
			wc.closed = append(wc.closed, closedWindow{seq: seq, session: ws})
			if len(wc.closed) > maxClosedBatches {
				wc.closed = wc.closed[len(wc.closed)-maxClosedBatches:]
			}
			wc.mu.Unlock()
			a.skipClosedRecord = true
		}
		ts.noHome = true
		ts.cur = nil
		a.closeWindowSelf()
		return
	}

	a.pushClosedBatch(closedBatch{tabs: []closedTab{entry}, cur: a.currentTabAtt(), curKey: a.currentTabKey(), seq: a.nextCloseSeq()})
	ts.noHome = true
	if ts.liveLib == nil {
		ts.liveLib = nil
	}
	if ts.cur == nil {
		a.selectTab(a.nextMRUTab(ts))
	} else {
		a.saveTabSession()
		a.bumpTabs()
	}
}
