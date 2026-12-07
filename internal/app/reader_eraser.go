package app

import (
	"context"
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

const inkEraserRadius = 8

type eraserCursor struct {
	on   bool
	page int
	pt   nreader.Point
}

type inkEraser struct {
	active bool
	page   int
	last   nreader.Point
	keys   map[string]bool
	orig   map[string][][]nreader.Point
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

func (r *nativeReader) trackEraser(x, y float32) {
	pane := r.mainPane()
	if pane == nil || pane.layout == nil || r.tool != toolEraser {
		r.eraser = eraserCursor{}
		return
	}
	cx, cy := x+pane.scrollX, y+pane.scroll
	page := pane.layout.PageAtPoint(cx, cy)
	if page < 0 || page >= len(pane.layout.Pages) {
		r.eraser = eraserCursor{}
		return
	}
	box := pane.layout.Pages[page]
	if cx < box.X || cx > box.X+box.W || cy < box.Y || cy > box.Y+box.H {
		r.eraser = eraserCursor{}
		return
	}
	px, py := pane.layout.PagePoint(box, cx-box.X, cy-box.Y)
	pt := nreader.Point{X: px, Y: py}
	if _, ok := eraserRingFor(box, pt, pane.layout.Zoom, r.eraserRadius()); !ok {
		r.eraser = eraserCursor{}
		return
	}
	r.eraser = eraserCursor{on: true, page: page, pt: pt}
}

func (r *nativeReader) eraserStart(page int, pt nreader.Point) {
	if r.opts.ReadOnly {
		r.status = "文档只读"
		r.wp3bBump()
		return
	}
	r.erase = inkEraser{
		active: true,
		page:   page,
		last:   pt,
		keys:   map[string]bool{},
		orig:   map[string][][]nreader.Point{},
	}
	r.eraseInkAt(page, pt, pt)
}

func (r *nativeReader) eraserMove(page int, pt nreader.Point) {
	if !r.erase.active || page != r.erase.page {
		return
	}
	r.eraseInkAt(page, r.erase.last, pt)
	r.erase.last = pt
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
	page := r.erase.page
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
	r.invalidatePage(page)
	r.wp3bBump()
}

func (r *nativeReader) eraserCommit() {
	keys := r.erase.keys
	page := r.erase.page
	r.erase = inkEraser{}
	if len(keys) == 0 {
		return
	}
	if r.opts.Store == nil {
		r.status = "没有可写的数据库"
		r.wp3bBump()
		return
	}
	var del []string
	var upd []int
	for i := range r.annots {
		a := &r.annots[i]
		if !keys[a.Key] {
			continue
		}
		if len(a.Paths) == 0 {
			del = append(del, a.Key)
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
	r.invalidatePage(page)
	if len(del) > 0 {
		r.status = fmt.Sprintf("已擦除墨迹，删掉 %d 条批注", len(del))
	} else {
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
