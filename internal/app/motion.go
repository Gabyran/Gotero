package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	motionHoverOut = 150 * time.Millisecond
	motionScaleIn  = 0.98
)

var motionSpring = ui.Animation{Spring: ui.SpringOptions{Stiffness: 2500, Damping: 100, Mass: 1}}

var motionOverlay = ui.ElementTransition{
	Animation: &motionSpring,
	Enter:     &ui.Motion{Opacity: 0, Scale: motionScaleIn},
	Exit:      &ui.Motion{Opacity: 0, Scale: motionScaleIn},
}

var motionDim = ui.ElementTransition{
	Animation: &motionSpring,
	Enter:     &ui.Motion{Opacity: 0},
	Exit:      &ui.Motion{Opacity: 0},
}

func hoverFade(e ui.Element, hovered bool) ui.Element {
	d := motionHoverOut
	if hovered {
		d = -1
	}
	return e.Transition(ui.ElementTransition{Colors: true, Duration: d, Ease: ui.EaseOut})
}

type (
	dimKey   struct{ open *bool }
	alertKey struct{ open *bool }
)

const motionDimAlpha = 0.4

func overlayDim(c *ui.Context, open *bool, alpha float32) {
	if !*open {
		return
	}
	ui.Overlay(c, func() {
		ui.Box(c.Key(dimKey{open})).Absolute().Left(0).Top(0).Right(0).Bottom(0).
			Background(ui.RGBA(0, 0, 0, alpha)).IgnoreInput(true).AccessHidden(true).
			Transition(motionDim)
	})
}

func marginDialog(c *ui.Context, open *bool, dim float32, fn func(back, panel ui.Element)) ui.Element {
	overlayDim(c, open, dim)
	return ui.DialogBase(c, open, func(back, panel ui.Element) {
		back.Transition(motionOverlay)
		fn(back, panel)
	})
}

func marginModal(c *ui.Context, open *bool, fn func()) ui.Element {
	t := c.Theme()
	w, h := c.Size()
	return marginDialog(c, open, motionDimAlpha, func(_, panel ui.Element) {
		panel.Padding(t.Space(5)).Gap(t.Space(3)).Radius(t.Space(2.5)).Background(t.Background).
			MaxWidth(w-t.Space(10)).MaxHeight(h-t.Space(10)).
			Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, 0.3))
		fn()
	})
}

func marginAlert(c *ui.Context, open *bool, title, message string, buttons ...string) int {
	bs := make([]ui.AlertButton, len(buttons))
	for i, label := range buttons {
		bs[i].Label = label
	}
	return marginAlertWith(c, open, title, message, bs...)
}

func marginAlertWith(c *ui.Context, open *bool, title, message string, buttons ...ui.AlertButton) int {
	if !*open {
		return -1
	}
	t := c.Theme()
	w, _ := c.Size()
	def := -1
	for i, b := range buttons {
		if !b.Destructive {
			def = i
		}
	}
	chosen, dismissed := -1, false
	overlayDim(c, open, motionDimAlpha)
	ui.Overlay(c, func() {
		back := ui.Box(c.Key(alertKey{open})).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().Modal().Transition(motionOverlay)
		dismissed = back.OverlayShortcut(0, ui.KeyEscape)
		back.Children(func() {
			room := w - t.Space(10)
			panel := ui.Column(c).MinWidth(min(t.Space(75), room)).MaxWidth(room).Padding(t.Space(5)).Gap(t.Space(3)).
				Radius(t.Space(2.5)).Background(t.Background).Role(ui.RoleAlertDialog).Label(title).Description(message).
				Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, 0.3))
			if def < 0 && len(buttons) > 0 {
				panel.Focusable().TabStop(false).FocusRing(false).AutoFocus()
			}
			panel.Children(func() {
				ui.Text(c, title).Bold().FontSize(t.FontSize + 1).Width(0).MinWidthPercent(100)
				if message != "" {
					ui.Text(c, message).TextColor(t.TextMuted).Width(0).MinWidthPercent(100)
				}
				ui.Row(c).Wrap().Gap(t.Space(2)).Justify(ui.End).Margin(t.Space(2), 0, 0, 0).Children(func() {
					for i, button := range buttons {
						var b ui.Element
						switch {
						case i == def:
							b = ui.PrimaryButton(c, button.Label).AutoFocus()
						case button.Destructive:
							b = ui.Button(c, button.Label).TextColor(t.Danger)
						default:
							b = ui.Button(c, button.Label)
						}
						b.MaxWidthPercent(100)
						if b.Clicked() {
							chosen = i
						}
					}
				})
			})
		})
	})
	if dismissed && chosen < 0 {
		chosen = ui.AlertDismissed
	}
	if chosen != -1 {
		*open = false
	}
	return chosen
}

func marginPopoverBase(c *ui.Context, anchor ui.Element, open *bool, fn func(panel ui.Element)) ui.Element {
	return ui.PopoverBase(c, anchor, open, func(panel ui.Element) {
		panel.AttachedOrigin().Transition(motionOverlay)
		fn(panel)
	})
}

func marginPopover(c *ui.Context, anchor ui.Element, open *bool, fn func()) ui.Element {
	t := c.Theme()
	return marginPopoverBase(c, anchor, open, func(panel ui.Element) {
		panel.MinWidth(anchor.Bounds().W).
			Margin(t.Space(1), 0, 0, 0).Padding(t.Space(1)).Radius(t.Radius+2).Background(t.Background).Border(1, t.Border).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18))
		fn()
	})
}
