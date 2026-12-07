//go:build mygo_v0_pending

package app

import (
	"github.com/egoist/mygo/ui"
)

func (a *App) attachmentSectionAdd(c *ui.Context, t *ui.Theme, open *bool) {
	d := a.detail
	if d == nil || !a.canEdit() {
		return
	}
	a.tinyButton(c, t, "attsec+", "plus", "为条目添加附件", "添加", true).PopoverMenuButton(func(m *ui.Menu) {
		a.expandPaneSection(secAttachments, open)
		a.attachMenuItems(m, d.ID, true)
	})
}

func (a *App) noteSectionAdd(c *ui.Context, t *ui.Theme, open *bool) {
	d := a.detail
	if d == nil || !a.canEdit() {
		return
	}
	if a.tinyButton(c, t, "notesc+", "plus", "新建条目笔记", "添加", true).Clicked() {
		a.expandPaneSection(secNotes, open)
		a.addChildNoteTo(d.ID)
	}
}

func (a *App) libCollSectionAdd(c *ui.Context, t *ui.Theme, open *bool) {
	d := a.detail
	if d == nil || !a.canEdit() {
		return
	}
	a.tinyButton(c, t, "libcollsec+", "plus", "将条目添加到分类", "添加", true).PopoverMenuButton(func(m *ui.Menu) {
		a.expandPaneSection(secLibColl, open)
		a.addToCollMenu(m, a.topIDs([]int64{d.ID}))
	})
}

func (a *App) expandPaneSection(section int, open *bool) {
	a.setPaneOpen(section, true)
	if open != nil {
		*open = true
	}
}

func (a *App) attachMenuItems(m *ui.Menu, id int64, enabled bool) {
	if m.Item("附加文件…").Disabled(!enabled).Chosen() {
		a.afterBuild(func() { a.addFiles(id, false) })
	}
	if m.Item("附加文件链接…").Disabled(!enabled).Chosen() {
		a.afterBuild(func() { a.addFiles(id, true) })
	}
	if m.Item("添加网页链接…").Disabled(!enabled).Chosen() {
		a.afterBuild(func() { a.openLinkURI(id) })
	}
}

func (a *App) addToCollMenu(m *ui.Menu, ids []int64) {
	if m.Item("新建分类…").Disabled(len(ids) == 0).Chosen() {
		a.afterBuild(func() { a.newCollection(0, ids) })
	}
	if len(a.colls) > 0 {
		m.Separator()
	}
	have := a.collsWithAll(ids)
	a.collMenu(m, 0, func(coll int64) bool { return len(ids) == 0 || have[coll] }, func(coll int64) {
		a.afterBuild(func() { a.addTo(coll, ids) })
	})
}
