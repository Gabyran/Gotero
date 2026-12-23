package app

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	importOptionsTitle     = "导入"
	importNewCollectionTxt = "将导入的分类和条目放入新分类"
)

type importOptionsDialog struct {
	paths   []string
	newColl bool
}

func (a *App) openImportOptions(paths []string) {
	if len(paths) == 0 {
		return
	}
	a.imp.impOpts = &importOptionsDialog{paths: paths, newColl: a.importIntoNewCollection()}
	bumpRev(a.imp.sig(a).impOptsRev)
	if a.win == nil {
		return
	}
	if a.imp.impOptsWin != nil {
		a.imp.impOptsWin.Focus()
		return
	}
	a.imp.impOptsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     importOptionsTitle,
		Width:     420,
		Height:    160,
		MinWidth:  360,
		MinHeight: 140,
		Content:   ui.View(a.importOptionsView),
	})
	a.imp.impOptsWin.OnClosed(func() { a.imp.impOptsWin = nil })
	a.imp.impOptsWin.Show()
	a.imp.impOptsWin.Focus()
}

func (a *App) importOptionsView() {
	a.useTheme()
	a.langScope(func() {
		ui.DynamicOn(a.imp.sig(a).impOptsRev.Get, func(int) {
			d := a.imp.impOpts
			if d == nil {
				return
			}
			newColl := ui.NewSignal(d.newColl)
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(spaceInset), s.Gap(spacePair)).Children(func() {
				ui.Checkbox(newColl, importNewCollectionTxt).OnChange(func() {
					d.newColl = newColl.Peek()
				})
				ui.Spacer()
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Spacer()
					ui.Button("取消").OnClick(a.closeImportOptions)
					ui.PrimaryButton("继续").OnClick(a.confirmImportOptions)
				})
			})
		})
	})
}

func (a *App) closeImportOptions() {
	a.imp.impOpts = nil
	bumpRev(a.imp.sig(a).impOptsRev)
	if w := a.imp.impOptsWin; w != nil {
		a.imp.impOptsWin = nil
		w.Close()
	}
}

func (a *App) confirmImportOptions() {
	d := a.imp.impOpts
	if d == nil {
		return
	}
	a.st.SetPref(prefImportNewCollection, boolPref(d.newColl))
	a.closeImportOptions()
	a.importPaths(d.paths)
}
