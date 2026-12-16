package pdfreflow

import (
	"context"
	"fmt"
	"html"
	"math"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"gotero/internal/flowdoc"
	"gotero/internal/pdfapi"
)

type Line struct {
	Text      string
	Rect      pdfapi.Rect
	Size      float32
	OCR       bool
	Hyphen    bool
	charRects []pdfapi.Rect
}

type Page struct {
	W      float32
	H      float32
	Label  string
	Lines  []Line
	Layout []LayoutRegion
	InkBox func(pdfapi.Rect) (pdfapi.Rect, bool)
}

type Kind int

const (
	Para Kind = iota
	Heading
	Caption
	Figure
	Table
	TOC
	Meta
	Formula
)

type Block struct {
	ID    string
	Kind  Kind
	Level int
	Text  string
	Rows  [][]string
	Page  int
	Pages [2]int
	Rect  pdfapi.Rect
	Spans []LineSpan
	Ref   bool
	Skip  bool
}

type Result struct {
	Title  string
	Blocks []Block
	Pages  int
}

func Extract(ctx context.Context, doc pdfapi.Document) ([]Page, error) {
	return ExtractRange(ctx, doc, 0, doc.PageCount())
}

func ExtractRange(ctx context.Context, doc pdfapi.Document, start, end int) ([]Page, error) {
	total := doc.PageCount()
	if start < 0 {
		start = 0
	}
	if end > total {
		end = total
	}
	if start >= end {
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	count := end - start
	pages := make([]Page, count)
	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}
	if workers > count {
		workers = count
	}
	if workers <= 1 {
		for idx := 0; idx < count; idx++ {
			pg, err := extractOne(ctx, doc, start+idx)
			if err != nil {
				return nil, err
			}
			pages[idx] = pg
		}
		return pages, nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var next atomic.Int64
	var errOnce sync.Once
	var firstErr error
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				idx := int(next.Add(1) - 1)
				if idx >= count {
					return
				}
				if runCtx.Err() != nil {
					return
				}
				pg, err := extractOne(runCtx, doc, start+idx)
				if err != nil {
					errOnce.Do(func() {
						firstErr = err
						cancel()
					})
					return
				}
				pages[idx] = pg
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return pages, nil
}

func extractOne(ctx context.Context, doc pdfapi.Document, page int) (Page, error) {
	if err := ctx.Err(); err != nil {
		return Page{}, err
	}
	sz, err := doc.Size(page)
	if err != nil {
		return Page{}, err
	}
	pg := Page{W: sz.W, H: sz.H}
	if lb, err := doc.Label(page); err == nil {
		pg.Label = lb
	}
	quads, err := doc.Text(ctx, page)
	if err != nil {
		if ctx.Err() != nil {
			return Page{}, ctx.Err()
		}
		return pg, nil
	}
	for _, q := range quads {
		pg.Lines = append(pg.Lines, splitQuad(q)...)
	}
	return pg, nil
}

func splitQuad(q pdfapi.Quad) []Line {
	if strings.TrimSpace(q.Text) == "" || len(q.Rects) == 0 {
		return nil
	}
	runes := []rune(q.Text)
	size := q.Size
	whole := q.Rects[0]
	for _, rc := range q.Rects[1:] {
		whole = whole.Union(rc)
	}
	if size <= 0 {
		size = whole.H()
	}
	if whole.H() > whole.W()*2 && whole.H() > size*3 {
		return nil
	}
	mk := func(rs []rune, rects []pdfapi.Rect) (Line, bool) {
		lo, hi := 0, len(rs)
		for lo < hi && unicode.IsSpace(rs[lo]) {
			lo++
		}
		for hi > lo && unicode.IsSpace(rs[hi-1]) {
			hi--
		}
		if lo >= hi || len(rects) == 0 {
			return Line{}, false
		}
		var subRects []pdfapi.Rect
		if len(rs) == len(rects) {
			subRects = rects[lo:hi]
		} else {
			subRects = rects
		}
		r := subRects[0]
		for _, rc := range subRects[1:] {
			r = r.Union(rc)
		}
		var crs []pdfapi.Rect
		if len(rs) == len(rects) {
			crs = append([]pdfapi.Rect(nil), subRects...)
		}
		return Line{Text: string(rs[lo:hi]), Rect: r, Size: size, OCR: q.OCR, charRects: crs}, true
	}
	if len(runes) != len(q.Rects) {
		l, ok := mk(runes, q.Rects)
		if !ok {
			return nil
		}
		l.Hyphen = q.Hyphen
		return []Line{l}
	}
	var out []Line
	start := 0
	limit := max(size*1.2, 8)
	if q.OCR {
		limit = max(size*1.25, 10)
	}
	for i, r := range runes {
		if r != ' ' || q.Rects[i].W() < limit {
			continue
		}
		if l, ok := mk(runes[start:i], q.Rects[start:i]); ok {
			out = append(out, l)
		}
		start = i + 1
	}
	if l, ok := mk(runes[start:], q.Rects[start:]); ok {
		out = append(out, l)
	}
	if len(out) > 0 && q.Hyphen {
		out[len(out)-1].Hyphen = true
	}
	return out
}

var (
	reNumHeading = regexp.MustCompile(`^((?:\d+\.)*\d+|[IVX]+\.|[A-H]\.(?:\d+\.?)*|第[一二三四五六七八九十百\d]+[章节部分篇]|[一二三四五六七八九十]+、|（[一二三四五六七八九十]+）)\s*[\p{Lu}\p{Han}“《]`)
	reChapter    = regexp.MustCompile(`(?i)^(chapter|part|appendix|cap[ií]tulo|parte|ap[eé]ndice|chapitre|kapitel)\s+[\dIVXA-Z]+\b`)
	reNamedHead  = regexp.MustCompile(`(?i)^(abstract|introduction|conclusions?|discussion|related work|background|methods?|results|acknowledg(e)?ments?|appendix|preface|foreword|摘\s*要|引\s*言|结\s*论|致\s*谢|前\s*言|附\s*录|关键词)\s*[:：]?$`)
	reRefHead    = regexp.MustCompile(`(?i)^(\d+(\.\d+)*\.?\s*)?(references|bibliography|works cited|literature cited|参\s*考\s*文\s*献|引\s*用\s*文\s*献)\s*$`)
	reTOCHead    = regexp.MustCompile(`(?i)^(table of )?contents$|^目\s*录$|^目\s*次$`)
	reTOCLine    = regexp.MustCompile(`^(.*?\S)(?:\s*[.·•…_\-]{2,}\s*|\s{1,}|\s*…\s*)([0-9]{1,4}|[ivxlcdm]{1,7})$`)
	reTOCLeader  = regexp.MustCompile(`[.·•…_]{3,}\s*([0-9]{1,4}|[ivxlcdm]{1,7})$`)
	reTableCap   = regexp.MustCompile(`(?i)^(table|tab\.)\s*[\dIVX]+[.:：]?|^表\s*\d+`)
	reFigureCap  = regexp.MustCompile(`(?i)^(figure|fig\.)\s*\d+[.:：]?|^图\s*\d+`)
	reCapStrict  = regexp.MustCompile(`(?i)^(table|tab\.|figure|fig\.)\s*[\dIVX]+(\.\d+)?\s*[.:：|]|^[图表]\s*\d+`)
	reRefEntry   = regexp.MustCompile(`^(\[\d+\]|\d{1,3}\.\s|［\d+］)`)
	rePageNum    = regexp.MustCompile(`(?i)^(page\s*)?[-–—]?\s*(\d{1,4}|[ivxlcdm]{1,7})\s*[-–—]?$|^第\s*\d+\s*页$|^\d+\s*/\s*\d+$`)
	reDigits     = regexp.MustCompile(`\d+`)
)

type item struct {
	line        *Line
	block       *Block
	rect        pdfapi.Rect
	class       int
	drop        bool
	breakBefore bool
	colLeft     float32
	colRight    float32
}

const (
	clsSpan = iota
	clsLeft
	clsRight
)

func Build(pages []Page) Result {
	return BuildRange(pages, 0, len(pages))
}

func BuildRange(pages []Page, startPage, totalPages int) Result {
	b := &builder{pages: pages, startPage: startPage}
	b.ocr = detectOCR(pages)
	if b.ocr {
		b.body = medianBodySize(pages)
		p95 := sizePercentile(pages, b.body*1.35, 0.95)
		b.headSize = max(b.body*1.30, p95*1.12)
	} else {
		b.body = bodySize(pages)
		b.headSize = b.body * 1.15
	}
	b.markRunning()
	b.run()
	if startPage > 0 {
		for i := range b.res.Blocks {
			b.res.Blocks[i].Page += startPage
			b.res.Blocks[i].Pages[0] += startPage
			b.res.Blocks[i].Pages[1] += startPage
			for j := range b.res.Blocks[i].Spans {
				b.res.Blocks[i].Spans[j].Page += startPage
			}
		}
	}
	if totalPages > b.res.Pages {
		b.res.Pages = totalPages
	}
	return b.res
}

type builder struct {
	pages     []Page
	startPage int
	body      float32
	headSize  float32
	ocr       bool
	running   map[string]int
	res       Result
	cur       *para
	inRefs    bool
	refLvl    int
	toc       *Block
	n         int
}

type para struct {
	lines []Line
	pages []int
	page  int
	last  int
	rect  pdfapi.Rect
	colX1 float32
	right float32
	class int
}

func bodySize(pages []Page) float32 {
	hist := map[int]int{}
	for _, p := range pages {
		for _, l := range p.Lines {
			hist[int(math.Round(float64(l.Size*2)))] += utf8.RuneCountInString(l.Text)
		}
	}
	best, bestN := 20, -1
	for k, v := range hist {
		if v > bestN || (v == bestN && k < best) {
			best, bestN = k, v
		}
	}
	return float32(best) / 2
}

func detectOCR(pages []Page) bool {
	ocrChars, totalChars := 0, 0
	adjPairs, jitterPairs := 0, 0
	for _, p := range pages {
		var prose []Line
		for _, l := range p.Lines {
			n := utf8.RuneCountInString(l.Text)
			totalChars += n
			if l.OCR {
				ocrChars += n
			}
			if !inMargin(p, l.Rect) && n >= 20 && l.Size > 0 {
				prose = append(prose, l)
			}
		}
		sort.SliceStable(prose, func(i, j int) bool { return prose[i].Rect.Y0 < prose[j].Rect.Y0 })
		for i := 1; i < len(prose); i++ {
			a, c := prose[i-1], prose[i]
			if a.Rect.X1 <= c.Rect.X0 || c.Rect.X1 <= a.Rect.X0 {
				continue
			}
			dy := c.Rect.Y0 - a.Rect.Y0
			maxS := max(a.Size, c.Size)
			if dy <= 0 || dy > maxS*2.2 {
				continue
			}
			adjPairs++
			diff := abs32(a.Size - c.Size)
			if diff > 0.3 && diff <= maxS*0.45 {
				jitterPairs++
			}
		}
	}
	if totalChars > 0 && ocrChars*2 > totalChars {
		return true
	}
	return adjPairs >= 4 && jitterPairs*4 >= adjPairs
}

type sizeWeight struct {
	size float32
	n    int
}

func weightedSizePercentile(pages []Page, maxSize float32, q float64) float32 {
	var samples []sizeWeight
	total := 0
	for _, p := range pages {
		for _, l := range p.Lines {
			if l.Size <= 0 || inMargin(p, l.Rect) {
				continue
			}
			if maxSize > 0 && l.Size > maxSize {
				continue
			}
			n := utf8.RuneCountInString(strings.TrimSpace(l.Text))
			if n <= 0 {
				continue
			}
			samples = append(samples, sizeWeight{size: l.Size, n: n})
			total += n
		}
	}
	if total == 0 {
		return 0
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].size < samples[j].size })
	target := int(math.Ceil(float64(total) * q))
	if target < 1 {
		target = 1
	}
	seen := 0
	for _, s := range samples {
		seen += s.n
		if seen >= target {
			return s.size
		}
	}
	return samples[len(samples)-1].size
}

func medianBodySize(pages []Page) float32 {
	if s := weightedSizePercentile(pages, 0, 0.5); s > 0 {
		return s
	}
	return bodySize(pages)
}

func sizePercentile(pages []Page, maxSize float32, q float64) float32 {
	if s := weightedSizePercentile(pages, maxSize, q); s > 0 {
		return s
	}
	return weightedSizePercentile(pages, 0, q)
}

func pagePitch(ordered []*item) float32 {
	var diffs []float32
	for i := 1; i < len(ordered); i++ {
		a, c := ordered[i-1], ordered[i]
		if a.drop || c.drop || a.line == nil || c.line == nil || a.class != c.class {
			continue
		}
		dy := midY(c.rect) - midY(a.rect)
		maxS := max(a.line.Size, c.line.Size)
		if dy <= maxS*0.6 || dy > maxS*3.0 {
			continue
		}
		diffs = append(diffs, dy)
	}
	if len(diffs) < 3 {
		return 0
	}
	sort.Slice(diffs, func(i, j int) bool { return diffs[i] < diffs[j] })
	return diffs[len(diffs)/2]
}

func midY(r pdfapi.Rect) float32 { return (r.Y0 + r.Y1) / 2 }

func normRunning(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Join(strings.Fields(s), "")
	return reDigits.ReplaceAllString(s, "#")
}

func inMargin(p Page, r pdfapi.Rect) bool {
	if p.H <= 0 {
		return false
	}
	return r.Y1 < p.H*0.085 || r.Y0 > p.H*0.915
}

func (b *builder) markRunning() {
	b.running = map[string]int{}
	for _, p := range b.pages {
		seen := map[string]bool{}
		for _, l := range p.Lines {
			if !inMargin(p, l.Rect) {
				continue
			}
			k := normRunning(l.Text)
			if !seen[k] {
				seen[k] = true
				b.running[k]++
			}
		}
	}
}

func (b *builder) isRunning(p Page, l Line) bool {
	if !inMargin(p, l.Rect) {
		return false
	}
	if rePageNum.MatchString(strings.TrimSpace(l.Text)) {
		return true
	}
	min := 3
	if len(b.pages) < 6 {
		min = 2
	}
	return len(b.pages) > 1 && b.running[normRunning(l.Text)] >= min
}

func (b *builder) nextID() string {
	b.n++
	return "b" + strconv.Itoa(b.n)
}

func (b *builder) emit(blk Block) {
	if blk.ID == "" {
		blk.ID = b.nextID()
	}
	if blk.Pages == [2]int{} {
		blk.Pages = [2]int{blk.Page, blk.Page}
	}
	b.res.Blocks = append(b.res.Blocks, blk)
}

func (b *builder) run() {
	b.res.Pages = len(b.pages)
	for pi := range b.pages {
		b.page(pi)
	}
	b.flushPara()
	b.flushTOC()
	if b.startPage == 0 {
		b.finishTitle()
	}
}

type colSplit struct {
	twoCol    bool
	mid       float32
	tol       float32
	leftEdge  float32
	rightEdge float32
	gutter    float32
}

func (cs colSplit) classify(r pdfapi.Rect) int {
	if !cs.twoCol {
		return clsSpan
	}
	switch {
	case r.X1 <= cs.mid+cs.tol:
		return clsLeft
	case r.X0 >= cs.mid-cs.tol:
		return clsRight
	}
	return clsSpan
}

func splitLinesAtGutter(lines []Line, cs colSplit) []Line {
	if !cs.twoCol || cs.gutter <= 0 {
		return lines
	}
	minGap := max(cs.gutter*0.55, 8)
	out := make([]Line, 0, len(lines))
	for _, l := range lines {
		if cs.classify(l.Rect) != clsSpan || len(l.charRects) == 0 {
			out = append(out, l)
			continue
		}
		runes := []rune(l.Text)
		if len(runes) != len(l.charRects) {
			out = append(out, l)
			continue
		}
		best := -1
		var bestW float32
		for i, r := range runes {
			if r != ' ' || i == 0 || i == len(runes)-1 {
				continue
			}
			rc := l.charRects[i]
			if rc.X1 < cs.leftEdge-4 || rc.X0 > cs.rightEdge+4 {
				continue
			}
			if rc.W() >= minGap && rc.W() > bestW {
				best, bestW = i, rc.W()
			}
		}
		if best < 0 {
			out = append(out, l)
			continue
		}
		mkPart := func(rs []rune, rects []pdfapi.Rect, hyph bool) (Line, bool) {
			lo, hi := 0, len(rs)
			for lo < hi && unicode.IsSpace(rs[lo]) {
				lo++
			}
			for hi > lo && unicode.IsSpace(rs[hi-1]) {
				hi--
			}
			if lo >= hi {
				return Line{}, false
			}
			sub := rects[lo:hi]
			box := sub[0]
			for _, rc := range sub[1:] {
				box = box.Union(rc)
			}
			return Line{
				Text:      string(rs[lo:hi]),
				Rect:      box,
				Size:      l.Size,
				OCR:       l.OCR,
				Hyphen:    hyph,
				charRects: append([]pdfapi.Rect(nil), sub...),
			}, true
		}
		if leftL, ok := mkPart(runes[:best], l.charRects[:best], false); ok {
			out = append(out, leftL)
		}
		if rightL, ok := mkPart(runes[best+1:], l.charRects[best+1:], l.Hyphen); ok {
			out = append(out, rightL)
		}
	}
	return out
}

func (b *builder) page(pi int) {
	p := b.pages[pi]
	rawLines := filterAbandonLines(p.Lines, p.Layout)
	var lines []Line
	for _, l := range rawLines {
		if b.isRunning(p, l) {
			continue
		}
		lines = append(lines, l)
	}
	if len(lines) == 0 && len(p.Layout) == 0 && (!b.ocr || p.InkBox == nil) {
		return
	}
	if len(lines) > 0 && b.tocPage(pi, lines) {
		return
	}
	b.flushTOC()

	cs := detectColumns(p, lines)
	if cs.twoCol {
		lines = splitLinesAtGutter(lines, cs)
	}
	items := make([]*item, 0, len(lines))
	for i := range lines {
		l := &lines[i]
		items = append(items, &item{line: l, rect: l.Rect, class: cs.classify(l.Rect)})
	}
	var layoutFigs []pdfapi.Rect
	if len(p.Layout) > 0 {
		items, layoutFigs = b.applyLayoutRegions(pi, p, items, cs)
	}
	items = b.tables(pi, p, items, cs)
	items = b.figures(pi, p, items, cs.twoCol, layoutFigs)
	items = b.detectScannedFigures(pi, p, items, cs, layoutFigs)
	ordered := order(items)
	pitch := pagePitch(ordered)
	var cLeft, cRight [3]float32
	for cls := 0; cls < 3; cls++ {
		cLeft[cls] = float32(math.MaxFloat32)
	}
	for _, it := range ordered {
		if it.drop || it.line == nil || it.class < 0 || it.class >= 3 {
			continue
		}
		if it.rect.X0 < cLeft[it.class] {
			cLeft[it.class] = it.rect.X0
		}
		if it.rect.X1 > cRight[it.class] {
			cRight[it.class] = it.rect.X1
		}
	}
	for cls := 0; cls < 3; cls++ {
		if cLeft[cls] == float32(math.MaxFloat32) {
			cLeft[cls] = 0
		}
	}
	for _, it := range ordered {
		if it.drop {
			continue
		}
		if it.block != nil {
			b.flushPara()
			b.emit(*it.block)
			continue
		}
		if it.breakBefore {
			b.flushPara()
		}
		left, right := float32(0), float32(0)
		if it.class >= 0 && it.class < 3 {
			left, right = cLeft[it.class], cRight[it.class]
		}
		if it.colLeft > 0 {
			left = it.colLeft
		}
		if it.colRight > 0 {
			right = it.colRight
			if b.cur != nil && b.cur.colX1 > it.colRight+b.body*4 {
				b.cur.colX1 = it.colRight
			}
		}
		b.addLine(pi, *it.line, it.class, left, right, pitch)
	}
}

func detectColumns(p Page, lines []Line) colSplit {
	if p.W <= 0 || len(lines) < 10 {
		return colSplit{}
	}
	step := max(p.W/120, 2)
	lo, hi := p.W*0.35, p.W*0.65
	bestScore := -1
	bestMinSide := -1
	bestDist := float32(math.MaxFloat32)
	bestX := float32(-1)

	for x := lo; x <= hi; x += step {
		left, right, cross := 0, 0, 0
		lMinY, lMaxY := float32(math.MaxFloat32), float32(-math.MaxFloat32)
		rMinY, rMaxY := float32(math.MaxFloat32), float32(-math.MaxFloat32)
		for _, l := range lines {
			switch {
			case l.Rect.X1 <= x+4:
				left++
				lMinY = min(lMinY, l.Rect.Y0)
				lMaxY = max(lMaxY, l.Rect.Y1)
			case l.Rect.X0 >= x-4:
				right++
				rMinY = min(rMinY, l.Rect.Y0)
				rMaxY = max(rMaxY, l.Rect.Y1)
			default:
				if l.Rect.W() > p.W*0.45 {
					cross++
				} else {
					cross++
				}
			}
		}
		if left < 5 || right < 5 || cross*2 >= left+right {
			continue
		}
		overlap := min(lMaxY, rMaxY) - max(lMinY, rMinY)
		minSpan := min(lMaxY-lMinY, rMaxY-rMinY)
		if overlap <= 0 || overlap < minSpan*0.4 {
			continue
		}
		score := left + right - cross*2
		minSide := min(left, right)
		dist := abs32(x - p.W/2)
		if score > bestScore ||
			(score == bestScore && minSide > bestMinSide) ||
			(score == bestScore && minSide == bestMinSide && dist < bestDist) {
			bestScore, bestMinSide, bestDist, bestX = score, minSide, dist, x
		}
	}
	if bestX < 0 {
		return colSplit{}
	}
	var leftX1s, rightX0s []float32
	for _, l := range lines {
		switch {
		case l.Rect.X1 <= bestX+4:
			leftX1s = append(leftX1s, l.Rect.X1)
		case l.Rect.X0 >= bestX-4:
			rightX0s = append(rightX0s, l.Rect.X0)
		}
	}
	if len(leftX1s) < 5 || len(rightX0s) < 5 {
		return colSplit{}
	}
	sort.Slice(leftX1s, func(i, j int) bool { return leftX1s[i] < leftX1s[j] })
	sort.Slice(rightX0s, func(i, j int) bool { return rightX0s[i] < rightX0s[j] })
	leftEdge := leftX1s[(len(leftX1s)*9)/10]
	rightEdge := rightX0s[len(rightX0s)/10]
	gutter := rightEdge - leftEdge
	if gutter < 4 {
		return colSplit{}
	}
	mid := (leftEdge + rightEdge) / 2
	tol := min(max(gutter*0.45, 4), 10)
	return colSplit{twoCol: true, mid: mid, tol: tol, leftEdge: leftEdge, rightEdge: rightEdge, gutter: gutter}
}

func sameBand(a, c *item) bool {
	size := float32(6)
	if a.line != nil {
		size = a.line.Size
	}
	if a.block != nil || c.block != nil {
		return false
	}
	return abs32((a.rect.Y0+a.rect.Y1)/2-(c.rect.Y0+c.rect.Y1)/2) <= size*0.45
}

func order(items []*item) []*item {
	sort.SliceStable(items, func(i, j int) bool { return items[i].rect.Y0 < items[j].rect.Y0 })
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && sameBand(items[j-1], items[j]) && items[j].rect.X0 < items[j-1].rect.X0; j-- {
			items[j-1], items[j] = items[j], items[j-1]
		}
	}
	out := make([]*item, 0, len(items))
	var left, right []*item
	flush := func() {
		out = append(out, left...)
		out = append(out, right...)
		left, right = left[:0], right[:0]
	}
	for _, it := range items {
		switch it.class {
		case clsLeft:
			left = append(left, it)
		case clsRight:
			right = append(right, it)
		default:
			flush()
			out = append(out, it)
		}
	}
	flush()
	return out
}

type band struct {
	items []*item
	rect  pdfapi.Rect
}

func bands(items []*item) []band {
	sorted := append([]*item(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].rect.Y0 < sorted[j].rect.Y0 })
	var out []band
	for _, it := range sorted {
		if it.block != nil {
			continue
		}
		cy := (it.rect.Y0 + it.rect.Y1) / 2
		placed := false
		if n := len(out); n > 0 {
			last := &out[n-1]
			ly := (last.rect.Y0 + last.rect.Y1) / 2
			tol := max(it.line.Size, 4) * 0.45
			if abs32(cy-ly) <= tol {
				last.items = append(last.items, it)
				last.rect = last.rect.Union(it.rect)
				placed = true
			}
		}
		if !placed {
			out = append(out, band{items: []*item{it}, rect: it.rect})
		}
	}
	for i := range out {
		sort.Slice(out[i].items, func(a, c int) bool { return out[i].items[a].rect.X0 < out[i].items[c].rect.X0 })
	}
	return out
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func (b *builder) tabular(p Page, bd band, cs colSplit) bool {
	n := len(bd.items)
	if cs.twoCol {
		leftN, rightN := 0, 0
		for _, it := range bd.items {
			switch it.class {
			case clsLeft:
				leftN++
			case clsRight:
				rightN++
			}
		}
		if n == 2 && leftN == 1 && rightN == 1 {
			return false
		}
		if n == 3 && leftN > 0 && rightN > 0 {
			minSameGap := float32(math.MaxFloat32)
			for i := 1; i < len(bd.items); i++ {
				if bd.items[i-1].class == bd.items[i].class {
					minSameGap = min(minSameGap, bd.items[i].rect.X0-bd.items[i-1].rect.X1)
				}
			}
			if minSameGap <= max(bd.items[0].line.Size, b.body)*1.8 {
				return false
			}
		}
	}
	if n >= 3 {
		return true
	}
	if n != 2 {
		return false
	}
	a, c := bd.items[0].rect, bd.items[1].rect
	gap := c.X0 - a.X1
	if b.ocr {
		return gap > max(bd.items[0].line.Size, b.body)*1.8
	}
	return gap > bd.items[0].line.Size*1.2
}

func (b *builder) tables(pi int, p Page, items []*item, cs colSplit) []*item {
	bs := bands(items)
	used := map[*item]bool{}
	var extra []*item
	for i := 0; i < len(bs); i++ {
		capIdx := -1
		if len(bs[i].items) >= 1 && reTableCap.MatchString(bs[i].items[0].line.Text) && len(bs[i].items) <= 2 {
			capIdx = i
		}
		start := i
		if capIdx >= 0 {
			start = i + 1
		}
		end := start
		for end < len(bs) {
			if !b.tabular(p, bs[end], cs) {
				bridge := end > start && end+1 < len(bs) && b.tabular(p, bs[end+1], cs) && bs[end].rect.W() < p.W*0.45
				if !bridge {
					break
				}
			}
			if end > start {
				prev := bs[end-1].rect
				if bs[end].rect.Y0-prev.Y1 > bs[end].items[0].line.Size*2.5 {
					break
				}
			}
			end++
		}
		rows := end - start
		if rows < 2 || (capIdx < 0 && rows < 3) {
			continue
		}
		var rect pdfapi.Rect
		var data [][]string
		for k := start; k < end; k++ {
			row := make([]string, 0, len(bs[k].items))
			for _, it := range bs[k].items {
				row = append(row, it.line.Text)
				used[it] = true
				if rect.Empty() {
					rect = it.rect
				} else {
					rect = rect.Union(it.rect)
				}
			}
			data = append(data, row)
		}
		if capIdx >= 0 {
			for _, it := range bs[capIdx].items {
				it.drop = true
				used[it] = true
			}
			capLines := itemLines(bs[capIdx].items)
			capText, capSpans := joinLinesWithSpans(capLines, repeatPage(pi, len(capLines)))
			capRect := bs[capIdx].rect
			cap := &item{block: &Block{Kind: Caption, Text: capText, Page: pi, Rect: capRect, Spans: capSpans}, rect: capRect}
			cap.class = cs.classify(capRect)
			extra = append(extra, cap)
		}
		pad := float32(4)
		rect = pdfapi.Rect{X0: max(rect.X0-pad, 0), Y0: max(rect.Y0-pad, 0), X1: min(rect.X1+pad, p.W), Y1: min(rect.Y1+pad, p.H)}
		tb := &item{block: &Block{Kind: Table, Rows: data, Page: pi, Rect: rect}, rect: rect}
		tb.class = cs.classify(rect)
		extra = append(extra, tb)
		i = end - 1
	}
	if len(used) == 0 {
		return items
	}
	out := items[:0]
	for _, it := range items {
		if used[it] {
			continue
		}
		out = append(out, it)
	}
	return append(out, extra...)
}

func itemLines(items []*item) []Line {
	out := make([]Line, 0, len(items))
	for _, it := range items {
		out = append(out, *it.line)
	}
	return out
}

func (b *builder) figures(pi int, p Page, items []*item, twoCol bool, layoutFigs []pdfapi.Rect) []*item {
	var extra []*item
	for _, cap := range items {
		if cap.line == nil || cap.drop || !reFigureCap.MatchString(cap.line.Text) {
			continue
		}
		if len(layoutFigs) > 0 && captionNearFigure(cap.rect, layoutFigs) {
			continue
		}
		cr := cap.rect
		left, right := cr.X0, cr.X1
		if twoCol && cap.class != clsSpan {
			if cap.class == clsLeft {
				left, right = colBounds(items, clsLeft, p)
			} else {
				left, right = colBounds(items, clsRight, p)
			}
		} else {
			l0, r0 := colBounds(items, -1, p)
			left, right = min(left, l0), max(right, r0)
		}
		top := float32(p.H * 0.06)
		var noise []*item
		for _, it := range items {
			if it == cap || it.drop || it.rect.Y1 > cr.Y0+0.5 {
				continue
			}
			if it.rect.X1 < left || it.rect.X0 > right {
				continue
			}
			if it.block == nil && b.prose(it, right-left) {
				if it.rect.Y1 > top {
					top = it.rect.Y1
				}
				continue
			}
			if it.block != nil && it.rect.Y1 > top {
				top = it.rect.Y1
			}
		}
		for _, it := range items {
			if it == cap || it.block != nil || it.drop {
				continue
			}
			if it.rect.Y0 >= top-0.5 && it.rect.Y1 <= cr.Y0+0.5 && it.rect.X0 >= left-2 && it.rect.X1 <= right+2 {
				noise = append(noise, it)
			}
		}
		h := cr.Y0 - top
		if h < 40 {
			continue
		}
		for _, it := range noise {
			it.drop = true
		}
		rect := pdfapi.Rect{X0: max(left-2, 0), Y0: top + 2, X1: min(right+2, p.W), Y1: cr.Y0 - 2}
		fig := &item{block: &Block{Kind: Figure, Page: pi, Rect: rect}, rect: rect, class: cap.class}
		extra = append(extra, fig)
	}
	return append(items, extra...)
}

func (b *builder) prose(it *item, width float32) bool {
	l := it.line
	if l.Size < b.body-0.6 {
		return false
	}
	return l.Rect.W() >= width*0.7
}

func colBounds(items []*item, cls int, p Page) (float32, float32) {
	l, r := p.W, float32(0)
	for _, it := range items {
		if it.line == nil || (cls >= 0 && it.class != cls) {
			continue
		}
		l = min(l, it.rect.X0)
		r = max(r, it.rect.X1)
	}
	if r <= l {
		return 0, p.W
	}
	return l, r
}

func endsSentence(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(strings.TrimSpace(s))
	switch r {
	case '.', '!', '?', ':', '。', '！', '？', '：', '”', '"', ')', '）', ';', '；':
		return true
	}
	return false
}

func isHyphenRune(r rune) bool {
	switch r {
	case '-', '\u00ad', '\u2010', '\u2011':
		return true
	}
	return false
}

func endsHyphen(s string) bool {
	s = strings.TrimSpace(s)
	last, sz := utf8.DecodeLastRuneInString(s)
	if !isHyphenRune(last) || len(s) <= sz {
		return false
	}
	before, _ := utf8.DecodeLastRuneInString(s[:len(s)-sz])
	return unicode.IsLetter(before)
}

func startsLower(s string) bool {
	s = strings.TrimSpace(s)
	first, _ := utf8.DecodeRuneInString(s)
	if !unicode.IsLower(first) {
		return false
	}

	for _, r := range strings.Fields(s)[0] {
		if unicode.IsUpper(r) {
			return false
		}
	}
	return true
}

func firstWordWidth(l Line) float32 {
	s := strings.TrimSpace(l.Text)
	total := utf8.RuneCountInString(s)
	if total == 0 || l.Rect.W() <= 0 {
		return 0
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0
	}
	fw := utf8.RuneCountInString(fields[0])
	return l.Rect.W() * float32(fw) / float32(total)
}

func paraSize(lines []Line) float32 {
	if len(lines) == 0 {
		return 0
	}
	if len(lines) == 1 {
		return lines[0].Size
	}
	samples := make([]sizeWeight, 0, len(lines))
	total := 0
	for _, l := range lines {
		n := max(utf8.RuneCountInString(strings.TrimSpace(l.Text)), 1)
		samples = append(samples, sizeWeight{size: l.Size, n: n})
		total += n
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].size < samples[j].size })
	target := (total + 1) / 2
	seen := 0
	for _, s := range samples {
		seen += s.n
		if seen >= target {
			return s.size
		}
	}
	return samples[len(samples)-1].size
}

func (b *builder) addLine(pi int, l Line, class int, left, right, pitch float32) {
	if c := b.cur; c != nil {
		prev := c.lines[len(c.lines)-1]
		if !b.continues(c, prev, l, pi, class, left, pitch) {
			b.flushPara()
		}
	}
	if b.cur == nil {
		b.cur = &para{page: pi, last: pi, rect: l.Rect, colX1: l.Rect.X1, right: right, class: class}
	} else {
		if b.cur.class != class || b.cur.last != pi {
			b.cur.colX1 = l.Rect.X1
		} else {
			b.cur.colX1 = max(b.cur.colX1, l.Rect.X1)
		}
		b.cur.rect = b.cur.rect.Union(l.Rect)
	}
	b.cur.lines = append(b.cur.lines, l)
	b.cur.pages = append(b.cur.pages, pi)
	b.cur.right = right
	b.cur.class = class
	b.cur.last = pi
}

func (b *builder) sameSize(prev, l Line) bool {
	a, c := prev.Size, l.Size
	if !b.ocr {
		return abs32(a-c) <= 0.9
	}
	if a >= b.headSize && b.looksLikeSizeHeading(prev.Text, a) && abs32(a-c) > b.body*0.18 {
		return false
	}
	if c >= b.headSize && b.looksLikeSizeHeading(l.Text, c) && abs32(a-c) > b.body*0.18 {
		return false
	}
	lo, hi := min(a, c), max(a, c)
	if lo > 0 && hi > lo*1.38 && hi-lo > b.body*0.32 {

		if !endsSentence(prev.Text) && (prev.Hyphen || endsHyphen(prev.Text) || startsLower(l.Text)) && hi <= lo*1.65 {
			return true
		}
		return false
	}
	return true
}

func (b *builder) continues(c *para, prev, l Line, pi, class int, left, pagePitch float32) bool {
	if !b.sameSize(prev, l) {
		return false
	}
	if reRefEntry.MatchString(l.Text) && b.inRefs {
		return false
	}
	if isHeadingText(prev.Text) && len(c.lines) == 1 && !prev.Hyphen && !endsHyphen(prev.Text) &&
		(prev.Rect.W() < (c.right-c.rect.X0)*0.88 || !startsLower(l.Text)) {
		return false
	}
	if isHeadingText(l.Text) && endsSentence(prev.Text) {
		return false
	}
	refSize := max(prev.Size, l.Size)
	if b.ocr {
		refSize = max(refSize, b.body)
	}
	if abs32(midY(l.Rect)-midY(prev.Rect)) <= refSize*0.45 && l.Rect.X0 > prev.Rect.X1 && c.class == class && pi == c.last {
		return true
	}
	tol := max(prev.Size*2.5, 12)
	if b.ocr {
		tol = max(refSize*2.5, 12)
	}
	edge := max(c.colX1, l.Rect.X1)
	if len(c.lines) == 1 && l.Rect.Y0 < prev.Rect.Y0-1 {
		edge = c.right
	}
	fw := firstWordWidth(l)
	full := prev.Rect.X1 >= edge-tol
	wrapped := false
	if !full && !endsSentence(prev.Text) {
		indentedNext := l.Rect.X0 > prev.Rect.X0+refSize*1.2 || (left > 0 && l.Rect.X0 > left+refSize*1.2 && prev.Rect.X0 <= left+refSize*0.6)
		colW := edge - left
		if !indentedNext {
			switch {
			case prev.Hyphen || endsHyphen(prev.Text):
				wrapped = true
			case prev.Rect.X1+fw >= edge-tol*1.2 && (colW <= 0 || prev.Rect.W() >= colW*0.45):
				wrapped = true
			case startsLower(l.Text) && prev.Rect.X1 >= edge-max(fw+tol*1.5, tol*2.5) && (colW <= 0 || prev.Rect.W() >= colW*0.45):
				wrapped = true
			}
		}
	}
	if (reTableCap.MatchString(l.Text) || reFigureCap.MatchString(l.Text)) && (!full || endsSentence(prev.Text)) {
		return false
	}
	jumped := c.class != class || pi != c.last || l.Rect.Y0 < prev.Rect.Y0-1
	if jumped {
		if isHeadingText(l.Text) || (b.ocr && l.Size >= b.headSize && b.looksLikeSizeHeading(l.Text, l.Size)) {
			return false
		}
		jEdge := max(c.colX1, c.right)
		jFull := prev.Rect.X1 >= jEdge-tol
		jWrap := prev.Hyphen || endsHyphen(prev.Text) ||
			prev.Rect.X1+fw >= jEdge-tol*1.2 ||
			(startsLower(l.Text) && prev.Rect.X1 >= jEdge-max(fw+tol*1.5, tol*2.5))
		return (jFull || jWrap) && !endsSentence(prev.Text)
	}
	dy := midY(l.Rect) - midY(prev.Rect)
	gap := l.Rect.Y0 - prev.Rect.Y1
	limit := float32(1.75)
	if hasCJK(prev.Text) {
		limit = 2.3
	}
	maxPitch := refSize * limit
	if b.ocr && pagePitch > 0 && pagePitch <= b.body*2.6 {
		maxPitch = max(maxPitch, pagePitch*1.38)
		if dy > pagePitch*1.45 && gap > refSize*0.75 && endsSentence(prev.Text) {
			return false
		}
	}
	if dy > maxPitch && (!b.ocr || gap > refSize*0.75) {
		return false
	}
	if !full && !wrapped {
		return false
	}
	if (l.Rect.X0 > prev.Rect.X0+refSize*1.2 || (len(c.lines) == 1 && left > 0 && l.Rect.X0 > left+refSize*1.2)) && endsSentence(prev.Text) {
		return false
	}
	return true
}

func isHeadingText(s string) bool {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > 90 {
		return false
	}
	return reNamedHead.MatchString(s) || reRefHead.MatchString(s) || reChapter.MatchString(s) ||
		(reNumHeading.MatchString(s) && !endsSentence(s) && wordCount(s) <= 14)
}

func hasSentenceSplit(s string) bool {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= 45 {
		return false
	}
	for i, r := range s {
		if r != '.' && r != '?' && r != '!' && r != '。' && r != '？' && r != '！' {
			continue
		}
		nextIdx := i + utf8.RuneLen(r)
		if nextIdx >= len(s) {
			continue
		}
		nr, _ := utf8.DecodeRuneInString(s[nextIdx:])
		if (r == '.' || r == '?' || r == '!') && !unicode.IsSpace(nr) {
			continue
		}
		before := strings.TrimSpace(s[:i])
		after := strings.TrimSpace(s[nextIdx:])
		if wordCount(before) >= 3 && wordCount(after) >= 4 {
			return true
		}
	}
	return false
}

func (b *builder) looksLikeSizeHeading(text string, size float32) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(text)
	switch first {
	case ',', '.', ';', ':', ')', ']', '»', '”', '’', '，', '。', '；', '：', '）', '】':
		return false
	}
	if startsLower(text) {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(text)
	switch last {
	case ',', ';', '-', '–', '—', '\u00ad', '\u2010', '\u2011', '、', '，', '；':
		return false
	}
	if b.ocr {
		if utf8.RuneCountInString(text) > 120 {
			return false
		}
		if hasSentenceSplit(text) {
			return false
		}
		if !b.looksLikeOCRHeadingText(text, size) {
			return false
		}
		if size < b.body*1.5 && (last == '.' || last == '。') && wordCount(text) > 10 {
			return false
		}
	}
	return true
}

func wordCount(s string) int {
	n := 0
	for _, f := range strings.Fields(s) {
		if f != "" {
			n++
		}
	}
	han := 0
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			han++
		}
	}
	return n + han/2
}

func (b *builder) flushPara() {
	c := b.cur
	if c == nil {
		return
	}
	b.cur = nil
	text, spans := joinLinesWithSpans(c.lines, c.pages)
	if strings.TrimSpace(text) == "" {
		return
	}
	size := paraSize(c.lines)
	blk := Block{Kind: Para, Text: text, Page: c.page, Rect: c.rect, Spans: spans}
	if b.ocr && len(c.lines) == 1 && b.isOCRWatermark(c.page, text, c.rect) {
		blk.Skip = true
		b.emit(blk)
		return
	}
	single := len(c.lines) <= 2
	sizeHeadOK := b.looksLikeSizeHeading(text, size)
	if b.ocr && sizeHeadOK {
		sizeHeadOK = b.looksLikeOCRHeadingBlock(c, text, size)
	}
	switch {
	case reRefHead.MatchString(text) && single:
		blk.Kind = Heading
		blk.Level = b.headingLevel(size, text)
		b.inRefs = true
		b.refLvl = blk.Level
		b.emit(blk)
		return
	case reCapStrict.MatchString(text) || ((reTableCap.MatchString(text) || reFigureCap.MatchString(text)) && utf8.RuneCountInString(text) < 160):
		blk.Kind = Caption
	case single && size >= b.headSize && utf8.RuneCountInString(text) < 200 && sizeHeadOK:
		blk.Kind = Heading
		blk.Level = b.headingLevel(size, text)
	case single && isHeadingText(text) && !b.inRefs && (!b.ocr || b.looksLikeOCRHeadingBlock(c, text, size)):
		blk.Kind = Heading
		blk.Level = b.headingLevel(size, text)
	}
	if blk.Kind == Heading && b.inRefs && blk.Level <= b.refLvl {
		b.inRefs = false
	}
	if b.inRefs && blk.Kind == Para {
		blk.Ref = true
	}
	b.emit(blk)
}

func (b *builder) headingLevel(size float32, text string) int {
	if m := reNumHeading.FindStringSubmatch(strings.TrimSpace(text)); m != nil && size < b.body*1.6 {
		return min(2+strings.Count(strings.TrimSuffix(m[1], "."), "."), 4)
	}
	switch {
	case size >= b.body*1.6:
		return 2
	case size >= b.body*1.25:
		return 2
	}
	return 3
}

func (b *builder) finishTitle() {
	minTitle := b.body * 1.2
	if b.ocr {
		minTitle = max(b.headSize, b.body*1.35)
	}
	best := -1
	var bestSize float32
	for i, blk := range b.res.Blocks {
		if blk.Page > 0 {
			break
		}
		if blk.Kind != Heading && blk.Kind != Para {
			continue
		}
		if blk.Skip {
			continue
		}
		sz := b.blockSize(i)
		if b.ocr && (b.isOCRWatermark(blk.Page, blk.Text, blk.Rect) || !b.looksLikeSizeHeading(blk.Text, sz)) {
			continue
		}
		if sz > bestSize+0.3 && utf8.RuneCountInString(blk.Text) < 300 {
			best, bestSize = i, sz
		}
	}
	if best < 0 {
		return
	}
	t := &b.res.Blocks[best]
	if bestSize < minTitle {
		topTitle := b.ocr && len(b.pages) > 0 && b.pages[0].H > 0 &&
			t.Rect.Y0 < b.pages[0].H*0.25 &&
			bestSize >= b.body*1.20 &&
			!endsSentence(t.Text) &&
			utf8.RuneCountInString(t.Text) <= 120 &&
			b.looksLikeSizeHeading(t.Text, bestSize)
		if !topTitle {
			return
		}
	}
	t.Kind = Heading
	t.Level = 1
	b.res.Title = t.Text
	for i := best + 1; i < len(b.res.Blocks); i++ {
		blk := &b.res.Blocks[i]
		if blk.Page > 0 || blk.Kind == Heading {
			break
		}
		if blk.Kind == Para && utf8.RuneCountInString(blk.Text) < 100 && !endsSentence(blk.Text) {
			blk.Kind = Meta
			continue
		}
		if blk.Kind == Para && utf8.RuneCountInString(blk.Text) < 100 {
			blk.Kind = Meta
			continue
		}
		if blk.Kind == Table || blk.Kind == Figure {
			blk.Skip = true
			continue
		}
		break
	}
}

func (b *builder) blockSize(i int) float32 {
	blk := b.res.Blocks[i]
	p := b.pages[blk.Page]
	var lines []Line
	for _, l := range p.Lines {
		if l.Rect.Y0 >= blk.Rect.Y0-0.5 && l.Rect.Y1 <= blk.Rect.Y1+0.5 && l.Rect.X0 >= blk.Rect.X0-0.5 && l.Rect.X1 <= blk.Rect.X1+0.5 {
			lines = append(lines, l)
		}
	}
	return paraSize(lines)
}

func maybeTOCEnd(s string) bool {
	s = strings.TrimRightFunc(s, unicode.IsSpace)
	if len(s) == 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	if r >= '0' && r <= '9' {
		return true
	}
	switch unicode.ToLower(normalizeOCRRomanRune(r)) {
	case 'i', 'v', 'x', 'l', 'c', 'd', 'm':
		return true
	}
	return false
}

func (b *builder) tocPage(pi int, lines []Line) bool {
	merged := mergeTOCLines(lines)
	headAt := -1
	for i, l := range merged {
		if l.Rect.Y0 > b.pages[pi].H*0.35 {
			break
		}
		if reTOCHead.MatchString(strings.TrimSpace(l.Text)) {
			headAt = i
			break
		}
	}
	matched := 0
	leaders := 0
	effective := 0
	needMatched := headAt >= 0 || b.toc != nil
	for i, l := range merged {
		if i == headAt {
			continue
		}
		if b.ocr && b.isOCRWatermark(pi, l.Text, l.Rect) {
			continue
		}
		effective++
		if !maybeTOCEnd(l.Text) {
			continue
		}
		if needMatched {
			if _, _, ok := matchTOCLine(l.Text); ok {
				matched++
			}
		}
		if strings.ContainsAny(l.Text, ".·•…_") && reTOCLeader.MatchString(normalizeTOCTrailRoman(l.Text)) {
			leaders++
		}
	}
	denom := effective
	if denom == 0 {
		denom = len(merged)
	}
	isTOC := headAt >= 0 && matched >= 3
	if !isTOC && b.toc != nil && matched*2 >= denom && matched >= 3 {
		isTOC = true
	}
	if !isTOC && leaders >= 6 && leaders*2 >= denom {
		isTOC = true
	}
	if !isTOC {
		return false
	}
	b.flushPara()
	if b.toc == nil {
		b.toc = &Block{Kind: TOC, Page: pi, Pages: [2]int{pi, pi}}
		if headAt >= 0 {
			headText, headSpans := joinLinesWithSpans([]Line{merged[headAt]}, []int{pi})
			b.emit(Block{Kind: Heading, Level: 2, Text: headText, Page: pi, Rect: merged[headAt].Rect, Spans: headSpans})
		}
	}
	b.toc.Pages[1] = pi
	var pendingTitle string
	for i, l := range merged {
		if i == headAt || reTOCHead.MatchString(strings.TrimSpace(l.Text)) {
			continue
		}
		if b.ocr && b.isOCRWatermark(pi, l.Text, l.Rect) {
			continue
		}
		t := strings.TrimSpace(l.Text)
		if title, page, ok := matchTOCLine(t); ok {
			if pendingTitle != "" {
				title = joinText(pendingTitle, title)
				pendingTitle = ""
			}
			b.toc.Rows = append(b.toc.Rows, []string{title, page})
			continue
		}
		pendingTitle = joinText(pendingTitle, t)
	}
	if pendingTitle != "" {
		b.toc.Rows = append(b.toc.Rows, []string{pendingTitle, ""})
	}
	return true
}

func (b *builder) flushTOC() {
	if b.toc == nil {
		return
	}
	t := *b.toc
	b.toc = nil
	if len(t.Rows) == 0 {
		return
	}
	b.emit(t)
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r) || (r >= 0x3000 && r <= 0x303f) || (r >= 0xff00 && r <= 0xffef)
}

func hasCJK(s string) bool {
	for _, r := range s {
		if isCJK(r) {
			return true
		}
	}
	return false
}

func joinText(a, c string) string {
	a = strings.TrimRight(a, " ")
	c = strings.TrimLeft(c, " ")
	if a == "" {
		return c
	}
	if c == "" {
		return a
	}
	last, lastSz := utf8.DecodeLastRuneInString(a)
	first, _ := utf8.DecodeRuneInString(c)
	if isHyphenRune(last) && len(a) > lastSz {
		head := a[:len(a)-lastSz]
		before, _ := utf8.DecodeLastRuneInString(head)
		words := strings.Fields(a)
		compound := strings.Count(words[len(words)-1], "-") > 1
		if unicode.IsLetter(before) && unicode.IsLower(first) && !compound {
			return head + c
		}
		if unicode.IsLetter(before) && unicode.IsLetter(first) {
			return a + c
		}
	}
	if isCJK(last) || isCJK(first) {
		return a + c
	}
	return a + " " + c
}

func joinLines(lines []Line) string {
	s, _ := joinLinesWithSpans(lines, nil)
	return s
}

func (r Result) FlowDoc() *flowdoc.Doc {
	blocks := make([]flowdoc.Block, 0, len(r.Blocks))
	for _, blk := range r.Blocks {
		ids := []string{blk.ID}
		switch blk.Kind {
		case Heading:
			lv := min(max(blk.Level, 1), 6)
			if strings.TrimSpace(blk.Text) == "" {
				continue
			}
			blocks = append(blocks, flowdoc.Block{
				Kind:  flowdoc.KindHeading,
				Level: lv,
				IDs:   ids,
				Spans: []flowdoc.Span{{Text: blk.Text}},
			})
		case Caption:
			if strings.TrimSpace(blk.Text) == "" {
				continue
			}
			blocks = append(blocks, flowdoc.Block{
				Kind:  flowdoc.KindParagraph,
				IDs:   ids,
				Spans: []flowdoc.Span{{Text: blk.Text, Italic: true}},
			})
		case Meta:
			if strings.TrimSpace(blk.Text) == "" {
				continue
			}
			blocks = append(blocks, flowdoc.Block{
				Kind:  flowdoc.KindParagraph,
				Align: "center",
				IDs:   ids,
				Spans: []flowdoc.Span{{Text: blk.Text}},
			})
		case Figure, Table, Formula:
			w, h := int((blk.Rect.X1-blk.Rect.X0)*CropScale+0.5), int((blk.Rect.Y1-blk.Rect.Y0)*CropScale+0.5)
			img := &flowdoc.Image{
				Src:    CropSrc(blk.Page, blk.Rect),
				Width:  w,
				Height: h,
			}
			blocks = append(blocks, flowdoc.Block{
				Kind:  flowdoc.KindImage,
				IDs:   ids,
				Image: img,
			})
		case TOC:
			for ri, row := range blk.Rows {
				cells := make([][]flowdoc.Span, len(row))
				for ci, c := range row {
					if c != "" {
						cells[ci] = []flowdoc.Span{{Text: c}}
					}
				}
				var rowIDs []string
				if ri == 0 {
					rowIDs = ids
				}
				blocks = append(blocks, flowdoc.Block{
					Kind:  flowdoc.KindTableRow,
					IDs:   rowIDs,
					Cells: cells,
				})
			}
		default:
			if strings.TrimSpace(blk.Text) == "" {
				continue
			}
			blocks = append(blocks, flowdoc.Block{
				Kind:  flowdoc.KindParagraph,
				IDs:   ids,
				Spans: []flowdoc.Span{{Text: blk.Text}},
			})
		}
	}
	return flowdoc.NewDirect(r.Title, blocks)
}

func (r Result) HTML() string {
	var sb strings.Builder
	sb.WriteString("<html><head><meta charset=\"utf-8\"><title>")
	sb.WriteString(html.EscapeString(r.Title))
	sb.WriteString("</title></head><body>")
	for _, blk := range r.Blocks {
		id := html.EscapeString(blk.ID)
		switch blk.Kind {
		case Heading:
			lv := min(max(blk.Level, 1), 6)
			fmt.Fprintf(&sb, "<h%d id=\"%s\">%s</h%d>", lv, id, html.EscapeString(blk.Text), lv)
		case Caption:
			fmt.Fprintf(&sb, "<p id=\"%s\"><i>%s</i></p>", id, html.EscapeString(blk.Text))
		case Meta:
			fmt.Fprintf(&sb, "<p id=\"%s\" style=\"text-align:center\">%s</p>", id, html.EscapeString(blk.Text))
		case Figure, Table, Formula:
			w, h := int((blk.Rect.X1-blk.Rect.X0)*CropScale+0.5), int((blk.Rect.Y1-blk.Rect.Y0)*CropScale+0.5)
			fmt.Fprintf(&sb, "<p id=\"%s\"><img src=\"%s\" alt=\"\" width=\"%d\" height=\"%d\"></p>", id, CropSrc(blk.Page, blk.Rect), w, h)
		case TOC:
			fmt.Fprintf(&sb, "<table id=\"%s\">", id)
			for _, row := range blk.Rows {
				sb.WriteString("<tr>")
				for _, c := range row {
					sb.WriteString("<td>")
					sb.WriteString(html.EscapeString(c))
					sb.WriteString("</td>")
				}
				sb.WriteString("</tr>")
			}
			sb.WriteString("</table>")
		default:
			fmt.Fprintf(&sb, "<p id=\"%s\">%s</p>", id, html.EscapeString(blk.Text))
		}
	}
	sb.WriteString("</body></html>")
	return sb.String()
}

const cropScheme = "pdfcrop:"

const CropScale = 1.3

func CropSrc(page int, r pdfapi.Rect) string {
	return fmt.Sprintf("%s%d/%.1f/%.1f/%.1f/%.1f", cropScheme, page, r.X0, r.Y0, r.X1, r.Y1)
}

func ParseCrop(src string) (int, pdfapi.Rect, bool) {
	rest, ok := strings.CutPrefix(src, cropScheme)
	if !ok {
		return 0, pdfapi.Rect{}, false
	}
	parts := strings.Split(rest, "/")
	if len(parts) != 5 {
		return 0, pdfapi.Rect{}, false
	}
	page, err := strconv.Atoi(parts[0])
	if err != nil || page < 0 {
		return 0, pdfapi.Rect{}, false
	}
	var v [4]float32
	for i := 0; i < 4; i++ {
		f, err := strconv.ParseFloat(parts[i+1], 32)
		if err != nil {
			return 0, pdfapi.Rect{}, false
		}
		v[i] = float32(f)
	}
	r := pdfapi.Rect{X0: v[0], Y0: v[1], X1: v[2], Y1: v[3]}
	if r.Empty() {
		return 0, pdfapi.Rect{}, false
	}
	return page, r, true
}

func (r Result) Units() []Block {
	var out []Block
	for _, blk := range r.Blocks {
		if blk.Skip {
			continue
		}
		switch blk.Kind {
		case Para, Heading, Caption:
			if strings.TrimSpace(blk.Text) != "" {
				out = append(out, blk)
			}
		case Table, TOC:
			if len(blk.Rows) > 0 {
				out = append(out, blk)
			}
		}
	}
	return out
}

func RowsText(rows [][]string) string {
	lines := make([]string, len(rows))
	for i, row := range rows {
		lines[i] = strings.Join(row, "\t")
	}
	return strings.Join(lines, "\n")
}

func ParseRows(s string) [][]string {
	var out [][]string
	for _, ln := range strings.Split(strings.TrimSpace(s), "\n") {
		ln = strings.TrimRight(ln, "\r ")
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var cells []string
		if strings.Contains(ln, "\t") {
			cells = strings.Split(ln, "\t")
		} else if strings.Contains(ln, " | ") || strings.HasPrefix(ln, "|") {
			t := strings.Trim(ln, "| ")
			if strings.Trim(t, "-:| ") == "" {
				continue
			}
			cells = strings.Split(t, "|")
		} else {
			cells = []string{ln}
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		out = append(out, cells)
	}
	return out
}
