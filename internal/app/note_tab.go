package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func init() {
	tabBodies[tabNote] = (*App).noteTabView
}

func (a *App) noteTabTitle(id int64) string {
	title := tr("笔记")
	if a != nil && a.st != nil && id != 0 {
		if n, err := a.st.Note(id); err == nil && n != nil {
			if t := store.NoteTitle(n.HTML); t != "" {
				title = t
			}
		}
	}
	return title
}

func (a *App) newNoteTab(id int64) *readerTab {
	return &readerTab{
		key:   "note:" + strconv.FormatInt(id, 10),
		kind:  tabNote,
		item:  id,
		title: a.noteTabTitle(id),
	}
}

func (a *App) openNoteTab(id int64) *readerTab {
	if a == nil || a.st == nil || id == 0 {
		return nil
	}
	if target := a.liveTargetApp(); target != nil && target != a {
		t := target.openNoteTab(id)
		target.focusMainWindow()
		return t
	}
	for _, t := range a.tabs().list {
		if t != nil && t.kind == tabNote && t.item == id {
			a.selectTab(t)
			return t
		}
	}
	tab := a.newNoteTab(id)
	a.insertNewTab(tab)
	a.selectTab(tab)
	return tab
}

func (a *App) openNoteWindow(id int64) *App {
	if a == nil || a.st == nil || id == 0 {
		return nil
	}
	tab := a.newNoteTab(id)
	return a.openMainWindow(newWindowOptions{
		NoHome: true,
		Tabs:   []*readerTab{tab},
	})
}

func (a *App) noteTabView(tab *readerTab) {
	if a == nil || a.st == nil || tab == nil || tab.item == 0 {
		return
	}
	c := ui.Current()
	if a.ned == nil || a.ned.id != tab.item {
		a.openNotePost(tab.item, c)
	} else {
		a.ned.syncFromHub(a.st, a.noteHub())
	}
	e := a.ned
	if e != nil {
		if del, err := a.st.ItemDeleted(tab.item); err == nil {
			e.viewOnly = del
		} else {
			e.viewOnly = false
		}
		if title := store.NoteTitle(e.saved); title != "" && tab.title != title {
			tab.title = title
			c.Post(func() {
				a.setMainWindowTitle(title)
				a.bumpTabs()
			})
		}
	}
	ui.OnCleanup(func() {
		if a.ned != nil && a.ned.id == tab.item && a.ned.dirty {
			a.flushNotePost(c)
		}
	})
	a.notePane()
}
