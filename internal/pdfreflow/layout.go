package pdfreflow

import (
	"math"

	"gotero/internal/pdfapi"
)

// RegionKind mirrors DocLayout-YOLO DocStructBench region classes without
// introducing a package dependency on internal/pdf2zh.
type RegionKind int

const (
	RegionUnknown RegionKind = iota
	RegionTitle
	RegionText
	RegionAbandon
	RegionFigure
	RegionFigureCaption
	RegionTable
	RegionTableCaption
	RegionFormula
	RegionFormulaCaption
)

// LayoutRegion is an optional ML-detected page region in visual PDF coordinates
// (origin top-left, [0..Page.W] x [0..Page.H]).
type LayoutRegion struct {
	Kind RegionKind
	Rect pdfapi.Rect
	Conf float32
}

func rectOverlapFrac(inner, outer pdfapi.Rect) float32 {
	ix0 := max(inner.X0, outer.X0)
	iy0 := max(inner.Y0, outer.Y0)
	ix1 := min(inner.X1, outer.X1)
	iy1 := min(inner.Y1, outer.Y1)
	if ix1 <= ix0 || iy1 <= iy0 {
		return 0
	}
	ia := (ix1 - ix0) * (iy1 - iy0)
	area := inner.W() * inner.H()
	if area <= 0 {
		return 0
	}
	return ia / area
}

func rectCenterInside(inner, outer pdfapi.Rect) bool {
	cx := (inner.X0 + inner.X1) * 0.5
	cy := (inner.Y0 + inner.Y1) * 0.5
	return cx >= outer.X0 && cx <= outer.X1 && cy >= outer.Y0 && cy <= outer.Y1
}

func lineInRegion(l pdfapi.Rect, r pdfapi.Rect) bool {
	return rectCenterInside(l, r) || rectOverlapFrac(l, r) >= 0.45
}

func padClampRect(r pdfapi.Rect, pad, maxW, maxH float32) pdfapi.Rect {
	return pdfapi.Rect{
		X0: max(0, r.X0-pad),
		Y0: max(0, r.Y0-pad),
		X1: min(maxW, r.X1+pad),
		Y1: min(maxH, r.Y1+pad),
	}
}

func rectsCloseVert(a, b pdfapi.Rect, tol float32) bool {
	return a.Y0 <= b.Y1+tol && b.Y0 <= a.Y1+tol
}

// filterAbandonLines drops text lines inside DocLayout-YOLO RegionAbandon boxes
// (running headers, footers, page numbers, margin watermarks).
func filterAbandonLines(lines []Line, regions []LayoutRegion) []Line {
	if len(regions) == 0 {
		return lines
	}
	var abandons []pdfapi.Rect
	for _, r := range regions {
		if r.Kind == RegionAbandon && r.Rect.W() > 0 && r.Rect.H() > 0 {
			abandons = append(abandons, r.Rect)
		}
	}
	if len(abandons) == 0 {
		return lines
	}
	out := make([]Line, 0, len(lines))
	for _, l := range lines {
		dropped := false
		for _, ab := range abandons {
			if lineInRegion(l.Rect, ab) {
				dropped = true
				break
			}
		}
		if !dropped {
			out = append(out, l)
		}
	}
	return out
}

// applyLayoutRegions uses optional DocLayout-YOLO regions to:
//  1. Crop standalone display formulas (+ aligned equation numbers) as Formula
//     blocks and drop their garbled raw math text lines so they are never sent
//     to translation or broken across paragraphs.
//  2. Crop detected figures as Figure blocks and strip internal axis/diagram
//     labels while preserving external captions.
//  3. Prevent caption/title regions from accidentally merging with prose.
//
// It also returns the figure rects already emitted so the rule-based figure
// detector does not double-crop the same figure.
func (b *builder) applyLayoutRegions(pi int, p Page, items []*item, cs colSplit) ([]*item, []pdfapi.Rect) {
	if len(p.Layout) == 0 {
		return items, nil
	}

	var (
		formulas   []pdfapi.Rect
		formCaps   []pdfapi.Rect
		figures    []pdfapi.Rect
		figCaps    []pdfapi.Rect
		tableCaps  []pdfapi.Rect
		usedFormCp []bool
	)
	for _, r := range p.Layout {
		if r.Rect.W() <= 0 || r.Rect.H() <= 0 {
			continue
		}
		switch r.Kind {
		case RegionFormula:
			if r.Rect.W() >= 12 && r.Rect.H() >= 8 {
				formulas = append(formulas, r.Rect)
			}
		case RegionFormulaCaption:
			formCaps = append(formCaps, r.Rect)
		case RegionFigure:
			if r.Rect.W() >= 24 && r.Rect.H() >= 24 {
				figures = append(figures, r.Rect)
			}
		case RegionFigureCaption:
			figCaps = append(figCaps, r.Rect)
		case RegionTableCaption:
			tableCaps = append(tableCaps, r.Rect)
		}
	}
	usedFormCp = make([]bool, len(formCaps))

	var extra []*item

	// 1. Standalone display formulas (merge horizontally aligned equation numbers).
	mergedFormulas := make([]pdfapi.Rect, 0, len(formulas))
	for _, fr := range formulas {
		box := fr
		fMidY := (fr.Y0 + fr.Y1) * 0.5
		for ci, cr := range formCaps {
			if usedFormCp[ci] {
				continue
			}
			cMidY := (cr.Y0 + cr.Y1) * 0.5
			if float32(math.Abs(float64(cMidY-fMidY))) <= max(fr.H()*0.75, 14) {
				box = box.Union(cr)
				usedFormCp[ci] = true
			}
		}
		mergedFormulas = append(mergedFormulas, box)
		padded := padClampRect(box, 3, p.W, p.H)
		blk := &Block{Kind: Formula, Page: pi, Rect: padded}
		extra = append(extra, &item{block: blk, rect: padded, class: cs.classify(padded)})
	}

	// Drop raw text lines inside display formulas and their equation numbers.
	for _, it := range items {
		if it.line == nil || it.drop || it.block != nil {
			continue
		}
		for _, fr := range mergedFormulas {
			if lineInRegion(it.rect, fr) {
				it.drop = true
				break
			}
		}
		if it.drop {
			continue
		}
		for _, cr := range formCaps {
			if lineInRegion(it.rect, cr) {
				it.drop = true
				break
			}
		}
	}

	// 2. Detected figures: drop internal axis/diagram labels (preserve external captions).
	inAnyCaption := func(r pdfapi.Rect) bool {
		for _, c := range figCaps {
			if lineInRegion(r, c) {
				return true
			}
		}
		for _, c := range tableCaps {
			if lineInRegion(r, c) {
				return true
			}
		}
		return false
	}

	emittedFigs := make([]pdfapi.Rect, 0, len(figures))
	for _, fr := range figures {
		padded := padClampRect(fr, 2, p.W, p.H)
		emittedFigs = append(emittedFigs, padded)
		for _, it := range items {
			if it.line == nil || it.drop || it.block != nil {
				continue
			}
			if inAnyCaption(it.rect) {
				continue
			}
			if lineInRegion(it.rect, fr) {
				it.drop = true
			}
		}
		blk := &Block{Kind: Figure, Page: pi, Rect: padded}
		extra = append(extra, &item{block: blk, rect: padded, class: cs.classify(padded)})
	}

	// 3. Emit explicit FigureCaption / TableCaption regions as atomic Caption blocks
	// so they stay cleanly separated from surrounding body paragraphs.
	emitCaps := func(caps []pdfapi.Rect) {
		for _, cr := range caps {
			var capItems []*item
			var box pdfapi.Rect
			for _, it := range items {
				if it.line == nil || it.drop || it.block != nil {
					continue
				}
				if lineInRegion(it.rect, cr) {
					capItems = append(capItems, it)
					if len(capItems) == 1 {
						box = it.rect
					} else {
						box = box.Union(it.rect)
					}
				}
			}
			if len(capItems) == 0 {
				continue
			}
			for _, it := range capItems {
				it.drop = true
			}
			txt := joinLines(itemLines(capItems))
			blk := &Block{Kind: Caption, Text: txt, Page: pi, Rect: box}
			extra = append(extra, &item{block: blk, rect: box, class: cs.classify(box)})
		}
	}
	emitCaps(figCaps)
	emitCaps(tableCaps)

	return append(items, extra...), emittedFigs
}

func captionNearFigure(capRect pdfapi.Rect, figs []pdfapi.Rect) bool {
	for _, f := range figs {
		if capRect.X1 < f.X0-20 || capRect.X0 > f.X1+20 {
			continue
		}
		if rectsCloseVert(capRect, f, 48) {
			return true
		}
	}
	return false
}
