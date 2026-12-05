package app

import "github.com/egoist/mygo/ui"

func marginSelect(c *ui.Context, selected *string, options []string) ui.Element {
	return marginSelectWith(c, selected, options, false)
}

func marginToolbarSelect(c *ui.Context, selected *string, options []string) ui.Element {
	return marginSelectWith(c, selected, options, true)
}

func marginSelectWith(c *ui.Context, selected *string, options []string, flat bool) ui.Element {
	t := c.Theme()
	sel := ui.SelectBase(c, selected)
	b := sel.Trigger
	base := t.Surface
	if flat {
		base = ui.Color{}
		b.Padding(t.Space(1.5), t.Space(2.5))
	} else {
		b.Padding(t.Space(1.5), t.Space(3.5))
		if t.Border.A > 0 {
			b.Border(1, t.Border)
		}
	}
	b.Gap(t.Space(1.5)).Radius(t.Radius).TextColor(t.Text).Justify(ui.SpaceBetween).MinWidth(t.Space(35))
	hovered := b.Hovered()
	switch {
	case b.Pressed():
		b.Background(t.SurfacePressed)
	case hovered:
		b.Background(t.SurfaceHover)
	default:
		b.Background(base)
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Text(c, *selected).SingleLine()
		ui.Box(c).Size(t.Space(2.5), t.Space(2.5)).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
			var path ui.Path
			path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
			p.StrokePath(&path, 1.5, t.TextMuted)
		})
	})
	sel.Popup(func(panel ui.Element) {
		panel.AttachedOrigin().Transition(motionOverlay).
			Margin(t.Space(1), 0, 0, 0).Radius(t.Radius+2).Background(t.Background).Border(1, t.Border).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18))
		ui.Scroll(c).Padding(t.Space(1)).ScrollbarInsets(-1).Shrink(1).MinHeight(0).Children(func() {
			for _, opt := range options {
				item := sel.Item(opt).Padding(t.Space(1.5), t.Space(2.5)).Radius(t.Radius)
				switch {
				case item.Highlighted():
					item.Background(t.Accent).TextColor(t.AccentText)
				case opt == *selected:
					item.Background(t.Surface)
				}
				item.Children(func() { ui.Text(c, opt).SingleLine() })
			}
		})
	})
	return b
}
