package app

import (
	"context"
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

const inkEraserRadius = 8

const (
	eraserModeElement = iota
	eraserModeStroke
)

const (
	eraseTargetHighlight uint8 = 1 << iota
	eraseTargetUnderline
	eraseTargetInk
	eraseTargetText
	eraseTargetNote
	eraseTargetImage
	eraseTargetAll = eraseTargetHighlight | eraseTargetUnderline | eraseTargetInk | eraseTargetText | eraseTargetNote | eraseTargetImage
)

type eraserCursor struct {
	on   bool
	page int
	pt   nreader.Point
}

type inkEraser struct {
	active  bool
	page    int
	last    nreader.Point
	keys    map[string]bool
	delKeys map[string]bool
	orig    map[string][][]nreader.Point
}

func (r *nativeReader) eraserTargetMask() uint8 {
	if !r.eraserMaskSet {
		return eraseTargetAll
	}
	return r.eraserMask
}

func (r *nativeReader) setEraserTargetMask(mask uint8) {
	r.eraserMask = mask
	r.eraserMaskSet = true
}

func (r *nativeReader) toggleEraserTarget(bit uint8) {
	mask := r.eraserTargetMask()
	if mask&bit != 0 {
		mask &^= bit
	} else {
		mask |= bit
	}
	r.setEraserTargetMask(mask)
}

func eraserTargetBit(kind string) uint8 {
	switch kind {
	case nreader.TypeHighlight:
		return eraseTargetHighlight
	case nreader.TypeUnderline:
		return eraseTargetUnderline
	case nreader.TypeInk:
		return eraseTargetInk
	case nreader.TypeText:
		return eraseTargetText
	case nreader.TypeNote:
		return eraseTargetNote
	case nreader.TypeImage:
		return eraseTargetImage
	}
	return 0
}

func (r *nativeReader) eraserAllows(kind string) bool {
	bit := eraserTargetBit(kind)
	if bit == 0 {
		return false
	}
	return r.eraserTargetMask()&bit != 0
}

func cloneInkPaths(paths [][]nreader.Point) [][]nreader.Point {
	out := make([][]nreader.Point, len(paths))
	for i, path := range paths {
		out[i] = append([]nreader.Point(nil), path...)
	}
	return out
}

func eraseInkPaths(paths [][]nreader.Point, from, to nreader.Point, radius float32) [][]nreader.Point {
	out := make([][]nreader.Point, 0, len(paths))
	for _, path := range paths {
		run := make([]nreader.Point, 0, len(path))
		for _, pt := range path {
			if inkPointTouched(pt, from, to, radius) {
				if len(run) > 1 {
					out = append(out, run)
				}
				run = make([]nreader.Point, 0, len(path))
				continue
			}
			run = append(run, pt)
		}
		if len(run) > 1 {
			out = append(out, run)
		}
	}
	return out
}

func inkPointTouched(pt, from, to nreader.Point, radius float32) bool {
	dx, dy := to.X-from.X, to.Y-from.Y
	if dx == 0 && dy == 0 {
		return math.Hypot(float64(pt.X-from.X), float64(pt.Y-from.Y)) <= float64(radius)
	}
	t := ((pt.X-from.X)*dx + (pt.Y-from.Y)*dy) / (dx*dx + dy*dy)
	t = wp3bClampF(t, 0, 1)
	x, y := from.X+t*dx, from.Y+t*dy
	return math.Hypot(float64(pt.X-x), float64(pt.Y-y)) <= float64(radius)
}

func segsCross(a, b, c, d nreader.Point) bool {
	cross := func(p, q, r nreader.Point) float64 {
		return float64(q.X-p.X)*float64(r.Y-p.Y) - float64(q.Y-p.Y)*float64(r.X-p.X)
	}
	d1, d2 := cross(a, b, c), cross(a, b, d)
	d3, d4 := cross(c, d, a), cross(c, d, b)
	return ((d1 > 0 && d2 < 0) || (d1 < 0 && d2 > 0)) && ((d3 > 0 && d4 < 0) || (d3 < 0 && d4 > 0))
}

func segTouched(a, b, c, d nreader.Point, radius float32) bool {
	if segsCross(a, b, c, d) {
		return true
	}
	return inkPointTouched(a, c, d, radius) ||
		inkPointTouched(b, c, d, radius) ||
		inkPointTouched(c, a, b, radius) ||
		inkPointTouched(d, a, b, radius)
}

func segmentIntersectsRect(from, to nreader.Point, rr pdfapi.Rect, pad float32) bool {
	if rr.X1 < rr.X0 || rr.Y1 < rr.Y0 {
		return false
	}
	x0, y0 := rr.X0-pad, rr.Y0-pad
	x1, y1 := rr.X1+pad, rr.Y1+pad
	if max(from.X, to.X) < x0 || min(from.X, to.X) > x1 || max(from.Y, to.Y) < y0 || min(from.Y, to.Y) > y1 {
		return false
	}
	// Liang-Barsky clip of segment against expanded rect.
	dx, dy := to.X-from.X, to.Y-from.Y
	t0, t1 := float32(0), float32(1)
	clip := func(p, q float32) bool {
		if p == 0 {
			return q >= 0
		}
		r := q / p
		if p < 0 {
			if r > t1 {
				return false
			}
			if r > t0 {
				t0 = r
			}
		} else {
			if r < t0 {
				return false
			}
			if r < t1 {
				t1 = r
			}
		}
		return true
	}
	return clip(-dx, from.X-x0) && clip(dx, x1-from.X) && clip(-dy, from.Y-y0) && clip(dy, y1-from.Y)
}

func eraserHitsAnnotation(a nreader.Annotation, from, to nreader.Point, radius float32) bool {
	if a.Type == nreader.TypeInk {
		rad := radius + inkWidthPoints(a)/2
		for _, path := range a.Paths {
			if len(path) == 1 {
				if inkPointTouched(path[0], from, to, rad) {
					return true
				}
				continue
			}
			for i := 0; i+1 < len(path); i++ {
				if segTouched(path[i], path[i+1], from, to, rad) {
					return true
				}
			}
		}
		return false
	}
	if a.Type == nreader.TypeText {
		for _, rr := range a.Rects {
			c := textRectCenter(rr)
			uf := textUnrotatePoint(from, c, a.Rotation)
			ut := textUnrotatePoint(to, c, a.Rotation)
			if segmentIntersectsRect(uf, ut, rr, radius) {
				return true
			}
		}
		return false
	}
	for _, rr := range a.Rects {
		if segmentIntersectsRect(from, to, rr, radius) {
			return true
		}
	}
	return false
}

func inkPointCount(paths [][]nreader.Point) int {
	n := 0
	for _, path := range paths {
		n += len(path)
	}
	return n
}

func eraserRing(box nreader.PageBox, pt nreader.Point, zoom float32) (ui.Rect, bool) {
	return eraserRingFor(box, pt, zoom, inkEraserRadius)
}

func eraserRingFor(box nreader.PageBox, pt nreader.Point, zoom, radius float32) (ui.Rect, bool) {
	if pt.X < 0 || pt.Y < 0 || pt.X > box.Points.W || pt.Y > box.Points.H {
		return ui.Rect{}, false
	}
	l := nreader.Layout{Zoom: zoom}
	cx, cy := l.DisplayPoint(box, pt.X, pt.Y)
	rad := radius * zoom
	return ui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad}, true
}

func (r *nativeReader) trackEraser(x, y float32) bool {
	prev := r.eraser
	r.eraser = eraserCursor{}
	pane := r.mainPane()
	if pane == nil || pane.layout == nil || r.tool != toolEraser {
		return prev != r.eraser
	}
	cx, cy := x+pane.scrollX, y+pane.scroll
	page := pane.layout.PageAtPoint(cx, cy)
	if page < 0 || page >= len(pane.layout.Pages) {
		return prev != r.eraser
	}
	box := pane.layout.Pages[page]
	if cx < box.X || cx > box.X+box.W || cy < box.Y || cy > box.Y+box.H {
		return prev != r.eraser
	}
	px, py := pane.layout.PagePoint(box, cx-box.X, cy-box.Y)
	pt := nreader.Point{X: px, Y: py}
	if _, ok := eraserRingFor(box, pt, pane.layout.Zoom, r.eraserRadius()); !ok {
		return prev != r.eraser
	}
	r.eraser = eraserCursor{on: true, page: page, pt: pt}
	return prev != r.eraser
}

func (r *nativeReader) eraserStart(page int, pt nreader.Point) {
	if r.opts.ReadOnly {
		r.status = "文档只读"
		r.wp3bBump()
		return
	}
	r.erase = inkEraser{
		active:  true,
		page:    page,
		last:    pt,
		keys:    map[string]bool{},
		delKeys: map[string]bool{},
		orig:    map[string][][]nreader.Point{},
	}
	r.eraseAt(page, pt, pt)
}

func (r *nativeReader) eraserMove(page int, pt nreader.Point) {
	if !r.erase.active || page != r.erase.page {
		return
	}
	r.eraseAt(page, r.erase.last, pt)
	r.erase.last = pt
}

func (r *nativeReader) eraseAt(page int, from, to nreader.Point) {
	if r.eraserMode == eraserModeStroke {
		r.eraseInkAt(page, from, to)
		return
	}
	r.eraseElementsAt(page, from, to)
}

func (r *nativeReader) eraseElementsAt(page int, from, to nreader.Point) {
	rad := r.eraserRadius()
	for i := range r.annots {
		a := &r.annots[i]
		if a.Page != page || a.External || !r.eraserAllows(a.Type) {
			continue
		}
		if r.erase.delKeys[a.Key] {
			continue
		}
		if !eraserHitsAnnotation(*a, from, to, rad) {
			continue
		}
		r.erase.delKeys[a.Key] = true
		if a.Type == nreader.TypeInk && len(a.Paths) > 0 {
			if r.erase.orig != nil {
				if _, ok := r.erase.orig[a.Key]; !ok {
					r.erase.orig[a.Key] = cloneInkPaths(a.Paths)
				}
			}
			a.Paths = nil
		}
	}
}

func (r *nativeReader) eraseInkAt(page int, from, to nreader.Point) {
	for i := range r.annots {
		a := &r.annots[i]
		if a.Page != page || a.Type != nreader.TypeInk || a.External || len(a.Paths) == 0 {
			continue
		}
		paths := eraseInkPaths(a.Paths, from, to, r.eraserRadius())
		if inkPointCount(paths) == inkPointCount(a.Paths) && len(paths) == len(a.Paths) {
			continue
		}
		if r.erase.orig != nil {
			if _, ok := r.erase.orig[a.Key]; !ok {
				r.erase.orig[a.Key] = cloneInkPaths(a.Paths)
			}
		}
		a.Paths = paths
		r.erase.keys[a.Key] = true
	}
}

func (r *nativeReader) eraserCancel() {
	orig := r.erase.orig
	wasActive := r.erase.active
	r.erase = inkEraser{}
	if !wasActive || len(orig) == 0 {
		return
	}
	for i := range r.annots {
		a := &r.annots[i]
		if paths, ok := orig[a.Key]; ok {
			a.Paths = paths
		}
	}
	r.wp3bBump()
}

func (r *nativeReader) eraserCommit() {
	keys := r.erase.keys
	delKeys := r.erase.delKeys
	r.erase = inkEraser{}
	if len(keys) == 0 && len(delKeys) == 0 {
		return
	}
	if r.opts.Store == nil {
		r.status = "没有可写的数据库"
		r.wp3bBump()
		return
	}
	var del []string
	seenDel := map[string]bool{}
	var upd []int
	for i := range r.annots {
		a := &r.annots[i]
		if delKeys[a.Key] {
			if !seenDel[a.Key] {
				seenDel[a.Key] = true
				del = append(del, a.Key)
			}
			continue
		}
		if !keys[a.Key] {
			continue
		}
		if len(a.Paths) == 0 {
			if !seenDel[a.Key] {
				seenDel[a.Key] = true
				del = append(del, a.Key)
			}
			continue
		}
		a.Position = string(inkPositionAfterErase(*a, r.pageH(a.Page)))
		a.DateModified = wp3bIsoNow()
		upd = append(upd, i)
	}
	for _, i := range upd {
		if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(r.annots[i])); err != nil {
			r.status = "保存墨迹失败: " + err.Error()
			r.wp3bBump()
			return
		}
	}
	for _, key := range del {
		r.deleteAnnotation(key)
		if _, ok := r.annotationByKey(key); ok {
			return
		}
	}
	switch {
	case len(del) > 0 && len(upd) > 0:
		r.status = fmt.Sprintf("已擦除墨迹，删掉 %d 条批注", len(del))
	case len(del) > 0:
		r.status = fmt.Sprintf("已擦除 %d 条批注", len(del))
	default:
		r.status = "墨迹已擦除"
	}
	r.wp3bBump()
}

func inkPositionAfterErase(a nreader.Annotation, pageH float32) []byte {
	return inkPositionWidth(a, pageH, inkWidthPoints(a))
}

func roundCoord(v float32) float64 {
	return math.Round(float64(v)*100) / 100
}
