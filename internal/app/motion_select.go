package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type selectOptions interface {
	[]string | func() []string
}

var (
	marginSelectTrigger = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6), s.NoShrink(true),
		s.Padding(6, 14), s.Radius(6), s.MinWidth(140),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)
	marginSelectPopup = s.Of(
		s.Padding(4), s.Radius(8), s.Overflow(s.Scroll),
		s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.16)}),
	)
	marginSelectOption = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Padding(4, 8), s.MinHeight(24), s.Radius(5),
		s.Focused(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText)),
	)
	marginSelectArrow = s.Of(s.Width(10), s.Height(10), s.NoShrink(true), s.AlignSelf(s.Center))
	marginSelectHover = s.Of(motionHoverLeave, s.Hover(motionHoverEnter), s.Pressed(motionHoverEnter))
)

func marginSelect[V selectOptions](selected *ui.Signal[string], options V) ui.Element {
	sel := ui.SelectBase(selected)
	b := sel.Trigger.BaseStyle(marginSelectTrigger).Style(marginSelectHover)
	b.Children(func() {
		ui.Text(selected).Style(s.SingleLine(true))
		ui.Box().BaseStyle(marginSelectArrow).Draw(func(p *ui.Painter, r ui.Rect) {
			var path ui.Path
			path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
			p.StrokePath(&path, 1.5, s.Palette.TextMuted)
		})
	})
	sel.Popup(func(panel ui.Element) {
		panel.BaseStyle(marginSelectPopup, s.MinWidth(b.Bounds().W)).Style(motionOverlay)
		var opts []string
		switch v := any(options).(type) {
		case []string:
			opts = v
		case func() []string:
			opts = v()
		}
		for _, o := range opts {
			sel.Item(o).Label(o).BaseStyle(marginSelectOption).Children(func() {
				ui.Text(func() string {
					if selected.Get() == o {
						return "✓"
					}
					return ""
				}).Style(s.Width(12), s.NoShrink(true))
				ui.Text(o)
			})
		}
	})
	return b
}

func marginToolbarSelect[V selectOptions](selected *ui.Signal[string], options V) ui.Element {
	return marginSelect(selected, options)
}
