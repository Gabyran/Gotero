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
	page := tab.page
	if tab.r != nil {
		page = tab.r.currentPage()
	}
	e := closedTab{att: tab.att, key: tab.key, page: page, title: tab.title, author: tab.author,
		index: max(0, a.tabIndex(tab))}
	if g := a.tabGroupByID(tab.group); g != nil {
		e.group = g.ID
		e.groupName = g.Name
		e.groupColor = g.Color
	}
	return e
}

func (a *App) pushRecentClosed(tabs []closedTab) {
	ts := a.tabs()
	for _, c := range tabs {
		if c.att == 0 {
			continue
		}
		keep := ts.recent[:0]
		for _, old := range ts.recent {
			if old.att != c.att {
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

func (a *App) reopenClosedTab(c closedTab) *readerTab {
	if c.att == 0 || a.st == nil {
		return nil
	}
	ts := a.tabs()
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
	if c.group != "" {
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
	a.moveTab(tab, clampInt(c.index, 0, len(ts.list)-1))
	a.normalizeTabGroups()
	a.saveTabSession()
	a.bumpTabs()
	return tab
}

func (a *App) pushClosedBatch(batch closedBatch) {
	if len(batch.tabs) == 0 {
		return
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
	a.selectTab(nil)
	for _, t := range ts.list {
		if t.att == batch.cur {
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
	batch := closedBatch{cur: a.currentTabAtt()}
	for _, t := range ts.list {
		if t == tab {
			keep = append(keep, t)
			continue
		}
		batch.tabs = append(batch.tabs, a.closedEntry(t))
		t.closeReader()
	}
	ts.list = keep
	a.pushClosedBatch(batch)
	a.pushRecentClosed(batch.tabs)
	if tab != nil {
		a.selectTab(tab)
	} else {
		ts.cur = nil
		a.releaseLimit()
	}
	a.saveTabSession()
	a.bumpTabs()
	debug.FreeOSMemory()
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
