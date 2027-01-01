package app

import (
	"github.com/egoist/mygo"
	"gotero/internal/platform"
)

func (a *App) importMenuItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: tr("导入…"), Accelerator: "CmdOrCtrl+Shift+I", Click: func(*mygo.MenuItem, *mygo.Window) { a.importFile() }}
}

func (a *App) importClipboardMenuItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: tr("从剪贴板导入"), Accelerator: "CmdOrCtrl+Shift+Alt+I", Click: func(*mygo.MenuItem, *mygo.Window) { a.importFromClipboard() }}
}

func (a *App) exportLibraryMenuItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: tr("导出文库…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.exportLibrary() }}
}

func (a *App) citationMenuItems() []*mygo.MenuItem {
	items := []*mygo.MenuItem{
		{Label: tr("复制引文"), Accelerator: a.keyAccelerator("copySelectedItemCitationsToClipboard"), Click: func(*mygo.MenuItem, *mygo.Window) { a.copyCitation(false) }},
		{Label: tr("复制参考文献"), Accelerator: "CmdOrCtrl+Shift+C", Click: func(*mygo.MenuItem, *mygo.Window) { a.copyCitation(true) }},
		{Label: tr("创建参考文献表…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openCreateBib(a.wp2bTopIDs(a.chosenIDs())) }},
		mygo.Separator(),
		a.importMenuItem(),
		a.importClipboardMenuItem(),
		{Label: tr("导出所选条目…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.exportChosenItems() }},
		a.exportLibraryMenuItem(),
		{Label: tr("自动导出为 .bib…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openAutobibDialog(a.currentCollectionID()) }},
		mygo.Separator(),
		{Label: tr("引用样式…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettingsPane(paneCite) }},
		{Label: tr(".bib 字段…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openBibFields() }},
		mygo.Separator(),
		{Label: tr("RTF 扫描"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openRTFScan() }},
	}
	if a.menuTargetOS() != platform.Linux {
		items = append(items, &mygo.MenuItem{Label: tr("Word 插件…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettingsPane(paneCite) }})
	}
	return items
}

func (a *App) currentCollectionID() int64 {
	if cur := a.sig().cur.Peek(); cur.kind == "coll" {
		return cur.id
	}
	return 0
}

func (a *App) exportChosenItems() {
	ids := a.wp2bTopIDs(a.chosenIDs())
	if _, _, ok := a.exportMenuItem(ids); !ok {
		a.setStatus(tr("先选一条条目"))
		return
	}
	a.exportIDs(ids, "导出的条目")
}
