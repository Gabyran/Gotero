//go:build mygo_v0_pending

package app

import (
	"github.com/egoist/mygo"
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
	if a.win == nil {
		return
	}
	if a.imp.impOptsWin != nil {
		a.imp.impOptsWin.Invalidate()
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

func (a *App) importOptionsView(c *ui.Context) {
	d := a.imp.impOpts
	if d == nil {
		return
	}
	ui.Column(c).Fill().Padding(18).Gap(10).Children(func() {
		ui.Checkbox(c, &d.newColl, importNewCollectionTxt)
		ui.Spacer(c)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, "取消").Clicked() {
				a.closeImportOptions()
			}
			if ui.PrimaryButton(c, "继续").Clicked() {
				a.confirmImportOptions()
			}
		})
	})
}

func (a *App) closeImportOptions() {
	a.imp.impOpts = nil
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
