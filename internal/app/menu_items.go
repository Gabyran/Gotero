//go:build mygo_v0_pending

package app

import "github.com/egoist/mygo"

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
	if a.cur.kind == "coll" {
		parent = a.cur.id
	}
	a.newCollection(parent, nil)
}

func (a *App) fileMenuItems() []*mygo.MenuItem {
	r := a.fileMenuRefsFor()
	items := []*mygo.MenuItem{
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
	rotateSep   *mygo.MenuItem
	rotateLeft  *mygo.MenuItem
	rotateRight *mygo.MenuItem
}

func (a *App) editMenuRefsFor() *editMenuRefs {
	r := &editMenuRefs{}
	r.rotateSep = mygo.Separator()
	r.rotateLeft = &mygo.MenuItem{Label: tr("逆时针旋转"), Click: func(*mygo.MenuItem, *mygo.Window) {
		a.readerCmd(func(r *nativeReader) { r.rotateThumbPages([]int{r.currentPage()}, 270) })
	}}
	r.rotateRight = &mygo.MenuItem{Label: tr("顺时针旋转"), Click: func(*mygo.MenuItem, *mygo.Window) {
		a.readerCmd(func(r *nativeReader) { r.rotateThumbPages([]int{r.currentPage()}, 90) })
	}}
	return r
}

func (a *App) syncEditMenu() {
	r := a.editMen
	if r == nil {
		return
	}
	f := a.fileMenuFlags()
	menuSetVisible(r.rotateSep, f.pdf)
	menuSetVisible(r.rotateLeft, f.pdf)
	menuSetVisible(r.rotateRight, f.pdf)
}

func (a *App) editMenuItems() []*mygo.MenuItem {
	r := a.editMenuRefsFor()
	items := []*mygo.MenuItem{
		{Role: mygo.RoleUndo},
		{Role: mygo.RoleRedo},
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
		{Label: tr("快速搜索…"), Accelerator: "CmdOrCtrl+Alt+F", Click: func(*mygo.MenuItem, *mygo.Window) { a.togglePanel() }},
		{Label: tr("高级搜索…"), Accelerator: "CmdOrCtrl+Shift+F", Click: func(*mygo.MenuItem, *mygo.Window) { a.openAdvanced("") }},
		{Label: tr("命令面板…"), Accelerator: "CmdOrCtrl+K", Click: func(*mygo.MenuItem, *mygo.Window) { a.openCommands() }},
	}
	a.editMen = r
	a.syncEditMenu()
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
