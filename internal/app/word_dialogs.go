//go:build mygo_v0_pending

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
		Content: ui.View(func(c *ui.Context) {
			wordDlgApplyTheme(c, a)
			view(c)
		}),
	})
}

func (a *App) wordDlgShow(w *mygo.Window) {
	a.word.dlg.Store(w)
	mygo.App.Focus()
	w.Show()
	w.Focus()
}

func wordDlgApplyTheme(c *ui.Context, a *App) *ui.Theme {
	if a != nil && a.st != nil {
		th := a.styledTheme(c.Theme())
		c.SetTheme(th)
		return th
	}
	base := c.Theme()
	m := margin(base)
	var th ui.Theme
	if base != nil {
		th = *base
	} else {
		th = *ui.LightTheme()
	}
	th.Background = m.Paper
	th.Surface = m.Card
	th.Text = m.Ink
	th.TextMuted = m.InkTertiary
	th.Accent = m.Accent
	th.Warning = m.Warn
	th.Success = m.OK
	if th.Dark {
		th.SurfaceHover = ui.Hex("#2a2d34")
		th.SurfacePressed = ui.Hex("#343841")
		th.Border = ui.Hex("#3a3e47")
		th.AccentHover = ui.Hex("#b4c9e6")
		th.AccentPressed = colorMix(th.Accent, ui.RGB(0, 0, 0), 0.16)
		th.AccentText = ui.Hex("#0f1a2b")
		th.Danger = ui.Hex("#f08a7b")
		th.Selection = th.Accent.Alpha(0.35)
		th.Focus = th.Accent.Alpha(0.50)
	} else {
		th.SurfaceHover = ui.Hex("#f4f3ef")
		th.SurfacePressed = ui.Hex("#e8e7e1")
		th.Border = ui.Hex("#dcdad3")
		th.AccentHover = ui.Hex("#162944")
		th.AccentPressed = colorMix(th.Accent, ui.RGB(0, 0, 0), 0.16)
		th.AccentText = ui.Hex("#ffffff")
		th.Danger = ui.Hex("#a3271b")
		th.Selection = th.Accent.Alpha(0.25)
		th.Focus = th.Accent.Alpha(0.45)
	}
	c.SetTheme(&th)
	return &th
}

func wordDlgRowSelBg(t *ui.Theme) ui.Color {
	if t.Dark {
		return colorMix(t.SurfaceHover, t.SurfacePressed, 0.35)
	}
	return colorMix(t.SurfaceHover, t.SurfacePressed, 0.75)
}

func wordDlgPageHeader(c *ui.Context, title, desc string) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(18, 22, 14, 22).Gap(4).Shrink(0).Children(func() {
		ui.Text(c, title).Font(settingsTitleFont).FontSize(20).FontWeight(600).LineHeight(1.3).TextColor(t.Text)
		if desc != "" {
			ui.Text(c, desc).FontSize(12).LineHeight(1.42).TextColor(t.TextMuted)
		}
	})
	ui.Box(c).FillWidth().Height(1).Background(settingsRuleColor(t))
}

func wordDlgKeycap(c *ui.Context, t *ui.Theme, label string) {
	ui.Box(c).Padding(1, 6).Radius(4).Background(t.Background).Border(1, t.Border).
		AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
}

func wordDlgPill(c *ui.Context, label string, bg, fg ui.Color) {
	ui.Box(c).Padding(2, 8).Radius(999).Background(bg).
		AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(fg).SingleLine()
	})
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
		if ui.Button(c.Key("word-dlg-cancel"), tr("取消")).Clicked() {
			onCancel()
		}
		if ui.PrimaryButton(c.Key("word-dlg-ok"), tr("好")).Clicked() {
			onOK()
		}
	})
}
