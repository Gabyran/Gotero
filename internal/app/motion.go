package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	motionHoverOut = 150 * time.Millisecond
	motionScaleIn  = 0.98
	motionDimAlpha = 0.4
)

var motionSpring = ui.Animation{Spring: ui.SpringOptions{Stiffness: 2500, Damping: 100, Mass: 1}}

var motionOverlay = s.Of(
	ui.Animate(&ui.Transition{Animation: motionSpring, Opacity: true, Pose: true}),
	s.Enter(s.Opacity(0), s.Scale(motionScaleIn)),
	s.Exit(s.Opacity(0), s.Scale(motionScaleIn)),
)

var (
	motionHoverLeave = ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: motionHoverOut, Ease: ui.EaseOut}})
	motionHoverEnter = ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: -1}})
)

type biSegPillMatch struct{ key string }

var (
	biModeSpring    = ui.Animation{Spring: ui.SpringOptions{Duration: 280 * time.Millisecond}}
	biSegPillSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond}}
	biZoomAnim      = ui.Animation{Duration: 360 * time.Millisecond, Ease: ui.EaseOut}

	biPDFZoomTransition = s.Of(
		s.Origin(0.5, 0.24),
		ui.Animate(&ui.Transition{
			Animation:    biZoomAnim,
			Opacity:      true,
			Pose:         true,
			ExitDuration: 380 * time.Millisecond,
			ExitEase:     ui.EaseOut,
		}),
		s.Enter(s.Opacity(0), s.Scale(1.26)),
		s.Exit(s.Scale(1.26)),
	)

	biReflowZoomTransition = s.Of(
		s.Origin(0.5, 0.24),
		ui.Animate(&ui.Transition{
			Animation:    biZoomAnim,
			Opacity:      true,
			Pose:         true,
			ExitDuration: 380 * time.Millisecond,
			ExitEase:     ui.EaseOut,
		}),
		s.Enter(s.Opacity(0), s.Scale(0.79)),
		s.Exit(s.Scale(0.79)),
	)

	biCardTransition = s.Of(
		ui.Animate(&ui.Transition{
			Animation:    biModeSpring,
			Opacity:      true,
			Pose:         true,
			ClipInset:    true,
			ExitDuration: 180 * time.Millisecond,
			ExitEase:     ui.EaseOut,
		}),
		s.Enter(s.Opacity(0), s.Y(-8), s.ClipInset(s.Inset{Bottom: 100, Percent: true})),
		s.Exit(s.Opacity(0), s.Y(-6), s.ClipInset(s.Inset{Bottom: 100, Percent: true})),
	)

	biStripTransition = s.Of(
		ui.Animate(&ui.Transition{
			Animation:    ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut},
			Opacity:      true,
			Pose:         true,
			Height:       true,
			ExitDuration: 150 * time.Millisecond,
			ExitEase:     ui.EaseOut,
		}),
		s.Enter(s.Opacity(0), s.Height(0), s.Y(-6)),
		s.Exit(s.Opacity(0), s.Height(0), s.Y(-6)),
	)

	biBlockPosTransition = ui.Animate(&ui.Transition{
		Animation: biModeSpring,
		Position:  true,
	})
)

func hoverFade(hover ...s.Attr) s.Attr {
	return s.Of(motionHoverLeave, s.Hover(s.Of(hover...), motionHoverEnter))
}

func marginDialog(open *ui.Signal[bool], dim float32, fn func(back, panel ui.Element)) {
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(s.Background(s.RGBA(0, 0, 0, dim)))
		panel.Style(motionOverlay)
		fn(back, panel)
	})
}

func marginModalStyle(c *ui.Context) s.Attr {
	size := c.Size()
	return s.Dynamic(func() s.Attr {
		t, sz := c.Theme(), size.Get()
		return s.Of(
			s.Padding(t.Space(5)), s.Gap(t.Space(3)), s.Radius(t.Space(2.5)),
			s.MaxWidth(max(sz.Width-t.Space(10), 0)), s.MaxHeight(max(sz.Height-t.Space(10), 0)),
		)
	})
}

var marginModalLook = s.Of(
	s.Background(s.Palette.Background),
	s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}),
)

func marginModal(open *ui.Signal[bool], fn func()) {
	c := ui.Current()
	marginDialog(open, motionDimAlpha, func(_, panel ui.Element) {
		panel.Style(marginModalLook, marginModalStyle(c))
		fn()
	})
}

func marginAlert(open *ui.Signal[bool], title, message string, buttons ...ui.AlertButton) {
	marginAlertWith(open, func() string { return title }, func() string { return message }, buttons...)
}

func marginAlertWith(open *ui.Signal[bool], title, message func() string, buttons ...ui.AlertButton) {
	c := ui.Current()
	def := -1
	for i, b := range buttons {
		if !b.Destructive {
			def = i
		}
	}
	marginDialog(open, motionDimAlpha, func(_, layer ui.Element) {
		size := c.Size()
		head, body := title(), message()
		layer.Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).
			Role(ui.RoleAlertDialog).Label(head).Description(body)
		panel := ui.Column().Style(marginModalLook, s.Dynamic(func() s.Attr {
			t := c.Theme()
			room := max(size.Get().Width-t.Space(10), 0)
			return s.Of(
				s.MinWidth(min(t.Space(75), room)), s.MaxWidth(room),
				s.Padding(t.Space(5)), s.Gap(t.Space(3)), s.Radius(t.Space(2.5)),
			)
		}))
		if def < 0 && len(buttons) > 0 {
			panel.TabStop(false).FocusRing(false).AutoFocus()
		}
		panel.Children(func() {
			t := themeSnap(c)
			ui.Text(head).Style(s.FontWeight(s.Bold), s.FontSize(t.FontSize+1), s.Width(0), s.MinWidth(s.Percent(100)))
			if body != "" {
				ui.Text(body).Style(s.TextColor(s.Palette.TextMuted), s.Width(0), s.MinWidth(s.Percent(100)))
			}
			ui.Row().Style(s.Wrap(true), s.Gap(t.Space(2)), s.Justify(s.End), s.Margin(t.Space(2), 0, 0, 0)).Children(func() {
				for i, button := range buttons {
					var b ui.Element
					switch {
					case i == def:
						b = ui.PrimaryButton(button.Label).AutoFocus()
					case button.Destructive:
						b = ui.Button(button.Label).Style(s.TextColor(s.Palette.Danger))
					default:
						b = ui.Button(button.Label)
					}
					b.Style(s.MaxWidth(s.Fill)).OnClick(func() {
						open.Set(false)
						if button.OnClick != nil {
							button.OnClick()
						}
					})
				}
			})
		})
	})
}

func marginPopoverBase(anchor ui.Element, open *ui.Signal[bool], fn func(panel ui.Element), place ...ui.Placement) {
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Style(motionOverlay)
		fn(panel)
	}, place...)
}

var marginPopupLook = s.Of(
	s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.18)}),
)

func themeSnap(c *ui.Context) *ui.Theme {
	return ui.Untrack(func() *ui.Theme { return c.Theme() })
}

func marginPopover(anchor ui.Element, open *ui.Signal[bool], fn func()) {
	c := ui.Current()
	offset := themeSnap(c).Space(1)
	marginPopoverBase(anchor, open, func(panel ui.Element) {
		panel.Style(marginPopupLook, s.MinWidth(anchor.Bounds().W), s.Dynamic(func() s.Attr {
			t := c.Theme()
			return s.Of(s.Padding(t.Space(1)), s.Radius(t.Radius+2))
		}))
		fn()
	}, ui.Placement{Offset: offset})
}
