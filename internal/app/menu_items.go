package app

import (
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/platform"
)

func (a *App) newItemMenuItems() []*mygo.MenuItem {
	var out []*mygo.MenuItem
	for _, typ := range commonTypes {
		t := typ
		out = append(out, &mygo.MenuItem{Label: typeName(t), Click: func(*mygo.MenuItem, *mygo.Window) { a.newItem(t) }})
	}
	more := a.moreItemMenuItems()
	if len(more) > 0 {
		out = append(out, mygo.Separator(), &mygo.MenuItem{Label: tr("更多"), Submenu: more})
	}
	return out
}

func (a *App) moreItemMenuItems() []*mygo.MenuItem {
	var out []*mygo.MenuItem
	for _, typ := range moreTypes() {
		t := typ
		out = append(out, &mygo.MenuItem{Label: typeName(t), Click: func(*mygo.MenuItem, *mygo.Window) { a.newItem(t) }})
	}
	return out
}

func (a *App) menuNewCollection() {
	parent := int64(0)
	if a.sig().cur.Peek().kind == "coll" {
		parent = a.sig().cur.Peek().id
	}
	a.newCollection(parent, nil)
}

func (a *App) fileMenuItems() []*mygo.MenuItem {
	r := a.fileMenuRefsFor()
	items := []*mygo.MenuItem{
		{Label: tr("新建窗口"), Accelerator: "CmdOrCtrl+N", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.openMainWindow(newWindowOptions{})
		}},
		{Label: tr("新建文库标签页"), Accelerator: "CmdOrCtrl+T", Click: func(*mygo.MenuItem, *mygo.Window) {
			st := libTabState{Nav: "lib"}
			if a.libraryViewActive() {
				cur := a.captureLibrary()
				st.Nav, st.Tag = cur.Nav, cur.Tag
			}
			a.openLibraryTab(st)
		}},
		mygo.Separator(),
		{Label: tr("新建条目"), Submenu: a.newItemMenuItems()},
		{Label: tr("新建笔记"), Submenu: []*mygo.MenuItem{
			{Label: tr("条目笔记"), Click: func(*mygo.MenuItem, *mygo.Window) { a.addNote(true) }},
			{Label: tr("独立笔记"), Click: func(*mygo.MenuItem, *mygo.Window) { a.addNote(false) }},
			mygo.Separator(),
			{Label: tr("从 Markdown 文件导入…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.importMarkdownNote(false) }},
			{Label: tr("管理笔记模板…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openNoteTemplates() }},
		}},
		{Label: tr("新建分类…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.menuNewCollection() }},
		{Label: tr("新建已保存搜索…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.newSavedSearch() }},
		mygo.Separator(),
		{Label: tr("通过标识符添加…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openAdd() }},
		{Label: tr("导入…"), Accelerator: "CmdOrCtrl+Shift+I", Click: func(*mygo.MenuItem, *mygo.Window) { a.importFile() }},
		{Label: tr("从剪贴板导入"), Accelerator: "CmdOrCtrl+Shift+Alt+I", Click: func(*mygo.MenuItem, *mygo.Window) { a.importFromClipboard() }},
		{Label: tr("从 Zotero 迁移…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openMigration() }},
		mygo.Separator(),
		{Label: tr("添加附件"), Submenu: r.attachSub},
		r.importAnnots,
		mygo.Separator(),
		r.showInLibrary,
		r.showFile,
		r.saveAs,
		{Label: tr("导出 PDF…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.exportPDFSelection() }},
		{Label: tr("导出文库…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.exportLibrary() }},
		{Label: tr("打印"), Accelerator: "CmdOrCtrl+P", Click: func(*mygo.MenuItem, *mygo.Window) { a.printReader() }},
		mygo.Separator(),
		{Label: tr("设置…"), Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { a.triggerSettings() }},
		{Label: tr("关闭标签页"), Accelerator: "CmdOrCtrl+W", Click: func(_ *mygo.MenuItem, w *mygo.Window) { a.menuCloseTab(w) }},
	}
	a.fileMen = r
	a.syncFileMenu()
	return items
}

type editMenuRefs struct {
	undo        *mygo.MenuItem
	redo        *mygo.MenuItem
	readerMode  bool
	rotateSep   *mygo.MenuItem
	rotateLeft  *mygo.MenuItem
	rotateRight *mygo.MenuItem
}

var (
	readerTextFocusMu sync.Mutex
	readerTextFocused = map[*App]map[ui.Element]bool{}
)

func (a *App) setReaderTextInputFocused(el ui.Element, on bool) {
	if a == nil {
		return
	}
	if on && !el.Valid() {
		return
	}
	readerTextFocusMu.Lock()
	m := readerTextFocused[a]
	changed := false
	if on {
		if m == nil {
			m = map[ui.Element]bool{}
			readerTextFocused[a] = m
		}
		if !m[el] {
			m[el] = true
			changed = true
		}
	} else if m != nil && m[el] {
		delete(m, el)
		if len(m) == 0 {
			delete(readerTextFocused, a)
		}
		changed = true
	}
	readerTextFocusMu.Unlock()
	if changed {
		a.syncEditMenu()
	}
}

func (a *App) hasFocusedReaderTextInput() bool {
	if a == nil {
		return false
	}
	readerTextFocusMu.Lock()
	defer readerTextFocusMu.Unlock()
	m := readerTextFocused[a]
	for el := range m {
		if el.Valid() && el.FocusWithin() {
			return true
		}
		delete(m, el)
	}
	if len(m) == 0 {
		delete(readerTextFocused, a)
	}
	return false
}

func (a *App) trackReaderTextInput(el ui.Element) ui.Element {
	if a == nil || !el.Valid() {
		return el
	}
	ui.Watch(el.FocusWithin, func(on, _ bool) {
		a.setReaderTextInputFocused(el, on)
	})
	ui.OnCleanup(func() {
		a.setReaderTextInputFocused(el, false)
	})
	return el
}

func (a *App) isReaderTyping() bool {
	if a == nil {
		return false
	}
	if a.hasFocusedReaderTextInput() {
		return true
	}
	tab := a.tabs().cur
	if tab == nil || tab.kind != tabReader || !tab.loaded() {
		return false
	}
	switch {
	case tab.bi != nil && tab.bi.mode != biModePDF && tab.bi.flow != nil:
		return (tab.bi.editKey != nil && tab.bi.editKey.Peek() != "") || tab.bi.flow.isTyping()
	case tab.flow != nil:
		return tab.flow.isTyping()
	case tab.r != nil:
		return tab.r.isReaderTyping() || tab.r.focusSearch
	}
	return false
}

func (a *App) readerUndoRedoState() (active, canUndo bool, undoLabel string, canRedo bool, redoLabel string) {
	if a.isReaderTyping() {
		return false, false, "", false, ""
	}
	tab := a.tabs().cur
	if tab == nil || tab.kind != tabReader || !tab.loaded() {
		return false, false, "", false, ""
	}
	var undoAct, redoAct string
	switch {
	case tab.bi != nil && tab.bi.mode != biModePDF && tab.bi.flow != nil:
		canUndo = tab.bi.flow.canUndoAnnot()
		canRedo = tab.bi.flow.canRedoAnnot()
		undoAct = tab.bi.flow.undoAnnotAction()
		redoAct = tab.bi.flow.redoAnnotAction()
	case tab.flow != nil:
		canUndo = tab.flow.canUndoAnnot()
		canRedo = tab.flow.canRedoAnnot()
		undoAct = tab.flow.undoAnnotAction()
		redoAct = tab.flow.redoAnnotAction()
	case tab.r != nil:
		canUndo = tab.r.canUndoAnnotation()
		canRedo = tab.r.canRedoAnnotation()
		undoAct = tab.r.undoAnnotationAction()
		redoAct = tab.r.redoAnnotationAction()
	default:
		return false, false, "", false, ""
	}
	if !canUndo && !canRedo {
		return false, false, "", false, ""
	}
	undoLabel = tr("撤销")
	if canUndo && undoAct != "" {
		undoLabel = trf("撤销%s", tr(undoAct))
	}
	redoLabel = tr("重做")
	if canRedo && redoAct != "" {
		redoLabel = trf("重做%s", tr(redoAct))
	}
	return true, canUndo, undoLabel, canRedo, redoLabel
}

func (a *App) undoAnnotation() {
	if a.isReaderTyping() {
		return
	}
	tab := a.tabs().cur
	if tab == nil {
		return
	}
	if tab.bi != nil && tab.bi.mode != biModePDF && tab.bi.flow != nil {
		tab.bi.flow.undoAnnot()
		a.syncEditMenu()
		a.invalidate()
		return
	}
	if tab.flow != nil {
		tab.flow.undoAnnot()
		a.syncEditMenu()
		a.invalidate()
		return
	}
	if tab.r != nil {
		tab.r.undoAnnotationChange()
		tab.r.wp3bBump()
		a.syncEditMenu()
		a.invalidate()
	}
}

func (a *App) redoAnnotation() {
	if a.isReaderTyping() {
		return
	}
	tab := a.tabs().cur
	if tab == nil {
		return
	}
	if tab.bi != nil && tab.bi.mode != biModePDF && tab.bi.flow != nil {
		tab.bi.flow.redoAnnot()
		a.syncEditMenu()
		a.invalidate()
		return
	}
	if tab.flow != nil {
		tab.flow.redoAnnot()
		a.syncEditMenu()
		a.invalidate()
		return
	}
	if tab.r != nil {
		tab.r.redoAnnotationChange()
		tab.r.wp3bBump()
		a.syncEditMenu()
		a.invalidate()
	}
}

func (a *App) editMenuRefsFor() *editMenuRefs {
	r := &editMenuRefs{}
	active, canUndo, undoLabel, canRedo, redoLabel := a.readerUndoRedoState()
	r.readerMode = active
	if active {
		r.undo = &mygo.MenuItem{
			ID:          "edit-menu-undo",
			Label:       undoLabel,
			Accelerator: "CmdOrCtrl+Z",
			Disabled:    !canUndo,
			Click:       func(*mygo.MenuItem, *mygo.Window) { a.undoAnnotation() },
		}
		r.redo = &mygo.MenuItem{
			ID:          "edit-menu-redo",
			Label:       redoLabel,
			Accelerator: "CmdOrCtrl+Shift+Z",
			Disabled:    !canRedo,
			Click:       func(*mygo.MenuItem, *mygo.Window) { a.redoAnnotation() },
		}
	} else {
		r.undo = &mygo.MenuItem{ID: "edit-menu-undo", Role: mygo.RoleUndo}
		r.redo = &mygo.MenuItem{ID: "edit-menu-redo", Role: mygo.RoleRedo}
	}
	r.rotateSep = mygo.Separator()
	r.rotateLeft = &mygo.MenuItem{Label: tr("逆时针旋转"), Click: func(*mygo.MenuItem, *mygo.Window) {
		a.readerCmd(func(r *nativeReader) { r.rotateThumbPages([]int{r.currentPage()}, 270) })
	}}
	r.rotateRight = &mygo.MenuItem{Label: tr("顺时针旋转"), Click: func(*mygo.MenuItem, *mygo.Window) {
		a.readerCmd(func(r *nativeReader) { r.rotateThumbPages([]int{r.currentPage()}, 90) })
	}}
	return r
}

func (a *App) syncEditRotateItems() {
	r := a.editMen
	if r == nil {
		return
	}
	f := a.fileMenuFlags()
	menuSetVisible(r.rotateSep, f.pdf)
	menuSetVisible(r.rotateLeft, f.pdf)
	menuSetVisible(r.rotateRight, f.pdf)
}

var rebuildAppMenuBarFn func(*App)

func init() {
	rebuildAppMenuBarFn = func(a *App) {
		a.nativeOnlyMenu = nil
		a.menuBar = mygo.NewMenu(a.menuBarItems())
		a.syncNativeMenus()
		if a.menuTargetOS() != platform.Darwin || a.setAppMenuFn != nil || a.win != nil {
			a.attachMenuBar()
		}
	}
}

func (a *App) syncEditMenu() {
	r := a.editMen
	if r == nil && a.menuBar == nil {
		return
	}
	a.syncEditRotateItems()
	active, canUndo, undoLabel, canRedo, redoLabel := a.readerUndoRedoState()
	isInactiveMac := a.menuTargetOS() == platform.Darwin && a.setAppMenuFn == nil && a.activeApp() != a
	if !isInactiveMac && a.menuBar != nil && rebuildAppMenuBarFn != nil {
		barUndo := a.menuBar.ItemByID("edit-menu-undo")
		barRedo := a.menuBar.ItemByID("edit-menu-redo")
		barReaderMode := barUndo != nil && barUndo.Role == ""
		if active != barReaderMode {
			rebuildAppMenuBarFn(a)
			return
		}
		if active {
			if barUndo != nil {
				if barUndo.Label != undoLabel {
					barUndo.SetLabel(undoLabel)
				}
				menuSetEnabled(barUndo, canUndo)
			}
			if barRedo != nil {
				if barRedo.Label != redoLabel {
					barRedo.SetLabel(redoLabel)
				}
				menuSetEnabled(barRedo, canRedo)
			}
		}
	}
	if !isInactiveMac && r != nil && active && r.readerMode {
		if r.undo != nil {
			if r.undo.Label != undoLabel {
				r.undo.SetLabel(undoLabel)
			}
			menuSetEnabled(r.undo, canUndo)
		}
		if r.redo != nil {
			if r.redo.Label != redoLabel {
				r.redo.SetLabel(redoLabel)
			}
			menuSetEnabled(r.redo, canRedo)
		}
	}
}

func (a *App) editMenuItems() []*mygo.MenuItem {
	r := a.editMenuRefsFor()
	items := []*mygo.MenuItem{
		r.undo,
		r.redo,
		mygo.Separator(),
		{Role: mygo.RoleCut},
		{Role: mygo.RoleCopy},
		{Role: mygo.RolePaste},
		{Role: mygo.RoleDelete},
		{Role: mygo.RoleSelectAll},
		r.rotateSep,
		r.rotateLeft,
		r.rotateRight,
		mygo.Separator(),
		{Label: tr("复制引文"), Accelerator: a.keyAccelerator("copySelectedItemCitationsToClipboard"), Click: func(*mygo.MenuItem, *mygo.Window) { a.copyCitation(false) }},
		{Label: tr("复制参考文献"), Accelerator: "CmdOrCtrl+Shift+C", Click: func(*mygo.MenuItem, *mygo.Window) { a.copyCitation(true) }},
		mygo.Separator(),
		{Label: tr("全局速搜面板…"), Accelerator: "CmdOrCtrl+Alt+F", Click: func(*mygo.MenuItem, *mygo.Window) { a.togglePanel() }},
		{Label: tr("高级搜索…"), Accelerator: "CmdOrCtrl+Shift+F", Click: func(*mygo.MenuItem, *mygo.Window) { a.openAdvanced("") }},
		{Label: tr("命令面板…"), Accelerator: "CmdOrCtrl+K", Click: func(*mygo.MenuItem, *mygo.Window) { a.openCommands() }},
	}
	a.editMen = r
	a.syncEditRotateItems()
	return items
}

func (a *App) rearrangeToolsMenu(items []*mygo.MenuItem) []*mygo.MenuItem {
	byLabel := make(map[string]*mygo.MenuItem, len(items))
	for _, it := range items {
		if it.Type != mygo.MenuItemSeparator && it.Label != "" {
			byLabel[it.Label] = it
		}
	}
	take := func(key string) *mygo.MenuItem {
		lbl := tr(key)
		it := byLabel[lbl]
		if it != nil {
			delete(byLabel, lbl)
		}
		return it
	}
	var out []*mygo.MenuItem
	add := func(it *mygo.MenuItem) {
		if it != nil {
			out = append(out, it)
		}
	}
	add(take("插件…"))
	add(take("重新加载插件"))
	add(take("安装浏览器扩展…"))
	out = append(out, mygo.Separator())
	add(take("管理附件"))
	add(take("RTF 扫描"))
	add(take("重建索引"))
	for _, it := range items {
		if it.Type != mygo.MenuItemSeparator && byLabel[it.Label] == it {
			out = append(out, it)
		}
	}
	return out
}
