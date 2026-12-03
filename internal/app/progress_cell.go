package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

func (a *App) progressCell(c *ui.Context, t *ui.Theme, id int64, on bool) {
	e := a.progressOf(id)
	if e.Pct <= 0 {
		return
	}
	fill, track, num := t.Accent, t.Border, t.TextMuted
	if e.Pct >= 100 {
		fill = t.Success
	}
	if on {
		fill, track, num = t.AccentText, t.AccentText.Alpha(0.32), t.AccentText
	}
	hint := progressHint(e)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Tooltip(hint).Label(tr("阅读进度 ") + hint).Children(func() {
		bar := ui.Box(c).Width(progressBarWidth).Height(progressBarHeight).
			Radius(progressBarHeight / 2).Background(track).Shrink(0)
		bar.Children(func() {
			ui.Box(c).Absolute().Left(0).Top(0).Height(progressBarHeight).
				Radius(progressBarHeight / 2).WidthPercent(float32(e.Pct)).Background(fill)
		})
		ui.Text(c, fmt.Sprintf("%d%%", e.Pct)).FontSize(10).TextColor(num).Shrink(0).SingleLine()
	})
}

func (a *App) progressStrip(c *ui.Context, pct int, color, track ui.Color) {
	strip := ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(progressTitleHeight)
	if track != ui.Transparent {
		strip.Background(track)
	}
	width := strip.Bounds().W * float32(clampInt(pct, 0, 100)) / 100
	if width <= 0 {
		return
	}
	ui.Box(c).Absolute().Left(0).Bottom(0).Height(progressTitleHeight).Width(width).Background(color)
}

func (a *App) titleText(c *ui.Context, t *ui.Theme, id int64, title string, color ui.Color, on bool) {
	e := a.progressOf(id)
	hint := ""
	if heat := a.heatOf(id); heat.Secs > 0 {
		if d, ok := a.heatDetailOf(id); ok {
			hint = heatHint(d)
		}
	}
	if !a.progressTitleEnabled() || e.Pct <= 0 {
		txt := ui.Text(c, title).TextColor(color).SingleLine()
		if hint != "" {
			txt.Tooltip(hint)
		}
		return
	}
	fill := t.Accent
	if e.Pct >= 100 {
		fill = t.Success
	}
	if on {
		fill = t.AccentText
	}
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Justify(ui.Center).Tooltip(hint).Children(func() {
		txt := ui.Text(c, title).TextColor(color).SingleLine()
		width := txt.Bounds().W * float32(e.Pct) / 100
		if width <= 0 {
			return
		}
		ui.Box(c).Height(progressTitleHeight).Width(width).Background(fill)
	})
}

func (a *App) tabProgressLine(c *ui.Context, t *ui.Theme, id int64) {
	e, ok := a.tabProgress(id)
	if !ok {
		return
	}
	color := t.Accent
	if e.Pct >= 100 {
		color = t.Success
	}
	a.progressStrip(c, e.Pct, color, ui.Transparent)
}
