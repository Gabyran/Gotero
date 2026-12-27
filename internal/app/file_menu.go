package app

import (
	"context"

	"github.com/egoist/mygo"
)

type fileMenuRefs struct {
	attachSub         []*mygo.MenuItem
	attachChildFile   *mygo.MenuItem
	attachChildLinked *mygo.MenuItem
	attachChildURL    *mygo.MenuItem
	importAnnots      *mygo.MenuItem
	saveAs            *mygo.MenuItem
	showInLibrary     *mygo.MenuItem
	showFile          *mygo.MenuItem
}

type fileMenuFlags struct {
	reader     bool
	pdf        bool
	external   bool
	oneRegular bool
	files      int
}

func menuSetEnabled(it *mygo.MenuItem, on bool) {
	if it != nil && it.IsEnabled() != on {
		it.SetEnabled(on)
	}
}

func menuSetVisible(it *mygo.MenuItem, on bool) {
	if it != nil && it.IsVisible() != on {
		it.SetVisible(on)
	}
}

func (a *App) fileMenuRefsFor() *fileMenuRefs {
	r := &fileMenuRefs{}
	r.attachChildFile = &mygo.MenuItem{Label: tr("附加文件…"), Click: func(*mygo.MenuItem, *mygo.Window) {
		if id := a.singleRegularID(); id != 0 {
			a.addFiles(id, false)
		}
	}}
	r.attachChildLinked = &mygo.MenuItem{Label: tr("附加文件链接…"), Click: func(*mygo.MenuItem, *mygo.Window) {
		if id := a.singleRegularID(); id != 0 {
			a.addFiles(id, true)
		}
	}}
	r.attachChildURL = &mygo.MenuItem{Label: tr("添加网页链接…"), Click: func(*mygo.MenuItem, *mygo.Window) {
		if id := a.singleRegularID(); id != 0 {
			a.openLinkURI(id)
		}
	}}
	r.attachSub = []*mygo.MenuItem{
		{Label: tr("添加文件…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.addFiles(0, false) }},
		{Label: tr("添加文件链接…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.addFiles(0, true) }},
		mygo.Separator(),
		r.attachChildFile,
		r.attachChildLinked,
		r.attachChildURL,
	}
	r.importAnnots = &mygo.MenuItem{Label: tr("导入批注…"), Click: func(*mygo.MenuItem, *mygo.Window) {
		if att := a.currentTabAtt(); att != 0 {
			a.startPDFAnnotationImport(att)
		}
	}}
	r.saveAs = &mygo.MenuItem{Label: tr("另存为…"), Click: func(*mygo.MenuItem, *mygo.Window) {
		if att := a.currentTabAtt(); att != 0 {
			a.saveAsFile(att)
		}
	}}
	r.showInLibrary = &mygo.MenuItem{Label: tr("在文库中显示"), Click: func(*mygo.MenuItem, *mygo.Window) {
		if att := a.currentTabAtt(); att != 0 {
			a.showInLibraryResolved(att)
		}
	}}
	r.showFile = &mygo.MenuItem{Label: revealLabel(), Click: func(*mygo.MenuItem, *mygo.Window) { a.revealSelection() }}
	return r
}

func (a *App) fileMenuFlags() fileMenuFlags {
	var f fileMenuFlags
	if a.st == nil {
		return f
	}
	ids := a.chosenIDs()
	f.files = len(a.fileTargets(ids))
	f.oneRegular = len(ids) == 1 && a.isRegular(ids[0])
	tab := a.tabs().cur
	if tab == nil || tab.kind != tabReader || tab.att == 0 {
		return f
	}
	f.reader = true
	if a.st == nil {
		return f
	}
	if _, ct, err := a.st.AttachmentPath(tab.att); err == nil && ct == "application/pdf" {
		f.pdf = true
		if key, err := a.st.ItemKey(tab.att); err == nil {
			if list, err := a.st.Annotations(context.Background(), key); err == nil {
				f.external = hasExternalPDFAnnotations(list)
			}
		}
	}
	return f
}

func (a *App) syncFileMenu() {
	a.syncNativeMenus()
	r := a.fileMen
	if r == nil {
		return
	}
	f := a.fileMenuFlags()
	menuSetEnabled(r.attachChildFile, f.oneRegular)
	menuSetEnabled(r.attachChildLinked, f.oneRegular)
	menuSetEnabled(r.attachChildURL, f.oneRegular)
	menuSetEnabled(r.showFile, f.files > 0)
	menuSetEnabled(r.importAnnots, f.external)
	menuSetEnabled(r.saveAs, f.pdf)
	menuSetVisible(r.importAnnots, f.pdf)
	menuSetVisible(r.saveAs, f.pdf)
	menuSetVisible(r.showInLibrary, f.reader)
}

func (a *App) fileTarget(id int64) (int64, bool) {
	if k, ok := a.kid[id]; ok {
		if k.Note || k.File == "" {
			return 0, false
		}
		return id, true
	}
	if i, ok := a.index[id]; ok && a.sig().items.Peek()[i].Type == "attachment" {
		if a.st == nil {
			return 0, false
		}
		if path, _, err := a.st.AttachmentPath(id); err != nil || path == "" {
			return 0, false
		}
		return id, true
	}
	if a.best[id] == "" || a.st == nil {
		return 0, false
	}
	first, err := a.st.FirstAttachment(id)
	if err != nil || first == 0 {
		return 0, false
	}
	return first, true
}

func (a *App) fileTargets(ids []int64) []int64 {
	var out []int64
	seen := map[int64]bool{}
	for _, id := range ids {
		att, ok := a.fileTarget(id)
		if !ok || seen[att] {
			continue
		}
		seen[att] = true
		out = append(out, att)
	}
	return out
}

func (a *App) revealSelection() {
	atts := a.fileTargets(a.chosenIDs())
	if len(atts) == 0 {
		a.setStatus("所选条目没有文件")
		return
	}
	for _, att := range atts {
		a.revealFile(att)
	}
}

func (a *App) saveAsFile(att int64) {
	t, ok := a.pdfExportTarget(att)
	if !ok {
		a.setStatus("没有可保存的 PDF")
		return
	}
	a.exportPDFWithTitle(t, "另存为")
}

func (a *App) singleRegularID() int64 {
	ids := a.chosenIDs()
	if len(ids) == 1 && a.isRegular(ids[0]) {
		return ids[0]
	}
	return 0
}
