package pdfreflow

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"gotero/internal/pdfapi"
)

const (
	scanMinGapH   float32 = 65
	scanMinFigDim float32 = 36
)

var reInlineFigRef = regexp.MustCompile(`(?i)(?:\b(?:figure|fig\.)\s*\d+\b|图\s*\d+)`)

type scriptKind int

const (
	scriptUnknown scriptKind = iota
	scriptLatin
	scriptCJK
	scriptHangul
	scriptCyrillic
)

func isHangulRune(r rune) bool {
	return unicode.Is(unicode.Hangul, r) || (r >= 0x1100 && r <= 0x11FF) || (r >= 0x3130 && r <= 0x318F)
}

func isHanOrKana(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r)
}

func countLineScripts(s string, latin, cjk, hangul, cyr *int) {
	for _, r := range s {
		switch {
		case isHangulRune(r):
			*hangul++
		case isHanOrKana(r):
			*cjk++
		case unicode.Is(unicode.Cyrillic, r):
			*cyr++
		case unicode.Is(unicode.Latin, r):
			*latin++
		}
	}
}

func dominantScript(pages []Page, p Page) scriptKind {
	var latin, cjk, hangul, cyr int
	for _, l := range p.Lines {
		t := strings.TrimSpace(l.Text)
		if utf8.RuneCountInString(t) < 12 || inMargin(p, l.Rect) {
			continue
		}
		countLineScripts(t, &latin, &cjk, &hangul, &cyr)
	}
	if latin+cjk+hangul+cyr < 40 {
		for _, pg := range pages {
			for _, l := range pg.Lines {
				t := strings.TrimSpace(l.Text)
				if utf8.RuneCountInString(t) < 12 || inMargin(pg, l.Rect) {
					continue
				}
				countLineScripts(t, &latin, &cjk, &hangul, &cyr)
			}
		}
	}
	total := latin + cjk + hangul + cyr
	if total == 0 {
		return scriptUnknown
	}
	switch {
	case latin*10 >= total*7:
		return scriptLatin
	case cjk*10 >= total*4:
		return scriptCJK
	case hangul*2 >= total:
		return scriptHangul
	case cyr*2 >= total:
		return scriptCyrillic
	default:
		return scriptUnknown
	}
}

func hasAlienScript(s string, dom scriptKind) bool {
	if dom != scriptLatin && dom != scriptCJK {
		return false
	}
	for _, r := range s {
		if isHangulRune(r) || unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

func hasAlphaNum(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func scanBodyBounds(pages []Page, p Page, items []*item) (float32, float32) {
	var pageX0, pageX1 []float32
	for _, it := range items {
		if it.line == nil || it.drop {
			continue
		}
		t := strings.TrimSpace(it.line.Text)
		if utf8.RuneCountInString(t) >= 20 || it.rect.W() >= p.W*0.35 {
			pageX0 = append(pageX0, it.rect.X0)
			pageX1 = append(pageX1, it.rect.X1)
		}
	}
	var docX0, docX1 []float32
	for _, pg := range pages {
		for _, l := range pg.Lines {
			if inMargin(pg, l.Rect) {
				continue
			}
			t := strings.TrimSpace(l.Text)
			if utf8.RuneCountInString(t) >= 20 || l.Rect.W() >= pg.W*0.35 {
				docX0 = append(docX0, l.Rect.X0)
				docX1 = append(docX1, l.Rect.X1)
			}
		}
	}
	pick := func(vals []float32, num, den int) (float32, bool) {
		if len(vals) == 0 {
			return 0, false
		}
		sort.Slice(vals, func(i, j int) bool { return vals[i] < vals[j] })
		idx := (len(vals) * num) / den
		if idx >= len(vals) {
			idx = len(vals) - 1
		}
		return vals[idx], true
	}
	bx0, ok0 := pick(pageX0, 1, 10)
	bx1, ok1 := pick(pageX1, 9, 10)
	if dx0, ok := pick(docX0, 1, 10); ok {
		if !ok0 || dx0 < bx0 {
			bx0, ok0 = dx0, true
		}
	}
	if dx1, ok := pick(docX1, 9, 10); ok {
		if !ok1 || dx1 > bx1 {
			bx1, ok1 = dx1, true
		}
	}
	if !ok0 || !ok1 || bx1 <= bx0 {
		return p.W * 0.10, p.W * 0.90
	}
	if bx1-bx0 < p.W*0.55 {
		bx0 = min(bx0, p.W*0.10)
		bx1 = max(bx1, p.W*0.90)
	}
	bx0 = max(0, bx0)
	bx1 = min(p.W, bx1)
	return bx0, bx1
}

func (b *builder) classifyScanAnchors(items []*item, bodyW float32, dom scriptKind) map[*item]bool {
	anchors := make(map[*item]bool, len(items))
	var strongLines []*item
	for _, it := range items {
		if it.drop {
			continue
		}
		if it.block != nil {
			anchors[it] = true
			continue
		}
		if it.line == nil {
			continue
		}
		t := strings.TrimSpace(it.line.Text)
		if t == "" {
			continue
		}
		if (it.line.Size >= b.headSize && b.looksLikeSizeHeading(t, it.line.Size)) || isHeadingText(t) {
			anchors[it] = true
			strongLines = append(strongLines, it)
			continue
		}
		if hasAlienScript(t, dom) || !hasAlphaNum(t) {
			continue
		}
		if it.rect.W() >= bodyW*0.32 || utf8.RuneCountInString(t) >= 18 || wordCount(t) >= 4 {
			anchors[it] = true
			strongLines = append(strongLines, it)
		}
	}
	sort.SliceStable(strongLines, func(i, j int) bool { return strongLines[i].rect.Y0 < strongLines[j].rect.Y0 })
	pitch := pagePitch(strongLines)
	if pitch <= 0 {
		pitch = max(b.body*1.5, 14)
	}
	maxDY := max(pitch*1.65, b.body*2.5)
	bandTol := max(b.body*0.5, 6)

	for _, it := range items {
		if it.drop || it.line == nil || anchors[it] {
			continue
		}
		t := strings.TrimSpace(it.line.Text)
		if t == "" || !hasAlphaNum(t) || hasAlienScript(t, dom) {
			continue
		}
		my := midY(it.rect)
		for _, st := range strongLines {
			if st.class != it.class {
				continue
			}
			if abs32(my-midY(st.rect)) <= bandTol {
				hGap := max(it.rect.X0-st.rect.X1, st.rect.X0-it.rect.X1)
				if hGap <= max(b.body*3.5, 36) {
					anchors[it] = true
					break
				}
			}
			dy := my - midY(st.rect)
			if dy > 0 && dy <= maxDY && abs32(it.rect.X0-st.rect.X0) <= max(b.body*2.8, 28) {
				anchors[it] = true
				break
			}
		}
	}
	return anchors
}

func collectExistingRegions(p Page, items []*item, layoutFigs []pdfapi.Rect) []pdfapi.Rect {
	out := make([]pdfapi.Rect, 0, len(p.Layout)+len(layoutFigs))
	for _, r := range p.Layout {
		if r.Rect.Empty() {
			continue
		}
		switch r.Kind {
		case RegionFigure, RegionFormula, RegionTable:
			out = append(out, r.Rect)
		}
	}
	for _, f := range layoutFigs {
		if !f.Empty() {
			out = append(out, f)
		}
	}
	for _, it := range items {
		if it.drop || it.block == nil || it.rect.Empty() {
			continue
		}
		switch it.block.Kind {
		case Figure, Formula, Table:
			out = append(out, it.block.Rect)
		}
	}
	return out
}

func regionCovered(cand pdfapi.Rect, covered []pdfapi.Rect) bool {
	if cand.Empty() {
		return true
	}
	ca := cand.W() * cand.H()
	for _, ex := range covered {
		if ex.Empty() {
			continue
		}
		ix0 := max(cand.X0, ex.X0)
		iy0 := max(cand.Y0, ex.Y0)
		ix1 := min(cand.X1, ex.X1)
		iy1 := min(cand.Y1, ex.Y1)
		if ix1 <= ix0 || iy1 <= iy0 {
			continue
		}
		ia := (ix1 - ix0) * (iy1 - iy0)
		ea := ex.W() * ex.H()
		if ca > 0 && ia/ca >= 0.30 {
			return true
		}
		if ea > 0 && ia/ea >= 0.40 {
			return true
		}
	}
	return false
}

func validFigureRect(r pdfapi.Rect, p Page) bool {
	if r.Empty() {
		return false
	}
	if r.W() < scanMinFigDim || r.H() < scanMinFigDim {
		return false
	}
	return r.X0 >= -1 && r.Y0 >= -1 && r.X1 <= p.W+1 && r.Y1 <= p.H+1
}

func dropNoiseInArea(items []*item, anchors map[*item]bool, tight, cand pdfapi.Rect, p Page) {
	padded := padClampRect(tight, 10, p.W, p.H)
	for _, it := range items {
		if it.drop || it.block != nil || it.line == nil || anchors[it] {
			continue
		}
		if lineInRegion(it.rect, padded) || (!cand.Empty() && lineInRegion(it.rect, cand)) {
			it.drop = true
		}
	}
}

type narrowSide int

const (
	sideNone narrowSide = iota
	sideLeft
	sideRight
)

func classifyNarrowLine(r pdfapi.Rect, bodyX0, bodyX1, bodyW float32) narrowSide {
	if bodyW <= 0 || r.W() > bodyW*0.66 {
		return sideNone
	}
	minOther := max(bodyW*0.32, 90)
	if r.X0 <= bodyX0+bodyW*0.18 && r.X1 <= bodyX0+bodyW*0.64 && bodyX1-r.X1 >= minOther {
		return sideLeft
	}
	if r.X0 >= bodyX0+bodyW*0.36 && r.X0-bodyX0 >= minOther {
		return sideRight
	}
	return sideNone
}

func (b *builder) detectSideFigures(pi int, p Page, items []*item, anchors map[*item]bool, bodyX0, bodyX1 float32, covered *[]pdfapi.Rect) []*item {
	if p.InkBox == nil {
		return nil
	}
	bodyW := bodyX1 - bodyX0
	if bodyW <= 0 {
		return nil
	}
	var allAnchors []*item
	var textAnchors []*item
	for _, it := range items {
		if it.drop || !anchors[it] {
			continue
		}
		allAnchors = append(allAnchors, it)
		if it.line != nil {
			textAnchors = append(textAnchors, it)
		}
	}
	if len(textAnchors) < 3 {
		return nil
	}
	sort.SliceStable(allAnchors, func(i, j int) bool { return allAnchors[i].rect.Y0 < allAnchors[j].rect.Y0 })
	sort.SliceStable(textAnchors, func(i, j int) bool { return textAnchors[i].rect.Y0 < textAnchors[j].rect.Y0 })

	pitch := pagePitch(textAnchors)
	if pitch <= 0 {
		pitch = max(b.body*1.5, 14)
	}
	maxRunGap := max(pitch*3.0, b.body*4.5)

	var extra []*item
	i := 0
	for i < len(textAnchors) {
		sd := classifyNarrowLine(textAnchors[i].rect, bodyX0, bodyX1, bodyW)
		if sd == sideNone {
			i++
			continue
		}
		j := i + 1
		for j < len(textAnchors) {
			if classifyNarrowLine(textAnchors[j].rect, bodyX0, bodyX1, bodyW) != sd {
				break
			}
			if textAnchors[j].rect.Y0-textAnchors[j-1].rect.Y1 > maxRunGap {
				break
			}
			j++
		}
		run := textAnchors[i:j]
		i = j
		if len(run) < 3 {
			continue
		}
		substantive := 0
		runY0, runY1 := run[0].rect.Y0, run[0].rect.Y1
		runMinX0, runMaxX1 := run[0].rect.X0, run[0].rect.X1
		for _, it := range run {
			if it.rect.W() >= bodyW*0.26 && it.rect.W() <= bodyW*0.66 {
				substantive++
			}
			runY0 = min(runY0, it.rect.Y0)
			runY1 = max(runY1, it.rect.Y1)
			runMinX0 = min(runMinX0, it.rect.X0)
			runMaxX1 = max(runMaxX1, it.rect.X1)
		}
		runH := runY1 - runY0
		if substantive < 2 || runH < 40 {
			continue
		}

		prevAnchorY1 := p.H * 0.085
		nextAnchorY0 := p.H * 0.915
		var prevText, nextText *item
		for _, an := range allAnchors {
			ar := an.rect
			if an.block != nil {
				ar = an.block.Rect
			}
			if ar.Y1 <= runY0+1 && ar.Y1 > prevAnchorY1 {
				prevAnchorY1 = ar.Y1
				if an.line != nil {
					prevText = an
				}
			}
			if ar.Y0 >= runY1-1 && ar.Y0 < nextAnchorY0 {
				nextAnchorY0 = ar.Y0
				if an.line != nil {
					nextText = an
				}
			}
		}

		sy0 := max(prevAnchorY1+2, runY0-max(runH*0.5, 48))
		sy1 := min(nextAnchorY0-2, runY1+max(runH, 80))
		var sx0, sx1 float32
		if sd == sideLeft {
			sx0 = runMaxX1 + 6
			sx1 = min(p.W*0.96, bodyX1+16)
		} else {
			sx0 = max(p.W*0.04, bodyX0-16)
			sx1 = runMinX0 - 6
		}
		sideRect := pdfapi.Rect{X0: sx0, Y0: sy0, X1: sx1, Y1: sy1}
		if sideRect.W() < scanMinFigDim || sideRect.H() < scanMinFigDim {
			continue
		}
		hasAnchorInside := false
		for _, an := range allAnchors {
			if lineInRegion(an.rect, sideRect) {
				hasAnchorInside = true
				break
			}
		}
		if hasAnchorInside || regionCovered(sideRect, *covered) {
			continue
		}

		tightRect, ok := p.InkBox(sideRect)
		if !ok || !validFigureRect(tightRect, p) || regionCovered(tightRect, *covered) {
			continue
		}

		dropNoiseInArea(items, anchors, tightRect, sideRect, p)
		*covered = append(*covered, tightRect)

		if prevText != nil && prevText.rect.X1 > runMaxX1+b.body*4 && endsSentence(prevText.line.Text) {
			run[0].breakBefore = true
		}
		if sd == sideLeft {
			for _, it := range run {
				it.colRight = runMaxX1
			}
		} else {
			for _, it := range run {
				it.colLeft = runMinX0
			}
		}

		sortY0 := runY1 + 0.5
		if nextText != nil && !endsSentence(run[len(run)-1].line.Text) &&
			nextText.rect.Y0-runY1 <= max(pitch*1.6, b.body*2.5) &&
			(prevText == nil || endsSentence(prevText.line.Text)) {
			sortY0 = runY0 - 0.5
		}
		blk := &Block{Kind: Figure, Page: pi, Rect: tightRect}
		extra = append(extra, &item{
			block: blk,
			rect:  pdfapi.Rect{X0: tightRect.X0, Y0: sortY0, X1: tightRect.X1, Y1: sortY0 + 1},
			class: clsSpan,
		})
	}
	return extra
}

type yInterval struct {
	y0, y1 float32
	prev   *item
	next   *item
}

func anchorIntervals(anchors []*item, spanX0, spanX1 float32) []yInterval {
	type tagged struct {
		y0, y1 float32
		it     *item
	}
	var list []tagged
	for _, it := range anchors {
		r := it.rect
		if it.block != nil {
			r = it.block.Rect
		}
		if r.X1 <= spanX0 || r.X0 >= spanX1 {
			continue
		}
		list = append(list, tagged{y0: r.Y0, y1: r.Y1, it: it})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].y0 < list[j].y0 })
	var merged []yInterval
	for _, cur := range list {
		if len(merged) == 0 || cur.y0 > merged[len(merged)-1].y1 {
			merged = append(merged, yInterval{y0: cur.y0, y1: cur.y1, prev: cur.it, next: cur.it})
		} else {
			last := &merged[len(merged)-1]
			if cur.y1 > last.y1 {
				last.y1 = cur.y1
				last.next = cur.it
			}
		}
	}
	return merged
}

func adjacentHasInlineFigRef(anchors []*item, gy0, gy1 float32) bool {
	var before, after []*item
	for _, it := range anchors {
		if it.line == nil || it.drop {
			continue
		}
		if it.rect.Y1 <= gy0+4 {
			before = append(before, it)
		} else if it.rect.Y0 >= gy1-4 {
			after = append(after, it)
		}
	}
	sort.SliceStable(before, func(i, j int) bool { return before[i].rect.Y1 > before[j].rect.Y1 })
	sort.SliceStable(after, func(i, j int) bool { return after[i].rect.Y0 < after[j].rect.Y0 })
	for k := 0; k < len(before) && k < 3; k++ {
		if reInlineFigRef.MatchString(before[k].line.Text) {
			return true
		}
	}
	for k := 0; k < len(after) && k < 3; k++ {
		if reInlineFigRef.MatchString(after[k].line.Text) {
			return true
		}
	}
	return false
}

func (b *builder) probeVerticalGaps(
	pi int,
	p Page,
	items []*item,
	anchors map[*item]bool,
	anchorList []*item,
	spanX0, spanX1 float32,
	gapClass int,
	covered *[]pdfapi.Rect,
) []*item {
	topBound := p.H * 0.085
	botBound := p.H * 0.915
	if botBound-topBound < scanMinGapH {
		return nil
	}
	intervals := anchorIntervals(anchorList, spanX0, spanX1)

	type gapSpan struct {
		y0, y1 float32
	}
	var gaps []gapSpan
	if len(intervals) == 0 {
		gaps = append(gaps, gapSpan{y0: topBound, y1: botBound})
	} else {
		if intervals[0].y0-topBound >= scanMinGapH {
			gaps = append(gaps, gapSpan{y0: topBound, y1: intervals[0].y0 - 2})
		}
		for i := 1; i < len(intervals); i++ {
			gy0 := intervals[i-1].y1 + 2
			gy1 := intervals[i].y0 - 2
			if gy1-gy0 >= scanMinGapH {
				gaps = append(gaps, gapSpan{y0: gy0, y1: gy1})
			}
		}
		if botBound-intervals[len(intervals)-1].y1 >= scanMinGapH {
			gaps = append(gaps, gapSpan{y0: intervals[len(intervals)-1].y1 + 2, y1: botBound})
		}
	}

	var extra []*item
	for _, g := range gaps {
		x0 := spanX0
		x1 := spanX1
		if gapClass == clsSpan {
			x0 = max(p.W*0.04, spanX0-16)
			x1 = min(p.W*0.96, spanX1+16)
		}
		cand := pdfapi.Rect{X0: x0, Y0: g.y0, X1: x1, Y1: g.y1}
		if cand.W() < scanMinFigDim || cand.H() < scanMinFigDim {
			continue
		}
		if regionCovered(cand, *covered) {
			continue
		}
		if p.InkBox != nil {
			tightRect, ok := p.InkBox(cand)
			if !ok || !validFigureRect(tightRect, p) || regionCovered(tightRect, *covered) {
				continue
			}
			dropNoiseInArea(items, anchors, tightRect, cand, p)
			*covered = append(*covered, tightRect)
			blk := &Block{Kind: Figure, Page: pi, Rect: tightRect}
			extra = append(extra, &item{block: blk, rect: tightRect, class: gapClass})
			continue
		}

		var gapNoise []*item
		for _, it := range items {
			if it.drop || it.block != nil || it.line == nil || anchors[it] {
				continue
			}
			if lineInRegion(it.rect, cand) {
				gapNoise = append(gapNoise, it)
			}
		}
		if len(gapNoise) == 0 || !adjacentHasInlineFigRef(anchorList, g.y0, g.y1) {
			continue
		}
		for _, it := range gapNoise {
			it.drop = true
		}
		figRect := pdfapi.Rect{
			X0: spanX0,
			Y0: g.y0 + 4,
			X1: spanX1,
			Y1: g.y1 - 4,
		}
		if !validFigureRect(figRect, p) {
			continue
		}
		*covered = append(*covered, figRect)
		blk := &Block{Kind: Figure, Page: pi, Rect: figRect}
		extra = append(extra, &item{block: blk, rect: figRect, class: gapClass})
	}
	return extra
}

func isOrphanOCRNoise(text string, r pdfapi.Rect, bodyW float32, dom scriptKind) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return true
	}
	n := utf8.RuneCountInString(t)
	if !hasAlphaNum(t) && n <= 4 && r.W() < bodyW*0.25 {
		return true
	}
	if hasAlienScript(t, dom) && n <= 10 && r.W() < bodyW*0.40 {
		return true
	}
	if n == 1 {
		first, _ := utf8.DecodeRuneInString(t)
		if !isCJK(first) && r.W() < bodyW*0.15 {
			return true
		}
	}
	if n == 2 && r.W() < bodyW*0.20 {
		hasCJKChar := false
		hasNonLetter := false
		for _, ch := range t {
			if isCJK(ch) {
				hasCJKChar = true
			}
			if !unicode.IsLetter(ch) {
				hasNonLetter = true
			}
		}
		if !hasCJKChar && hasNonLetter {
			return true
		}
	}
	return false
}

func (b *builder) dropOrphanOCRNoise(items []*item, anchors map[*item]bool, bodyW float32, dom scriptKind) {
	for _, it := range items {
		if it.drop || it.block != nil || it.line == nil || anchors[it] {
			continue
		}
		t := strings.TrimSpace(it.line.Text)
		if it.line.Size >= b.headSize && b.looksLikeSizeHeading(t, it.line.Size) {
			continue
		}
		if isHeadingText(t) {
			continue
		}
		if isOrphanOCRNoise(t, it.rect, bodyW, dom) {
			it.drop = true
		}
	}
}

func (b *builder) detectScannedFigures(pi int, p Page, items []*item, cs colSplit, layoutFigs []pdfapi.Rect) []*item {
	if !b.ocr || p.W <= 0 || p.H <= 0 {
		return items
	}
	dom := dominantScript(b.pages, p)
	bodyX0, bodyX1 := scanBodyBounds(b.pages, p, items)
	bodyW := bodyX1 - bodyX0
	if bodyW <= 0 {
		return items
	}

	anchors := b.classifyScanAnchors(items, bodyW, dom)
	covered := collectExistingRegions(p, items, layoutFigs)

	var extra []*item
	if !cs.twoCol {
		sideFigs := b.detectSideFigures(pi, p, items, anchors, bodyX0, bodyX1, &covered)
		extra = append(extra, sideFigs...)
	}

	anchorList := make([]*item, 0, len(anchors)+len(extra))
	for _, it := range items {
		if !it.drop && anchors[it] {
			anchorList = append(anchorList, it)
		}
	}
	anchorList = append(anchorList, extra...)

	if cs.twoCol {
		spanFigs := b.probeVerticalGaps(pi, p, items, anchors, anchorList, bodyX0, bodyX1, clsSpan, &covered)
		extra = append(extra, spanFigs...)
		anchorList = append(anchorList, spanFigs...)

		lx0, lx1 := colBounds(items, clsLeft, p)
		if lx1 > lx0 {
			leftFigs := b.probeVerticalGaps(pi, p, items, anchors, anchorList, lx0, lx1, clsLeft, &covered)
			extra = append(extra, leftFigs...)
		}
		rx0, rx1 := colBounds(items, clsRight, p)
		if rx1 > rx0 {
			rightFigs := b.probeVerticalGaps(pi, p, items, anchors, anchorList, rx0, rx1, clsRight, &covered)
			extra = append(extra, rightFigs...)
		}
	} else {
		gapFigs := b.probeVerticalGaps(pi, p, items, anchors, anchorList, bodyX0, bodyX1, clsSpan, &covered)
		extra = append(extra, gapFigs...)
	}

	b.dropOrphanOCRNoise(items, anchors, bodyW, dom)
	return append(items, extra...)
}
