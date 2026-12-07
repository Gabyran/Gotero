package app

import (
	"bytes"
	"context"
	"image/png"
	"math"
	"sort"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

const (
	imageMinSize    = 10
	imageHandleHalf = 4
	imageHandleGrab = 7
)

type imgHandle int

const (
	imgHandleNone imgHandle = iota
	imgHandleNW
	imgHandleN
	imgHandleNE
	imgHandleE
	imgHandleSE
	imgHandleS
	imgHandleSW
	imgHandleW
)

type imageResize struct {
	active bool
	key    string
	handle imgHandle
	page   int
	start  nreader.Point
	orig   pdfapi.Rect
	rect   pdfapi.Rect
	moved  bool
}

func imageHandlePoints(dr ui.Rect) [8]nreader.Point {
	midX, midY := dr.X+dr.W/2, dr.Y+dr.H/2
	return [8]nreader.Point{
		{X: dr.X, Y: dr.Y},
		{X: midX, Y: dr.Y},
		{X: dr.X + dr.W, Y: dr.Y},
		{X: dr.X + dr.W, Y: midY},
		{X: dr.X + dr.W, Y: dr.Y + dr.H},
		{X: midX, Y: dr.Y + dr.H},
		{X: dr.X, Y: dr.Y + dr.H},
		{X: dr.X, Y: midY},
	}
}

func imageHandleAt(dr ui.Rect, x, y float32) imgHandle {
	for i, pt := range imageHandlePoints(dr) {
		if float32(math.Abs(float64(x-pt.X))) <= imageHandleGrab && float32(math.Abs(float64(y-pt.Y))) <= imageHandleGrab {
			return imgHandle(i + 1)
		}
	}
	return imgHandleNone
}

func resizeImageRect(orig pdfapi.Rect, h imgHandle, dx, dy, pageW, pageH float32) pdfapi.Rect {
	r := orig
	switch h {
	case imgHandleNone:
		return r
	case imgHandleNW, imgHandleW, imgHandleSW:
		r.X0 = wp3bClampF(orig.X0+dx, 0, max(0, orig.X1-imageMinSize))
	case imgHandleNE, imgHandleE, imgHandleSE:
		r.X1 = wp3bClampF(orig.X1+dx, min(pageW, orig.X0+imageMinSize), pageW)
	}
	switch h {
	case imgHandleNW, imgHandleN, imgHandleNE:
		r.Y0 = wp3bClampF(orig.Y0+dy, 0, max(0, orig.Y1-imageMinSize))
	case imgHandleSW, imgHandleS, imgHandleSE:
		r.Y1 = wp3bClampF(orig.Y1+dy, min(pageH, orig.Y0+imageMinSize), pageH)
	}
	return r
}

func imageAt(annots []nreader.Annotation, page int, pt nreader.Point) (nreader.Annotation, bool) {
	for _, a := range annots {
		if a.Page != page || a.Type != nreader.TypeImage || len(a.Rects) == 0 {
			continue
		}
		if textRectHit(a.Rects, pt) {
			return a, true
		}
	}
	return nreader.Annotation{}, false
}

func (r *nativeReader) imageResizeTarget() (nreader.Annotation, bool) {
	if r.tool != toolSelect || r.active == "" || r.opts.ReadOnly || r.opts.Store == nil {
		return nreader.Annotation{}, false
	}
	a, ok := r.annotationByKey(r.active)
	if !ok || a.Type != nreader.TypeImage || a.External || len(a.Rects) == 0 {
		return nreader.Annotation{}, false
	}
	return a, true
}

func (r *nativeReader) imageDisplayRect(a nreader.Annotation) (ui.Rect, bool) {
	pane := r.mainPane()
	if pane == nil || pane.layout == nil || a.Page < 0 || a.Page >= len(pane.layout.Pages) {
		return ui.Rect{}, false
	}
	box := pane.layout.Pages[a.Page]
	dst := ui.Rect{X: pane.canvasX + box.X - pane.scrollX, Y: pane.canvasY + box.Y - pane.scroll, W: box.W, H: box.H}
	return r.wp3bUIRect(box, dst, a.Rects[0]), true
}

func (r *nativeReader) imageHandleHit(x, y float32) (nreader.Annotation, imgHandle, bool) {
	pane := r.mainPane()
	if pane == nil {
		return nreader.Annotation{}, imgHandleNone, false
	}
	a, ok := r.imageResizeTarget()
	if !ok {
		return nreader.Annotation{}, imgHandleNone, false
	}
	dr, ok := r.imageDisplayRect(a)
	if !ok {
		return nreader.Annotation{}, imgHandleNone, false
	}
	if h := imageHandleAt(dr, x+pane.canvasX, y+pane.canvasY); h != imgHandleNone {
		return a, h, true
	}
	return nreader.Annotation{}, imgHandleNone, false
}

func (r *nativeReader) imageResizeStart(a nreader.Annotation, h imgHandle, page int, pt nreader.Point) {
	r.imgResize = imageResize{active: true, key: a.Key, handle: h, page: page, start: pt, orig: a.Rects[0], rect: a.Rects[0]}
}

func (r *nativeReader) imageResizeMove(pt nreader.Point) {
	st := &r.imgResize
	pane := r.mainPane()
	if !st.active || pane == nil || pane.layout == nil || st.page < 0 || st.page >= len(pane.layout.Pages) {
		return
	}
	if !st.moved {
		if math.Hypot(float64(pt.X-st.start.X), float64(pt.Y-st.start.Y)) <= float64(r.wp3bGestureSlopPt()) {
			return
		}
		st.moved = true
	}
	box := pane.layout.Pages[st.page]
	st.rect = resizeImageRect(st.orig, st.handle, pt.X-st.start.X, pt.Y-st.start.Y, box.Points.W, box.Points.H)
}

func (r *nativeReader) cancelImageResize() {
	r.imgResize = imageResize{}
}

func (r *nativeReader) imageResizeCommit() {
	st := r.imgResize
	r.imgResize = imageResize{}
	if !st.active || !st.moved {
		return
	}
	prev := r.annotBefore(st.key)
	for i := range r.annots {
		a := &r.annots[i]
		if a.Key != st.key {
			continue
		}
		a.Rects = []pdfapi.Rect{st.rect}
		a.Position = notePositionJSON(a.Position, a.Page, a.Rects, r.pageH(a.Page))
		a.SortIndex = nreader.SortIndex(a.Page, 0, a.Rects)
		a.DateModified = wp3bIsoNow()
		if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(*a)); err != nil {
			r.status = "保存图片批注失败: " + err.Error()
			r.wp3bBump()
			return
		}
		if err := r.saveAnnotationImage(a.Key, a.Page, st.rect); err != nil {
			r.status = "图片更新失败: " + err.Error()
			r.wp3bBump()
			return
		}
		sort.SliceStable(r.annots, func(i, j int) bool { return r.annots[i].SortIndex < r.annots[j].SortIndex })
		r.rebuildGroups()
		r.invalidatePage(a.Page)
		r.status = "图片区域已调整"
		r.annotRecord(prev)
		r.wp3bBump()
		return
	}
}

func (r *nativeReader) saveAnnotationImage(key string, page int, rect pdfapi.Rect) error {
	is, ok := r.opts.Store.(imageStore)
	if !ok {
		return nil
	}
	img, err := pdfapi.RenderTo(context.Background(), r.doc, pdfapi.RenderRequest{Page: page, Scale: 2, Area: rect})
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return err
	}
	return is.SaveAnnotationImage(context.Background(), key, buf.Bytes())
}
