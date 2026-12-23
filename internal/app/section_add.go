package app

import (
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func (a *App) attachmentSectionAdd(t *ui.Theme, open *bool) {
	c := ui.Current()
	ui.Show(a.canEditReactive, func() {
		a.tinyButton(t, "attsec+", "plus", "为条目添加附件", "添加", true).PopoverMenuButton(func(m *ui.Menu) {
			d := a.sig().detail.Peek()
			if d == nil {
				return
			}
			c.Post(func() { a.expandPaneSection(secAttachments, open) })
			a.attachMenuItems(m, d.ID, true)
		})
	})
}

func (a *App) noteSectionAdd(t *ui.Theme, open *bool) {
	ui.Show(a.canEditReactive, func() {
		a.tinyButton(t, "notesc+", "plus", "新建条目笔记", "添加", true).OnClick(func() {
			d := a.sig().detail.Peek()
			if d == nil {
				return
			}
			a.expandPaneSection(secNotes, open)
			a.addChildNoteTo(d.ID)
		})
	})
}

func (a *App) libCollSectionAdd(t *ui.Theme, open *bool) {
	c := ui.Current()
	ui.Show(a.canEditReactive, func() {
		a.tinyButton(t, "libcollsec+", "plus", "将条目添加到分类", "添加", true).PopoverMenuButton(func(m *ui.Menu) {
			d := a.sig().detail.Peek()
			if d == nil {
				return
			}
			c.Post(func() { a.expandPaneSection(secLibColl, open) })
			a.addToCollMenu(m, a.wp2bTopIDs([]int64{d.ID}))
		})
	})
}

func (a *App) expandPaneSection(section int, open *bool) {
	a.wp2bSetPaneOpen(section, true)
	if section >= 0 && section < len(a.ed.sig().paneOpen) {
		a.ed.sig().paneOpen[section].Set(true)
	}
	if open != nil {
		*open = true
	}
}

func (a *App) attachMenuItems(m *ui.Menu, id int64, enabled bool) {
	m.Item("附加文件…").Disabled(!enabled).OnClick(func() { a.wp2bAddFiles(id, false) })
	m.Item("附加文件链接…").Disabled(!enabled).OnClick(func() { a.wp2bAddFiles(id, true) })
	m.Item("添加网页链接…").Disabled(!enabled).OnClick(func() { a.openLinkURI(id) })
}

func (a *App) addToCollMenu(m *ui.Menu, ids []int64) {
	m.Item("新建分类…").Disabled(len(ids) == 0).OnClick(func() { a.newCollection(0, ids) })
	colls := a.sig().colls.Peek()
	if len(colls) > 0 {
		m.Separator()
	}
	if len(sectionIcons) > 0 {
		have := a.collsWithAll(ids)
		a.collMenuChecked(m, 0, func(coll int64) bool { return have[coll] }, func(coll int64) bool { return len(ids) == 0 || have[coll] }, func(coll int64) {
			a.addTo(coll, ids)
		})
		return
	}
	have := map[int64]bool{}
	if len(ids) > 0 && a.st != nil {
		if list, err := a.st.CollectionsWithAll(ids); err == nil {
			for _, cid := range list {
				have[cid] = true
			}
		}
	}
	a.wp2bCollMenu(m, colls, 0, func(coll int64) bool { return have[coll] }, func(coll int64) bool { return len(ids) == 0 || have[coll] }, func(coll int64) {
		if a.st != nil {
			if _, err := a.st.AddToCollection(coll, ids); err != nil {
				a.setStatus(err.Error())
				return
			}
			a.wp2bRefreshLibrary(ids[0])
		}
	})
}

func (a *App) wp2bCollMenu(m *ui.Menu, colls []store.Collection, parent int64, checked, disabled func(int64) bool, pick func(int64)) {
	childrenOf := func(p int64) []store.Collection {
		var out []store.Collection
		for _, c := range colls {
			if c.Parent == p {
				out = append(out, c)
			}
		}
		return out
	}
	var subtreeMatch func(id int64) bool
	subtreeMatch = func(id int64) bool {
		if checked == nil {
			return false
		}
		if checked(id) {
			return true
		}
		for _, ch := range childrenOf(id) {
			if subtreeMatch(ch.ID) {
				return true
			}
		}
		return false
	}
	for _, c := range childrenOf(parent) {
		c := c
		if len(childrenOf(c.ID)) == 0 {
			it := m.Item(c.Name).Disabled(disabled(c.ID)).OnClick(func() { pick(c.ID) })
			if checked != nil {
				it.Checked(checked(c.ID))
			}
			continue
		}
		sub := m.Submenu(c.Name, func(sm *ui.Menu) {
			it := sm.Item(c.Name).Disabled(disabled(c.ID)).OnClick(func() { pick(c.ID) })
			if checked != nil {
				it.Checked(checked(c.ID))
			}
			sm.Separator()
			a.wp2bCollMenu(sm, colls, c.ID, checked, disabled, pick)
		})
		if checked != nil && subtreeMatch(c.ID) {
			sub.Trailing("✓")
		}
	}
}
