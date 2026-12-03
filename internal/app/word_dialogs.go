package app

import (
	"context"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/wordint"
)

type wordDialogs struct{ a *App }

func (d *wordDialogs) Citation(ctx context.Context, req wordint.CitationDialogRequest) ([]wordint.CitationDialogItem, bool, error) {
	defer d.a.word.dlg.Store(nil)
	return d.a.wordCiteRun(ctx, req)
}

func (d *wordDialogs) DocPrefs(ctx context.Context, cur wordint.DocPrefs, first bool) (wordint.DocPrefs, bool, error) {
	defer d.a.word.dlg.Store(nil)
	return d.a.wordPrefsRun(ctx, cur, first)
}

func (d *wordDialogs) EditBibliography(ctx context.Context, entries []wordint.BibEditEntry) ([]wordint.BibEditEntry, bool, error) {
	defer d.a.word.dlg.Store(nil)
	return d.a.wordBibRun(ctx, entries)
}

func (a *App) wordDlgWindow(title string, width, height int, view func(*ui.Context)) *mygo.Window {
	return mygo.NewWindow(mygo.WindowOptions{
		Title:         title,
		Width:         width,
		Height:        height,
		MinWidth:      width,
		MinHeight:     height,
		DisableResize: true,
		TitleBarStyle: mygo.TitleBarHidden,
		Content:       ui.View(view),
	})
}

func (a *App) wordDlgShow(w *mygo.Window) {
	a.word.dlg.Store(w)
	mygo.App.Focus()
	w.Show()
	w.Focus()
}

func wordDlgHeader(c *ui.Context, title string) {
	ui.Row(c).Height(36).Shrink(0).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(12).Bold()
	})
	ui.Divider(c)
}

func wordDlgFooter(c *ui.Context, onCancel, onOK func()) {
	ui.Row(c).Height(52).Shrink(0).AlignItems(ui.Center).Padding(0, 20).Gap(8).Children(func() {
		ui.Spacer(c)
		if ui.Button(c.Key("word-dlg-cancel"), "取消").Clicked() {
			onCancel()
		}
		if ui.PrimaryButton(c.Key("word-dlg-ok"), "好").Clicked() {
			onOK()
		}
	})
}
