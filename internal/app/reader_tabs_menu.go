package app

import (
	"runtime/debug"

	"github.com/egoist/mygo/ui"
)

const (
	maxClosedBatches = 10
	maxRecentClosed  = 20
)

func (a *App) closedEntry(tab *readerTab) closedTab {
	ts := a.tabs()
	if tab.kind == tabLibrary && ts.cur == tab && ts.liveLib == tab && a.colOn != nil {
		a.flushNote()
		snap := a.captureLiveLibrary()
		if tab.lib == nil {
			tab.lib = &snap
		} else {
			*tab.lib = snap
		}
		tab.title = a.libStateTitle(snap)
	}
	page := tab.page
	if tab.r != nil {
		page = tab.r.currentPage()
	}
	e := closedTab{
		att:    tab.att,
		key:    tab.key,
		kind:   tab.kind,
		pinned: tab.pinned,
		item:   tab.item,
		page:   page,
		title:  tab.title,
		author: tab.author,
		index:  max(0, a.tabIndex(tab)),
	}
	if tab.kind == tabLibrary {
		st := libTabState{Nav: "lib"}
		if tab.lib != nil {
			st = cloneLibTabState(*tab.lib)
		}
		e.lib = &st
	}
	if g := a.tabGroupByID(tab.group); g != nil {
		e.group = g.ID
		e.groupName = g.Name
		e.groupColor = g.Color
	}
	return e
}

func sameClosedTabIdentity(a, b closedTab) bool {
	if a.noHome || b.noHome {
		return a.noHome && b.noHome
	}
	if a.kind != b.kind {
		return false
	}
	if a.kind == tabReader {
		return a.att != 0 && a.att == b.att
	}
	return a.key != "" && a.key == b.key
}

func (a *App) pushRecentClosed(tabs []closedTab) {
	ts := a.tabs()
	for _, c := range tabs {
		if c.noHome || (c.kind == tabReader && c.att == 0) {
			continue
		}
		keep := ts.recent[:0]
		for _, old := range ts.recent {
			if !sameClosedTabIdentity(old, c) {
				keep = append(keep, old)
			}
		}
		ts.recent = append(keep, c)
	}
	if len(ts.recent) > maxRecentClosed {
		ts.recent = ts.recent[len(ts.recent)-maxRecentClosed:]
	}
}

func (a *App) dropRecentClosed(att int64) {
	ts := a.tabs()
	keep := ts.recent[:0]
	for _, c := range ts.recent {
		if c.att != att {
			keep = append(keep, c)
		}
	}
	ts.recent = keep
}

func (a *App) dropRecentClosedEntry(target closedTab) {
	ts := a.tabs()
	keep := ts.recent[:0]
	for _, c := range ts.recent {
		if !sameClosedTabIdentity(c, target) {
			keep = append(keep, c)
		}
	}
	ts.recent = keep
}

func (a *App) restoreClosedTabGroup(tab *readerTab, c closedTab) {
	if tab == nil || tab.pinned || c.group == "" {
		return
	}
	ts := a.tabs()
	g := a.tabGroupByID(c.group)
	if g == nil {
		name := c.groupName
		color := c.groupColor
		if name == "" {
			name = tr("旧标签组")
		}
		if !parsedHexColor(color) {
			color = tabGroupColors[len(ts.groups)%len(tabGroupColors)]
		}
		g = &tabGroup{ID: c.group, Name: name, Color: color}
		ts.groups = append(ts.groups, g)
	}
	tab.group = g.ID
}

func (a *App) reopenClosedTab(c closedTab) *readerTab {
	if a == nil || a.st == nil {
		return nil
	}
	ts := a.tabs()
	switch {
	case c.noHome:
		ts.noHome = false
		ts.homePinInit = true
		ts.homePinned = c.pinned
		if c.lib != nil {
			ts.homeState = cloneLibTabState(*c.lib)
			ts.homePending = true
		}
		a.selectTab(nil)
		return nil

	case c.kind == tabLibrary:
		a.dropRecentClosedEntry(c)
		st := libTabState{Nav: "lib"}
		if c.lib != nil {
			st = cloneLibTabState(*c.lib)
		}
		tab := a.openLibraryTab(st)
		if tab == nil {
			return nil
		}
		if c.key != "" {
			tab.key = c.key
		}
		if c.pinned {
			a.setTabPinned(tab, true)
		}
		a.restoreClosedTabGroup(tab, c)
		a.moveTab(tab, clampInt(c.index, 0, max(0, len(ts.list)-1)))
		a.normalizeTabGroups()
		a.sortPinnedTabsFirst()
		a.saveTabSession()
		a.bumpTabs()
		return tab

	case c.kind == tabNote, c.kind == tabAdvanced:
		a.dropRecentClosedEntry(c)
		for _, t := range ts.list {
			if t != nil && t.kind == c.kind && ((c.item != 0 && t.item == c.item) || (c.key != "" && t.key == c.key)) {
				a.selectTab(t)
				return t
			}
		}
		k := c.key
		if k == "" {
			k = string(c.kind) + ":" + nextLibTabKey()
		}
		title := c.title
		if title == "" {
			title = k
		}
		tab := &readerTab{
			key:    k,
			kind:   c.kind,
			pinned: c.pinned,
			item:   c.item,
			title:  title,
		}
		a.attachTab(tab, c.index)
		a.restoreClosedTabGroup(tab, c)
		a.normalizeTabGroups()
		a.sortPinnedTabsFirst()
		a.selectTab(tab)
		return tab
	}

	if c.att == 0 {
		return nil
	}
	a.dropRecentClosed(c.att)
	for _, t := range ts.list {
		if t.att == c.att {
			if c.page > 0 {
				if t.r != nil {
					t.r.openPage = clampInt(c.page, 0, max(0, t.r.pages-1))
				} else {
					t.page = c.page
				}
			}
			a.selectTab(t)
			return t
		}
	}
	a.openTab(c.att)
	var tab *readerTab
	for _, t := range ts.list {
		if t.att == c.att {
			tab = t
			break
		}
	}
	if tab == nil {
		a.bumpTabs()
		return nil
	}
	if c.page > 0 {
		if tab.r != nil {
			tab.r.openPage = clampInt(c.page, 0, max(0, tab.r.pages-1))
		} else {
			tab.page = c.page
		}
	}
	if c.pinned {
		a.setTabPinned(tab, true)
	}
	a.restoreClosedTabGroup(tab, c)
	a.moveTab(tab, clampInt(c.index, 0, len(ts.list)-1))
	a.normalizeTabGroups()
	a.sortPinnedTabsFirst()
	a.saveTabSession()
	a.bumpTabs()
	return tab
}

func (a *App) pushClosedBatch(batch closedBatch) {
	if len(batch.tabs) == 0 {
		return
	}
	if batch.seq == 0 {
		batch.seq = a.nextCloseSeq()
	}
	ts := a.tabs()
	ts.closed = append(ts.closed, batch)
	if len(ts.closed) > maxClosedBatches {
		ts.closed = ts.closed[len(ts.closed)-maxClosedBatches:]
	}
}

func (a *App) currentTabAtt() int64 {
	if c := a.tabs().cur; c != nil {
		return c.att
	}
	return 0
}

func (a *App) currentTabKey() string {
	if c := a.tabs().cur; c != nil {
		return c.key
	}
	return ""
}

func (a *App) undoCloseTab() {
	ts := a.tabs()
	if len(ts.closed) == 0 {
		return
	}
	batch := ts.closed[len(ts.closed)-1]
	ts.closed = ts.closed[:len(ts.closed)-1]
	for _, c := range batch.tabs {
		a.reopenClosedTab(c)
	}
	if !ts.noHome {
		a.selectTab(nil)
	}
	for _, t := range ts.list {
		if t == nil {
			continue
		}
		if (batch.cur != 0 && t.att == batch.cur) || (batch.curKey != "" && t.key == batch.curKey) {
			a.selectTab(t)
			break
		}
	}
	a.saveTabSession()
	a.bumpTabs()
}

func (a *App) closeOtherTabs(tab *readerTab) {
	ts := a.tabs()
	keep := make([]*readerTab, 0, len(ts.list))
	batch := closedBatch{cur: a.currentTabAtt(), curKey: a.currentTabKey(), seq: a.nextCloseSeq()}
	for _, t := range ts.list {
		if t == tab {
			keep = append(keep, t)
			continue
		}
		batch.tabs = append(batch.tabs, a.closedEntry(t))
		if t.openedOnce {
			a.pluginReaderChanged(t.att, "close")
		}
		t.closeReader()
	}
	ts.list = keep
	a.pushClosedBatch(batch)
	a.pushRecentClosed(batch.tabs)
	if tab != nil {
		a.selectTab(tab)
	} else {
		a.selectTab(nil)
		a.releaseLimit()
	}
	a.saveTabSession()
	a.bumpTabs()
	debug.FreeOSMemory()
}

func (a *App) closeTabsToRight(tab *readerTab) {
	ts := a.tabs()
	start := 0
	if tab != nil {
		idx := a.tabIndex(tab)
		if idx < 0 {
			return
		}
		start = idx + 1
	}
	if start >= len(ts.list) {
		return
	}
	keep := make([]*readerTab, 0, len(ts.list))
	keep = append(keep, ts.list[:start]...)
	batch := closedBatch{cur: a.currentTabAtt(), curKey: a.currentTabKey(), seq: a.nextCloseSeq()}
	closedCur := false
	for _, t := range ts.list[start:] {
		if t != nil && t.pinned {
			keep = append(keep, t)
			continue
		}
		batch.tabs = append(batch.tabs, a.closedEntry(t))
		if t.openedOnce {
			a.pluginReaderChanged(t.att, "close")
		}
		if ts.cur == t {
			closedCur = true
		}
		if ts.liveLib == t {
			ts.liveLib = nil
		}
		t.closeReader()
	}
	if len(batch.tabs) == 0 {
		return
	}
	ts.list = keep
	a.pushClosedBatch(batch)
	a.pushRecentClosed(batch.tabs)
	if closedCur {
		ts.cur = nil
		if tab != nil {
			a.selectTab(tab)
		} else {
			a.selectTab(a.nextMRUTab(ts))
		}
	} else {
		a.releaseLimit()
	}
	a.normalizeTabGroups()
	a.saveTabSession()
	a.bumpTabs()
}

func (a *App) showTabInLibrary(tab *readerTab) {
	if tab == nil {
		return
	}
	a.showInLibraryResolved(tab.att)
}

func (a *App) tabMenu(m *ui.Menu, tab *readerTab, idx int) {
	ts := a.tabs()
	if tab != nil {
		m.Item(tr("在文库中显示")).OnClick(func() {
			a.showTabInLibrary(tab)
		})
		m.Item(popoutLocalText("在新窗口中打开", "Open in New Window")).OnClick(func() {
			a.popoutTab(tab)
		})
		m.Separator()
		m.Submenu(tr("移动标签"), func(sm *ui.Menu) {
			sm.Item(tr("移动到头部")).Disabled(idx <= 0).OnClick(func() {
				a.moveTab(tab, 0)
			})
			sm.Item(tr("移到末尾")).Disabled(idx < 0 || idx >= len(ts.list)-1).OnClick(func() {
				a.moveTab(tab, len(ts.list)-1)
			})
		})
		g := a.tabGroupByID(tab.group)
		m.Submenu(tr("标签组"), func(sm *ui.Menu) {
			sm.Item(tr("加入新组")).OnClick(func() {
				a.addTabToNewGroup(tab)
				a.invalidate()
			})
			sm.Item(tr("移出组")).Disabled(g == nil).OnClick(func() {
				a.removeTabFromGroup(tab)
				a.invalidate()
			})
			if len(ts.groups) > 0 {
				sm.Separator()
			}
			for _, other := range ts.groups {
				if other.ID == tab.group {
					continue
				}
				id := other.ID
				sm.Item(trf("加入「%s」", other.Name)).OnClick(func() {
					a.addTabToGroup(tab, id)
					a.invalidate()
				})
			}
		})
		m.Separator()
		m.Item(tr("关闭")).Shortcut(ui.Cmd, ui.KeyW).OnClick(func() {
			a.closeTab(tab)
		})
	}
	others := len(ts.list)
	if tab != nil {
		others--
	}
	m.Item(tr("关闭其他标签页")).Disabled(others <= 0).OnClick(func() {
		a.closeOtherTabs(tab)
	})
	m.Separator()
	m.Item(tr("重新打开已关闭的标签页")).Disabled(len(ts.closed) == 0).OnClick(a.undoCloseTab)
}
