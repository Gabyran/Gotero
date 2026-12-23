package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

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

func (a *App) essTap(el ui.Element, id int64, down func(ev ui.InputEvent), tap func(x float32, clicks int)) {
	el.ObserveInput(func(ev ui.InputEvent) {
		if ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.InputPointerDown:
			a.ess.cellDownID = id
			a.ess.cellDownX = ev.X
			a.ess.cellDownY = ev.Y
			a.ess.cellDownClicks = ev.Clicks
			if down != nil {
				down(ev)
			}
		case ui.InputPointerUp:
			downID := a.ess.cellDownID
			a.ess.cellDownID = 0
			if ev.Canceled || downID != id || tap == nil {
				return
			}
			dx, dy := ev.X-a.ess.cellDownX, ev.Y-a.ess.cellDownY
			if dx*dx+dy*dy > gestureSlopPx*gestureSlopPx {
				return
			}
			tap(ev.X, a.ess.cellDownClicks)
		}
	})
}

func (a *App) startRemark(id int64) {
	a.ess.remID = id
	a.ess.remDraft = a.remarkOf(id)
	a.lv().remDraft.Set(a.ess.remDraft)
	a.refreshRows()
}

func (a *App) tagsCell(_ *ui.Theme, id int64, muted s.Color, _ bool) {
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
	row := ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center), s.Shrink(1), s.MinWidth(0)).Tooltip(hint).Label(hint)
	row.Children(func() {
		for _, name := range dots {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(s.Hex(a.tagColor(name))), s.NoShrink(true)).Tooltip(name)
		}
		if len(plain) > 0 {
			ui.Text(strings.Join(plain, ", ")).Style(s.TextColor(muted), s.SingleLine(true))
		}
	})
}

func (a *App) tagTextCell(_ *ui.Theme, id int64, muted s.Color, _ bool) {
	texts := essTagTexts(a.columnExtra(id).Tags)
	if len(texts) == 0 {
		return
	}
	hint := tr("#标签：") + strings.Join(texts, tr("、"))
	ui.Text(strings.Join(texts, "  ")).Style(s.TextColor(muted), s.SingleLine(true)).Tooltip(hint).Label(hint)
}

var (
	essMenuLook  = s.Of(s.Grow(1), s.Padding(spaceTight, spaceGroup), s.Radius(4), hoverFade(s.Background(s.Palette.SurfaceHover)))
	essPanelLook = s.Of(s.Width(150), s.Padding(spaceTight), s.Radius(6), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
)

func (a *App) statusCell(t *ui.Theme, id int64, _ bool) {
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
	open := ui.NewSignal(false)
	hover := ui.NewSignal(false)
	row := ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(20), s.Align(s.Center), s.ZIndex(1)).Tooltip(hint).Label(hint)
	a.cellDrop(row, id)
	row.OnHover(hover.Set)
	a.essTap(row, id, nil, func(float32, int) {
		a.ess.statusFor = id
		open.Set(true)
	})
	row.Children(func() {
		switch {
		case color != "":
			col := s.Hex(color)
			fg := col
			if t.Dark {
				fg = colorMix(col, t.Text, 0.55)
			}
			ui.Row().Style(s.Height(18), s.Padding(0, spaceGroup), s.Radius(5), s.Background(col.Alpha(0.14)), s.Align(s.Center)).Children(func() {
				ui.Text(label).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(fg), s.SingleLine(true))
			})
		case label != "":
			ui.Text(label).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.SingleLine(true))
		default:
			ui.Show(hover, func() {
				ui.Row().Style(s.Height(18), s.Padding(0, spaceTight), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
					ui.Icon(icons.Get("plus")).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.NoShrink(true))
					ui.Text(tr("状态")).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.SingleLine(true))
				})
			})
		}
	})
	ui.Watch(open.Get, func(on, _ bool) { a.ess.statusOpen = on })
	set := func(tag string) func() {
		return func() {
			open.Set(false)
			a.setItemStatus([]int64{id}, tag)
		}
	}
	marginPopoverBase(row, open, func(panel ui.Element) {
		panel.Style(essPanelLook)
		panel.Children(func() {
			ui.Column().Style(s.Gap(0)).Children(func() {
				opts := a.statusOptions()
				if len(opts) == 0 {
					ui.Text(tr("还没有状态标签")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Padding(spaceTight, spaceGroup))
					menuButton(t, tr("建好未读、在读、已读")).OnClick(func() {
						open.Set(false)
						a.statusCreateDefaults()
					})
					return
				}
				for _, o := range opts {
					b := menuButton(t, essStatusLabel(o.Name))
					if o.Name == tag {
						b.Style(s.Background(s.Palette.SurfaceHover))
					}
					b.OnClick(set(o.Name))
				}
				ui.Box().Style(s.Height(1), s.Background(s.Palette.Border), s.Margin(spaceHair, 0))
				menuButton(t, tr("清除状态")).OnClick(set(""))
			})
		})
	})
}

func menuButton(_ *ui.Theme, label string) ui.Element {
	return ui.ButtonBase().Style(essMenuLook).Label(label).Children(func() {
		ui.Text(label).Style(s.FontSize(11.5), s.TextColor(s.Palette.Text), s.SingleLine(true))
	})
}

func (a *App) ratingCell(t *ui.Theme, id int64, _ bool) {
	n := a.ratingOf(id)
	hint := tr("评级：还没评，点星星就能评")
	if n > 0 {
		hint = trf("评级：%s，再点同一颗可以清除", strings.Repeat("★", n))
	}
	hover := ui.NewSignal(false)
	preview := ui.NewSignal(0)
	stars := make([]ui.Element, 0, essRatingMax)
	row := ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(20), s.Gap(spaceLine), s.Align(s.Center), s.ZIndex(1)).Tooltip(hint).Label(hint)
	a.cellDrop(row, id)
	row.OnHover(func(in bool) {
		hover.Set(in)
		if !in {
			preview.Set(0)
		}
	})
	a.essTap(row, id, nil, func(x float32, clicks int) {
		if clicks > 1 {
			return
		}
		x += row.Bounds().X
		for i, star := range stars {
			if r := star.Bounds(); r.W > 0 && x >= r.X && x <= r.X+r.W {
				a.clickRating(id, i+1)
				return
			}
		}
	})
	row.Children(func() {
		for i := 1; i <= essRatingMax; i++ {
			filled := i <= n
			lit := func() bool {
				p := preview.Get()
				return p > 0 && ((p > n && i > n && i <= p) || (p <= n && i <= p))
			}
			star := ui.Text(func() string {
				if filled || lit() {
					return "★"
				}
				return "☆"
			}).Style(s.FontSize(11), s.TextColor(func() s.Color {
				switch {
				case lit():
					return t.Warning
				case filled:
					return t.Text
				}
				return t.TextMuted
			}))
			if !filled {
				star.Hidden(func() bool { return !hover.Get() })
			}
			star.OnHover(func(in bool) {
				if in {
					preview.Set(i)
				} else if preview.Peek() == i {
					preview.Set(0)
				}
			})
			stars = append(stars, star)
		}
	})
}

func (a *App) remarkCell(t *ui.Theme, id int64, on bool) {
	text := a.remarkOf(id)
	if a.ess.remID == id {
		draft := a.lv().remDraft
		done := false
		finish := func(save bool) {
			if done {
				return
			}
			done = true
			a.ess.remDraft = draft.Peek()
			if save {
				a.commitRemark(id)
				return
			}
			a.ess.remID = 0
			a.refreshRows()
		}
		in := ui.TextInputBase(draft).OnTextKey(func(k ui.TextKey) bool {
			switch {
			case k.Mods != 0:
				return false
			case k.Key == ui.KeyEnter:
				finish(true)
			case k.Key == ui.KeyEscape:
				finish(false)
			default:
				return false
			}
			return true
		})
		in.AutoFocus().Label(tr("简记")).Style(s.Grow(1), s.FontSize(11.5)).OnFocus(func(focused bool) {
			if !focused && a.ess.remID == id {
				finish(true)
			}
		})
		return
	}
	hint := tr("简记：双击可以写一句")
	if text != "" {
		hint = trf("简记：%s，双击可以改", text)
	}
	row := ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Center), s.ZIndex(1)).Tooltip(hint).Label(hint)
	a.essTap(row, id, func(ev ui.InputEvent) {
		if ev.Clicks == 2 && a.ess.remID == 0 {
			a.startRemark(id)
		}
	}, nil)
	row.Children(func() {
		switch {
		case text != "":
			ui.Text(text).Style(s.TextColor(t.TextMuted), s.SingleLine(true))
		case on:
			ui.Text(tr("双击写一句")).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.SingleLine(true))
		}
	})
}
