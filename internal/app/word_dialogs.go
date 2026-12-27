package app

import (
	"context"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/wordint"
)

type wordDialogs struct{ a *App }

var wordDlgRowSel = s.LightDark(s.RGB(235, 234, 229), s.RGB(46, 49, 57))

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

func (d *wordDialogs) SelectNoteOrCite(ctx context.Context) (wordint.NoteDialogResult, bool, error) {
	defer d.a.word.dlg.Store(nil)
	return d.a.wordNoteOrCiteRun(ctx)
}

func (a *App) wordDlgRoot(view func()) func() {
	return func() {
		a.useTheme()
		a.langScope(view)
	}
}

func (a *App) wordDlgWindow(title string, width, height int, view func()) *mygo.Window {
	return mygo.NewWindow(mygo.WindowOptions{
		Title:         title,
		Width:         width,
		Height:        height,
		MinWidth:      width,
		MinHeight:     height,
		DisableResize: true,
		TitleBarStyle: mygo.TitleBarHidden,
		Content:       ui.View(a.wordDlgRoot(view)),
	})
}

func (a *App) wordDlgShow(w *mygo.Window) {
	a.word.dlg.Store(w)
	mygo.App.Focus()
	w.Show()
	w.Focus()
}

func wordDlgRule() ui.Element {
	c := ui.Current()
	return ui.Box().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true),
		s.Background(func() s.Color { return settingsRuleColor(c.Theme()) }))
}

func wordDlgPageHeader(title, desc string) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(spaceInset, spaceSection, spaceInset, spaceSection), s.Gap(spaceTight), s.NoShrink(true)).Children(func() {
		ui.Text(title).Style(s.Font(settingsTitleFont), s.FontSize(20), s.FontWeight(600), s.LineHeight(1.3), s.TextColor(s.Palette.Text))
		if desc != "" {
			ui.Text(desc).Style(s.FontSize(12), s.LineHeight(1.42), s.TextColor(s.Palette.TextMuted))
		}
	})
	wordDlgRule()
}

func wordDlgKeycap(label string) {
	ui.Box().Style(s.Padding(spaceHair, spaceGroup), s.Radius(4), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
}

func wordDlgPill(label string, bg, fg s.Attr) {
	ui.Box().Style(s.Padding(spaceHair, spaceGroup), s.Radius(999), bg,
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.FontWeight(500), fg, s.SingleLine(true))
	})
}

func wordDlgHeader(title string) {
	ui.Row().Style(s.Height(36), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Bold))
	})
	ui.Divider()
}
