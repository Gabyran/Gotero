package app

import (
	"context"
	"encoding/json"
	"math"
	"sort"

	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

type noteDrag struct {
	active bool
	key    string
	page   int
	start  nreader.Point
	orig   pdfapi.Rect
	rect   pdfapi.Rect
	moved  bool
}

func noteAt(annots []nreader.Annotation, page int, pt nreader.Point) (nreader.Annotation, bool) {
	for _, a := range annots {
		if a.Page != page || a.Type != nreader.TypeNote || len(a.Rects) == 0 {
			continue
		}
		if textRectHit(a.Rects, pt) {
			return a, true
		}
	}
	return nreader.Annotation{}, false
}

func noteDragRect(orig pdfapi.Rect, from, to nreader.Point, pageW, pageH float32) pdfapi.Rect {
	dx, dy := to.X-from.X, to.Y-from.Y
	w, h := orig.W(), orig.H()
	r := pdfapi.Rect{X0: orig.X0 + dx, Y0: orig.Y0 + dy, X1: orig.X1 + dx, Y1: orig.Y1 + dy}
	r.X0 = wp3bClampF(r.X0, 0, max(0, pageW-w))
	r.X1 = r.X0 + w
	r.Y0 = wp3bClampF(r.Y0, 0, max(0, pageH-h))
	r.Y1 = r.Y0 + h
	return r
}

func notePositionJSON(pos string, page int, rects []pdfapi.Rect, pageH float32) string {
	fields := map[string]json.RawMessage{}
	if pos != "" {
		if err := json.Unmarshal([]byte(pos), &fields); err != nil {
			fields = map[string]json.RawMessage{}
		}
	}
	pageRaw, _ := json.Marshal(page)
	fields["pageIndex"] = pageRaw
	pdfRects := nreader.ToPDF(rects, pageH)
	flat := make([][4]float64, 0, len(pdfRects))
	for _, rr := range pdfRects {
		flat = append(flat, [4]float64{roundCoord(rr.X0), roundCoord(rr.Y0), roundCoord(rr.X1), roundCoord(rr.Y1)})
	}
	raw, _ := json.Marshal(flat)
	fields["rects"] = raw
	out, _ := json.Marshal(fields)
	return string(out)
}

func (r *nativeReader) noteDragStart(a nreader.Annotation, pt nreader.Point) {
	if len(a.Rects) == 0 || r.opts.ReadOnly || r.opts.Store == nil || a.External {
		return
	}
	r.noteDrag = noteDrag{active: true, key: a.Key, page: a.Page, start: pt, orig: a.Rects[0], rect: a.Rects[0]}
}

func (r *nativeReader) noteDragMove(pt nreader.Point) {
	d := &r.noteDrag
	pane := r.mainPane()
	if !d.active || pane == nil || pane.layout == nil || d.page < 0 || d.page >= len(pane.layout.Pages) {
		return
	}
	if !d.moved {
		if math.Hypot(float64(pt.X-d.start.X), float64(pt.Y-d.start.Y)) <= float64(r.wp3bGestureSlopPt()) {
			return
		}
		d.moved = true
	}
	box := pane.layout.Pages[d.page]
	d.rect = noteDragRect(d.orig, d.start, pt, box.Points.W, box.Points.H)
}

func (r *nativeReader) cancelNoteDrag() {
	r.noteDrag = noteDrag{}
}

func (r *nativeReader) noteDragCommit() {
	d := r.noteDrag
	r.noteDrag = noteDrag{}
	if !d.active || !d.moved {
		return
	}
	prev := r.annotBefore(d.key)
	for i := range r.annots {
		a := &r.annots[i]
		if a.Key != d.key {
			continue
		}
		a.Rects = []pdfapi.Rect{d.rect}
		a.Position = notePositionJSON(a.Position, a.Page, a.Rects, r.pageH(a.Page))
		a.SortIndex = nreader.SortIndex(a.Page, 0, a.Rects)
		a.DateModified = wp3bIsoNow()
		if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(*a)); err != nil {
			r.status = "保存便签失败: " + err.Error()
			r.wp3bBump()
			return
		}
		sort.SliceStable(r.annots, func(i, j int) bool { return r.annots[i].SortIndex < r.annots[j].SortIndex })
		r.rebuildGroups()
		r.invalidatePage(a.Page)
		r.status = "便签已移动"
		r.annotRecord(prev)
		r.wp3bBump()
		return
	}
}
