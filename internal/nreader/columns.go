package nreader

import (
	"sort"
	"strings"
	"unicode"

	"gotero/internal/pdfapi"
)

type textRegion struct {
	rect  pdfapi.Rect
	start int
	end   int
}

type textFrag struct {
	runes    []rune
	rects    []pdfapi.Rect
	exact    bool
	bounds   pdfapi.Rect
	lineH    float32
	origQuad int
	vertical bool
}

type fragLine struct {
	frags  []textFrag
	bounds pdfapi.Rect
	lineH  float32
	orig   int
}

type regionGroup struct {
	lines []fragLine
}

func unionRects(rs []pdfapi.Rect) (pdfapi.Rect, bool) {
	var out pdfapi.Rect
	have := false
	for _, r := range rs {
		if r.Empty() {
			continue
		}
		if !have {
			out = r
			have = true
		} else {
			out = out.Union(r)
		}
	}
	return out, have
}

func medianF32(vals []float32) float32 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float32(nil), vals...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}

func percentileF32(vals []float32, p float32) float32 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float32(nil), vals...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := int(float32(len(cp)-1)*p + 0.5)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

func quadLineHeight(q pdfapi.Quad, bounds pdfapi.Rect, runes []rune) float32 {
	if len(q.Rects) == len(runes) {
		hs := make([]float32, 0, len(runes))
		for i, r := range runes {
			if unicode.IsSpace(r) {
				continue
			}
			if h := q.Rects[i].H(); h > 0 {
				hs = append(hs, h)
			}
		}
		if len(hs) > 0 {
			return medianF32(hs)
		}
	}
	if q.Size > 0 {
		return q.Size
	}
	return bounds.H()
}

func isVerticalQuad(q pdfapi.Quad, bounds pdfapi.Rect, runes []rune) bool {
	if isVerticalStrip(bounds) {
		return true
	}
	if len(q.Rects) == len(runes) && len(runes) >= 3 && bounds.H() > bounds.W()*2 && bounds.H() > 24 {
		return true
	}
	return false
}

// extractFrags converts raw pdfapi.Quads into horizontal and vertical textFrags.
// Horizontal quads with exact per-rune rects are tentatively split at wide gaps
// (>= max(lineH*0.9, 6)) so column detection can discover vertical gutters even
// when left and right columns were emitted on the same baseline as one quad.
// Any tentative splits that stay in the same column are re-merged during emission.
func extractFrags(quads []pdfapi.Quad) (horiz []textFrag, vert []textFrag) {
	for qi, q := range quads {
		if strings.TrimSpace(q.Text) == "" || len(q.Rects) == 0 {
			continue
		}
		runes := []rune(q.Text)
		if len(runes) == 0 {
			continue
		}
		bounds, ok := unionRects(q.Rects)
		if !ok {
			continue
		}
		exact := len(q.Rects) == len(runes)
		lh := quadLineHeight(q, bounds, runes)
		if lh <= 0 {
			lh = bounds.H()
		}
		if isVerticalQuad(q, bounds, runes) {
			vert = append(vert, textFrag{
				runes:    runes,
				rects:    q.Rects,
				exact:    exact,
				bounds:   bounds,
				lineH:    lh,
				origQuad: qi,
				vertical: true,
			})
			continue
		}
		if !exact {
			horiz = append(horiz, textFrag{
				runes:    runes,
				rects:    q.Rects,
				exact:    false,
				bounds:   bounds,
				lineH:    lh,
				origQuad: qi,
			})
			continue
		}
		splitGap := max(lh*0.9, float32(6))
		emitSlice := func(a, b int) {
			for a < b && unicode.IsSpace(runes[a]) {
				a++
			}
			for b > a && unicode.IsSpace(runes[b-1]) {
				b--
			}
			if a >= b {
				return
			}
			subRunes := runes[a:b]
			subRects := q.Rects[a:b]
			subBounds, ok := unionRects(subRects)
			if !ok {
				return
			}
			horiz = append(horiz, textFrag{
				runes:    subRunes,
				rects:    subRects,
				exact:    true,
				bounds:   subBounds,
				lineH:    lh,
				origQuad: qi,
			})
		}
		start := 0
		for i := 0; i < len(runes); i++ {
			if unicode.IsSpace(runes[i]) && q.Rects[i].W() >= splitGap {
				emitSlice(start, i)
				start = i + 1
				continue
			}
			if i > start && !unicode.IsSpace(runes[i]) && !unicode.IsSpace(runes[i-1]) {
				if q.Rects[i].X0-q.Rects[i-1].X1 >= splitGap {
					emitSlice(start, i)
					start = i
				}
			}
		}
		emitSlice(start, len(runes))
	}
	return horiz, vert
}

// groupFragLines merges horizontally adjacent word-level fragments on the same
// Y-band into line segments, while keeping fragments separated by a column-width
// gap (>= max(lineH*0.85, 5)) distinct for column analysis.
func groupFragLines(frags []textFrag) []fragLine {
	if len(frags) == 0 {
		return nil
	}
	sorted := append([]textFrag(nil), frags...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].bounds.Y0 != sorted[j].bounds.Y0 {
			return sorted[i].bounds.Y0 < sorted[j].bounds.Y0
		}
		return sorted[i].bounds.X0 < sorted[j].bounds.X0
	})
	type band struct {
		y0, y1 float32
		items  []textFrag
	}
	var bands []band
	for _, f := range sorted {
		placed := false
		for i := len(bands) - 1; i >= 0; i-- {
			if f.bounds.Y0 > bands[i].y1+f.lineH*2 {
				break
			}
			if sameLineBand(bands[i].y0, bands[i].y1, f.bounds) {
				bands[i].items = append(bands[i].items, f)
				if f.bounds.Y0 < bands[i].y0 {
					bands[i].y0 = f.bounds.Y0
				}
				if f.bounds.Y1 > bands[i].y1 {
					bands[i].y1 = f.bounds.Y1
				}
				placed = true
				break
			}
		}
		if !placed {
			bands = append(bands, band{y0: f.bounds.Y0, y1: f.bounds.Y1, items: []textFrag{f}})
		}
	}
	var lines []fragLine
	for _, b := range bands {
		sort.SliceStable(b.items, func(i, j int) bool {
			if b.items[i].bounds.X0 != b.items[j].bounds.X0 {
				return b.items[i].bounds.X0 < b.items[j].bounds.X0
			}
			return b.items[i].origQuad < b.items[j].origQuad
		})
		cur := fragLine{
			frags:  []textFrag{b.items[0]},
			bounds: b.items[0].bounds,
			lineH:  b.items[0].lineH,
			orig:   b.items[0].origQuad,
		}
		for _, f := range b.items[1:] {
			gap := f.bounds.X0 - cur.bounds.X1
			lh := max(cur.lineH, f.lineH)
			maxWordGap := max(lh*0.85, float32(5))
			if gap >= -2 && gap < maxWordGap {
				cur.frags = append(cur.frags, f)
				cur.bounds = cur.bounds.Union(f.bounds)
				cur.lineH = lh
				if f.origQuad < cur.orig {
					cur.orig = f.origQuad
				}
			} else {
				lines = append(lines, cur)
				cur = fragLine{
					frags:  []textFrag{f},
					bounds: f.bounds,
					lineH:  f.lineH,
					orig:   f.origQuad,
				}
			}
		}
		lines = append(lines, cur)
	}
	return lines
}

// sortLinesTopDown groups lines into Y-bands sorted top-to-bottom, and sorts
// lines left-to-right within each Y-band.
func sortLinesTopDown(lines []fragLine) []fragLine {
	if len(lines) <= 1 {
		return append([]fragLine(nil), lines...)
	}
	cp := append([]fragLine(nil), lines...)
	sort.SliceStable(cp, func(i, j int) bool {
		if cp[i].bounds.Y0 != cp[j].bounds.Y0 {
			return cp[i].bounds.Y0 < cp[j].bounds.Y0
		}
		if cp[i].bounds.X0 != cp[j].bounds.X0 {
			return cp[i].bounds.X0 < cp[j].bounds.X0
		}
		return cp[i].orig < cp[j].orig
	})
	type band struct {
		y0, y1 float32
		items  []fragLine
	}
	var bands []band
	for _, l := range cp {
		placed := false
		for i := len(bands) - 1; i >= 0; i-- {
			if l.bounds.Y0 > bands[i].y1+l.lineH*2 {
				break
			}
			if sameLineBand(bands[i].y0, bands[i].y1, l.bounds) {
				bands[i].items = append(bands[i].items, l)
				if l.bounds.Y0 < bands[i].y0 {
					bands[i].y0 = l.bounds.Y0
				}
				if l.bounds.Y1 > bands[i].y1 {
					bands[i].y1 = l.bounds.Y1
				}
				placed = true
				break
			}
		}
		if !placed {
			bands = append(bands, band{y0: l.bounds.Y0, y1: l.bounds.Y1, items: []fragLine{l}})
		}
	}
	sort.SliceStable(bands, func(i, j int) bool { return bands[i].y0 < bands[j].y0 })
	out := make([]fragLine, 0, len(cp))
	for _, b := range bands {
		sort.SliceStable(b.items, func(i, j int) bool {
			if b.items[i].bounds.X0 != b.items[j].bounds.X0 {
				return b.items[i].bounds.X0 < b.items[j].bounds.X0
			}
			return b.items[i].orig < b.items[j].orig
		})
		out = append(out, b.items...)
	}
	return out
}

func countDistinctRows(lines []fragLine) int {
	if len(lines) == 0 {
		return 0
	}
	rows := 1
	y0, y1 := lines[0].bounds.Y0, lines[0].bounds.Y1
	for _, l := range lines[1:] {
		if sameLineBand(y0, y1, l.bounds) {
			if l.bounds.Y0 < y0 {
				y0 = l.bounds.Y0
			}
			if l.bounds.Y1 > y1 {
				y1 = l.bounds.Y1
			}
			continue
		}
		rows++
		y0, y1 = l.bounds.Y0, l.bounds.Y1
	}
	return rows
}

type colRun struct {
	start  int
	end    int
	gutter float32
}

type cutPlan struct {
	xCut         float32
	runs         []colRun
	coveredLines int
	minGutter    float32
}

func collectCutCandidates(byY []fragLine, minGutter float32) []float32 {
	var raw []float32
	// 1. Unbroken 1D X-gaps across the entire region.
	byX := append([]fragLine(nil), byY...)
	sort.Slice(byX, func(i, j int) bool { return byX[i].bounds.X0 < byX[j].bounds.X0 })
	maxX1 := byX[0].bounds.X1
	for _, l := range byX[1:] {
		if l.bounds.X0-maxX1 >= minGutter {
			raw = append(raw, (maxX1+l.bounds.X0)/2)
		}
		if l.bounds.X1 > maxX1 {
			maxX1 = l.bounds.X1
		}
	}
	// 2. Gaps between Y-overlapping lines (reveals column gutters when full-width
	// titles, abstracts, captions, or footers span across the gutter).
	for i := range byY {
		a := byY[i].bounds
		var row []pdfapi.Rect
		row = append(row, a)
		win := max(a.H()*1.5, minGutter)
		for j := i + 1; j < len(byY); j++ {
			b := byY[j].bounds
			if b.Y0 > a.Y1+win {
				break
			}
			if b.Y0 < a.Y1+win && b.Y1 > a.Y0-win {
				row = append(row, b)
			}
		}
		if len(row) < 2 {
			continue
		}
		sort.Slice(row, func(p, q int) bool { return row[p].X0 < row[q].X0 })
		rx1 := row[0].X1
		for _, r := range row[1:] {
			gap := r.X0 - rx1
			if gap >= minGutter {
				raw = append(raw, (rx1+r.X0)/2)
				raw = append(raw, rx1+minGutter*0.5)
				raw = append(raw, r.X0-minGutter*0.5)
			}
			if r.X1 > rx1 {
				rx1 = r.X1
			}
		}
	}
	if len(raw) == 0 {
		return nil
	}
	sort.Slice(raw, func(i, j int) bool { return raw[i] < raw[j] })
	out := make([]float32, 0, len(raw))
	for _, x := range raw {
		if len(out) == 0 || x-out[len(out)-1] >= 2.0 {
			out = append(out, x)
		}
	}
	return out
}

func validateColRun(slice []fragLine, xCut, medH, minGutter, minColW float32) (float32, bool) {
	var left, right []fragLine
	for _, l := range slice {
		if l.bounds.X1 <= xCut {
			left = append(left, l)
		} else if l.bounds.X0 >= xCut {
			right = append(right, l)
		} else {
			return 0, false
		}
	}
	if len(left) < 2 || len(right) < 2 {
		return 0, false
	}
	if countDistinctRows(left) < 2 || countDistinctRows(right) < 2 {
		return 0, false
	}
	leftMinX, leftMaxX := left[0].bounds.X0, left[0].bounds.X1
	leftMinY, leftMaxY := left[0].bounds.Y0, left[0].bounds.Y1
	leftWs := make([]float32, 0, len(left))
	for _, l := range left {
		if l.bounds.X0 < leftMinX {
			leftMinX = l.bounds.X0
		}
		if l.bounds.X1 > leftMaxX {
			leftMaxX = l.bounds.X1
		}
		if l.bounds.Y0 < leftMinY {
			leftMinY = l.bounds.Y0
		}
		if l.bounds.Y1 > leftMaxY {
			leftMaxY = l.bounds.Y1
		}
		leftWs = append(leftWs, l.bounds.W())
	}
	rightMinX, rightMaxX := right[0].bounds.X0, right[0].bounds.X1
	rightMinY, rightMaxY := right[0].bounds.Y0, right[0].bounds.Y1
	rightWs := make([]float32, 0, len(right))
	for _, l := range right {
		if l.bounds.X0 < rightMinX {
			rightMinX = l.bounds.X0
		}
		if l.bounds.X1 > rightMaxX {
			rightMaxX = l.bounds.X1
		}
		if l.bounds.Y0 < rightMinY {
			rightMinY = l.bounds.Y0
		}
		if l.bounds.Y1 > rightMaxY {
			rightMaxY = l.bounds.Y1
		}
		rightWs = append(rightWs, l.bounds.W())
	}
	gutter := rightMinX - leftMaxX
	if gutter < minGutter {
		return 0, false
	}
	if min(leftMaxY, rightMaxY)-max(leftMinY, rightMinY) < medH {
		return 0, false
	}
	leftOv, rightOv := 0, 0
	for _, l := range left {
		if l.bounds.Y1 > rightMinY && l.bounds.Y0 < rightMaxY {
			leftOv++
		}
	}
	for _, l := range right {
		if l.bounds.Y1 > leftMinY && l.bounds.Y0 < leftMaxY {
			rightOv++
		}
	}
	if leftOv < 2 && rightOv < 2 {
		return 0, false
	}
	leftColW := leftMaxX - leftMinX
	rightColW := rightMaxX - rightMinX
	if leftColW < minColW || rightColW < minColW {
		return 0, false
	}
	if percentileF32(leftWs, 0.75) < minColW*0.8 || percentileF32(rightWs, 0.75) < minColW*0.8 {
		return 0, false
	}
	return gutter, true
}

func trimRunBoundaries(byY []fragLine, rStart, rEnd int, xCut, medH float32) (int, int) {
	sideOf := func(l fragLine) int {
		if l.bounds.X1 <= xCut {
			return -1
		}
		return 1
	}
	// Trim leading single-sided lines that sit closer to a preceding spanning line
	// (e.g. a short last line of a full-width abstract right above two columns).
	if rStart > 0 {
		prevSpan := byY[rStart-1].bounds
		for rStart < rEnd {
			first := byY[rStart]
			if sameLineBand(prevSpan.Y0, prevSpan.Y1, first.bounds) {
				rStart++
				continue
			}
			s := sideOf(first)
			hasSame, hasOther := false, false
			var sameMinY0, otherMinY0 float32
			for k := rStart + 1; k < rEnd; k++ {
				y0 := byY[k].bounds.Y0
				if sideOf(byY[k]) == s {
					if !hasSame || y0 < sameMinY0 {
						sameMinY0 = y0
						hasSame = true
					}
				} else {
					if !hasOther || y0 < otherMinY0 {
						otherMinY0 = y0
						hasOther = true
					}
				}
			}
			if !hasSame || !hasOther || first.bounds.Y1 >= otherMinY0 {
				break
			}
			gapBelow := sameMinY0 - first.bounds.Y1
			gapAbove := first.bounds.Y0 - prevSpan.Y1
			if gapBelow > gapAbove && gapBelow > medH*0.8 {
				rStart++
			} else {
				break
			}
		}
	}
	// Trim trailing single-sided lines that sit closer to a following spanning line
	// (e.g. a short left-aligned heading immediately above a full-width section).
	if rEnd < len(byY) {
		nextSpan := byY[rEnd].bounds
		for rEnd > rStart {
			last := byY[rEnd-1]
			if sameLineBand(nextSpan.Y0, nextSpan.Y1, last.bounds) {
				rEnd--
				continue
			}
			s := sideOf(last)
			hasSame, hasOther := false, false
			var sameMaxY1, otherMaxY1 float32
			for k := rStart; k < rEnd-1; k++ {
				y1 := byY[k].bounds.Y1
				if sideOf(byY[k]) == s {
					if !hasSame || y1 > sameMaxY1 {
						sameMaxY1 = y1
						hasSame = true
					}
				} else {
					if !hasOther || y1 > otherMaxY1 {
						otherMaxY1 = y1
						hasOther = true
					}
				}
			}
			if !hasSame || !hasOther || last.bounds.Y0 <= otherMaxY1 {
				break
			}
			gapAbove := last.bounds.Y0 - sameMaxY1
			gapBelow := nextSpan.Y0 - last.bounds.Y1
			if gapAbove > gapBelow && gapAbove > medH*0.8 {
				rEnd--
			} else {
				break
			}
		}
	}
	return rStart, rEnd
}

func evalCut(byY []fragLine, xCut, medH, minGutter, minColW float32) cutPlan {
	plan := cutPlan{xCut: xCut, minGutter: 1e18}
	isSpan := func(l fragLine) bool {
		return l.bounds.X0 < xCut && l.bounds.X1 > xCut
	}
	i := 0
	for i < len(byY) {
		if isSpan(byY[i]) {
			i++
			continue
		}
		j := i
		for j < len(byY) && !isSpan(byY[j]) {
			j++
		}
		rs, re := trimRunBoundaries(byY, i, j, xCut, medH)
		if gutter, ok := validateColRun(byY[rs:re], xCut, medH, minGutter, minColW); ok {
			plan.runs = append(plan.runs, colRun{start: rs, end: re, gutter: gutter})
			plan.coveredLines += re - rs
			if gutter < plan.minGutter {
				plan.minGutter = gutter
			}
		}
		i = j
	}
	if len(plan.runs) == 0 {
		plan.minGutter = 0
	}
	return plan
}

// segmentColumns recursively partitions horizontal line segments into reading-order
// column regions using span-aware XY-cut. Returns (groups, didSplit).
func segmentColumns(lines []fragLine, depth int) ([]regionGroup, bool) {
	byY := sortLinesTopDown(lines)
	if len(byY) < 4 || depth >= 6 {
		return []regionGroup{{lines: byY}}, false
	}
	hs := make([]float32, 0, len(byY))
	minX, maxX := byY[0].bounds.X0, byY[0].bounds.X1
	for _, l := range byY {
		if l.lineH > 0 {
			hs = append(hs, l.lineH)
		}
		if l.bounds.X0 < minX {
			minX = l.bounds.X0
		}
		if l.bounds.X1 > maxX {
			maxX = l.bounds.X1
		}
	}
	medH := max(medianF32(hs), float32(4))
	minGutter := max(medH*0.9, float32(6))
	minColW := max(medH*5.0, float32(45))
	regCenter := (minX + maxX) / 2

	cands := collectCutCandidates(byY, minGutter)
	var best cutPlan
	for _, x := range cands {
		p := evalCut(byY, x, medH, minGutter, minColW)
		if len(p.runs) == 0 {
			continue
		}
		if len(best.runs) == 0 ||
			p.coveredLines > best.coveredLines ||
			(p.coveredLines == best.coveredLines && len(p.runs) < len(best.runs)) ||
			(p.coveredLines == best.coveredLines && len(p.runs) == len(best.runs) && p.minGutter > best.minGutter+0.5) ||
			(p.coveredLines == best.coveredLines && len(p.runs) == len(best.runs) && absF(p.minGutter-best.minGutter) <= 0.5 && absF(p.xCut-regCenter) < absF(best.xCut-regCenter)) {
			best = p
		}
	}
	if len(best.runs) == 0 {
		return []regionGroup{{lines: byY}}, false
	}

	var out []regionGroup
	cursor := 0
	for _, run := range best.runs {
		if run.start > cursor {
			prefix, _ := segmentColumns(byY[cursor:run.start], depth+1)
			out = append(out, prefix...)
		}
		var left, right []fragLine
		for _, l := range byY[run.start:run.end] {
			if l.bounds.X1 <= best.xCut {
				left = append(left, l)
			} else {
				right = append(right, l)
			}
		}
		lg, _ := segmentColumns(left, depth+1)
		rg, _ := segmentColumns(right, depth+1)
		out = append(out, lg...)
		out = append(out, rg...)
		cursor = run.end
	}
	if cursor < len(byY) {
		suffix, _ := segmentColumns(byY[cursor:], depth+1)
		out = append(out, suffix...)
	}
	return out, true
}

// DetectPageColumns returns the bounding rectangles (in unrotated page points,
// sorted left-to-right by X0) of multi-column regions on a page, or nil if the
// page is single-column. Full-width titles, abstracts, captions, and footers
// that span across the column gutter are ignored, and vertically separated
// segments belonging to the same X column band are merged into one rect.
func DetectPageColumns(quads []pdfapi.Quad) []pdfapi.Rect {
	horiz, _ := extractFrags(quads)
	lines := groupFragLines(horiz)
	if len(lines) < 4 {
		return nil
	}
	groups, didSplit := segmentColumns(lines, 0)
	if !didSplit || len(groups) < 2 {
		return nil
	}
	hs := make([]float32, 0, len(lines))
	for _, l := range lines {
		if l.lineH > 0 {
			hs = append(hs, l.lineH)
		}
	}
	medH := max(medianF32(hs), float32(4))
	minGutter := max(medH*0.9, float32(6))
	minColW := max(medH*5.0, float32(45))
	minColH := max(medH*2.0, float32(18))

	type candGroup struct {
		rect  pdfapi.Rect
		lines int
	}
	var cands []candGroup
	for _, g := range groups {
		if len(g.lines) < 2 || countDistinctRows(g.lines) < 2 {
			continue
		}
		rs := make([]pdfapi.Rect, 0, len(g.lines))
		for _, l := range g.lines {
			rs = append(rs, l.bounds)
		}
		rect, ok := unionRects(rs)
		if !ok || rect.W() < minColW || rect.H() < minColH {
			continue
		}
		cands = append(cands, candGroup{rect: rect, lines: len(g.lines)})
	}
	if len(cands) < 2 {
		return nil
	}

	// Keep only regions that sit side-by-side with at least one other region
	// (disjoint horizontal X range separated by at least minGutter, with
	// meaningful vertical overlap). This filters out full-width titles/abstracts.
	hasPartner := make([]bool, len(cands))
	for i := 0; i < len(cands); i++ {
		for j := i + 1; j < len(cands); j++ {
			a, b := cands[i].rect, cands[j].rect
			gutter := max(a.X0, b.X0) - min(a.X1, b.X1)
			if gutter < minGutter {
				continue
			}
			yOv := min(a.Y1, b.Y1) - max(a.Y0, b.Y0)
			if yOv >= medH {
				hasPartner[i] = true
				hasPartner[j] = true
			}
		}
	}

	var sideBySide []candGroup
	for i, c := range cands {
		if hasPartner[i] {
			sideBySide = append(sideBySide, c)
		}
	}
	if len(sideBySide) < 2 {
		return nil
	}

	sort.Slice(sideBySide, func(i, j int) bool {
		if sideBySide[i].rect.X0 != sideBySide[j].rect.X0 {
			return sideBySide[i].rect.X0 < sideBySide[j].rect.X0
		}
		return sideBySide[i].rect.Y0 < sideBySide[j].rect.Y0
	})

	var bands []candGroup
	for _, cg := range sideBySide {
		merged := false
		for i := range bands {
			b := &bands[i]
			ovX := min(b.rect.X1, cg.rect.X1) - max(b.rect.X0, cg.rect.X0)
			minW := min(b.rect.W(), cg.rect.W())
			if ovX > 0 && ovX >= minW*0.4 {
				b.rect = b.rect.Union(cg.rect)
				b.lines += cg.lines
				merged = true
				break
			}
		}
		if !merged {
			bands = append(bands, cg)
		}
	}
	if len(bands) < 2 {
		return nil
	}

	sort.Slice(bands, func(i, j int) bool {
		return bands[i].rect.X0 < bands[j].rect.X0
	})
	for i := 0; i+1 < len(bands); i++ {
		if bands[i].rect.X1 > bands[i+1].rect.X0 {
			return nil
		}
	}

	out := make([]pdfapi.Rect, len(bands))
	for i, b := range bands {
		out[i] = b.rect
	}
	return out
}

