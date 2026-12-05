package pdfreflow

import (
	"context"
	"fmt"
	"html"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gotero/internal/pdfapi"
)

type Line struct {
	Text string
	Rect pdfapi.Rect
	Size float32
}

type Page struct {
	W     float32
	H     float32
	Label string
	Lines []Line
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
	Ref   bool
	Skip  bool
}

type Result struct {
	Title  string
	Blocks []Block
	Pages  int
}

func Extract(ctx context.Context, doc pdfapi.Document) ([]Page, error) {
	n := doc.PageCount()
	pages := make([]Page, 0, n)
	for i := 0; i < n; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sz, err := doc.Size(i)
		if err != nil {
			return nil, err
		}
		pg := Page{W: sz.W, H: sz.H}
		if lb, err := doc.Label(i); err == nil {
			pg.Label = lb
		}
		quads, err := doc.Text(ctx, i)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			pages = append(pages, pg)
			continue
		}
		for _, q := range quads {
			pg.Lines = append(pg.Lines, splitQuad(q)...)
		}
		pages = append(pages, pg)
	}
	return pages, nil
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
		t := strings.TrimSpace(string(rs))
		if t == "" || len(rects) == 0 {
			return Line{}, false
		}
		r := rects[0]
		for _, rc := range rects[1:] {
			r = r.Union(rc)
		}
		return Line{Text: t, Rect: r, Size: size}, true
	}
	if len(runes) != len(q.Rects) {
		l, ok := mk(runes, q.Rects)
		if !ok {
			return nil
		}
		return []Line{l}
	}
	var out []Line
	start := 0
	limit := max(size*1.2, 8)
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
	return out
}

var (
	reNumHeading = regexp.MustCompile(`^((?:\d+\.)*\d+|[IVX]+\.|[A-H]\.(?:\d+\.?)*|第[一二三四五六七八九十百\d]+[章节部分篇]|[一二三四五六七八九十]+、|（[一二三四五六七八九十]+）)\s*[\p{Lu}\p{Han}“《]`)
	reChapter    = regexp.MustCompile(`(?i)^(chapter|part|appendix)\s+[\dIVXA-Z]+\b`)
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
	line  *Line
	block *Block
	rect  pdfapi.Rect
	class int
	drop  bool
}

const (
	clsSpan = iota
	clsLeft
	clsRight
)

func Build(pages []Page) Result {
	b := &builder{pages: pages}
	b.body = bodySize(pages)
	b.markRunning()
	b.run()
	return b.res
}

type builder struct {
	pages   []Page
	body    float32
	running map[string]int
	res     Result
	cur     *para
	inRefs  bool
	refLvl  int
	toc     *Block
	n       int
}

type para struct {
	lines []Line
	page  int
	last  int
	rect  pdfapi.Rect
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

func normRunning(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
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
	b.finishTitle()
}

func classify(p Page, r pdfapi.Rect) int {
	mid := p.W / 2
	switch {
	case r.X1 <= mid+4:
		return clsLeft
	case r.X0 >= mid-4:
		return clsRight
	}
	return clsSpan
}

func (b *builder) page(pi int) {
	p := b.pages[pi]
	var lines []Line
	for _, l := range p.Lines {
		if b.isRunning(p, l) {
			continue
		}
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return
	}
	if b.tocPage(pi, lines) {
		return
	}
	b.flushTOC()

	items := make([]*item, 0, len(lines))
	for i := range lines {
		l := &lines[i]
		items = append(items, &item{line: l, rect: l.Rect})
	}
	twoCol := isTwoColumn(p, lines)
	for _, it := range items {
		if twoCol {
			it.class = classify(p, it.rect)
		}
	}
	items = b.tables(pi, p, items, twoCol)
	items = b.figures(pi, p, items, twoCol)
	ordered := order(items)
	for _, it := range ordered {
		if it.drop {
			continue
		}
		if it.block != nil {
			b.flushPara()
			b.emit(*it.block)
			continue
		}
		b.addLine(pi, *it.line, it.class, ordered)
	}
}

func isTwoColumn(p Page, lines []Line) bool {
	if p.W <= 0 {
		return false
	}
	mid := p.W / 2
	left, right, span := 0, 0, 0
	for _, l := range lines {
		switch {
		case l.Rect.X1 <= mid+4:
			left++
		case l.Rect.X0 >= mid-4:
			right++
		default:
			if l.Rect.W() > p.W*0.5 {
				span++
			}
		}
	}
	return left >= 6 && right >= 6 && span*2 < left+right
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

func tabular(p Page, bd band, twoCol bool) bool {
	n := len(bd.items)
	if n >= 3 {
		return true
	}
	if n != 2 {
		return false
	}
	a, c := bd.items[0].rect, bd.items[1].rect
	if twoCol && a.X1 <= p.W/2+4 && c.X0 >= p.W/2-4 && a.W() > p.W*0.25 && c.W() > p.W*0.25 {
		return false
	}
	gap := c.X0 - a.X1
	return gap > bd.items[0].line.Size*1.2
}

func (b *builder) tables(pi int, p Page, items []*item, twoCol bool) []*item {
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
			if !tabular(p, bs[end], twoCol) {
				bridge := end > start && end+1 < len(bs) && tabular(p, bs[end+1], twoCol) && bs[end].rect.W() < p.W*0.45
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
			capText := joinLines(itemLines(bs[capIdx].items))
			capRect := bs[capIdx].rect
			cap := &item{block: &Block{Kind: Caption, Text: capText, Page: pi, Rect: capRect}, rect: capRect}
			cap.class = spanClass(p, capRect, twoCol)
			extra = append(extra, cap)
		}
		pad := float32(4)
		rect = pdfapi.Rect{X0: max(rect.X0-pad, 0), Y0: max(rect.Y0-pad, 0), X1: min(rect.X1+pad, p.W), Y1: min(rect.Y1+pad, p.H)}
		tb := &item{block: &Block{Kind: Table, Rows: data, Page: pi, Rect: rect}, rect: rect}
		tb.class = spanClass(p, rect, twoCol)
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

func spanClass(p Page, r pdfapi.Rect, twoCol bool) int {
	if !twoCol {
		return clsSpan
	}
	return classify(p, r)
}

func itemLines(items []*item) []Line {
	out := make([]Line, 0, len(items))
	for _, it := range items {
		out = append(out, *it.line)
	}
	return out
}

func (b *builder) figures(pi int, p Page, items []*item, twoCol bool) []*item {
	var extra []*item
	for _, cap := range items {
		if cap.line == nil || cap.drop || !reFigureCap.MatchString(cap.line.Text) {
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

func colRight(items []*item, cls int) float32 {
	r := float32(0)
	for _, it := range items {
		if it.line == nil || it.class != cls {
			continue
		}
		r = max(r, it.rect.X1)
	}
	return r
}

func endsSentence(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(strings.TrimSpace(s))
	switch r {
	case '.', '!', '?', ':', '。', '！', '？', '：', '”', '"', ')', '）', ';', '；':
		return true
	}
	return false
}

func (b *builder) addLine(pi int, l Line, class int, ordered []*item) {
	right := colRight(ordered, class)
	if c := b.cur; c != nil {
		prev := c.lines[len(c.lines)-1]
		if !b.continues(c, prev, l, pi, class) {
			b.flushPara()
		}
	}
	if b.cur == nil {
		b.cur = &para{page: pi, last: pi, rect: l.Rect, right: right, class: class}
	} else {
		b.cur.rect = b.cur.rect.Union(l.Rect)
	}
	b.cur.lines = append(b.cur.lines, l)
	b.cur.right = right
	b.cur.class = class
	b.cur.last = pi
}

func (b *builder) continues(c *para, prev, l Line, pi, class int) bool {
	if abs32(prev.Size-l.Size) > 0.9 {
		return false
	}
	if reRefEntry.MatchString(l.Text) && b.inRefs {
		return false
	}
	if isHeadingText(prev.Text) && len(c.lines) == 1 && prev.Rect.W() < (c.right-c.rect.X0)*0.75 {
		return false
	}
	if abs32((l.Rect.Y0+l.Rect.Y1)/2-(prev.Rect.Y0+prev.Rect.Y1)/2) <= l.Size*0.45 && l.Rect.X0 > prev.Rect.X1 && c.class == class && pi == c.last {
		return true
	}
	tol := max(prev.Size*2.5, 12)
	edge := max(c.rect.X1, l.Rect.X1)
	if len(c.lines) == 1 && l.Rect.Y0 < prev.Rect.Y0-1 {
		edge = c.right
	}
	full := prev.Rect.X1 >= edge-tol
	if (reTableCap.MatchString(l.Text) || reFigureCap.MatchString(l.Text)) && (!full || endsSentence(prev.Text)) {
		return false
	}
	jumped := c.class != class || pi != c.last || l.Rect.Y0 < prev.Rect.Y0-1
	if jumped {
		return prev.Rect.X1 >= max(c.rect.X1, c.right)-tol && !endsSentence(prev.Text)
	}
	pitch := l.Rect.Y0 - prev.Rect.Y0
	limit := float32(1.75)
	if hasCJK(prev.Text) {
		limit = 2.3
	}
	if pitch > max(prev.Size, l.Size)*limit {
		return false
	}
	if !full {
		return false
	}
	if l.Rect.X0 > prev.Rect.X0+l.Size*1.2 && endsSentence(prev.Text) {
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
	text := joinLines(c.lines)
	if strings.TrimSpace(text) == "" {
		return
	}
	size := c.lines[0].Size
	blk := Block{Kind: Para, Text: text, Page: c.page, Rect: c.rect}
	single := len(c.lines) <= 2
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
	case single && size >= b.body*1.15 && utf8.RuneCountInString(text) < 200:
		blk.Kind = Heading
		blk.Level = b.headingLevel(size, text)
	case single && isHeadingText(text) && !b.inRefs:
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
	best := -1
	var bestSize float32
	for i, blk := range b.res.Blocks {
		if blk.Page > 0 {
			break
		}
		if blk.Kind != Heading && blk.Kind != Para {
			continue
		}
		sz := b.blockSize(i)
		if sz > bestSize+0.3 && utf8.RuneCountInString(blk.Text) < 300 {
			best, bestSize = i, sz
		}
	}
	if best < 0 || bestSize < b.body*1.2 {
		return
	}
	t := &b.res.Blocks[best]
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
	var best float32
	for _, l := range p.Lines {
		if l.Rect.Y0 >= blk.Rect.Y0-0.5 && l.Rect.Y1 <= blk.Rect.Y1+0.5 && l.Rect.X0 >= blk.Rect.X0-0.5 && l.Rect.X1 <= blk.Rect.X1+0.5 {
			best = max(best, l.Size)
		}
	}
	return best
}

func (b *builder) tocPage(pi int, lines []Line) bool {
	headAt := -1
	for i, l := range lines {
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
	for _, l := range lines {
		if reTOCLine.MatchString(l.Text) {
			matched++
		}
		if reTOCLeader.MatchString(l.Text) {
			leaders++
		}
	}
	isTOC := headAt >= 0 && matched >= 3
	if !isTOC && b.toc != nil && matched*2 >= len(lines) && matched >= 3 {
		isTOC = true
	}
	if !isTOC && leaders >= 6 && leaders*2 >= len(lines) {
		isTOC = true
	}
	if !isTOC {
		return false
	}
	b.flushPara()
	if b.toc == nil {
		b.toc = &Block{Kind: TOC, Page: pi, Pages: [2]int{pi, pi}}
		if headAt >= 0 {
			b.emit(Block{Kind: Heading, Level: 2, Text: strings.TrimSpace(lines[headAt].Text), Page: pi, Rect: lines[headAt].Rect})
		}
	}
	b.toc.Pages[1] = pi
	sorted := append([]Line(nil), lines...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if abs32(sorted[i].Rect.Y0-sorted[j].Rect.Y0) > 2 {
			return sorted[i].Rect.Y0 < sorted[j].Rect.Y0
		}
		return sorted[i].Rect.X0 < sorted[j].Rect.X0
	})
	var pendingTitle string
	for i, l := range sorted {
		if i == headAt || reTOCHead.MatchString(strings.TrimSpace(l.Text)) {
			continue
		}
		t := strings.TrimSpace(l.Text)
		if m := reTOCLine.FindStringSubmatch(t); m != nil {
			title := strings.TrimSpace(strings.TrimRight(m[1], ".·•… _-"))
			if pendingTitle != "" {
				title = joinText(pendingTitle, title)
				pendingTitle = ""
			}
			b.toc.Rows = append(b.toc.Rows, []string{title, m[2]})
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
	last, _ := utf8.DecodeLastRuneInString(a)
	first, _ := utf8.DecodeRuneInString(c)
	if last == '-' && len(a) > 1 {
		before, _ := utf8.DecodeLastRuneInString(a[:len(a)-1])
		words := strings.Fields(a)
		compound := strings.Count(words[len(words)-1], "-") > 1
		if unicode.IsLetter(before) && unicode.IsLower(first) && !compound {
			return a[:len(a)-1] + c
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
	s := ""
	for _, l := range lines {
		s = joinText(s, strings.TrimSpace(l.Text))
	}
	return s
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
		case Figure, Table:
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
