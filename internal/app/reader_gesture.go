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
	pages := map[int]bool{}
	if r.dragInk {
		pages[r.inkPage] = true
	}
	if r.imgSel {
		pages[r.imgPage] = true
	}
	if r.textDrag.active {
		pages[r.textDrag.page] = true
	}
	if r.noteDrag.active {
		pages[r.noteDrag.page] = true
	}
	if r.imgResize.active {
		pages[r.imgResize.page] = true
	}
	if r.erase.active {
		pages[r.erase.page] = true
	}
	if r.drag {
		for p := range r.sel.Rects {
			pages[p] = true
		}
	}
	r.hasDown = false
	r.downLink = pdfapi.Link{}
	r.barDrag = barAxisNone
	r.barHover = barAxisNone
	r.handDrag = false
	r.dragInk = false
	r.ink = nil
	r.imgSel = false
	r.drag = false
	r.dragMoved = false
	r.sel = nreader.Selection{}
	r.cancelTextDrag()
	r.cancelNoteDrag()
	r.cancelImageResize()
	r.eraserCancel()
	for p := range pages {
		if p >= 0 && p < r.pages {
			r.invalidatePage(p)
		}
	}
}
