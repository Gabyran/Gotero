package flat

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type color = style.Color

var defaultBlue = style.Hex("#5A76F2")

func rgb(c color) (int, int, int) { return int(c.R), int(c.G), int(c.B) }

func hex(c color) string { r, g, b := rgb(c); return fmt.Sprintf("#%02X%02X%02X", r, g, b) }

func resolveColor(t *ui.Theme, c style.Color) style.Color {
	if c.Themed() {
		if t == nil {
			t = ui.LightTheme()
		}
		return t.Resolve(c)
	}
	return c
}

func resolveOptions(o Options, t *ui.Theme) Options {
	o.Color = resolveColor(t, o.Color)
	o.Light = resolveColor(t, o.Light)
	o.FillColor = resolveColor(t, o.FillColor)
	o.BadgeColor = resolveColor(t, o.BadgeColor)
	return o
}

type Options struct {
	Size float32
	// Color is a line icon's lines (black by default) or a two-tone icon's accent (#5A76F2 by default). ColorFunc, when set, is followed instead.
	Color     style.Color
	ColorFunc func() style.Color
	// Light is the light tone: a two-tone icon's body, and the light parts of a LineDuo line icon. By default it is mixed from Color.
	Light style.Color
	// FillColor is the tone a SolidTint line icon fills its areas with. By default it is mixed from Color.
	FillColor style.Color
	// BadgeColor is the corner badge (a plus, a check, a slash...). By default it takes Color.
	BadgeColor style.Color
	// SemanticBadge inks a line icon's corner badge in its own meaning's color, green for add and red for remove, over BadgeColor.
	SemanticBadge bool
	// Variant is how a line icon is drawn: Outline by default.
	Variant Variant
	// StrokeWidth is a line icon's stroke width: any width above 0, 2 by default.
	StrokeWidth float64
	// Fill is the same as Variant: Fill, kept for older code.
	Fill    bool
	Hovered func() bool
	Still   bool
	Label   string
}

type restCacheKey struct {
	paint   Paint
	variant Variant
	width   float64
	on      bool
}

func (ic *Icon) SVG(o Options, hovered bool) *ui.SVG {
	var p Player
	if o.ColorFunc != nil {
		o.Color = o.ColorFunc()
	}
	p.Set(ic, o.variant(), o.StrokeWidth, hovered, true, time.Time{})
	svg, _ := p.Frame(time.Time{}, ic.paint(resolveOptions(o, nil)))
	return ui.MustParseSVG(svg)
}

func (ic *Icon) View(o Options) ui.Element {
	size := o.Size
	if size <= 0 {
		size = 24
	}
	box := ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true))
	if o.Label != "" {
		box = box.Label(o.Label)
	}
	var p Player
	extHover := false
	if o.Hovered != nil {
		first := true
		ui.Watch(o.Hovered, func(v, _ bool) {
			extHover = v
			if !first {
				box.Repaint()
			}
			first = false
		})
	}
	curColor := o.Color
	if o.ColorFunc != nil {
		first := true
		ui.Watch(o.ColorFunc, func(c, _ style.Color) {
			curColor = c
			if !first {
				box.Repaint()
			}
			first = false
		})
	}
	baseOpts := o
	baseOpts.ColorFunc = nil
	var (
		restKey restCacheKey
		restSVG *ui.SVG
	)
	return box.Draw(func(pt *ui.Painter, r ui.Rect) {
		hovered := extHover || (!o.Still && pt.Hovered())
		now := pt.Now()
		v := baseOpts.variant()
		w := StrokeWidth(baseOpts.StrokeWidth)
		p.Set(ic, v, w, hovered, pt.ReduceMotion(), now)
		cur := baseOpts
		cur.Color = curColor
		paint := ic.paint(resolveOptions(cur, pt.Theme()))
		key := restCacheKey{paint: paint, variant: v, width: w, on: hovered}
		if !p.running && restSVG != nil && restKey == key {
			pt.Image(restSVG, r, ui.Contain)
			return
		}
		svg, more := p.Frame(now, paint)
		if more {
			pt.AnimationFrame()
		}
		parsed := ui.MustParseSVG(svg)
		if !more {
			restKey = key
			restSVG = parsed
		}
		pt.Image(parsed, r, ui.Contain)
	})
}
