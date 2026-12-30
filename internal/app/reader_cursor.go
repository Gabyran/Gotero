package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"gotero/internal/nreader"
)

var highlightMultiplyShader = shader.MustCompile(`package main

var Tint vec4
var Dark float

func Fragment(dst vec4, pos vec2) vec4 {
	b := backdropAt(pos)
	a := Tint.a
	if Dark > 0.5 {
		rgb := min(b.rgb+Tint.rgb*a, vec3(1))
		return vec4(rgb, 1)
	}
	rgb := b.rgb*(1-a) + (b.rgb*Tint.rgb)*a
	return vec4(rgb, 1)
}
`)

func (r *nativeReader) drawHighlightFill(p *ui.Painter, dr ui.Rect, col style.Color, radius float32) {
	if dr.W <= 0 || dr.H <= 0 {
		return
	}
	alpha := float32(0.4)
	dark := float32(0)
	if r.darkPage() {
		alpha = 0.3
		dark = 1
	}
	highlightMultiplyShader.Draw(p, dr, shader.Options{
		Uniforms: map[string]any{
			"Tint": col.Alpha(alpha),
			"Dark": dark,
		},
		Radius: radius,
	})
}

type toolCursorState struct {
	on       bool
	page     int
	pt       nreader.Point
	overText bool
}

func (r *nativeReader) hasToolOverlayCursor() bool {
	switch r.tool {
	case toolEraser, toolInk, toolHighlight, toolUnderline:
		return true
	}
	return false
}

func (r *nativeReader) clearHoverCursors() {
	r.eraser = eraserCursor{}
	r.toolCur = toolCursorState{}
	r.markupHover = false
	r.linkHover = false
}

func (r *nativeReader) trackToolCursor(x, y float32) bool {
	prevCur := r.toolCur
	prevEraser := r.eraser
	if r.layout == nil || r.hand || r.textEditKey != "" {
		r.toolCur = toolCursorState{}
		r.eraser = eraserCursor{}
		return prevCur != r.toolCur || prevEraser != r.eraser
	}
	if axis, _ := r.scrollbarAxisAt(x, y); axis != barAxisNone || r.overPopup(x, y) || r.overAnnotPopup(x, y) || r.overSizeOverlay(x, y) {
		r.toolCur = toolCursorState{}
		r.eraser = eraserCursor{}
		return prevCur != r.toolCur || prevEraser != r.eraser
	}
	if r.tool == toolEraser {
		r.trackEraser(x, y)
	} else {
		r.eraser = eraserCursor{}
	}
	cx, cy := x+r.scrollX, y+r.scroll
	page := r.layout.PageAtPoint(cx, cy)
	if page < 0 || page >= len(r.layout.Pages) {
		r.toolCur = toolCursorState{}
		return prevCur != r.toolCur || prevEraser != r.eraser
	}
	box := r.layout.Pages[page]
	if cx < box.X || cx > box.X+box.W || cy < box.Y || cy > box.Y+box.H {
		r.toolCur = toolCursorState{}
		return prevCur != r.toolCur || prevEraser != r.eraser
	}
	px, py := r.layout.PagePoint(box, cx-box.X, cy-box.Y)
	pt := nreader.Point{X: px, Y: py}
	overText := false
	switch r.tool {
	case toolHighlight, toolUnderline, toolSelect:
		if text := r.hoverText(page); text != nil {
			overText = text.ContainsPoint(px, py, 2)
		}
	}
	r.toolCur = toolCursorState{on: true, page: page, pt: pt, overText: overText}
	if r.tool == toolEraser {
		return prevEraser != r.eraser
	}
	if r.hasToolOverlayCursor() {
		if (r.tool == toolHighlight || r.tool == toolUnderline) && prevCur.overText && r.toolCur.overText {
			return false
		}
		return prevCur != r.toolCur
	}
	return false
}

func (r *nativeReader) hoverText(page int) *nreader.PageText {
	if r.tl == nil {
		return nil
	}
	if text, ok := r.tl.CachedPage(page); ok {
		return text
	}
	r.tl.Warm(page, r.hoverTextReady)
	return nil
}

func (r *nativeReader) hoverTextReady() {
	r.postUI(&r.hoverTextQueued, func() {
		if !r.ptrSet || r.ptrPane == nil || r.drag || r.handDrag || r.barDrag != barAxisNone {
			return
		}
		r.onPane(r.ptrPane, func() {
			r.afterPointerMove(r.refreshHover(r.ptrX, r.ptrY))
		})
	})
}

func (r *nativeReader) refreshHover(x, y float32) bool {
	hovered := r.updateHoverOnMove(x, y)
	return r.updateColFocusHover(x, y) || hovered
}

func (r *nativeReader) updateMarkupHover() {
	if r.layout == nil || r.hand || r.tool != toolSelect || r.textEditKey != "" || !r.ptrSet || r.drag || r.handDrag || r.barDrag != barAxisNone || r.barHover != barAxisNone {
		r.markupHover = false
		return
	}
	if r.overPopup(r.ptrX, r.ptrY) || r.overAnnotPopup(r.ptrX, r.ptrY) || r.overSizeOverlay(r.ptrX, r.ptrY) {
		r.markupHover = false
		return
	}
	page, pt, ok := r.pagePoint(r.ptrX, r.ptrY)
	if !ok {
		r.markupHover = false
		return
	}
	_, r.markupHover = markupAt(r.annots, page, pt, r.underlineHitPadPt())
}

func (r *nativeReader) canvasCursor() style.CursorShape {
	r.updateLinkHover()
	r.updateMarkupHover()
	switch {
	case r.barDrag != barAxisNone || r.barHover != barAxisNone:
		return style.CursorDefault
	case r.hand && r.handDrag:
		return style.CursorGrabbing
	case r.hand:
		return style.CursorGrab
	case r.linkHover:
		return style.CursorPointer
	}
	if cur, ok := r.textCursor(); ok {
		return cur
	}
	if cur, ok := r.markupResizeCursor(); ok {
		return cur
	}
	switch r.tool {
	case toolHighlight, toolUnderline:
		if r.toolCur.on && r.toolCur.overText {
			return style.CursorText
		}
	case toolInk, toolNote, toolImage:
		if r.toolCur.on {
			return style.CursorCrosshair
		}
	case toolText:
		if r.toolCur.on {
			return style.CursorText
		}
	case toolSelect:
		if r.markupHover {
			return style.CursorPointer
		}
		if r.toolCur.on && r.toolCur.overText {
			return style.CursorText
		}
	}
	return style.CursorDefault
}

func (r *nativeReader) updateHoverOnMove(x, y float32) bool {
	barChanged := r.updateScrollbarHover(x, y)
	overlayChanged := r.trackToolCursor(x, y)
	r.lastCursor = r.canvasCursor()
	return barChanged || overlayChanged
}

func (r *nativeReader) drawToolCursor(p *ui.Painter, page int, dst ui.Rect, box nreader.PageBox) {
	if r.layout == nil || r.hand || r.textEditKey != "" || r.markupResize.active {
		return
	}
	if r.tool == toolEraser {
		if r.eraser.on && r.eraser.page == page {
			if ring, ok := eraserRingFor(box, r.eraser.pt, r.layout.Zoom, r.eraserRadius()); ok {
				p.Border(ui.Rect{X: dst.X + ring.X, Y: dst.Y + ring.Y, W: ring.W, H: ring.H}, style.RGBA(80, 80, 80, 0.85), 1.5, ring.W/2)
			}
		}
		return
	}
	if !r.toolCur.on || r.toolCur.page != page {
		return
	}
	dx, dy := r.layout.DisplayPoint(box, r.toolCur.pt.X, r.toolCur.pt.Y)
	cx, cy := dst.X+dx, dst.Y+dy
	col := r.annotationColor(r.pen)
	switch r.tool {
	case toolInk:
		rad := max(float32(3), r.inkWidthDefault()*r.layout.Zoom/2)
		ring := ui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad}
		p.Fill(ring, col.Alpha(0.32), rad)
		p.Border(ring, col.Alpha(0.9), 1.2, rad)
	case toolHighlight:
		if r.toolCur.overText || r.drag {
			return
		}
		const rad = float32(6.5)
		ring := ui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad}
		r.drawHighlightFill(p, ring, col, rad)
		p.Border(ring, col.Alpha(0.38), 0.8, rad)
	case toolUnderline:
		if r.toolCur.overText || r.drag {
			return
		}
		const rad = float32(4.5)
		ring := ui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad}
		r.drawHighlightFill(p, ring, col, rad)
		p.Fill(ui.Rect{X: cx - 6, Y: cy + rad + 2, W: 12, H: 1.8}, col, 0.9)
	}
}
