package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) progressCell(t *ui.Theme, id int64, _ bool) {
	e := a.progressOf(id)
	if e.Pct <= 0 {
		return
	}
	fill, track, num := t.Accent, t.Border, t.TextMuted
	if e.Pct >= 100 {
		fill = t.Success
	}
	hint := progressHint(e)
	ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Tooltip(hint).Label(tr("阅读进度 ") + hint).Children(func() {
		bar := ui.Box().Style(s.Width(progressBarWidth), s.Height(progressBarHeight), s.Radius(progressBarHeight/2), s.Background(track), s.NoShrink(true))
		bar.Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Height(progressBarHeight), s.Radius(progressBarHeight/2),
				s.Width(s.Percent(float32(e.Pct))), s.Background(fill))
		})
		ui.Textf("%d%%", e.Pct).Style(s.FontSize(10), s.FontFeatures("tnum"), s.TextColor(num), s.NoShrink(true), s.SingleLine(true))
	})
}

func (a *App) progressStrip(pct int, color, track s.Color) {
	strip := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(progressTitleHeight))
	if track != s.Transparent {
		strip.Style(s.Background(track))
	}
	pct = clampInt(pct, 0, 100)
	if pct <= 0 {
		return
	}
	strip.Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Bottom(0), s.Height(progressTitleHeight), s.Width(s.Percent(float32(pct))), s.Background(color))
	})
}

func (a *App) titleText(t *ui.Theme, id int64, title string, color s.Color, _ bool) {
	e := a.progressOf(id)
	hint := ""
	if heat := a.heatOf(id); heat.Secs > 0 {
		if d, ok := a.heatDetailOf(id); ok {
			hint = heatHint(d)
		}
	}
	if !a.progressTitleEnabled() || e.Pct <= 0 {
		txt := ui.Text(title).Style(s.TextColor(color), s.SingleLine(true))
		if hint != "" {
			txt.Tooltip(hint)
		}
		return
	}
	if pHint := progressHint(e); pHint != "" {
		if hint != "" {
			hint = pHint + " · " + hint
		} else {
			hint = pHint
		}
	}
	fill := t.Accent
	if e.Pct >= 100 {
		fill = t.Success
	}
	col := ui.Column().Style(s.Shrink(1), s.MinWidth(0), s.Justify(s.Center))
	if hint != "" {
		col.Tooltip(hint)
	}
	col.Children(func() {
		txt := ui.Text(title).Style(s.TextColor(color), s.SingleLine(true))
		if hint != "" {
			txt.Tooltip(hint)
		}
		ui.Box().Style(s.Height(progressTitleHeight), s.Width(s.Percent(float32(clampInt(e.Pct, 0, 100)))), s.Background(fill))
	})
}

func (a *App) tabProgressLine(t *ui.Theme, id int64) {
	e, ok := a.tabProgress(id)
	if !ok {
		return
	}
	color := t.Accent
	if e.Pct >= 100 {
		color = t.Success
	}
	a.progressStrip(e.Pct, color, s.Transparent)
}
