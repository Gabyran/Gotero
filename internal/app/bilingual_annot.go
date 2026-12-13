package app

import (
	"math"
	"strings"

	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/pdfreflow"
)

func (d *biDoc) pageH(page int) float32 {
	if d.tab != nil && d.tab.r != nil {
		return d.tab.r.pageH(page)
	}
	if d.doc != nil {
		if sz, err := d.doc.Size(page); err == nil {
			return sz.H
		}
	}
	return 792
}

func (d *biDoc) onAnnotsChanged() {
	d.annotsDirty = true
}

func (d *biDoc) syncAnnotsToPDF() {
	if !d.annotsDirty || d.tab == nil || d.tab.r == nil {
		return
	}
	d.annotsDirty = false
	d.tab.r.loadAnnotations()
}

func (d *biDoc) annotPageOffset(page int, rect pdfapi.Rect, blockIdx, runeIdx int) int {
	if d.tab != nil && d.tab.r != nil && d.tab.r.tl != nil {
		if off := d.tab.r.tl.OffsetOf(page, rect); off > 0 {
			return off
		}
	}
	return blockIdx*1000 + runeIdx
}

func (d *biDoc) annotPosition(parts []flowSelPart) (string, string, string, bool) {
	if d.flow == nil || len(parts) == 0 {
		return "", "", "", false
	}
	blocks := d.flow.blocks()
	if len(parts) == 1 && parts[0].DocStart == parts[0].DocEnd {
		p := parts[0]
		if p.Block < 0 || p.Block >= len(blocks) || p.Block >= len(d.blockRB) {
			return "", "", "", false
		}
		k := d.blockRB[p.Block]
		if k < 0 || k >= len(d.res.Blocks) {
			return "", "", "", false
		}
		fb := blocks[p.Block]
		rb := d.res.Blocks[k]
		rIdx := runeOffsetForUTF16(blockText(fb), max(p.DocStart-fb.Start, 0))
		page, cr, ok := rb.PointAt(rIdx)
		if !ok {
			return "", "", "", false
		}
		cx := cr.X0 + cr.W()/2
		cy := (cr.Y0 + cr.Y1) / 2
		rect := pdfapi.Rect{X0: cx - 11, Y0: cy - 11, X1: cx + 11, Y1: cy + 11}
		rects := []pdfapi.Rect{rect}
		pos := string(nreader.PositionJSON(page, rects, d.pageH(page)))
		off := d.annotPageOffset(page, rect, p.Block, rIdx)
		return pos, nreader.SortIndex(page, off, rects), d.pageLabel(page), true
	}

	var pageRects []pdfreflow.PageRect
	firstBlock, firstRune := 0, 0
	for _, p := range parts {
		if p.Block < 0 || p.Block >= len(blocks) || p.Block >= len(d.blockRB) {
			continue
		}
		k := d.blockRB[p.Block]
		if k < 0 || k >= len(d.res.Blocks) {
			continue
		}
		fb := blocks[p.Block]
		rb := d.res.Blocks[k]
		text := blockText(fb)
		startRune := runeOffsetForUTF16(text, max(p.DocStart-fb.Start, 0))
		endRune := runeOffsetForUTF16(text, max(p.DocEnd-fb.Start, 0))
		if endRune <= startRune {
			continue
		}
		prs := rb.RectsForRange(startRune, endRune)
		if len(prs) > 0 && len(pageRects) == 0 {
			firstBlock, firstRune = p.Block, startRune
		}
		pageRects = append(pageRects, prs...)
	}
	if len(pageRects) == 0 {
		return "", "", "", false
	}
	page := pageRects[0].Page
	rects := make([]pdfapi.Rect, 0, len(pageRects))
	for _, pr := range pageRects {
		if pr.Page == page {
			rects = append(rects, pr.Rect)
		}
	}
	if len(rects) == 0 {
		return "", "", "", false
	}
	pos := string(nreader.PositionJSON(page, rects, d.pageH(page)))
	off := d.annotPageOffset(page, rects[0], firstBlock, firstRune)
	return pos, nreader.SortIndex(page, off, rects), d.pageLabel(page), true
}

func (d *biDoc) parseAnnotPosition(a *flowAnnot) (int, []pdfapi.Rect, bool) {
	raw := strings.TrimSpace(a.Raw)
	if raw == "" {
		return 0, nil, false
	}
	if a.Type == nreader.TypeInk {
		page, _, err := nreader.ParseInkPosition(raw, 0)
		if err != nil {
			return 0, nil, false
		}
		page, paths, err := nreader.ParseInkPosition(raw, d.pageH(page))
		if err != nil || len(paths) == 0 {
			return 0, nil, false
		}
		bounds := (nreader.Annotation{Paths: paths}).InkBounds()
		if bounds.Empty() {
			return 0, nil, false
		}
		return page, []pdfapi.Rect{bounds}, true
	}
	if a.Type == nreader.TypeText {
		tp, err := nreader.ParseTextPosition(raw, 0)
		if err != nil {
			return 0, nil, false
		}
		tp, err = nreader.ParseTextPosition(raw, d.pageH(tp.Page))
		if err != nil || len(tp.Rects) == 0 {
			return 0, nil, false
		}
		return tp.Page, tp.Rects, true
	}
	page, rects, err := nreader.ParsePosition(raw, 0)
	if err != nil || len(rects) == 0 {
		return 0, nil, false
	}
	page, rects, err = nreader.ParsePosition(raw, d.pageH(page))
	if err != nil || len(rects) == 0 {
		return 0, nil, false
	}
	return page, rects, true
}

func (d *biDoc) resolveAnnot(a *flowAnnot) (int, int, int, bool) {
	if d.flow == nil || len(d.blockRB) == 0 {
		return 0, 0, 0, false
	}
	page, rects, ok := d.parseAnnotPosition(a)
	if !ok || len(rects) == 0 {
		return 0, 0, 0, false
	}
	blocks := d.flow.blocks()
	if len(blocks) == 0 {
		return 0, 0, 0, false
	}

	if a.Type == nreader.TypeNote {
		r := rects[0]
		cx, cy := (r.X0+r.X1)/2, (r.Y0+r.Y1)/2
		bestBlock, bestRune := -1, 0
		bestDist := float32(math.MaxFloat32)
		for bi, k := range d.blockRB {
			if bi >= len(blocks) || k < 0 || k >= len(d.res.Blocks) {
				continue
			}
			rIdx, dist, found := d.res.Blocks[k].CaretForPoint(page, cx, cy)
			if found && dist < bestDist {
				bestDist = dist
				bestBlock = bi
				bestRune = rIdx
			}
		}
		if bestBlock < 0 {
			return 0, 0, 0, false
		}
		fb := blocks[bestBlock]
		off := fb.Start + runeOffsetToUTF16(blockText(fb), bestRune)
		return off, off, bestBlock, true
	}

	if a.Type == nreader.TypeHighlight || a.Type == nreader.TypeUnderline {
		matched := false
		minStart, maxEnd, firstBlock := 0, 0, -1
		for bi, k := range d.blockRB {
			if bi >= len(blocks) || k < 0 || k >= len(d.res.Blocks) {
				continue
			}
			lo, hi, hit := d.res.Blocks[k].RangeForRects(page, rects)
			if !hit || hi <= lo {
				continue
			}
			fb := blocks[bi]
			txt := blockText(fb)
			ds := fb.Start + runeOffsetToUTF16(txt, lo)
			de := fb.Start + runeOffsetToUTF16(txt, hi)
			if de <= ds {
				continue
			}
			if !matched {
				minStart, maxEnd, firstBlock, matched = ds, de, bi, true
			} else {
				if ds < minStart {
					minStart = ds
				}
				if de > maxEnd {
					maxEnd = de
				}
				if bi < firstBlock {
					firstBlock = bi
				}
			}
		}
		if matched {
			return minStart, maxEnd, firstBlock, true
		}
		if needle := strings.TrimSpace(collapseSpace(a.Text)); needle != "" {
			for bi, k := range d.blockRB {
				if bi >= len(blocks) || k < 0 || k >= len(d.res.Blocks) {
					continue
				}
				if !biBlockOnPage(d.res.Blocks[k], page) {
					continue
				}
				fb := blocks[bi]
				txt := blockText(fb)
				idx := strings.Index(txt, needle)
				if idx < 0 {
					continue
				}
				ds := fb.Start + utf16LenString(txt[:idx])
				de := ds + utf16LenString(needle)
				return ds, de, bi, true
			}
		}
		return 0, 0, 0, false
	}

	target := rects[0]
	for _, r := range rects[1:] {
		target = target.Union(r)
	}
	cx, cy := (target.X0+target.X1)/2, (target.Y0+target.Y1)/2
	bestBlock := -1
	bestScore := float32(math.MaxFloat32)
	for bi, k := range d.blockRB {
		if bi >= len(blocks) || k < 0 || k >= len(d.res.Blocks) {
			continue
		}
		rb := d.res.Blocks[k]
		if !biBlockOnPage(rb, page) || rb.Rect.Empty() {
			continue
		}
		score := biRectDist(cx, cy, rb.Rect)
		if a.Type == nreader.TypeImage && (rb.Kind == pdfreflow.Figure || rb.Kind == pdfreflow.Table || rb.Kind == pdfreflow.Formula) {
			score -= 20
		}
		if bestBlock < 0 || score < bestScore {
			bestScore = score
			bestBlock = bi
		}
	}
	if bestBlock < 0 {
		return 0, 0, 0, false
	}
	fb := blocks[bestBlock]
	return fb.Start, fb.Start, bestBlock, true
}

func biBlockOnPage(rb pdfreflow.Block, page int) bool {
	if rb.Page == page {
		return true
	}
	for _, sp := range rb.Spans {
		if sp.Page == page {
			return true
		}
	}
	return false
}

func biRectDist(x, y float32, r pdfapi.Rect) float32 {
	var dx, dy float32
	if x < r.X0 {
		dx = r.X0 - x
	} else if x > r.X1 {
		dx = x - r.X1
	}
	if y < r.Y0 {
		dy = r.Y0 - y
	} else if y > r.Y1 {
		dy = y - r.Y1
	}
	return float32(math.Hypot(float64(dx), float64(dy)))
}
