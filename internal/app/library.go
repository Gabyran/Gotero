package app

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/zschema"
)

type libState struct {
	once   sync.Once
	v      *libView
	chosen *ui.Set[int64]

	seen     int64
	dupN     int
	choosing bool
	later    []func()

	editRename bool
	editParent int64
	editColl   int64
	editAdd    []int64

	askIDs  []int64
	askColl int64

	homes  map[int64]int64
	rows   []libRow
	tapped rowTap

	menuCopy int64
}

type rowTap struct {
	id, home int64
	at       time.Time
}

type libView struct {
	chosen *ui.Set[int64]
	open   *ui.Set[int64]

	foldersOpen *ui.Set[int64]
	foldersShut *ui.Set[int64]
	folderOver  *ui.Signal[int64]
	folderHover *ui.Signal[int64]

	cells   *ui.Signal[int]
	cols    *ui.Signal[int]
	main    *ui.Signal[int]
	reveal  *ui.Signal[int]
	columns *ui.Signal[ui.TableLayout]
	order   *ui.Signal[ui.SortOrder]

	navOpen *ui.Set[string]
	navSel  *ui.Signal[string]
	navRev  *ui.Signal[int]
	status  *ui.Signal[int]

	remDraft *ui.Signal[string]
	vgEdit   *ui.Signal[bool]
	vgName   *ui.Signal[string]
	vgRev    *ui.Signal[int]
	editing  *ui.Signal[bool]
	editName *ui.Signal[string]
	asking   *ui.Signal[bool]
	askKind  *ui.Signal[string]

	split        *ui.Signal[float32]
	splitStacked *ui.Signal[float32]

	table *ui.TableElement[libRow, int64]
	nav   ui.Element
}

func (a *App) lv() *libView {
	a.lib.once.Do(func() {
		a.lib.v = &libView{
			chosen:       ui.NewSet[int64](),
			open:         ui.NewSet[int64](),
			foldersOpen:  ui.NewSet[int64](),
			foldersShut:  ui.NewSet[int64](),
			folderOver:   ui.NewSignal(int64(0)),
			folderHover:  ui.NewSignal(int64(0)),
			cells:        ui.NewSignal(0),
			cols:         ui.NewSignal(0),
			main:         ui.NewSignal(0),
			reveal:       ui.NewSignal(0),
			columns:      ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal),
			order:        ui.NewSignal(ui.SortOrder{}),
			navOpen:      ui.NewSet("lib"),
			navSel:       ui.NewSignal("lib"),
			navRev:       ui.NewSignal(0),
			status:       ui.NewSignal(0),
			remDraft:     ui.NewSignal(""),
			vgEdit:       ui.NewSignal(false),
			vgName:       ui.NewSignal(""),
			vgRev:        ui.NewSignal(0),
			editing:      ui.NewSignal(false),
			editName:     ui.NewSignal(""),
			asking:       ui.NewSignal(false),
			askKind:      ui.NewSignal(""),
			split:        ui.NewSignal(splitPct),
			splitStacked: ui.NewSignal(splitStackedPct),
		}
		a.lib.chosen = a.lib.v.chosen
	})
	return a.lib.v
}

var commonTypes = []string{"book", "bookSection", "journalArticle", "newspaperArticle", "document"}

func (a *App) refreshRows() { bumpRev(a.lv().cells) }

func (a *App) refreshMain() { bumpRev(a.lv().main) }

func (a *App) revealRow() {
	a.selDirty = true
	bumpRev(a.lv().reveal)
}

func (a *App) expandItem(id int64) { a.lv().open.Add(id) }

func (a *App) focusNav() {
	if nav := a.lv().nav; nav.Valid() {
		nav.Focus()
	}
}

func (a *App) setSelection(id int64) {
	a.lib.seen = id
	a.sig().selID.Set(id)
	a.syncChosen(id)
}

func (a *App) syncChosen(id int64) {
	chosen := a.lv().chosen
	switch {
	case id == 0:
		if chosen.PeekLen() > 0 {
			chosen.Clear()
		}
	case !chosen.PeekHas(id):
		chosen.Replace(id)
	}
}

func (a *App) loadTrashKids() {
	cur := a.sig().cur.Peek()
	if cur.kind != "lib" || cur.id != store.CollTrash {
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

func (a *App) afterBuild(fn func()) {
	a.lib.later = append(a.lib.later, fn)
	a.onUI(a.runLater)
}

func (a *App) runLater() {
	for len(a.lib.later) > 0 {
		later := a.lib.later
		a.lib.later = nil
		for _, fn := range later {
			fn()
		}
	}
}

func (a *App) inTrash() bool {
	cur := a.sig().cur.Peek()
	return cur.kind == "lib" && cur.id == store.CollTrash
}

func (a *App) chosenIDs() []int64 {
	chosen := a.lv().chosen
	var out []int64
	if chosen.PeekLen() > 0 {
		for _, r := range a.sig().items.Peek() {
			if chosen.PeekHas(r.ID) {
				out = append(out, r.ID)
			}
			for _, k := range a.kids[r.ID] {
				if chosen.PeekHas(k) {
					out = append(out, k)
				}
			}
		}
	}
	if id := a.sig().selID.Peek(); len(out) == 0 && id != 0 {
		out = []int64{id}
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
	a.refreshLibraryLocal(keep)
	a.eachWindow(func(other *App) {
		if other == a {
			return
		}
		notify := func() {
			if other.libraryViewActive() {
				other.refreshLibraryLocal(other.sig().selID.Peek())
			} else {
				other.libDirty = true
			}
		}
		if other.win != nil && other.win != a.win {
			other.win.Update(notify)
		} else {
			notify()
		}
	})
}

func (a *App) refreshLibraryCollectionsAndCounts() {
	sg, lv := a.sig(), a.lv()
	if colls, err := a.st.ListCollections(); err == nil {
		sg.colls.Set(colls)
	}
	tags, _ := a.st.ListTags()
	sg.tags.Set(tags)
	a.tagsSorted = nil
	counts := sg.counts.Peek()
	counts.all, counts.trash, counts.unfiled, _ = a.st.Counts()
	sg.counts.Set(counts)
	a.refreshDupCount()
	a.stats = ""
	a.navLib, a.navSubs = nil, nil
	bumpRev(lv.navRev)
	a.loadChildren()
}

func (a *App) refreshLibraryLocal(keep int64) {
	a.libDirty = false
	sg, lv := a.sig(), a.lv()
	a.refreshLibraryCollectionsAndCounts()
	cur := sg.cur.Peek()
	if cur.kind == "coll" && !a.hasColl(cur.id) {
		sg.nav.Set("lib")
		a.navRow = 0
		cur = scope{kind: "lib", id: store.CollAll, name: tr(libName)}
	}
	if cur.kind == "coll" {
		cur.name = a.collName(cur.id)
	}
	a.setCurScope(cur)
	a.reload()
	sg.detail.Set(nil)
	if i, ok := a.index[keep]; ok {
		a.selectItem(i)
	} else if k, ok := a.kid[keep]; ok {
		if i, ok := a.index[k.Parent]; ok {
			lv.open.Add(k.Parent)
			a.selectItem(i)
			sg.selID.Set(keep)
			a.focusKid = keep
			if !k.Note {
				a.selectAttachment(keep)
			}
		}
	}
	id := sg.selID.Peek()
	a.lib.seen = id
	if id != 0 {
		lv.chosen.Replace(id)
	} else if lv.chosen.PeekLen() > 0 {
		lv.chosen.Clear()
	}
	a.syncActiveLibraryTabMeta()
	bumpRev(lv.reveal)
}

func (a *App) hasColl(id int64) bool {
	for _, c := range a.sig().colls.Peek() {
		if c.ID == id {
			return true
		}
	}
	return false
}

const mygoTableCellPadX = 10

func (a *App) libCell(r libRow, col int, fill func()) {
	id := r.id
	is := a.imp.sig(a)
	forceKey := a.dragKey("row", id)
	box := ui.Row().Style(
		style.Grow(1), style.Shrink(1), style.MinWidth(0),
		style.Height(style.Fill), style.Margin(0, -mygoTableCellPadX), style.Padding(0, mygoTableCellPadX),
		style.Align(style.Center),
		style.Background(func() style.Color {
			if is.rowOver.Get() == id || is.force.Get() == forceKey {
				return style.Palette.Accent.Alpha(0.18)
			}
			return style.Transparent
		}),
	).Children(fill)
	if col >= 0 && col < len(a.tblCols) {
		if a.tblCols[col].Kind == "att" {
			box.Style(style.Justify(style.Center))
		}
	}
	a.cellDrop(box, id)
	box.OnMenuPress(func(ui.Point) { a.chooseForMenu(r) })
	if r.key == r.id {
		box.PopoverMenu(func(m *ui.Menu) { a.rowMenu(m, id) })
	}
}

func (a *App) rowMenu(m *ui.Menu, id int64) {
	a.itemMenu(m, id)
	a.pluginItemMenu(m, id)
}

func (a *App) copyMenu(rows ui.Element) {
	rows.PopoverMenu(func(m *ui.Menu) {
		if id := a.lib.menuCopy; id != 0 {
			a.rowMenu(m, id)
		}
	})
	ui.Watch(ui.Current().PopoverMenuOpen, func(open, _ bool) {
		if !open {
			a.lib.menuCopy = 0
		}
	})
}

func (a *App) chooseForMenu(r libRow) {
	if r.key != r.id {
		a.lib.menuCopy = r.id
	}
	chosen := a.lv().chosen
	if r.key == r.id && chosen.PeekHas(r.id) {
		return
	}
	a.settleHome(r)
	a.choose(r.id)
	if len(a.dupGroupOf(r.id)) == 0 {
		chosen.Replace(r.id)
	}
}

func (a *App) libTable(tbl ui.Element) {
	tbl.OnShortcut(0, ui.KeyBackspace, func() { a.deleteKey(false) })
	tbl.OnShortcut(0, ui.KeyDelete, func() { a.deleteKey(false) })
	tbl.OnShortcut(ui.Cmd, ui.KeyBackspace, func() { a.deleteKey(true) })
	tbl.OnShortcut(ui.Cmd, ui.KeyDelete, func() { a.deleteKey(true) })
	tbl.OnShortcut(0, ui.KeyEqual, a.expandAll)
	tbl.OnShortcut(ui.Shift, ui.KeyEqual, a.expandAll)
	tbl.OnShortcut(0, ui.KeyMinus, a.collapseAll)
	tbl.OnShortcut(0, ui.KeyRight, func() { a.expandKey(true) })
	tbl.OnShortcut(0, ui.KeyLeft, func() { a.expandKey(false) })
}

func (a *App) expandKey(open bool) {
	id := a.sig().selID.Peek()
	lv := a.lv()
	if k, ok := a.kid[id]; ok {
		if !open {
			a.choose(k.Parent)
			a.revealRow()
		}
		return
	}
	if len(a.kids[id]) == 0 {
		return
	}
	switch {
	case open && !lv.open.PeekHas(id):
		lv.open.Add(id)
	case open:
		a.choose(a.kids[id][0])
		a.revealRow()
	case lv.open.PeekHas(id):
		lv.open.Delete(id)
	}
}

func (a *App) toggleItem(id int64) {
	lv := a.lv()
	if !lv.open.PeekHas(id) {
		lv.open.Add(id)
		return
	}
	lv.open.Delete(id)
	if k, ok := a.kid[a.sig().selID.Peek()]; ok && k.Parent == id {
		a.choose(id)
	}
}

func (a *App) expandAll() {
	var ids []int64
	for _, r := range a.sig().items.Peek() {
		if len(a.kids[r.ID]) > 0 {
			ids = append(ids, r.ID)
		}
	}
	a.lv().open.Replace(ids...)
	a.openEveryFolder()
	if a.sig().selID.Peek() != 0 {
		a.revealRow()
	}
}

func (a *App) collapseAll() {
	sg := a.sig()
	a.pinChoice()
	a.lv().open.Clear()
	a.closeEveryFolder()
	if _, ok := a.kid[sg.selID.Peek()]; ok {
		a.focusKid = 0
		if items := sg.items.Peek(); a.sel >= 0 && a.sel < len(items) {
			a.setSelection(items[a.sel].ID)
		}
	}
	a.forgetHiddenChoice()
	if sg.selID.Peek() != 0 {
		a.revealRow()
	}
}

func (a *App) deleteKey(force bool) {
	ids := a.chosenIDs()
	if len(ids) == 0 {
		return
	}
	cur := a.sig().cur.Peek()
	switch {
	case a.inTrash():
		a.ask("erase", ids, 0)
	case cur.kind == "coll" && !force:
		if top := a.topIDs(ids); len(top) > 0 {
			a.ask("remove", top, cur.id)
		}
	default:
		a.ask("trash", ids, 0)
	}
}

func (a *App) ask(kind string, ids []int64, coll int64) {
	lv := a.lv()
	a.lib.askIDs, a.lib.askColl = ids, coll
	lv.askKind.Set(kind)
	lv.asking.Set(true)
}

func (a *App) askText() (title, msg, button string) {
	n := len(a.lib.askIDs)
	switch a.lv().askKind.Peek() {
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
	items := a.shownItems()
	if len(ids) == 0 || len(items) == 0 {
		return 0
	}
	removed := make(map[int64]bool, len(ids))
	for _, id := range ids {
		removed[id] = true
	}
	first, last := -1, -1
	for i, r := range items {
		if removed[r] {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if last < 0 {
		return 0
	}
	for i := last + 1; i < len(items); i++ {
		if !removed[items[i]] {
			return items[i]
		}
	}
	for i := first - 1; i >= 0; i-- {
		if !removed[items[i]] {
			return items[i]
		}
	}
	return 0
}

func (a *App) doAsk() {
	ids, coll := a.lib.askIDs, a.lib.askColl
	var err error
	keep := int64(0)
	kind := a.lv().askKind.Peek()
	switch kind {
	case "trash":
		keep = a.neighborAfter(ids)
		err = a.st.TrashItems(ids)
		if err == nil {
			a.setStatus(trf("已将 %d 个条目移到回收站", len(ids)))
		}
	case "remove":
		err = a.removeFromHomes(ids, coll, 0)
	case "erase":
		keep = a.neighborAfter(ids)
		err = a.st.EraseItems(ids)
	case "empty":
		err = a.st.EmptyTrash()
	case "coll", "collItems":
		err = a.st.DeleteCollection(coll, kind == "collItems")
		keep = a.sig().selID.Peek()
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
	a.refreshLibrary(a.sig().selID.Peek())
}

func (a *App) itemMenu(m *ui.Menu, id int64) {
	ids := a.targetIDs(id)
	if isNote, _ := a.isNoteMenuTarget(ids); isNote {
		a.noteRowMenu(m, id)
		return
	}
	top := a.topIDs(ids)
	cur := a.sig().cur.Peek()
	p := &itemMenuPlan{}
	if a.inTrash() {
		p.item("还原到文库中", func(it *ui.MenuItem) {
			it.OnClick(func() { a.restore(ids) })
		})
		p.item("永久删除…", func(it *ui.MenuItem) {
			it.Shortcut(0, ui.KeyBackspace).Danger()
			it.OnClick(func() { a.ask("erase", ids, 0) })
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
			it.OnClick(func() { a.showInLibraryResolved(id) })
		})
	}
	p.item(revealKey(), func(it *ui.MenuItem) {
		it.Disabled(!single || !file)
		it.OnClick(func() { a.revealFile(id) })
	})
	p.item("在线查看", func(it *ui.MenuItem) {
		it.Disabled(!single || a.onlineURLFor(id) == "")
		it.OnClick(func() { a.openOnline(id) })
	})
	if graphed := a.regularIDs(top); len(graphed) > 0 {
		p.item("查看关系图谱", func(it *ui.MenuItem) {
			it.OnClick(func() { a.openGraph(graphed...) })
		})
	}
	p.sep()
	if single && !isKid && a.isRegular(id) {
		p.item("添加笔记", func(it *ui.MenuItem) {
			it.OnClick(func() { a.addChildNoteTo(id) })
		})
	}
	if single && a.hasAnnotations(id) {
		p.item("从批注添加笔记", func(it *ui.MenuItem) {
			it.OnClick(func() { a.addNoteFromAnnotations(id) })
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
	if cur.kind == "coll" && !isKid {
		label := "从分类中移除条目…"
		if len(top) > 1 {
			label = "从分类中移除多个条目…"
		}
		p.item(label, func(it *ui.MenuItem) {
			coll := cur.id
			it.Shortcut(0, ui.KeyBackspace).Disabled(len(top) == 0)
			it.OnClick(func() { a.ask("remove", top, coll) })
		})
	}
	p.blockIf(func() bool { return len(top) > 0 }, "状态与评级", func(b *itemMenuBuild) { a.essMenuItems(b, top) })
	p.container("阅读进度", "阅读进度", func(sub *itemMenuPlan) {
		sub.block("阅读进度", func(b *itemMenuBuild) { a.progressMenuItems(b, ids) })
		sub.blockIf(func() bool { return len(ids) > 0 }, "清除阅读时长", func(b *itemMenuBuild) { a.heatMenuItems(b, ids) })
	})
	if a.canChangeParent(ids) {
		p.item("改变上级条目…", func(it *ui.MenuItem) {
			it.OnClick(func() { a.openChangeParent(ids) })
		})
	}
	if single && !isKid && a.isRegular(id) {
		switch a.typeOf(id) {
		case "book":
			p.item("创建图书章节", func(it *ui.MenuItem) {
				it.OnClick(func() { a.duplicateAndConvert(id) })
			})
		case "bookSection":
			p.item("从章节创建图书", func(it *ui.MenuItem) {
				it.OnClick(func() { a.duplicateAndConvert(id) })
			})
		}
		p.item("创建条目副本", func(it *ui.MenuItem) {
			it.OnClick(func() { a.duplicateItem(id) })
		})
	}
	if len(a.regularIDs(top)) > 1 {
		if !a.isDuplicates() {
			p.item("合并条目…", func(it *ui.MenuItem) {
				it.OnClick(func() { a.mergeItems(top) })
			})
		}
		p.item("关联条目", func(it *ui.MenuItem) {
			it.OnClick(func() { a.relateItems(top) })
		})
	}
	p.sep()
	copyable := len(a.regularIDs(top)) > 0
	p.item("复制引文", func(it *ui.MenuItem) {
		it.Disabled(!copyable)
		it.OnClick(func() { a.copyCitation(false) })
	})
	p.item("复制参考文献", func(it *ui.MenuItem) {
		it.Disabled(!copyable)
		it.OnClick(func() { a.copyCitation(true) })
	})
	p.block("复制引用键", func(b *itemMenuBuild) { a.citekeyMenuItem(b, top) })
	p.container("导出", "导出条目…", func(sub *itemMenuPlan) {
		if label, show, ok := a.exportMenuItem(top); show {
			sub.item(label, func(it *ui.MenuItem) {
				it.Disabled(!ok)
				it.OnClick(func() { a.exportIDs(top, "导出的条目") })
			})
		}
		if a.exportMDVisible(ids) {
			sub.item("导出批注为 Markdown…", func(it *ui.MenuItem) {
				it.OnClick(func() { a.exportMDAnnotations(ids) })
			})
		}
		createBib := len(a.regularIDs(top)) > 0
		sub.item("用所选条目创建参考文献表…", func(it *ui.MenuItem) {
			it.Disabled(!createBib)
			it.OnClick(func() { a.openCreateBib(top) })
		})
		sub.item("生成条目报告…", func(it *ui.MenuItem) {
			it.Disabled(!createBib)
			it.OnClick(func() { a.generateItemReport(top) })
		})
		if a.matrixOn() && len(a.regularIDs(top)) > 1 {
			sub.item("文献矩阵…", func(it *ui.MenuItem) {
				it.OnClick(func() { a.openMatrix(top) })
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
				it.OnClick(func() { a.recognizeID(id) })
			})
		}
		if a.showFindPDF(ids) {
			sub.item("查找全文", func(it *ui.MenuItem) {
				it.OnClick(func() { a.findAvailableFiles(ids) })
			})
		}
	})
	p.container("文字与翻译", "识别文字（OCR）…", func(sub *itemMenuPlan) {
		if a.canOCR(ids) {
			sub.item("识别文字（OCR）…", func(it *ui.MenuItem) {
				it.OnClick(func() { a.openOCRDialog(ids) })
			})
		}
		if a.canPDF2ZH(ids) {
			sub.item("PDF 全文翻译…", func(it *ui.MenuItem) {
				it.OnClick(func() { a.openPDF2ZHDialog(ids) })
			})
		}
		if a.trMenuVisible(ids) {
			sub.item(a.trMenuLabel(ids, false), func(it *ui.MenuItem) {
				it.OnClick(func() { a.trTranslateItems(ids, false) })
			})
			sub.item(a.trMenuLabel(ids, true), func(it *ui.MenuItem) {
				it.OnClick(func() { a.trTranslateItems(ids, true) })
			})
		}
	})
	if a.canCreateParent(ids) {
		label := "创建上级条目"
		if single {
			label = "创建上级条目…"
		}
		p.item(label, func(it *ui.MenuItem) {
			it.OnClick(func() { a.createParentItems(ids) })
		})
	}
	if a.showConvertCAJ(ids) {
		p.item("转换为 PDF", func(it *ui.MenuItem) {
			it.OnClick(func() { a.convertCAJToPDF(ids) })
		})
	}
	if single && isKid && !k.Note {
		p.item("按上级元数据重命名文件", func(it *ui.MenuItem) {
			it.OnClick(func() { a.renameID(id) })
		})
	}
	if a.attachmentsIndexable(ids) {
		p.item("重建条目索引", func(it *ui.MenuItem) {
			it.OnClick(func() { a.reindexAttachments(ids) })
		})
	}
	p.sep()
	p.item("移到回收站…", func(it *ui.MenuItem) {
		if cur.kind == "coll" {
			it.Shortcut(ui.Cmd, ui.KeyBackspace)
		} else {
			it.Shortcut(0, ui.KeyBackspace)
		}
		it.Danger()
		it.OnClick(func() { a.ask("trash", ids, 0) })
	})
	p.flush(a, m, a.menuCfg())
}

func (a *App) isRegular(id int64) bool {
	i, ok := a.index[id]
	if !ok {
		return a.regularStored(id)
	}
	switch a.sig().items.Peek()[i].Type {
	case "attachment", "note", "annotation":
		return false
	}
	return true
}

func (a *App) collMenu(m *ui.Menu, parent int64, disabled func(int64) bool, pick func(int64)) {
	a.collMenuChecked(m, parent, nil, disabled, pick)
}

func (a *App) collSubtreeMatches(id int64, match func(int64) bool) bool {
	if match == nil {
		return false
	}
	if match(id) {
		return true
	}
	for _, c := range a.childColls(id) {
		if a.collSubtreeMatches(c.ID, match) {
			return true
		}
	}
	return false
}

func (a *App) collMenuChecked(m *ui.Menu, parent int64, checked, disabled func(int64) bool, pick func(int64)) {
	for _, c := range a.childColls(parent) {
		id := c.ID
		if len(a.childColls(id)) == 0 {
			it := m.Item(c.Name).Disabled(disabled(id)).OnClick(func() { pick(id) })
			if checked != nil {
				it.Checked(checked(id))
			}
			continue
		}
		sub := m.Submenu(c.Name, func(m *ui.Menu) {
			it := m.Item(c.Name).Disabled(disabled(id)).OnClick(func() { pick(id) })
			if checked != nil {
				it.Checked(checked(id))
			}
			m.Separator()
			a.collMenuChecked(m, id, checked, disabled, pick)
		})
		if checked != nil && a.collSubtreeMatches(id, checked) {
			sub.Trailing("✓")
		}
	}
}

func (a *App) duplicateCollection(id int64) int64 {
	if cur := a.sig().cur.Peek(); cur.kind == "coll" {
		if in, err := a.st.ItemCollections(id); err == nil && slices.Contains(in, cur.id) {
			return cur.id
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
	for _, c := range a.sig().colls.Peek() {
		if c.Parent == parent {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) newCollection(parent int64, add []int64) {
	lv := a.lv()
	a.lib.editRename, a.lib.editParent, a.lib.editColl = false, parent, 0
	a.lib.editAdd = add
	lv.editName.Set(a.untitledName())
	lv.editing.Set(true)
}

func (a *App) renameCollection(id int64) {
	lv := a.lv()
	a.lib.editRename, a.lib.editColl = true, id
	lv.editName.Set(a.collName(id))
	lv.editing.Set(true)
}

func (a *App) untitledName() string {
	names := map[string]bool{}
	for _, c := range a.sig().colls.Peek() {
		names[c.Name] = true
	}
	name := tr("未命名")
	for i := 2; names[name]; i++ {
		name = trf("未命名 %d", i)
	}
	return name
}

func (a *App) commitCollectionEdit() {
	lv := a.lv()
	name := strings.TrimSpace(lv.editName.Peek())
	if name == "" {
		return
	}
	lv.editing.Set(false)
	if a.lib.editRename {
		if err := a.st.RenameCollection(a.lib.editColl, name); err != nil {
			a.setStatus(err.Error())
		}
		a.refreshLibrary(a.sig().selID.Peek())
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
		lv.navOpen.Add(fmt.Sprintf("coll:%d", a.lib.editParent))
	}
	a.refreshLibrary(a.sig().selID.Peek())
}

func (a *App) moveCollection(id, parent int64) {
	if err := a.st.MoveCollection(id, parent); err != nil {
		a.setStatus(err.Error())
		return
	}
	if parent != 0 {
		a.lv().navOpen.Add(fmt.Sprintf("coll:%d", parent))
	}
	a.refreshLibrary(a.sig().selID.Peek())
}

func (a *App) navTarget(box ui.Element, k string) {
	over := ui.NewSignal(false)
	box.Style(style.Radius(4), style.Background(func() style.Color {
		if over.Get() {
			return style.Palette.Accent.Alpha(0.25)
		}
		return style.Transparent
	}))
	box.OnDragOver(func(v any, in bool) { over.Set(in && a.canDropNow(k, v)) })
	box.OnDrop(func(v any, _ ui.Point) {
		over.Set(false)
		a.dropOnWithMove(k, v, ui.Current().Modifiers()&ui.Shift != 0)
	})
	a.navDrop(k, box)
	box.PopoverMenu(func(m *ui.Menu) {
		a.navMenu(m, k)
		a.pluginCollMenu(m, k)
	})
}

func (a *App) navMenu(m *ui.Menu, k string) {
	switch {
	case k == "lib":
		m.Item(tr("新建分类…")).OnClick(func() { a.newCollection(0, nil) })
		m.Item(tr("新建已保存搜索…")).OnClick(func() { a.newSavedSearch() })
		m.Separator()
		m.Item(tr("导出文库…")).OnClick(a.exportLibrary)
	case strings.HasPrefix(k, "search:"):
		a.savedSearchMenu(m, k)
	case k == "trash":
		m.Item(tr("清空回收站")).Disabled(a.sig().counts.Peek().trash == 0).Danger().OnClick(func() { a.ask("empty", nil, 0) })
	case strings.HasPrefix(k, "coll:"):
		id := navColl(k)
		m.Item(tr("在新标签页中打开")).OnClick(func() {
			a.openLibraryTab(libTabState{Nav: k})
		})
		m.Item(tr("在新窗口中打开")).OnClick(func() {
			a.openMainWindow(newWindowOptions{Library: &libTabState{Nav: k}})
		})
		m.Separator()
		m.Item(tr("新建子分类…")).OnClick(func() { a.newCollection(id, nil) })
		m.Item(tr("重命名")).OnClick(func() { a.renameCollection(id) })
		m.Submenu(tr("移动到"), func(m *ui.Menu) {
			own := map[int64]bool{}
			if tree, err := a.st.CollectionTree(id); err == nil {
				for _, d := range tree {
					own[d] = true
				}
			}
			cur := a.collParent(id)
			m.Item(tr(libName)).Disabled(cur == 0).OnClick(func() { a.moveCollection(id, 0) })
			if len(a.sig().colls.Peek()) > 1 {
				m.Separator()
			}
			a.collMenu(m, 0, func(c int64) bool { return own[c] || c == cur }, func(to int64) {
				a.moveCollection(id, to)
			})
		})
		m.Separator()
		m.Item(tr("导出…")).OnClick(func() { a.exportColl(id, a.collName(id)) })
		a.autobibCollMenuItem(m, id)
		top := a.collTopIDs(id)
		m.Item(tr("创建参考文献表…")).Disabled(len(top) == 0).OnClick(func() { a.openCreateBib(top) })
		m.Item(tr("生成报告…")).Disabled(len(top) == 0).OnClick(func() { a.generateItemReport(top) })
		m.Separator()
		m.Item(tr("删除分类…")).OnClick(func() { a.ask("coll", nil, id) })
		m.Separator()
		m.Item(tr("删除分类和条目…")).Danger().OnClick(func() { a.ask("collItems", nil, id) })
	}
}

func (a *App) collParent(id int64) int64 {
	for _, c := range a.sig().colls.Peek() {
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

type libItemsDrag struct{ ids []int64 }

type libCollDrag struct{ id int64 }

func (a *App) draggedItems(v any) ([]int64, bool) {
	d, ok := v.(libItemsDrag)
	return d.ids, ok && len(d.ids) > 0
}

func (a *App) draggedColl(v any) (int64, bool) {
	d, ok := v.(libCollDrag)
	return d.id, ok && d.id != 0
}

func (a *App) canDrop(k string, v any) bool { return a.canDropAs(k, v, false) }

func (a *App) canDropNow(k string, v any) bool {
	return a.canDropAs(k, v, ui.Current().Modifiers()&ui.Shift != 0)
}

func (a *App) canDropAs(k string, v any, move bool) bool {
	if ids, ok := a.draggedItems(v); ok {
		switch {
		case k == "trash":
			return !a.inTrash()
		case strings.HasPrefix(k, "coll:"):
			to := navColl(k)
			if to == 0 {
				return false
			}
			top := a.topIDs(ids)
			return len(top) > 0 && (!a.allInside(top, to) || move && a.movesFrom(top, to))
		}
		return false
	}
	if id, ok := a.draggedColl(v); ok {
		switch {
		case k == "lib":
			return a.collParent(id) != 0
		case strings.HasPrefix(k, "coll:"):
			to := navColl(k)
			if to == 0 || to == id || a.collParent(id) == to {
				return false
			}
			tree, err := a.st.CollectionTree(id)
			if err != nil {
				return false
			}
			return !slices.Contains(tree, to)
		}
	}
	return false
}

func (a *App) dropOn(k string, v any) {
	a.dropOnWithMove(k, v, false)
}

func (a *App) dropOnWithMove(k string, v any, move bool) {
	if !a.canDropAs(k, v, move) {
		return
	}
	if ids, ok := a.draggedItems(v); ok {
		if k == "trash" {
			if err := a.st.TrashItems(ids); err != nil {
				a.setDropStatus(err.Error())
			} else {
				a.setDropStatus(trf("已将 %d 个条目移到回收站", len(ids)))
			}
			a.refreshLibrary(0)
			return
		}
		a.dropItemsOnCollection(ids, navColl(k), move)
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

var (
	libToolLook = style.Of(
		style.Height(28), style.Radius(6), style.Align(style.Center), style.Justify(style.Center),
		style.TextColor(style.Palette.TextMuted),
		hoverFade(style.Background(marginStyle.Fill), style.TextColor(style.Palette.Text)),
	)
	libToolSep = style.Of(style.Width(1), style.Height(16), style.Margin(0, spaceGroup), style.Background(marginStyle.Separator))
)

func libTool(icon, label string, _ style.Color) ui.Element {
	l := tr(label)
	hovered := ui.NewSignal(false)
	return ui.ButtonBase().Style(libToolLook, style.Width(30)).Label(l).Tooltip(l).OnHover(hovered.Set).Children(func() {
		icons.Animated(icon, icons.AnimOptions{
			Size:    16,
			Hovered: hovered.Get,
			ColorFunc: func() style.Color {
				if hovered.Get() {
					return style.Palette.Text
				}
				return style.Palette.TextMuted
			},
		})
	})
}

func libSplitTool(icon, label string) ui.Element {
	l := tr(label)
	hovered := ui.NewSignal(false)
	return ui.ButtonBase().Style(libToolLook, style.Padding(0, spaceTight, 0, spaceGroup), style.Gap(0)).Label(l).Tooltip(l).OnHover(hovered.Set).Children(func() {
		icons.Animated(icon, icons.AnimOptions{
			Size:    16,
			Hovered: hovered.Get,
			ColorFunc: func() style.Color {
				if hovered.Get() {
					return style.Palette.Text
				}
				return style.Palette.TextMuted
			},
		})
		ui.Icon(icons.Get("chevron-down")).Style(style.FontSize(11))
	})
}

func (a *App) libToolbar() {
	c := ui.Current()
	sg, lv := a.sig(), a.lv()
	sep := func() { ui.Box().Style(libToolSep) }
	libTool("folder-plus", "新建分类…", style.Palette.TextMuted).OnClick(func() {
		parent := int64(0)
		if cur := sg.cur.Peek(); cur.kind == "coll" {
			parent = cur.id
		}
		a.newCollection(parent, nil)
	})
	libSplitTool("circle-plus", "新建条目").PopoverMenuButton(func(menu *ui.Menu) {
		for _, typ := range commonTypes {
			menu.Item(typeName(typ)).OnClick(func() { a.newItem(typ) })
		}
		menu.Separator()
		menu.Submenu(tr("更多"), func(menu *ui.Menu) {
			for _, typ := range moreTypes() {
				menu.Item(typeName(typ)).OnClick(func() { a.newItem(typ) })
			}
		})
	})
	a.lookupButton(libTool)
	libSplitTool("paperclip", "添加附件").PopoverMenuButton(a.attachMenu)
	sep()
	libSplitTool("map-pin", "在线定位").PopoverMenuButton(a.locateMenu)
	a.viewGroupButton()
	libTool("tag", "给选中的条目打标签", style.Palette.TextMuted).OnClick(a.quickTagOpen)
	a.vocabToolbarButton(themeSnap(c))
	sep()
	ui.Show(func() bool {
		cur := sg.cur.Get()
		return cur.kind == "lib" && cur.id == store.CollTrash
	}, func() {
		ui.Button(tr("还原到文库中")).Disabled(func() bool {
			return sg.selID.Get() == 0 && lv.chosen.Len() == 0
		}).OnClick(func() { a.restore(a.chosenIDs()) })
		ui.Button(tr("清空回收站")).Disabled(func() bool { return sg.counts.Get().trash == 0 }).OnClick(func() {
			a.ask("empty", nil, 0)
		})
	})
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
	sg := a.sig()
	coll := int64(0)
	switch cur := sg.cur.Peek(); {
	case cur.kind == "coll":
		coll = cur.id
	case cur.kind == "tag" || a.inTrash():
		sg.nav.Set("lib")
		a.navRow = 0
		a.setCurScope(scope{kind: "lib", id: store.CollAll, name: tr(libName)})
	}
	id, err := a.st.CreateItem(typ, coll)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.refreshLibrary(id)
}

func (a *App) libDialogs() {
	lv := a.lv()
	a.exportMDToast()
	marginModal(lv.editing, func() {
		title, button := tr("新建分类"), tr("创建分类")
		if a.lib.editRename {
			title, button = tr("重命名分类"), tr("重命名")
		}
		ui.Column().Style(style.Width(320), style.Gap(spacePair)).Children(func() {
			ui.Text(title).Style(style.FontWeight(style.Bold))
			ui.Row().Style(style.Gap(spaceGroup), style.Align(style.Center)).Children(func() {
				ui.Text(tr("名称："))
				ui.TextInput(lv.editName).OnSubmit(a.commitCollectionEdit).Style(style.Grow(1)).AutoFocus().Label(tr("名称"))
			})
			if !a.lib.editRename {
				where := tr(libName)
				if a.lib.editParent != 0 {
					where = a.collName(a.lib.editParent)
				}
				ui.Text(tr("创建到：") + where).Style(style.TextColor(style.Palette.TextMuted))
			}
			ui.Row().Style(style.Gap(spaceGroup), style.Justify(style.End)).Children(func() {
				ui.Button(tr("取消")).OnClick(func() {
					lv.editing.Set(false)
					a.lib.editAdd = nil
				})
				ui.PrimaryButton(button).Disabled(func() bool {
					return strings.TrimSpace(lv.editName.Get()) == ""
				}).OnClick(a.commitCollectionEdit)
			})
		})
	})
	ui.DynamicOn(lv.askKind.Get, func(string) {
		_, _, button := a.askText()
		marginAlertWith(lv.asking, func() string {
			title, _, _ := a.askText()
			return title
		}, func() string {
			_, msg, _ := a.askText()
			return msg
		}, ui.AlertButton{Label: tr("取消")}, ui.AlertButton{Label: button, OnClick: a.doAsk})
	})
	a.createParentDialog()
	a.changeParentDialog()
	a.ocrDialog()
	a.pdf2zhDialog()
	a.createBibDialog()
	a.viewGroupDialog()
	a.rtfScanDialog()
}

func (a *App) libMultiOn() bool { return a.lv().chosen.Len() >= 2 }

func (a *App) libMulti() bool {
	chosen := a.lv().chosen
	if chosen.PeekLen() < 2 {
		return false
	}
	a.renderLibMulti()
	return true
}
