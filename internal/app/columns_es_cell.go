package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type essStar struct {
	N    int
	X, W float32
}

func essTagTexts(tags []string) []string {
	var out []string
	for _, name := range tags {
		if !strings.HasPrefix(name, essTagPrefix) {
			continue
		}
		text := strings.TrimSpace(strings.TrimPrefix(name, essTagPrefix))
		if text != "" {
			out = append(out, text)
		}
	}
	return out
}

func (a *App) essStarsLocal(id int64, box ui.Element) {
	origin := box.Bounds().X
	for i := range a.ess.starRects[id] {
		a.ess.starRects[id][i].X -= origin
	}
}

func (a *App) essCellInput(col int, id int64, ev ui.InputEvent) {
	if ev.Kind != ui.InputPointerDown || ev.Button != 0 {
		return
	}
	if col < 0 || col >= len(a.tblCols) {
		return
	}
	switch a.tblCols[col].Kind {
	case essRemarkKind:
		now := time.Now()
		if a.ess.remDownID == id && now.Sub(a.ess.remDownAt) < 400*time.Millisecond && a.ess.remID == 0 {
			a.startRemark(id)
		}
		a.ess.remDownID, a.ess.remDownAt = id, now
	case essStatusKind:
		a.ess.statusFor, a.ess.statusOpen = id, true
		a.invalidate()
	case essRatingKind:
		x := ev.X
		for _, r := range a.ess.starRects[id] {
			if x >= r.X && x <= r.X+r.W {
				a.clickRating(id, r.N)
				return
			}
		}
	}
}

func (a *App) startRemark(id int64) {
	a.ess.remID = id
	a.ess.remDraft = a.remarkOf(id)
	a.ess.remSeen = false
	a.invalidate()
}

func (a *App) tagsCell(c *ui.Context, t *ui.Theme, id int64, muted ui.Color, on bool) {
	tags := a.columnExtra(id).Tags
	if len(tags) == 0 {
		return
	}
	have := make(map[string]bool, len(tags))
	for _, name := range tags {
		have[name] = true
	}
	var dots []string
	for _, col := range a.srch.colors {
		if !have[col.Name] || strings.HasPrefix(col.Name, essTagPrefix) {
			continue
		}
		dots = append(dots, col.Name)
	}
	var plain []string
	for _, name := range tags {
		if strings.HasPrefix(name, essTagPrefix) || a.tagColor(name) != "" {
			continue
		}
		plain = append(plain, name)
	}
	if len(dots) == 0 && len(plain) == 0 {
		return
	}
	shown := append(append([]string{}, dots...), plain...)
	hint := tr("标签：") + strings.Join(shown, tr("、"))
	row := ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(1).MinWidth(0).Tooltip(hint).Label(hint)
	row.Children(func() {
		for _, name := range dots {
			ui.Box(c).Size(8, 8).Radius(4).Background(ui.Hex(a.tagColor(name))).Shrink(0).Tooltip(name)
		}
		if len(plain) > 0 {
			color := muted
			if on {
				color = t.AccentText
			}
			ui.Text(c, strings.Join(plain, ", ")).TextColor(color).SingleLine()
		}
	})
}

func (a *App) tagTextCell(c *ui.Context, t *ui.Theme, id int64, muted ui.Color, on bool) {
	texts := essTagTexts(a.columnExtra(id).Tags)
	if len(texts) == 0 {
		return
	}
	hint := tr("#标签：") + strings.Join(texts, tr("、"))
	color := muted
	if on {
		color = t.AccentText
	}
	ui.Text(c, strings.Join(texts, "  ")).TextColor(color).SingleLine().Tooltip(hint).Label(hint)
}

func (a *App) statusCell(c *ui.Context, t *ui.Theme, id int64, on bool) {
	tag := a.statusTagOf(id)
	label, color := "", ""
	if tag != "" {
		label, color = essStatusLabel(tag), a.tagColor(tag)
	} else {
		label = a.statusDerivedLabel(id)
	}
	hint := tr("状态：还没设，点一下就能选")
	if label != "" {
		hint = trf("状态：%s，点一下可以改", label)
	}
	row := ui.Row(c).Gap(4).AlignItems(ui.Center).Padding(1, 5).Tooltip(hint).Label(hint)
	row.Children(func() {
		text := t.Text
		if on {
			text = t.AccentText
		}
		switch {
		case color != "":
			ui.Box(c).Size(8, 8).Radius(4).Background(ui.Hex(color)).Shrink(0)
			ui.Text(c, label).FontSize(11).TextColor(text).SingleLine()
		case label != "":
			ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
	})
	if !a.ess.statusOpen || a.ess.statusFor != id {
		return
	}
	ui.PopoverBase(c, row, &a.ess.statusOpen, func(panel ui.Element) {
		panel.Width(150).Padding(4).Radius(6).Background(t.Surface).Border(1, t.Border)
		panel.Children(func() {
			ui.Column(c).Gap(1).Children(func() {
				opts := a.statusOptions()
				if len(opts) == 0 {
					ui.Text(c, tr("还没有状态标签")).FontSize(11.5).TextColor(t.TextMuted).Padding(3, 6)
					if menuButton(c, t, tr("建好未读、在读、已读")).Clicked() {
						a.ess.statusOpen = false
						a.afterBuild(func() { a.statusCreateDefaults() })
					}
					return
				}
				for _, o := range opts {
					tag := o.Name
					b := menuButton(c, t, essStatusLabel(tag))
					if tag == a.statusTagOf(id) {
						b.Background(t.SurfaceHover)
					}
					if b.Clicked() {
						a.ess.statusOpen = false
						a.afterBuild(func() { a.setItemStatus([]int64{id}, tag) })
					}
				}
				ui.Box(c).Height(1).Background(t.Border).Margin(2, 0)
				if menuButton(c, t, tr("清除状态")).Clicked() {
					a.ess.statusOpen = false
					a.afterBuild(func() { a.setItemStatus([]int64{id}, "") })
				}
			})
		})
	})
}

func menuButton(c *ui.Context, t *ui.Theme, label string) ui.Element {
	b := ui.ButtonBase(c).Grow(1).Padding(3, 6).Radius(4).Label(label)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(11.5).TextColor(t.Text).SingleLine()
	})
	return b
}

func (a *App) ratingCell(c *ui.Context, t *ui.Theme, id int64, on bool) {
	n := a.ratingOf(id)
	if n == 0 && !on {
		return
	}
	hint := tr("评级：还没评，点星星就能评")
	if n > 0 {
		hint = trf("评级：%s，再点同一颗可以清除", strings.Repeat("★", n))
	}
	row := ui.Row(c).Gap(1).AlignItems(ui.Center).Tooltip(hint).Label(hint)
	if a.ess.starRects == nil {
		a.ess.starRects = map[int64][]essStar{}
	}
	a.ess.starRects[id] = nil
	row.Children(func() {
		for i := 1; i <= essRatingMax; i++ {
			filled := i <= n
			if !filled && !on {
				continue
			}
			text, color := "☆", t.TextMuted
			if filled {
				text, color = "★", t.Accent
				if on {
					color = t.AccentText
				}
			}
			star := ui.Text(c, text).FontSize(11).TextColor(color)
			r := star.Bounds()
			if r.W > 0 {
				a.ess.starRects[id] = append(a.ess.starRects[id], essStar{N: i, X: r.X, W: r.W})
			}
		}
	})
}

func (a *App) remarkCell(c *ui.Context, t *ui.Theme, id int64, on bool) {
	text := a.remarkOf(id)
	if a.ess.remID == id {
		in := ui.TextInputBase(c, &a.ess.remDraft).Grow(1).FontSize(11.5).AutoFocus().Label(tr("简记"))
		if in.Focused() {
			a.ess.remSeen = true
		}
		switch {
		case in.Submitted():
			a.commitRemark(id)
		case in.Shortcut(0, ui.KeyEscape):
			a.ess.remID, a.ess.remSeen = 0, false
			a.invalidate()
		case a.ess.remSeen && !in.Focused():
			a.commitRemark(id)
		}
		return
	}
	hint := tr("简记：双击可以写一句")
	if text != "" {
		hint = trf("简记：%s，双击可以改", text)
	}
	row := ui.Row(c).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).Tooltip(hint).Label(hint)
	row.Children(func() {
		switch {
		case text != "":
			color := t.TextMuted
			if on {
				color = t.AccentText
			}
			ui.Text(c, text).TextColor(color).SingleLine()
		case on:
			ui.Text(c, tr("双击写一句")).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
	})
}
