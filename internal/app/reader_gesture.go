package app

import (
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

const gestureSlopPx = 4

func (r *nativeReader) gestureSlopPt() float32 {
	if r.layout == nil || r.layout.Zoom <= 0 {
		return gestureSlopPx
	}
	return gestureSlopPx / r.layout.Zoom
}

func (r *nativeReader) cancelGesture() {
	r.hasDown = false
	r.downLink = pdfapi.Link{}
	r.downAnnotKey = ""
	r.barDrag = barAxisNone
	r.barHover = barAxisNone
	r.handDrag = false
	r.dragInk = false
	r.ink = nil
	r.imgSel = false
	r.drag = false
	r.dragMoved = false
	r.sel = nreader.Selection{}
	r.cancelTextCreate()
	r.cancelTextDrag()
	r.cancelNoteDrag()
	r.cancelImageResize()
	r.cancelMarkupResize()
	r.eraserCancel()
}
