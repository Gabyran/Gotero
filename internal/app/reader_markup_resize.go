package app

import (
	"context"
	"math"
	"slices"
	"sort"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

const (
	markupHandleRadius    = 3.5
	markupEdgeOutGrabPx   = 7
	markupEdgeInGrabPx    = 1.5
	markupUnderlineGrabPx = 5
	markupEdgeMinWidth    = 4
)

type markupEdge int

const (
	markupEdgeNone markupEdge = iota
	markupEdgeStart
	markupEdgeEnd
)

type markupResize struct {
	active      bool
	key         string
	kind        string
	edge        markupEdge
	page        int
	startX      float32
	startY      float32
	startPt     nreader.Point
	hasText     bool
	anchor      int
	from        int
	to          int
	origRects   []pdfapi.Rect
	rects       []pdfapi.Rect
	text        string
	moved       bool
	invalidated bool
}

func (r *nativeReader) markupResizeAllowed(a nreader.Annotation) bool {
	if r.opts.ReadOnly || r.opts.Store == nil || a.External || r.hand || r.textEditKey != "" {
		return false
	}
	if !isMarkupType(a.Type) || len(a.Rects) == 0 {
		return false
	}
	switch r.tool {
	case toolSelect:
		return true
	case toolHighlight:
		return a.Type == nreader.TypeHighlight
	case toolUnderline:
		return a.Type == nreader.TypeUnderline
	}
	return false
}

func (r *nativeReader) markupResizeTargets() []nreader.Annotation {
	if r.active == "" || len(r.selectedKeys()) > 1 {
		return nil
	}
	keys := r.cardMemberKeys(r.active)
	var out []nreader.Annotation
	for _, k := range keys {
		a, ok := r.annotationByKey(k)
		if ok && r.markupResizeAllowed(a) {
			out = append(out, a)
		}
	}
	return out
}

func (r *nativeReader) markupOrderedRects(a nreader.Annotation) []pdfapi.Rect {
	if r.markupResize.active && r.markupResize.key == a.Key && len(r.markupResize.rects) > 0 {
		return r.markupResize.rects
	}
	if r.tl != nil {
		if pt, err := r.tl.Page(context.Background(), a.Page); err == nil {
			if from, to, ok := pt.RangeIn(a.Rects); ok {
				rs := pt.RectOf(nreader.Locator{Page: a.Page, Offset: from}, nreader.Locator{Page: a.Page, Offset: to})
				if len(rs) > 0 {
					return rs
				}
			}
		}
	}
	return nreader.MergeLineRects(a.Rects)
}

func (r *nativeReader) markupEdgeSegment(box nreader.PageBox, dst ui.Rect, a nreader.Annotation, rects []pdfapi.Rect, edge markupEdge) (nreader.Point, nreader.Point, nreader.Point, nreader.Point, bool) {
	if r.layout == nil || len(rects) == 0 {
		return nreader.Point{}, nreader.Point{}, nreader.Point{}, nreader.Point{}, false
	}
	var rr pdfapi.Rect
	var px, outStep float32
	switch edge {
	case markupEdgeStart:
		rr = rects[0]
		px = rr.X0
		outStep = -1
	case markupEdgeEnd:
		rr = rects[len(rects)-1]
		px = rr.X1
		outStep = 1
	default:
		return nreader.Point{}, nreader.Point{}, nreader.Point{}, nreader.Point{}, false
	}
	ax, ay := r.layout.DisplayPoint(box, px, rr.Y0)
	bx, by := r.layout.DisplayPoint(box, px, rr.Y1)
	ox, oy := r.layout.DisplayPoint(box, px+outStep, rr.Y0)
	dx, dy := ox-ax, oy-ay
	if l := float32(math.Hypot(float64(dx), float64(dy))); l > 1e-6 {
		dx, dy = dx/l, dy/l
	}
	p0 := nreader.Point{X: dst.X + ax, Y: dst.Y + ay}
	p1 := nreader.Point{X: dst.X + bx, Y: dst.Y + by}
	knob := nreader.Point{X: (p0.X + p1.X) / 2, Y: (p0.Y + p1.Y) / 2}
	if a.Type == nreader.TypeUnderline {
		knob = p1
	}
	return p0, p1, knob, nreader.Point{X: dx, Y: dy}, true
}

func markupEdgeHitDist(x, y float32, p0, p1, knob, outDir nreader.Point, isUnderline bool) (float32, bool) {
	kx, ky := x-knob.X, y-knob.Y
	dk := float32(math.Hypot(float64(kx), float64(ky)))
	kOut := kx*outDir.X + ky*outDir.Y
	if isUnderline {
		if dk <= markupUnderlineGrabPx || (kOut >= 0 && dk <= markupEdgeOutGrabPx) {
			return dk, true
		}
		return 0, false
	}
	if dk <= markupHandleRadius || (kOut >= 0 && dk <= markupEdgeOutGrabPx) {
		return dk, true
	}
	ex, ey := p1.X-p0.X, p1.Y-p0.Y
	segLen := float32(math.Hypot(float64(ex), float64(ey)))
	if segLen <= 1e-6 {
		return 0, false
	}
	rx, ry := x-p0.X, y-p0.Y
	along := (rx*ex + ry*ey) / segLen
	out := rx*outDir.X + ry*outDir.Y
	if along >= -2 && along <= segLen+2 && out >= -markupEdgeInGrabPx && out <= markupEdgeOutGrabPx {
		return pointSegDist(x, y, p0, p1), true
	}
	return 0, false
}

func pointSegDist(px, py float32, p0, p1 nreader.Point) float32 {
	dx, dy := p1.X-p0.X, p1.Y-p0.Y
	len2 := dx*dx + dy*dy
	if len2 <= 1e-6 {
		return float32(math.Hypot(float64(px-p0.X), float64(py-p0.Y)))
	}
	t := ((px-p0.X)*dx + (py-p0.Y)*dy) / len2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	cx := p0.X + t*dx
	cy := p0.Y + t*dy
	return float32(math.Hypot(float64(px-cx), float64(py-cy)))
}

func (r *nativeReader) markupHandleHit(x, y float32) (nreader.Annotation, markupEdge, bool) {
	if r.layout == nil {
		return nreader.Annotation{}, markupEdgeNone, false
	}
	bestDist := float32(markupEdgeOutGrabPx + 1)
	var bestAnnot nreader.Annotation
	bestEdge := markupEdgeNone
	for _, a := range r.markupResizeTargets() {
		if a.Page < 0 || a.Page >= len(r.layout.Pages) {
			continue
		}
		box := r.layout.Pages[a.Page]
		dst := ui.Rect{X: box.X - r.scrollX, Y: box.Y - r.scroll, W: box.W, H: box.H}
		rects := r.markupOrderedRects(a)
		for _, edge := range [2]markupEdge{markupEdgeStart, markupEdgeEnd} {
			p0, p1, knob, outDir, ok := r.markupEdgeSegment(box, dst, a, rects, edge)
			if !ok {
				continue
			}
			d, hit := markupEdgeHitDist(x, y, p0, p1, knob, outDir, a.Type == nreader.TypeUnderline)
			if hit && d < bestDist {
				bestDist = d
				bestAnnot = a
				bestEdge = edge
			}
		}
	}
	return bestAnnot, bestEdge, bestEdge != markupEdgeNone
}

func markupCursorForPage(l *nreader.Layout, page int) style.CursorShape {
	if l != nil && page >= 0 && page < len(l.Pages) && pdfapi.NormalizeRotate(l.Pages[page].Rotate)%180 == 90 {
		return style.CursorResizeNS
	}
	return style.CursorResizeEW
}

func (r *nativeReader) markupResizeCursor() (style.CursorShape, bool) {
	if r.markupResize.active {
		return markupCursorForPage(r.layout, r.markupResize.page), true
	}
	if !r.ptrSet || r.layout == nil || r.hand || r.textEditKey != "" || r.drag || r.handDrag || r.barDrag != barAxisNone {
		return 0, false
	}
	if r.overPopup(r.ptrX, r.ptrY) || r.overAnnotPopup(r.ptrX, r.ptrY) || r.overSizeOverlay(r.ptrX, r.ptrY) {
		return 0, false
	}
	if a, _, ok := r.markupHandleHit(r.ptrX, r.ptrY); ok {
		return markupCursorForPage(r.layout, a.Page), true
	}
	return 0, false
}

func (r *nativeReader) markupPagePoint(page int, x, y float32) (nreader.Point, bool) {
	if r.layout == nil || page < 0 || page >= len(r.layout.Pages) {
		return nreader.Point{}, false
	}
	box := r.layout.Pages[page]
	px, py := r.layout.PagePoint(box, x+r.scrollX-box.X, y+r.scroll-box.Y)
	return nreader.Point{X: px, Y: py}, true
}

func (r *nativeReader) markupResizeStart(a nreader.Annotation, edge markupEdge, x, y float32) {
	pt, ok := r.markupPagePoint(a.Page, x, y)
	if !ok {
		return
	}
	origRects := slices.Clone(r.markupOrderedRects(a))
	st := markupResize{
		active:    true,
		key:       a.Key,
		kind:      a.Type,
		edge:      edge,
		page:      a.Page,
		startX:    x,
		startY:    y,
		startPt:   pt,
		origRects: origRects,
		rects:     slices.Clone(origRects),
		text:      a.Text,
	}
	if r.tl != nil {
		if pageText, err := r.tl.Page(context.Background(), a.Page); err == nil {
			if from, to, ok := pageText.RangeIn(a.Rects); ok {
				st.hasText = true
				st.from = from
				st.to = to
				if edge == markupEdgeStart {
					st.anchor = to
				} else {
					st.anchor = from
				}
			}
		}
	}
	r.markupResize = st
}

func markupNonEmptyFallback(pt *nreader.PageText, anchor int, edge markupEdge) (int, int, bool) {
	n := len(pt.Chars)
	if n == 0 {
		return 0, 0, false
	}
	searchBack := func(start int) (int, int, bool) {
		for i := min(start, n-1); i >= 0; i-- {
			if !unicode.IsSpace(pt.Chars[i].R) && !pt.Chars[i].Rect.Empty() {
				return i, i + 1, true
			}
		}
		return 0, 0, false
	}
	searchFwd := func(start int) (int, int, bool) {
		for i := max(start, 0); i < n; i++ {
			if !unicode.IsSpace(pt.Chars[i].R) && !pt.Chars[i].Rect.Empty() {
				return i, i + 1, true
			}
		}
		return 0, 0, false
	}
	if edge == markupEdgeStart {
		if a, b, ok := searchBack(anchor - 1); ok {
			return a, b, true
		}
		return searchFwd(anchor)
	}
	if a, b, ok := searchFwd(anchor); ok {
		return a, b, true
	}
	return searchBack(anchor - 1)
}

func (r *nativeReader) markupResizeMove(x, y float32) {
	st := &r.markupResize
	if !st.active || r.layout == nil || st.page < 0 || st.page >= len(r.layout.Pages) {
		return
	}
	if !st.moved {
		if math.Hypot(float64(x-st.startX), float64(y-st.startY)) <= gestureSlopPx {
			return
		}
		st.moved = true
	}
	pt, ok := r.markupPagePoint(st.page, x, y)
	if !ok {
		return
	}
	if st.hasText && r.tl != nil {
		if pageText, err := r.tl.Page(context.Background(), st.page); err == nil && len(pageText.Chars) > 0 {
			loc := pageText.HitBoundary(pt.X, pt.Y)
			from, to := pageText.TrimRange(st.anchor, loc.Offset)
			if from >= to {
				if fa, fb, ok := markupNonEmptyFallback(pageText, st.anchor, st.edge); ok {
					from, to = fa, fb
				}
			}
			if from < to {
				if sel, err := r.tl.Select(context.Background(), nreader.Locator{Page: st.page, Offset: from}, nreader.Locator{Page: st.page, Offset: to}); err == nil && !sel.Empty() && len(sel.Rects[st.page]) > 0 {
					st.from, st.to = from, to
					st.rects = sel.Rects[st.page]
					st.text = sel.Text
				}
			}
		}
	} else if len(st.origRects) > 0 {
		box := r.layout.Pages[st.page]
		rects := slices.Clone(st.origRects)
		dx := pt.X - st.startPt.X
		if st.edge == markupEdgeStart {
			rects[0].X0 = clampF(rects[0].X0+dx, 0, max(0, rects[0].X1-markupEdgeMinWidth))
		} else {
			last := len(rects) - 1
			rects[last].X1 = clampF(rects[last].X1+dx, min(box.Points.W, rects[last].X0+markupEdgeMinWidth), box.Points.W)
		}
		st.rects = rects
	}
	if !st.invalidated {
		st.invalidated = true
		r.invalidatePage(st.page)
	}
}

func (r *nativeReader) cancelMarkupResize() {
	st := r.markupResize
	r.markupResize = markupResize{}
	if st.active && st.invalidated {
		r.markPendingMarkup(st.key, st.page)
		r.invalidatePage(st.page)
	}
}

func markupRectsEqual(a, b []pdfapi.Rect) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Abs(float64(a[i].X0-b[i].X0)) > 0.01 ||
			math.Abs(float64(a[i].Y0-b[i].Y0)) > 0.01 ||
			math.Abs(float64(a[i].X1-b[i].X1)) > 0.01 ||
			math.Abs(float64(a[i].Y1-b[i].Y1)) > 0.01 {
			return false
		}
	}
	return true
}

func (r *nativeReader) markupResizeCommit() {
	st := r.markupResize
	r.markupResize = markupResize{}
	if !st.active || !st.moved || len(st.rects) == 0 {
		if st.active && st.invalidated {
			r.markPendingMarkup(st.key, st.page)
			r.invalidatePage(st.page)
		}
		return
	}
	for i := range r.annots {
		a := &r.annots[i]
		if a.Key != st.key {
			continue
		}
		if markupRectsEqual(a.Rects, st.rects) && (!st.hasText || a.Text == st.text) {
			if st.invalidated {
				r.markPendingMarkup(st.key, st.page)
				r.invalidatePage(st.page)
			}
			return
		}
		prev := r.annotBefore(st.key)
		old := cloneAnnotation(*a)
		a.Rects = slices.Clone(st.rects)
		if st.hasText && st.text != "" {
			a.Text = st.text
			r.fillMu.Lock()
			delete(r.filled, a.Key)
			r.fillMu.Unlock()
		}
		a.Position = notePositionJSON(a.Position, a.Page, a.Rects, r.pageH(a.Page))
		a.SortIndex = nreader.SortIndex(a.Page, st.from, a.Rects)
		a.DateModified = wp3bIsoNow()
		if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(*a)); err != nil {
			*a = old
			r.status = "保存批注失败: " + err.Error()
			r.markPendingMarkup(st.key, st.page)
			r.invalidatePage(st.page)
			r.wp3bBump()
			return
		}
		sort.SliceStable(r.annots, func(i, j int) bool {
			if r.annots[i].SortIndex != r.annots[j].SortIndex {
				return r.annots[i].SortIndex < r.annots[j].SortIndex
			}
			return r.annots[i].Key < r.annots[j].Key
		})
		r.rebuildGroups()
		r.markPendingMarkup(st.key, st.page)
		r.invalidatePage(st.page)
		r.status = "批注范围已调整"
		r.annotRecord(prev)
		r.wp3bBump()
		return
	}
}

func (r *nativeReader) drawMarkupHandles(p *ui.Painter, page int, dst ui.Rect, box nreader.PageBox) {
	for _, a := range r.markupResizeTargets() {
		if a.Page != page {
			continue
		}
		rects := r.markupOrderedRects(a)
		col := r.annotationColor(a.Color)
		for _, edge := range [2]markupEdge{markupEdgeStart, markupEdgeEnd} {
			p0, p1, knob, _, ok := r.markupEdgeSegment(box, dst, a, rects, edge)
			if !ok {
				continue
			}
			if a.Type != nreader.TypeUnderline {
				p.Line(p0.X, p0.Y, p1.X, p1.Y, 2, col)
			}
			k := ui.Rect{
				X: knob.X - markupHandleRadius,
				Y: knob.Y - markupHandleRadius,
				W: markupHandleRadius * 2,
				H: markupHandleRadius * 2,
			}
			p.Fill(k, style.RGBA(255, 255, 255, 1), markupHandleRadius)
			p.Border(k, col, 1.5, markupHandleRadius)
		}
	}
}
