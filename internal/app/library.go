//go:build mygo_v0_pending

package app

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"unsafe"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/zschema"
)

type libState struct {
	chosen ui.Selection[int64]
	seen   int64
	scope  scope
	later  []func()

	editing    bool
	editRename bool
	editName   string
	editParent int64
	editColl   int64
	editAdd    []int64

	asking  bool
	askKind string
	askIDs  []int64
	askColl int64
}

var commonTypes = []string{"book", "bookSection", "journalArticle", "newspaperArticle", "document"}

func (a *App) libPrepare() {
	a.rows.List.Selection = &a.lib.chosen
	a.rows.List.HeaderMenu = func(m *ui.Menu, col int) { a.headerMenu(m, col) }
	if a.rows.List.Reorder == nil {
		a.rows.List.Reorder = func([]int, int) {}
	}
	if a.navTree.List.Reorder == nil {
		a.navTree.List.Reorder = func([]int, int) {}
	}
	if a.cur != a.lib.scope {
		a.lib.scope = a.cur
		a.loadTrashKids()
	}
	if a.selID != a.lib.seen {
		a.lib.seen = a.selID
		if a.selID == 0 {
			a.lib.chosen.Clear()
		} else if !a.lib.chosen.Has(a.selID) {
			a.lib.chosen.Clear()
			a.lib.chosen.Add(a.selID)
		}
	}
	a.syncFileMenu()
	a.syncEditMenu()
}

func (a *App) loadTrashKids() {
	if a.cur.kind != "lib" || a.cur.id != store.CollTrash {
		return
	}
	rows, err := a.st.TrashChildRows()
	if err != nil {
		return
	}
	for _, r := range rows {
		if _, ok := a.kid[r.ID]; ok {
			continue
		}
		a.kids[r.Parent] = append(a.kids[r.Parent], r.ID)
		a.kid[r.ID] = r
		if !r.Note {
			if cur, ok := a.best[r.Parent]; !ok || attRank(r.ContentType) > attRank(cur) {
				a.best[r.Parent] = r.ContentType
			}
		}
	}
}

func (a *App) afterBuild(fn func()) { a.lib.later = append(a.lib.later, fn) }

func (a *App) runLater(c *ui.Context) {
	if len(a.lib.later) == 0 {
		return
	}
	later := a.lib.later
	a.lib.later = nil
	for _, fn := range later {
		fn()
	}
	c.Invalidate()
}

func (a *App) inTrash() bool { return a.cur.kind == "lib" && a.cur.id == store.CollTrash }

func (a *App) chosenIDs() []int64 {
	var out []int64
	for _, r := range a.items {
		if a.lib.chosen.Has(r.ID) {
			out = append(out, r.ID)
		}
		for _, k := range a.kids[r.ID] {
			if a.lib.chosen.Has(k) {
				out = append(out, k)
			}
		}
	}
	if len(out) == 0 && a.selID != 0 {
		out = []int64{a.selID}
	}
	return out
}

func (a *App) targetIDs(id int64) []int64 {
	ids := a.chosenIDs()
	if !slices.Contains(ids, id) {
		ids = []int64{id}
	}
	return ids
}

func (a *App) topIDs(ids []int64) []int64 {
	var out []int64
	for _, id := range ids {
		if _, ok := a.index[id]; ok {
			out = append(out, id)
		}
	}
	return out
}

func (a *App) refreshLibrary(keep int64) {
	if colls, err := a.st.ListCollections(); err == nil {
		a.colls = colls
	}
	a.tags, _ = a.st.ListTags()
	a.tagsSorted = nil
	a.cAll, a.cTrash, a.cUnfiled, _ = a.st.Counts()
	a.refreshDupCount()
	a.stats = ""
	a.navLib, a.navSubs = nil, nil
	a.loadChildren()
	if a.cur.kind == "coll" && !a.hasColl(a.cur.id) {
		a.nav = "lib"
		a.navRow = 0
		a.cur = scope{kind: "lib", id: store.CollAll, name: tr(libName)}
	}
	if a.cur.kind == "coll" {
		a.cur.name = a.collName(a.cur.id)
	}
	a.lib.scope = a.cur
	a.loadTrashKids()
	a.reload()
	a.detail = nil
	if i, ok := a.index[keep]; ok {
		a.selectItem(i)
	} else if k, ok := a.kid[keep]; ok {
		if i, ok := a.index[k.Parent]; ok {
			a.rows.Open.Add(k.Parent)
			a.selectItem(i)
			a.selID, a.focusKid = keep, keep
			if !k.Note {
				a.selectAttachment(keep)
			}
		}
	}
	a.lib.chosen.Clear()
	if a.selID != 0 {
		a.lib.chosen.Add(a.selID)
	}
	a.lib.seen = a.selID
}

func (a *App) hasColl(id int64) bool {
	for _, c := range a.colls {
		if c.ID == id {
			return true
		}
	}
	return false
}

func (a *App) libCell(c *ui.Context, id int64, col int, fill func()) {
	box := ui.Row(c).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).Children(fill)
	if col >= 0 && col < len(a.tblCols) {
		switch a.tblCols[col].Kind {
		case essStatusKind, essRatingKind, essRemarkKind:
			if a.tblCols[col].Kind == essRatingKind {
				a.essStarsLocal(id, box)
			}
			box.ObserveInput(func(ev ui.InputEvent) { a.essCellInput(col, id, ev) })
		}
	}
	if col >= 0 && col < len(a.tblCols) && a.tblCols[col].Kind == "att" {
		box.Justify(ui.Center)
	}
	box.PopoverMenu(func(m *ui.Menu) {
		a.itemMenu(m, id)
		a.pluginItemMenu(m, id)
	})
}

func (a *App) libTable(c *ui.Context, tbl ui.Element) {
	tbl.OnShortcut(0, ui.KeyBackspace, func() { a.deleteKey(false) })
	tbl.OnShortcut(0, ui.KeyDelete, func() { a.deleteKey(false) })
	tbl.OnShortcut(ui.Cmd, ui.KeyBackspace, func() { a.deleteKey(true) })
	tbl.OnShortcut(ui.Cmd, ui.KeyDelete, func() { a.deleteKey(true) })
	tbl.OnShortcut(0, ui.KeyEqual, a.expandAll)
	tbl.OnShortcut(ui.Shift, ui.KeyEqual, a.expandAll)
	tbl.OnShortcut(0, ui.KeyMinus, a.collapseAll)
	a.runLater(c)
}

func (a *App) expandAll() {
	for _, r := range a.items {
		if len(a.kids[r.ID]) > 0 {
			a.rows.Open.Add(r.ID)
		}
	}
	a.selDirty = a.selID != 0
}

func (a *App) collapseAll() {
	a.rows.Open.Clear()
	if _, ok := a.kid[a.selID]; ok {
		a.focusKid = 0
		if a.sel >= 0 && a.sel < len(a.items) {
			a.selID = a.items[a.sel].ID
		}
	}
	a.selDirty = a.selID != 0
}

func (a *App) deleteKey(force bool) {
	ids := a.chosenIDs()
	if len(ids) == 0 {
		return
	}
	switch {
	case a.inTrash():
		a.ask("erase", ids, 0)
	case a.cur.kind == "coll" && !force:
		if top := a.topIDs(ids); len(top) > 0 {
			a.ask("remove", top, a.cur.id)
		}
	default:
		a.ask("trash", ids, 0)
	}
}

func (a *App) ask(kind string, ids []int64, coll int64) {
	a.lib.askKind, a.lib.askIDs, a.lib.askColl = kind, ids, coll
	a.lib.asking = true
}

func (a *App) askText() (title, msg, button string) {
	n := len(a.lib.askIDs)
	switch a.lib.askKind {
	case "trash":
		return tr("移动到回收站"), tr("您确定要将选中的条目移动到回收站吗？"), tr("确定")
	case "remove":
		if n > 1 {
			return tr("从分类中移除"), tr("您确定要从分类中移除所选的多个条目吗？"), tr("移除")
		}
		return tr("从分类中移除"), tr("您确定要从分类中移除所选的条目吗？"), tr("移除")
	case "erase":
		return tr("删除"), tr("您确定要删除所选的条目吗？此操作无法撤销。"), tr("确定")
	case "empty":
		return tr("清空回收站"), tr("您确定要永久删除回收站里的条目吗？"), tr("确定")
	case "coll":
		return tr("删除分类"), tr("您确定要删除 1 个分类吗？\n这些分类中的条目不会被删除。"), tr("删除")
	case "collItems":
		return tr("删除分类和条目"), tr("您确定要删除 1 个分类并删除其中所有条目吗？"), tr("删除")
	}
	return "", "", ""
}

func (a *App) neighborAfter(ids []int64) int64 {
	if len(ids) == 0 || len(a.items) == 0 {
		return 0
	}
	removed := make(map[int64]bool, len(ids))
	for _, id := range ids {
		removed[id] = true
	}
	first, last := -1, -1
	for i, r := range a.items {
		if removed[r.ID] {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if last < 0 {
		return 0
	}
	for i := last + 1; i < len(a.items); i++ {
		if !removed[a.items[i].ID] {
			return a.items[i].ID
		}
	}
	for i := first - 1; i >= 0; i-- {
		if !removed[a.items[i].ID] {
			return a.items[i].ID
		}
	}
	return 0
}

func (a *App) doAsk() {
	ids, coll := a.lib.askIDs, a.lib.askColl
	var err error
	keep := int64(0)
	switch a.lib.askKind {
	case "trash":
		keep = a.neighborAfter(ids)
		err = a.st.TrashItems(ids)
		if err == nil {
			a.setStatus(trf("已将 %d 个条目移到回收站", len(ids)))
		}
	case "remove":
		err = a.st.RemoveFromCollection(coll, ids)
	case "erase":
		keep = a.neighborAfter(ids)
		err = a.st.EraseItems(ids)
	case "empty":
		err = a.st.EmptyTrash()
	case "coll", "collItems":
		err = a.st.DeleteCollection(coll, a.lib.askKind == "collItems")
		keep = a.selID
	}
	if err != nil {
		a.setStatus(err.Error())
	}
	a.lib.askIDs = nil
	a.refreshLibrary(keep)
}

func (a *App) restore(ids []int64) {
	keep := a.neighborAfter(ids)
	if err := a.st.RestoreItems(ids); err != nil {
		a.setStatus(err.Error())
	} else {
		a.setStatus(trf("已将 %d 个条目还原到文库中", len(ids)))
	}
	a.refreshLibrary(keep)
}

func (a *App) addTo(coll int64, ids []int64) {
	n, err := a.st.AddToCollection(coll, ids)
	if err != nil {
		a.setStatus(err.Error())
	} else {
		a.setStatus(trf("已将 %d 个条目添加到“%s”", n, a.collName(coll)))
	}
	a.refreshLibrary(a.selID)
}

func (a *App) itemMenu(m *ui.Menu, id int64) {
	ids := a.targetIDs(id)
	if isNote, _ := a.isNoteMenuTarget(ids); isNote {
		a.noteRowMenu(m, id)
		return
	}
	top := a.topIDs(ids)
	p := &itemMenuPlan{}
	if a.inTrash() {
		p.item("还原到文库中", func(it *ui.MenuItem) {
			if it.Chosen() {
				a.afterBuild(func() { a.restore(ids) })
			}
		})
		p.item("永久删除…", func(it *ui.MenuItem) {
			it.Shortcut(0, ui.KeyBackspace).Danger()
			if it.Chosen() {
				a.afterBuild(func() { a.ask("erase", ids, 0) })
			}
		})
		p.flush(a, m, a.menuCfg())
		return
	}
	single := len(ids) == 1
	k, isKid := a.kid[id]
	file := a.best[id] != "" || isKid && !k.Note
	regular := single && !isKid && a.isRegular(id)
	p.blockIf(func() bool { return single && len(a.viewableAttachments(id)) > 0 }, "查看附件", func(b *itemMenuBuild) {
		a.viewAttachmentMenu(b, id, single)
	})
	if single && !a.inMyLibrary() {
		p.item("在文库中显示", func(it *ui.MenuItem) {
			if it.Chosen() {
				a.afterBuild(func() { a.showInLibraryResolved(id) })
			}
		})
	}
	p.item(revealKey(), func(it *ui.MenuItem) {
		it.Disabled(!single || !file)
		if it.Chosen() {
			a.afterBuild(func() { a.revealFile(id) })
		}
	})
	p.item("在线查看", func(it *ui.MenuItem) {
		it.Disabled(!single || a.onlineURLFor(id) == "")
		if it.Chosen() {
			a.afterBuild(func() { a.openOnline(id) })
		}
	})
	if single && !isKid && a.isRegular(id) {
		p.item("查看关系图谱", func(it *ui.MenuItem) {
			if it.Chosen() {
				a.afterBuild(func() { a.openGraph(id) })
			}
		})
	}
	p.sep()
	if single && !isKid && a.isRegular(id) {
		p.item("添加笔记", func(it *ui.MenuItem) {
			if it.Chosen() {
				a.afterBuild(func() { a.addChildNoteTo(id) })
			}
		})
	}
	if single && a.hasAnnotations(id) {
		p.item("从批注添加笔记", func(it *ui.MenuItem) {
			if it.Chosen() {
				a.afterBuild(func() { a.addNoteFromAnnotations(id) })
			}
		})
	}
	p.sub("添加附件", func(m *ui.Menu) {
		a.attachMenuItems(m, id, regular)
	})
	p.sep()
	if !isKid {
		p.sub("添加到分类", func(m *ui.Menu) {
			a.addToCollMenu(m, top)
		})
	}
	if a.cur.kind == "coll" && !isKid {
		label := "从分类中移除条目…"
		if len(top) > 1 {
			label = "从分类中移除多个条目…"
		}
		p.item(label, func(it *ui.MenuItem) {
			it.Shortcut(0, ui.KeyBackspace).Disabled(len(top) == 0)
			if it.Chosen() {
				coll := a.cur.id
				a.afterBuild(func() { a.ask("remove", top, coll) })
			}
		})
	}
	p.blockIf(func() bool { return len(top) > 0 }, "状态与评级", func(b *itemMenuBuild) { a.essMenuItems(b, top) })
	p.container("阅读进度", "阅读进度", func(sub *itemMenuPlan) {
		sub.block("阅读进度", func(b *itemMenuBuild) { a.progressMenuItems(b, ids) })
		sub.blockIf(func() bool { return len(ids) > 0 }, "清除阅读时长", func(b *itemMenuBuild) { a.heatMenuItems(b, ids) })
	})
	if a.canChangeParent(ids) {
		p.item("改变上级条目…", func(it *ui.MenuItem) {
			if it.Chosen() {
				a.afterBuild(func() { a.openChangeParent(ids) })
			}
		})
	}
	if single && !isKid && a.isRegular(id) {
		switch a.typeOf(id) {
		case "book":
			p.item("创建图书章节", func(it *ui.MenuItem) {
				if it.Chosen() {
					a.afterBuild(func() { a.duplicateAndConvert(id) })
				}
			})
		case "bookSection":
			p.item("从章节创建图书", func(it *ui.MenuItem) {
				if it.Chosen() {
					a.afterBuild(func() { a.duplicateAndConvert(id) })
				}
			})
		}
		p.item("创建条目副本", func(it *ui.MenuItem) {
			if it.Chosen() {
				a.afterBuild(func() { a.duplicateItem(id) })
			}
		})
	}
	if len(a.regularIDs(top)) > 1 {
		if !a.isDuplicates() {
			p.item("合并条目…", func(it *ui.MenuItem) {
				if it.Chosen() {
					a.afterBuild(func() { a.mergeItems(top) })
				}
			})
		}
		p.item("关联条目", func(it *ui.MenuItem) {
			if it.Chosen() {
				a.afterBuild(func() { a.relateItems(top) })
			}
		})
	}
	p.sep()
	copyable := len(a.regularIDs(top)) > 0
	p.item("复制引文", func(it *ui.MenuItem) {
		it.Disabled(!copyable)
		if it.Chosen() {
			a.afterBuild(func() { a.copyCitation(false) })
		}
	})
	p.item("复制参考文献", func(it *ui.MenuItem) {
		it.Disabled(!copyable)
		if it.Chosen() {
			a.afterBuild(func() { a.copyCitation(true) })
		}
	})
	p.block("复制引用键", func(b *itemMenuBuild) { a.citekeyMenuItem(b, top) })
	p.container("导出", "导出条目…", func(sub *itemMenuPlan) {
		if label, show, ok := a.exportMenuItem(top); show {
			sub.item(label, func(it *ui.MenuItem) {
				it.Disabled(!ok)
				if it.Chosen() {
					a.afterBuild(func() { a.exportIDs(top, "导出的条目") })
				}
			})
		}
		if a.exportMDVisible(ids) {
			sub.item("导出批注为 Markdown…", func(it *ui.MenuItem) {
				if it.Chosen() {
					a.afterBuild(func() { a.exportMDAnnotations(ids) })
				}
			})
		}
		createBib := len(a.regularIDs(top)) > 0
		sub.item("用所选条目创建参考文献表…", func(it *ui.MenuItem) {
			it.Disabled(!createBib)
			if it.Chosen() {
				a.afterBuild(func() { a.openCreateBib(top) })
			}
		})
		sub.item("生成条目报告…", func(it *ui.MenuItem) {
			it.Disabled(!createBib)
			if it.Chosen() {
				a.afterBuild(func() { a.generateItemReport(top) })
			}
		})
		if a.matrixOn() && len(a.regularIDs(top)) > 1 {
			sub.item("文献矩阵…", func(it *ui.MenuItem) {
				if it.Chosen() {
					ids := top
					a.afterBuild(func() { a.openMatrix(ids) })
				}
			})
		}
	})
	p.sep()
	p.container("更新数据", "更新期刊分区", func(sub *itemMenuPlan) {
		sub.blockIf(func() bool { return a.jrank != nil && a.jrankOn() }, "更新期刊分区", func(b *itemMenuBuild) {
			a.jrankItemMenu(b, ids, top)
		})
		sub.blockIf(func() bool { return a.cited != nil && a.citedOn() && !a.inTrash() }, "更新被引次数", func(b *itemMenuBuild) {
			a.citedItemMenu(b, ids)
		})
		if single && !isKid && a.standaloneRecognizable(id) {
			sub.item("检索元数据", func(it *ui.MenuItem) {
				if it.Chosen() {
					a.afterBuild(func() { a.recognizeID(id) })
				}
			})
		}
		if a.showFindPDF(ids) {
			sub.item("查找全文", func(it *ui.MenuItem) {
				if it.Chosen() {
					a.afterBuild(func() { a.findAvailableFiles(ids) })
				}
			})
		}
	})
	p.container("文字与翻译", "识别文字（OCR）…", func(sub *itemMenuPlan) {
		if a.canOCR(ids) {
			sub.item("识别文字（OCR）…", func(it *ui.MenuItem) {
				if it.Chosen() {
					a.afterBuild(func() { a.openOCRDialog(ids) })
				}
			})
		}
		if a.canPDF2ZH(ids) {
			sub.item("PDF 全文翻译…", func(it *ui.MenuItem) {
				if it.Chosen() {
					a.afterBuild(func() { a.openPDF2ZHDialog(ids) })
				}
			})
		}
		if a.trMenuVisible(ids) {
			sub.item(a.trMenuLabel(ids, false), func(it *ui.MenuItem) {
				if it.Chosen() {
					a.afterBuild(func() { a.trTranslateItems(ids, false) })
				}
			})
			sub.item(a.trMenuLabel(ids, true), func(it *ui.MenuItem) {
				if it.Chosen() {
					a.afterBuild(func() { a.trTranslateItems(ids, true) })
				}
			})
		}
	})
	if a.canCreateParent(ids) {
		label := "创建上级条目"
		if single {
			label = "创建上级条目…"
		}
		p.item(label, func(it *ui.MenuItem) {
			if it.Chosen() {
				a.afterBuild(func() { a.createParentItems(ids) })
			}
		})
	}
	if a.showConvertCAJ(ids) {
		p.item("转换为 PDF", func(it *ui.MenuItem) {
			if it.Chosen() {
				a.afterBuild(func() { a.convertCAJToPDF(ids) })
			}
		})
	}
	if single && isKid && !k.Note {
		p.item("按上级元数据重命名文件", func(it *ui.MenuItem) {
			if it.Chosen() {
				a.afterBuild(func() { a.renameID(id) })
			}
		})
	}
	if a.attachmentsIndexable(ids) {
		p.item("重建条目索引", func(it *ui.MenuItem) {
			if it.Chosen() {
				a.afterBuild(func() { a.reindexAttachments(ids) })
			}
		})
	}
	p.sep()
	p.item("移到回收站…", func(it *ui.MenuItem) {
		if a.cur.kind == "coll" {
			it.Shortcut(ui.Cmd, ui.KeyBackspace)
		} else {
			it.Shortcut(0, ui.KeyBackspace)
		}
		it.Danger()
		if it.Chosen() {
			a.afterBuild(func() { a.ask("trash", ids, 0) })
		}
	})
	p.flush(a, m, a.menuCfg())
}

func (a *App) isRegular(id int64) bool {
	i, ok := a.index[id]
	if !ok {
		return a.regularStored(id)
	}
	switch a.items[i].Type {
	case "attachment", "note", "annotation":
		return false
	}
	return true
}

func (a *App) collMenu(m *ui.Menu, parent int64, disabled func(int64) bool, pick func(int64)) {
	for _, c := range a.childColls(parent) {
		id := c.ID
		if len(a.childColls(id)) == 0 {
			if m.Item(c.Name).Disabled(disabled(id)).Chosen() {
				pick(id)
			}
			continue
		}
		m.Submenu(c.Name, func(m *ui.Menu) {
			if m.Item(c.Name).Disabled(disabled(id)).Chosen() {
				pick(id)
			}
			m.Separator()
			a.collMenu(m, id, disabled, pick)
		})
	}
}

func (a *App) duplicateCollection(id int64) int64 {
	if a.cur.kind == "coll" {
		if in, err := a.st.ItemCollections(id); err == nil && slices.Contains(in, a.cur.id) {
			return a.cur.id
		}
	}
	return 0
}

func (a *App) duplicateItem(id int64) {
	newID, err := a.st.DuplicateItem(id, a.duplicateCollection(id))
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.setStatus(tr("已创建条目副本"))
	a.refreshLibrary(newID)
}

func (a *App) duplicateAndConvert(id int64) {
	newID, err := a.st.DuplicateAndConvert(id, a.duplicateCollection(id))
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.refreshLibrary(newID)
}

func (a *App) collsWithAll(ids []int64) map[int64]bool {
	out := map[int64]bool{}
	if len(ids) == 0 {
		return out
	}
	colls, err := a.st.CollectionsWithAll(ids)
	if err != nil {
		return out
	}
	for _, id := range colls {
		out[id] = true
	}
	return out
}

func (a *App) childColls(parent int64) []store.Collection {
	var out []store.Collection
	for _, c := range a.colls {
		if c.Parent == parent {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) newCollection(parent int64, add []int64) {
	a.lib.editRename, a.lib.editParent, a.lib.editColl = false, parent, 0
	a.lib.editName = a.untitledName()
	a.lib.editAdd = add
	a.lib.editing = true
}

func (a *App) renameCollection(id int64) {
	a.lib.editRename, a.lib.editColl = true, id
	a.lib.editName = a.collName(id)
	a.lib.editing = true
}

func (a *App) untitledName() string {
	names := map[string]bool{}
	for _, c := range a.colls {
		names[c.Name] = true
	}
	name := tr("未命名")
	for i := 2; names[name]; i++ {
		name = trf("未命名 %d", i)
	}
	return name
}

func (a *App) commitCollectionEdit() {
	name := strings.TrimSpace(a.lib.editName)
	if name == "" {
		return
	}
	a.lib.editing = false
	if a.lib.editRename {
		if err := a.st.RenameCollection(a.lib.editColl, name); err != nil {
			a.setStatus(err.Error())
		}
		a.refreshLibrary(a.selID)
		return
	}
	id, err := a.st.CreateCollection(name, a.lib.editParent)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if ids := a.lib.editAdd; len(ids) > 0 {
		a.lib.editAdd = nil
		if _, err := a.st.AddToCollection(id, ids); err != nil {
			a.setStatus(err.Error())
		}
	}
	if a.lib.editParent != 0 {
		a.navTree.Open.Add(fmt.Sprintf("coll:%d", a.lib.editParent))
	}
	a.refreshLibrary(a.selID)
}

func (a *App) moveCollection(id, parent int64) {
	if err := a.st.MoveCollection(id, parent); err != nil {
		a.setStatus(err.Error())
		return
	}
	if parent != 0 {
		a.navTree.Open.Add(fmt.Sprintf("coll:%d", parent))
	}
	a.refreshLibrary(a.selID)
}

func (a *App) navLabel(c *ui.Context, k, name string, count int, muted ui.Color) {
	a.navLabelStyled(c, k, name, count, c.Theme().Text, muted, false)
}

func (a *App) navLabelStyled(c *ui.Context, k, name string, count int, textColor, countColor ui.Color, selected bool) {
	t := c.Theme()
	weight := 400
	if selected {
		weight = 600
	}
	box := ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, name).FontSize(13).FontWeight(weight).TextColor(textColor).SingleLine().Grow(1).Shrink(1)
		if count > 0 {
			ui.Text(c, fmt.Sprint(count)).FontSize(12).TextColor(countColor)
		}
	})
	if v, ok := ui.DragOver[any](box); ok && a.canDrop(k, v) {
		box.Background(t.Accent.Alpha(0.25)).Radius(4)
	}
	if v, ok := ui.Drop[any](box); ok {
		a.afterBuild(func() { a.dropOn(k, v) })
	}
	a.navDrop(c, k, box)
	box.PopoverMenu(func(m *ui.Menu) {
		a.navMenu(m, k)
		a.pluginCollMenu(m, k)
	})
}

func (a *App) navMenu(m *ui.Menu, k string) {
	switch {
	case k == "lib":
		if m.Item(tr("新建分类…")).Chosen() {
			a.afterBuild(func() { a.newCollection(0, nil) })
		}
		if m.Item(tr("新建已保存搜索…")).Chosen() {
			a.newSavedSearch()
		}
		m.Separator()
		if m.Item(tr("导出文库…")).Chosen() {
			a.afterBuild(a.exportLibrary)
		}
	case strings.HasPrefix(k, "search:"):
		a.savedSearchMenu(m, k)
	case k == "trash":
		if m.Item(tr("清空回收站")).Disabled(a.cTrash == 0).Danger().Chosen() {
			a.afterBuild(func() { a.ask("empty", nil, 0) })
		}
	case strings.HasPrefix(k, "coll:"):
		id := navColl(k)
		if m.Item(tr("新建子分类…")).Chosen() {
			a.afterBuild(func() { a.newCollection(id, nil) })
		}
		if m.Item(tr("重命名")).Chosen() {
			a.afterBuild(func() { a.renameCollection(id) })
		}
		m.Submenu(tr("移动到"), func(m *ui.Menu) {
			own := map[int64]bool{}
			if tree, err := a.st.CollectionTree(id); err == nil {
				for _, d := range tree {
					own[d] = true
				}
			}
			cur := a.collParent(id)
			if m.Item(tr(libName)).Disabled(cur == 0).Chosen() {
				a.afterBuild(func() { a.moveCollection(id, 0) })
			}
			if len(a.colls) > 1 {
				m.Separator()
			}
			a.collMenu(m, 0, func(c int64) bool { return own[c] || c == cur }, func(to int64) {
				a.afterBuild(func() { a.moveCollection(id, to) })
			})
		})
		m.Separator()
		if m.Item(tr("导出…")).Chosen() {
			a.afterBuild(func() { a.exportColl(id, a.collName(id)) })
		}
		a.autobibCollMenuItem(m, id)
		top := a.collTopIDs(id)
		if m.Item(tr("创建参考文献表…")).Disabled(len(top) == 0).Chosen() {
			a.afterBuild(func() { a.openCreateBib(top) })
		}
		if m.Item(tr("生成报告…")).Disabled(len(top) == 0).Chosen() {
			a.afterBuild(func() { a.generateItemReport(top) })
		}
		m.Separator()
		if m.Item(tr("删除分类…")).Chosen() {
			a.afterBuild(func() { a.ask("coll", nil, id) })
		}
		m.Separator()
		if m.Item(tr("删除分类和条目…")).Danger().Chosen() {
			a.afterBuild(func() { a.ask("collItems", nil, id) })
		}
	}
}

func (a *App) collParent(id int64) int64 {
	for _, c := range a.colls {
		if c.ID == id {
			return c.Parent
		}
	}
	return 0
}

func navColl(k string) int64 {
	var id int64
	fmt.Sscanf(k, "coll:%d", &id)
	return id
}

func dragRows(v any, list *ui.ListState) ([]int, bool) {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.IsNil() || rv.Elem().Kind() != reflect.Struct {
		return nil, false
	}
	e := rv.Elem()
	if e.Type().Name() != "rowDrag" {
		return nil, false
	}
	s, rows := e.FieldByName("s"), e.FieldByName("rows")
	if !s.IsValid() || !rows.IsValid() || s.Kind() != reflect.Pointer || rows.Kind() != reflect.Slice {
		return nil, false
	}
	if s.Pointer() != uintptr(unsafe.Pointer(list)) {
		return nil, false
	}
	out := make([]int, rows.Len())
	for i := range out {
		out[i] = int(rows.Index(i).Int())
	}
	return out, true
}

func (a *App) draggedItems(v any) ([]int64, bool) {
	rows, ok := dragRows(v, &a.rows.List)
	if !ok {
		return nil, false
	}
	var ids []int64
	for _, r := range rows {
		if r >= 0 && r < a.rows.Rows() {
			ids = append(ids, a.rows.Item(r))
		}
	}
	return ids, true
}

func (a *App) draggedColl(v any) (int64, bool) {
	rows, ok := dragRows(v, &a.navTree.List)
	if !ok || len(rows) != 1 || rows[0] < 0 || rows[0] >= a.navTree.Rows() {
		return 0, false
	}
	k := a.navTree.Item(rows[0])
	if !strings.HasPrefix(k, "coll:") {
		return 0, false
	}
	return navColl(k), true
}

func (a *App) canDrop(k string, v any) bool {
	if ids, ok := a.draggedItems(v); ok {
		switch {
		case k == "trash":
			return !a.inTrash()
		case strings.HasPrefix(k, "coll:"):
			return len(a.topIDs(ids)) > 0 && !(a.cur.kind == "coll" && a.cur.id == navColl(k))
		}
		return false
	}
	if id, ok := a.draggedColl(v); ok {
		switch {
		case k == "lib":
			return a.collParent(id) != 0
		case strings.HasPrefix(k, "coll:"):
			to := navColl(k)
			if to == id || a.collParent(id) == to {
				return false
			}
			tree, _ := a.st.CollectionTree(id)
			return !slices.Contains(tree, to)
		}
	}
	return false
}

func (a *App) dropOn(k string, v any) {
	if !a.canDrop(k, v) {
		return
	}
	if ids, ok := a.draggedItems(v); ok {
		if k == "trash" {
			if err := a.st.TrashItems(ids); err != nil {
				a.setStatus(err.Error())
			}
			a.refreshLibrary(0)
			return
		}
		a.addTo(navColl(k), a.topIDs(ids))
		return
	}
	if id, ok := a.draggedColl(v); ok {
		to := int64(0)
		if k != "lib" {
			to = navColl(k)
		}
		a.moveCollection(id, to)
	}
}

func (a *App) libToolbar(c *ui.Context) {
	t := c.Theme()
	m := margin(t)
	tool := func(icon, label string, _ ui.Color) ui.Element {
		l := tr(label)
		b := ui.ButtonBase(c.Key("lib:"+label)).Size(30, 28).Radius(6).Justify(ui.Center).AlignItems(ui.Center).Label(l).Tooltip(l)
		iconColor := t.TextMuted
		hovered := b.Hovered()
		if hovered {
			b.Background(m.Fill)
			iconColor = t.Text
		}
		hoverFade(b, hovered)
		b.Children(func() {
			ui.Icon(c, icons.Get(icon)).FontSize(16).TextColor(iconColor)
		})
		return b
	}
	splitTool := func(icon, label string) ui.Element {
		l := tr(label)
		b := ui.ButtonBase(c.Key("lib:"+label)).Height(28).Padding(0, 4, 0, 7).Gap(1).Radius(6).AlignItems(ui.Center).Label(l).Tooltip(l)
		iconColor := t.TextMuted
		hovered := b.Hovered()
		if hovered {
			b.Background(m.Fill)
			iconColor = t.Text
		}
		hoverFade(b, hovered)
		b.Children(func() {
			ui.Icon(c, icons.Get(icon)).FontSize(16).TextColor(iconColor)
			ui.Icon(c, icons.Get("chevron-down")).FontSize(11).TextColor(iconColor)
		})
		return b
	}
	sep := func() {
		ui.Box(c).Size(1, 16).Margin(0, 6).Background(m.Separator)
	}
	if tool("folder-plus", "新建分类…", t.TextMuted).Clicked() {
		parent := int64(0)
		if a.cur.kind == "coll" {
			parent = a.cur.id
		}
		a.newCollection(parent, nil)
	}
	splitTool("circle-plus", "新建条目").PopoverMenuButton(func(menu *ui.Menu) {
		for _, typ := range commonTypes {
			if menu.Item(typeName(typ)).Chosen() {
				a.afterBuild(func() { a.newItem(typ) })
			}
		}
		menu.Separator()
		menu.Submenu(tr("更多"), func(menu *ui.Menu) {
			for _, typ := range moreTypes() {
				if menu.Item(typeName(typ)).Chosen() {
					a.afterBuild(func() { a.newItem(typ) })
				}
			}
		})
	})
	a.lookupButton(c, tool)
	splitTool("paperclip", "添加附件").PopoverMenuButton(a.attachMenu)
	sep()
	splitTool("map", "定位").PopoverMenuButton(a.locateMenu)
	a.viewGroupButton(c, t)
	if tool("tag", "给选中的条目打标签", t.TextMuted).Clicked() {
		a.quickTagOpen()
	}
	a.vocabToolbarButton(c, t)
	sep()
	if a.inTrash() {
		ids := a.chosenIDs()
		if ui.Button(c.Key("lib:restore"), tr("还原到文库中")).Disabled(len(ids) == 0).Clicked() {
			a.restore(ids)
		}
		if ui.Button(c.Key("lib:empty-trash"), tr("清空回收站")).Disabled(a.cTrash == 0).Clicked() {
			a.ask("empty", nil, 0)
		}
	}
}

func moreTypes() []string {
	sc, err := zschema.Load()
	if err != nil {
		return nil
	}
	var out []string
	for _, typ := range sc.TypeNames() {
		switch typ {
		case "attachment", "note", "annotation":
			continue
		}
		if !slices.Contains(commonTypes, typ) {
			out = append(out, typ)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return typeName(out[i]) < typeName(out[j]) })
	return out
}

func (a *App) newItem(typ string) {
	coll := int64(0)
	switch {
	case a.cur.kind == "coll":
		coll = a.cur.id
	case a.cur.kind == "tag" || a.inTrash():
		a.nav, a.navRow = "lib", 0
		a.cur = scope{kind: "lib", id: store.CollAll, name: tr(libName)}
	}
	id, err := a.st.CreateItem(typ, coll)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.refreshLibrary(id)
}

func (a *App) libDialogs(c *ui.Context) {
	a.exportMDToast(c)
	marginModal(c, &a.lib.editing, func() {
		title, button := tr("新建分类"), tr("创建分类")
		if a.lib.editRename {
			title, button = tr("重命名分类"), tr("重命名")
		}
		ui.Column(c).Width(320).Gap(10).Children(func() {
			ui.Text(c, title).Bold()
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("名称："))
				if ui.TextInput(c, &a.lib.editName).Grow(1).AutoFocus().Label(tr("名称")).Submitted() {
					a.commitCollectionEdit()
				}
			})
			if !a.lib.editRename {
				where := tr(libName)
				if a.lib.editParent != 0 {
					where = a.collName(a.lib.editParent)
				}
				ui.Text(c, tr("创建到：")+where).TextColor(c.Theme().TextMuted)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, tr("取消")).Clicked() {
					a.lib.editing = false
					a.lib.editAdd = nil
				}
				if ui.PrimaryButton(c, button).Disabled(strings.TrimSpace(a.lib.editName) == "").Clicked() {
					a.commitCollectionEdit()
				}
			})
		})
	})
	title, msg, button := a.askText()
	if marginAlert(c, &a.lib.asking, title, msg, tr("取消"), button) == 1 {
		a.doAsk()
	}
	a.createParentDialog(c)
	a.changeParentDialog(c)
	a.ocrDialog(c)
	a.pdf2zhDialog(c)
	a.createBibDialog(c)
	a.viewGroupDialog(c)
	a.rtfScanDialog(c)
	a.runLater(c)
}

func (a *App) libMulti(c *ui.Context) bool {
	n := a.lib.chosen.Len()
	if n < 2 {
		return false
	}
	ui.Column(c).Fill().Center().Children(func() {
		ui.Text(c, trf("已选择 %d 个条目", n)).FontSize(15).TextColor(c.Theme().TextMuted)
	})
	return true
}
