package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	barAxisNone = iota
	barAxisV
	barAxisH
)

const (
	readerScrollbarTrackWidth float32 = 14
	readerScrollbarThumbWidth float32 = 6
	readerScrollbarMinLength  float32 = 32
)

func readerScrollbarLayoutStyle() ui.ScrollbarStyle {
	return ui.ScrollbarStyle{
		TrackWidth: readerScrollbarTrackWidth,
		ThumbWidth: readerScrollbarThumbWidth,
		Radius:     readerScrollbarThumbWidth / 2,
		MinLength:  readerScrollbarMinLength,
	}
}

func (r *nativeReader) canvasDark(t *ui.Theme) bool {
	if r.pageTheme != nil {
		return luma(r.pageTheme.Background) < 128
	}
	return t != nil && t.Dark
}

func (r *nativeReader) scrollbarStyle(t *ui.Theme, showTrack bool) ui.ScrollbarStyle {
	st := readerScrollbarLayoutStyle()
	if r.canvasDark(t) {
		st.Thumb = s.RGBA(255, 255, 255, 0.30)
		st.Hover = s.RGBA(255, 255, 255, 0.50)
		st.Active = s.RGBA(255, 255, 255, 0.65)
		if showTrack {
			st.Track = s.RGBA(255, 255, 255, 0.06)
		}
		return st
	}
	st.Thumb = s.RGBA(0, 0, 0, 0.28)
	st.Hover = s.RGBA(0, 0, 0, 0.48)
	st.Active = s.RGBA(0, 0, 0, 0.62)
	if showTrack {
		st.Track = s.RGBA(0, 0, 0, 0.04)
	}
	return st
}

func (r *nativeReader) scrollbars(box ui.Rect, style ui.ScrollbarStyle) (v, h ui.Scrollbar, hasV, hasH bool) {
	if r.layout == nil || box.W <= 0 || box.H <= 0 {
		return v, h, false, false
	}
	v = ui.Scrollbar{
		Box:     box,
		View:    box.H,
		Content: r.layout.Height,
		Offset:  r.scroll,
		Style:   style,
	}
	h = ui.Scrollbar{
		Box:        box,
		Horizontal: true,
		View:       box.W,
		Content:    r.layout.TotalW,
		Offset:     r.scrollX,
		Style:      style,
	}
	hasV = v.Scrolls()
	hasH = h.Scrolls()
	if hasV && hasH {
		v.Box.H = max(0, v.Box.H-style.TrackWidth)
		h.Box.W = max(0, h.Box.W-style.TrackWidth)
	}
	return v, h, hasV, hasH
}

func scrollbarTrackRect(bar ui.Scrollbar) ui.Rect {
	tw := bar.Style.TrackWidth
	if bar.Horizontal {
		return ui.Rect{X: bar.Box.X, Y: bar.Box.Y + bar.Box.H - tw, W: bar.Box.W, H: tw}
	}
	return ui.Rect{X: bar.Box.X + bar.Box.W - tw, Y: bar.Box.Y, W: tw, H: bar.Box.H}
}

func (r *nativeReader) scrollbarAxisAt(x, y float32) (int, ui.Scrollbar) {
	style := readerScrollbarLayoutStyle()
	v, h, hasV, hasH := r.scrollbars(ui.Rect{W: r.viewW, H: r.viewH}, style)
	pt := ui.Point{X: x, Y: y}
	if hasV && scrollbarTrackRect(v).Contains(pt) {
		return barAxisV, v
	}
	if hasH && scrollbarTrackRect(h).Contains(pt) {
		return barAxisH, h
	}
	return barAxisNone, ui.Scrollbar{}
}

func (r *nativeReader) updateScrollbarHover(x, y float32) bool {
	axis, _ := r.scrollbarAxisAt(x, y)
	if axis == r.barHover {
		return false
	}
	r.barHover = axis
	return true
}

func (r *nativeReader) scrollbarPointerDown(x, y float32) bool {
	axis, bar := r.scrollbarAxisAt(x, y)
	if axis == barAxisNone {
		return false
	}
	pos := y
	if axis == barAxisH {
		pos = x
	}
	start, length := bar.Thumb()
	r.barDrag = axis
	r.barHover = axis
	if pos >= start && pos <= start+length {
		r.barGrab = pos - start
		return true
	}
	r.barGrab = length / 2
	r.applyScrollbarDrag(axis, bar, pos)
	return true
}

func (r *nativeReader) scrollbarPointerMove(x, y float32) bool {
	if r.barDrag == barAxisNone {
		return false
	}
	style := readerScrollbarLayoutStyle()
	v, h, hasV, hasH := r.scrollbars(ui.Rect{W: r.viewW, H: r.viewH}, style)
	switch r.barDrag {
	case barAxisV:
		if !hasV {
			r.barDrag = barAxisNone
			return true
		}
		r.applyScrollbarDrag(barAxisV, v, y)
	case barAxisH:
		if !hasH {
			r.barDrag = barAxisNone
			return true
		}
		r.applyScrollbarDrag(barAxisH, h, x)
	}
	return true
}

func (r *nativeReader) applyScrollbarDrag(axis int, bar ui.Scrollbar, pos float32) {
	off := bar.OffsetAt(pos - r.barGrab)
	if axis == barAxisH {
		r.scrollX = off
	} else {
		r.scroll = off
	}
	r.clampScroll()
}

func (r *nativeReader) drawScrollbars(p *ui.Painter, rect ui.Rect) {
	t := p.Theme()
	base := readerScrollbarLayoutStyle()
	v, h, hasV, hasH := r.scrollbars(rect, base)
	if !hasV && r.barHover == barAxisV {
		r.barHover = barAxisNone
	}
	if !hasH && r.barHover == barAxisH {
		r.barHover = barAxisNone
	}
	if hasV {
		hov := r.barHover == barAxisV
		drag := r.barDrag == barAxisV
		v.Style = r.scrollbarStyle(t, hov || drag)
		p.Scrollbar(v, ui.ScrollbarState{Hovered: hov, Dragging: drag})
	}
	if hasH {
		hov := r.barHover == barAxisH
		drag := r.barDrag == barAxisH
		h.Style = r.scrollbarStyle(t, hov || drag)
		p.Scrollbar(h, ui.ScrollbarState{Hovered: hov, Dragging: drag})
	}
}
