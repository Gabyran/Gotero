package nreader

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"unicode"

	"gotero/internal/pdfapi"
)

type Char struct {
	R      rune
	Page   int
	Offset int
	Line   int
	Rect   pdfapi.Rect
}

type textLineSpan struct {
	start int
	end   int
	rect  pdfapi.Rect
}

type PageText struct {
	Page       int
	Text       string
	Chars      []Char
	Lines      int
	Columns    []pdfapi.Rect
	BodyFontPt float32
	regions    []textRegion
	lines      []textLineSpan
	lineHyphen map[int]bool
}

func (p *PageText) setLineHyphen(line int, hyphen bool) {
	if hyphen {
		if p.lineHyphen == nil {
			p.lineHyphen = map[int]bool{}
		}
		p.lineHyphen[line] = true
		return
	}
	if p.lineHyphen != nil {
		delete(p.lineHyphen, line)
	}
}

type Locator struct {
	Page   int
	Offset int
}

func (l Locator) Before(o Locator) bool {
	if l.Page != o.Page {
		return l.Page < o.Page
	}
	return l.Offset < o.Offset
}

type Selection struct {
	From  Locator
	To    Locator
	Text  string
	Rects map[int][]pdfapi.Rect
}

func (s Selection) Empty() bool { return s.Text == "" }

type Hit struct {
	Page    int
	Offset  int
	Length  int
	Snippet string
	Rects   []pdfapi.Rect
}

const maxCachedTextPages = 32

var errTextInterrupted = errors.New("page text extraction interrupted")

type textFlight struct {
	done chan struct{}
	page *PageText
	err  error
}

type textWarmRequest struct {
	page  int
	ready func()
}

type TextLayer struct {
	doc     pdfapi.Document
	mu      sync.Mutex
	pages   map[int]*PageText
	order   []int
	flights map[int]*textFlight

	warmPage   int
	warmNext   *textWarmRequest
	warmCancel context.CancelFunc
	warmFailed map[int]bool
	warmWG     sync.WaitGroup
	closed     bool
}

func NewTextLayer(doc pdfapi.Document) *TextLayer {
	return &TextLayer{
		doc:        doc,
		pages:      map[int]*PageText{},
		flights:    map[int]*textFlight{},
		warmFailed: map[int]bool{},
	}
}

func (t *TextLayer) Page(ctx context.Context, page int) (*PageText, error) {
	for {
		t.mu.Lock()
		if p, ok := t.pages[page]; ok {
			t.mu.Unlock()
			return p, nil
		}
		f, shared := t.flights[page]
		if !shared {
			f = &textFlight{done: make(chan struct{}), err: errTextInterrupted}
			t.flights[page] = f
		}
		t.mu.Unlock()
		if !shared {
			t.extract(ctx, page, f)
			return f.page, f.err
		}
		select {
		case <-f.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if !abandonedExtraction(f.err) {
			return f.page, f.err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
}

func abandonedExtraction(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func (t *TextLayer) extract(ctx context.Context, page int, f *textFlight) {
	defer func() {
		t.mu.Lock()
		if t.flights[page] == f {
			delete(t.flights, page)
			if f.err == nil {
				t.store(page, f.page)
			}
		}
		t.mu.Unlock()
		close(f.done)
	}()
	quads, err := t.doc.Text(ctx, page)
	if err != nil {
		f.err = err
		return
	}
	f.page, f.err = buildPageText(page, quads), nil
}

func (t *TextLayer) store(page int, p *PageText) {
	if _, exists := t.pages[page]; !exists {
		if len(t.order) >= maxCachedTextPages {
			evict := t.order[0]
			copy(t.order, t.order[1:])
			t.order = t.order[:len(t.order)-1]
			delete(t.pages, evict)
		}
		t.order = append(t.order, page)
	}
	t.pages[page] = p
}

func (t *TextLayer) Warm(page int, ready func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.pages[page] != nil || t.warmFailed[page] {
		return
	}
	if t.warmCancel != nil {
		t.warmNext = nil
		if t.warmPage != page {
			t.warmNext = &textWarmRequest{page: page, ready: ready}
		}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.warmCancel = cancel
	t.warmPage = page
	t.warmWG.Add(1)
	go t.warm(ctx, textWarmRequest{page: page, ready: ready})
}

func (t *TextLayer) warm(ctx context.Context, req textWarmRequest) {
	defer t.warmWG.Done()
	for {
		_, err := t.Page(ctx, req.page)
		t.mu.Lock()
		if ctx.Err() != nil {
			t.mu.Unlock()
			return
		}
		if err != nil {
			t.warmFailed[req.page] = true
		}
		next := t.warmNext
		t.warmNext = nil
		if next == nil {
			t.warmCancel()
			t.warmCancel = nil
		} else {
			t.warmPage = next.page
		}
		t.mu.Unlock()
		if err == nil && req.ready != nil {
			req.ready()
		}
		if next == nil {
			return
		}
		req = *next
	}
}

func (t *TextLayer) Forget() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.forget()
}

func (t *TextLayer) forget() {
	t.pages = map[int]*PageText{}
	t.order = nil
	t.flights = map[int]*textFlight{}
	t.warmFailed = map[int]bool{}
	t.warmNext = nil
	if t.warmCancel != nil {
		t.warmCancel()
		t.warmCancel = nil
	}
}

func (t *TextLayer) Close() {
	t.mu.Lock()
	t.closed = true
	t.forget()
	t.mu.Unlock()
	t.warmWG.Wait()
}

func (t *TextLayer) PageText(ctx context.Context, page int) (string, error) {
	p, err := t.Page(ctx, page)
	if err != nil {
		return "", err
	}
	return p.Text, nil
}

func (t *TextLayer) DocumentText(ctx context.Context, pages []int) (string, error) {
	var b strings.Builder
	for _, page := range pages {
		s, err := t.PageText(ctx, page)
		if err != nil {
			return "", err
		}
		b.WriteString(s)
		b.WriteString("\n\n")
	}
	return b.String(), nil
}

func appendFragChars(out *PageText, b *strings.Builder, page, curLine int, runes []rune, rects []pdfapi.Rect, exact bool) (lastRect pdfapi.Rect, ok bool) {
	if len(runes) == 0 || len(rects) == 0 {
		return pdfapi.Rect{}, false
	}
	if exact {
		for i, r := range runes {
			rc := rects[i]
			if rc.X1 < rc.X0+0.6 {
				rc.X1 = rc.X0 + 0.6
			}
			if rc.Y1 < rc.Y0+0.6 {
				rc.Y1 = rc.Y0 + 0.6
			}
			out.Chars = append(out.Chars, Char{
				R:      r,
				Page:   page,
				Offset: len(out.Chars),
				Line:   curLine,
				Rect:   rc,
			})
			b.WriteRune(r)
			lastRect = rc
			ok = true
		}
		return lastRect, ok
	}
	cum := make([]float32, len(rects)+1)
	for i, r := range rects {
		cum[i+1] = cum[i] + r.W()
	}
	total := cum[len(cum)-1]
	if total <= 0 {
		return pdfapi.Rect{}, false
	}
	rectAt := func(x float32) int {
		idx := sort.Search(len(rects), func(i int) bool { return cum[i+1] > x })
		if idx >= len(rects) {
			idx = len(rects) - 1
		}
		return idx
	}
	absX := func(x float32) float32 {
		idx := rectAt(x)
		return rects[idx].X0 + (x - cum[idx])
	}
	n := float32(len(runes))
	for i, r := range runes {
		fx := total * float32(i) / n
		idx := rectAt(fx)
		band := rects[idx]
		x0 := absX(fx)
		x1 := absX(total * float32(i+1) / n)
		if x1 <= x0 {
			x1 = band.X1
		}
		if x1 > band.X1 {
			x1 = band.X1
		}
		if x0 < band.X0 {
			x0 = band.X0
		}
		rc := pdfapi.Rect{X0: x0, X1: max(x1, x0+0.6), Y0: band.Y0, Y1: band.Y1}
		out.Chars = append(out.Chars, Char{
			R:      r,
			Page:   page,
			Offset: len(out.Chars),
			Line:   curLine,
			Rect:   rc,
		})
		b.WriteRune(r)
		lastRect = rc
		ok = true
	}
	return lastRect, ok
}

func appendSpaceChar(out *PageText, b *strings.Builder, page, curLine int, prevRect, nextRect pdfapi.Rect) {
	gx0, gx1 := prevRect.X1, nextRect.X0
	if gx1 <= gx0 {
		mid := (gx0 + gx1) / 2
		gx0, gx1 = mid, mid+0.6
	}
	out.Chars = append(out.Chars, Char{
		R:      ' ',
		Page:   page,
		Offset: len(out.Chars),
		Line:   curLine,
		Rect:   pdfapi.Rect{X0: gx0, X1: gx1, Y0: min(prevRect.Y0, nextRect.Y0), Y1: max(prevRect.Y1, nextRect.Y1)},
	})
	b.WriteByte(' ')
}

func buildPageText(page int, quads []pdfapi.Quad) *PageText {
	horiz, vert := extractFrags(quads)
	flines := groupFragLines(horiz)
	groups, didSplit := segmentColumns(flines, 0)
	var out *PageText
	if !didSplit {
		out = buildPageTextLinear(page, quads)
	} else {
		out = buildPageTextColumns(page, groups, vert)
	}
	out.Columns = detectPageColumnsFrom(flines, groups, didSplit)
	out.BodyFontPt = computeBodyFontPt(out.Chars)
	out.buildLineSpans()
	return out
}

func computeBodyFontPt(chars []Char) float32 {
	if len(chars) == 0 {
		return 0
	}
	step := max(1, len(chars)/256)
	heights := make([]float32, 0, min(len(chars), 256))
	for i := 0; i < len(chars); i += step {
		ch := chars[i]
		if ch.R <= 32 {
			continue
		}
		if h := ch.Rect.H(); h > 2 {
			heights = append(heights, h)
		}
	}
	if len(heights) == 0 {
		return 0
	}
	sort.Slice(heights, func(i, j int) bool { return heights[i] < heights[j] })
	return heights[len(heights)/2]
}

func (p *PageText) buildLineSpans() {
	if len(p.Chars) == 0 {
		p.lines = nil
		return
	}
	lines := make([]textLineSpan, 0, max(1, p.Lines))
	start := 0
	line := p.Chars[0].Line
	rect := p.Chars[0].Rect
	for i := 1; i < len(p.Chars); i++ {
		ch := p.Chars[i]
		if ch.Line == line {
			rect = rect.Union(ch.Rect)
			continue
		}
		lines = append(lines, textLineSpan{start: start, end: i, rect: rect})
		start = i
		line = ch.Line
		rect = ch.Rect
	}
	lines = append(lines, textLineSpan{start: start, end: len(p.Chars), rect: rect})
	p.lines = lines
}

func buildPageTextLinear(page int, quads []pdfapi.Quad) *PageText {
	qs := make([]pdfapi.Quad, 0, len(quads))
	for _, q := range quads {
		if strings.TrimSpace(q.Text) == "" || len(q.Rects) == 0 {
			continue
		}
		qs = append(qs, q)
	}
	out := &PageText{Page: page}
	var b strings.Builder
	curLine := -1
	var lastRect pdfapi.Rect
	haveLast := false
	for _, q := range qs {
		runes := []rune(q.Text)
		if len(runes) == 0 {
			continue
		}
		exact := len(q.Rects) == len(runes)
		if !exact {
			total := float32(0)
			for _, r := range q.Rects {
				total += r.W()
			}
			if total <= 0 {
				continue
			}
		}
		firstRect := q.Rects[0]
		sameLine := false
		if haveLast && sameLineBand(lastRect.Y0, lastRect.Y1, firstRect) && !(isVerticalStrip(lastRect) && isVerticalStrip(firstRect)) {
			gap := firstRect.X0 - lastRect.X1
			lineH := max(lastRect.H(), firstRect.H())
			if gap >= -2 && gap <= max(lineH*1.25, float32(4)) {
				sameLine = true
			}
		}
		if sameLine {
			appendSpaceChar(out, &b, page, curLine, lastRect, firstRect)
		} else {
			if out.Lines > 0 {
				b.WriteByte('\n')
			}
			curLine = out.Lines
			out.Lines++
		}
		if lr, ok := appendFragChars(out, &b, page, curLine, runes, q.Rects, exact); ok {
			out.setLineHyphen(curLine, q.Hyphen)
			lastRect = lr
			haveLast = true
		}
	}
	out.Text = b.String()
	if len(out.Chars) > 0 {
		rb := out.Chars[0].Rect
		for _, c := range out.Chars[1:] {
			rb = rb.Union(c.Rect)
		}
		out.regions = []textRegion{{rect: rb, start: 0, end: len(out.Chars)}}
	}
	return out
}

func buildPageTextColumns(page int, groups []regionGroup, vert []textFrag) *PageText {
	out := &PageText{Page: page}
	var b strings.Builder
	curLine := -1
	recordRegion := func(start int) {
		if start >= len(out.Chars) {
			return
		}
		rb := out.Chars[start].Rect
		for _, c := range out.Chars[start+1:] {
			rb = rb.Union(c.Rect)
		}
		out.regions = append(out.regions, textRegion{rect: rb, start: start, end: len(out.Chars)})
	}
	for _, grp := range groups {
		regStart := len(out.Chars)
		var lastRect pdfapi.Rect
		var lastLineY0, lastLineY1, lastLineH float32
		lastOrigQuad := -1
		haveLast := false
		for _, fl := range grp.lines {
			if len(fl.frags) == 0 {
				continue
			}
			firstFrag := fl.frags[0]
			firstRect := firstFrag.rects[0]
			sameLine := false
			if haveLast && sameLineBand(lastLineY0, lastLineY1, fl.bounds) {
				gap := firstRect.X0 - lastRect.X1
				lh := max(lastLineH, fl.lineH)
				sameOrig := lastOrigQuad >= 0 && firstFrag.origQuad == lastOrigQuad
				if (sameOrig && gap >= -2 && gap <= max(lh*3.0, float32(20))) || (gap >= -2 && gap <= max(lh*1.25, float32(4))) {
					sameLine = true
				}
			}
			if sameLine {
				appendSpaceChar(out, &b, page, curLine, lastRect, firstRect)
				if fl.bounds.Y0 < lastLineY0 {
					lastLineY0 = fl.bounds.Y0
				}
				if fl.bounds.Y1 > lastLineY1 {
					lastLineY1 = fl.bounds.Y1
				}
				if fl.lineH > lastLineH {
					lastLineH = fl.lineH
				}
			} else {
				if out.Lines > 0 {
					b.WriteByte('\n')
				}
				curLine = out.Lines
				out.Lines++
				lastLineY0, lastLineY1, lastLineH = fl.bounds.Y0, fl.bounds.Y1, fl.lineH
			}
			for fi, f := range fl.frags {
				if fi > 0 && haveLast {
					appendSpaceChar(out, &b, page, curLine, lastRect, f.rects[0])
				}
				if lr, ok := appendFragChars(out, &b, page, curLine, f.runes, f.rects, f.exact); ok {
					out.setLineHyphen(curLine, f.hyphen)
					lastRect = lr
					lastOrigQuad = f.origQuad
					haveLast = true
				}
			}
		}
		recordRegion(regStart)
	}
	for _, f := range vert {
		regStart := len(out.Chars)
		if out.Lines > 0 {
			b.WriteByte('\n')
		}
		curLine = out.Lines
		out.Lines++
		appendFragChars(out, &b, page, curLine, f.runes, f.rects, f.exact)
		recordRegion(regStart)
	}
	out.Text = b.String()
	return out
}

func (p *PageText) at(offset int) (Locator, bool) {
	if len(p.Chars) == 0 {
		return Locator{Page: p.Page}, false
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= len(p.Chars) {
		offset = len(p.Chars) - 1
	}
	return Locator{Page: p.Page, Offset: offset}, true
}

func rectPointDist(r pdfapi.Rect, x, y float32) (dx, dy float32) {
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
	return dx, dy
}

func (p *PageText) hitCharRangeScore(x, y float32, start, end int) (int, float32) {
	best := start
	bestScore := float32(1e18)
	bestY0 := start
	bestY0Score := float32(1e18)
	haveY0 := false
	for i := start; i < end; i++ {
		c := p.Chars[i]
		dx, dy := rectPointDist(c.Rect, x, y)
		score := dy*8 + dx
		if c.R == ' ' {
			score += 0.4
		}
		if dy == 0 {
			if !haveY0 || score < bestY0Score {
				haveY0 = true
				bestY0Score = score
				bestY0 = i
			}
		}
		if score < bestScore {
			bestScore = score
			best = i
		}
	}
	if haveY0 {
		best = bestY0
		bestScore = bestY0Score
	}
	return best, bestScore
}

func (p *PageText) hitRangeScore(x, y float32, start, end int) (int, float32) {
	best, bestScore := p.hitCharRangeScore(x, y, start, end)
	if best >= start && best < end {
		c := p.Chars[best]
		lastOnLine := best+1 == len(p.Chars) || p.Chars[best+1].Line != c.Line
		if lastOnLine && x > c.Rect.X1 && !isVerticalStrip(c.Rect) {
			best++
		}
	}
	return best, bestScore
}

func (p *PageText) hitCharIndex(x, y float32) int {
	if len(p.Chars) == 0 {
		return 0
	}
	if len(p.regions) <= 1 {
		idx, _ := p.hitCharRangeScore(x, y, 0, len(p.Chars))
		return idx
	}
	best := -1
	bestScore := float32(1e18)
	contained := false
	for _, reg := range p.regions {
		if reg.start >= reg.end {
			continue
		}
		if x >= reg.rect.X0 && x <= reg.rect.X1 && y >= reg.rect.Y0 && y <= reg.rect.Y1 {
			contained = true
			idx, sc := p.hitCharRangeScore(x, y, reg.start, reg.end)
			if sc < bestScore {
				bestScore = sc
				best = idx
			}
		}
	}
	if contained && best >= 0 {
		return best
	}
	bestRegDist2 := float32(1e30)
	for _, reg := range p.regions {
		if reg.start >= reg.end {
			continue
		}
		dx, dy := rectPointDist(reg.rect, x, y)
		d2 := dx*dx + dy*dy
		if d2 < bestRegDist2 {
			bestRegDist2 = d2
		}
	}
	for _, reg := range p.regions {
		if reg.start >= reg.end {
			continue
		}
		dx, dy := rectPointDist(reg.rect, x, y)
		d2 := dx*dx + dy*dy
		if d2 <= bestRegDist2+1 {
			idx, sc := p.hitCharRangeScore(x, y, reg.start, reg.end)
			if sc < bestScore {
				bestScore = sc
				best = idx
			}
		}
	}
	if best < 0 {
		return 0
	}
	return best
}

func (p *PageText) HitBoundary(x, y float32) Locator {
	if len(p.Chars) == 0 {
		return Locator{Page: p.Page}
	}
	idx := p.hitCharIndex(x, y)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(p.Chars) {
		return Locator{Page: p.Page, Offset: len(p.Chars)}
	}
	c := p.Chars[idx]
	if isVerticalStrip(c.Rect) {
		if y >= (c.Rect.Y0+c.Rect.Y1)/2 {
			idx++
		}
	} else if x >= (c.Rect.X0+c.Rect.X1)/2 {
		idx++
	}
	return Locator{Page: p.Page, Offset: idx}
}

func charCoveredByRects(cr pdfapi.Rect, rects []pdfapi.Rect) bool {
	cw, ch := cr.W(), cr.H()
	if cw <= 0 || ch <= 0 {
		return false
	}
	for _, rr := range rects {
		rh := rr.H()
		if rr.W() <= 0 || rh <= 0 {
			continue
		}
		ox := min(cr.X1, rr.X1) - max(cr.X0, rr.X0)
		if ox < cw*0.5 {
			continue
		}
		oy := min(cr.Y1, rr.Y1) - max(cr.Y0, rr.Y0)
		needY := ch * 0.5
		if rh < needY {
			needY = rh * 0.5
		}
		if oy >= needY {
			return true
		}
	}
	return false
}

func (p *PageText) RangeIn(rects []pdfapi.Rect) (from, to int, ok bool) {
	if p == nil || len(p.Chars) == 0 || len(rects) == 0 {
		return 0, 0, false
	}
	first, last := -1, -1
	for i, c := range p.Chars {
		if c.Rect.Empty() || unicode.IsSpace(c.R) {
			continue
		}
		if charCoveredByRects(c.Rect, rects) {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return 0, 0, false
	}
	return first, last + 1, true
}

func (p *PageText) TrimRange(from, to int) (int, int) {
	if p == nil || len(p.Chars) == 0 {
		return 0, 0
	}
	a := clampInt(from, 0, len(p.Chars))
	b := clampInt(to, 0, len(p.Chars))
	if b < a {
		a, b = b, a
	}
	for a < b && unicode.IsSpace(p.Chars[a].R) {
		a++
	}
	for b > a && unicode.IsSpace(p.Chars[b-1].R) {
		b--
	}
	return a, b
}

func (p *PageText) Hit(x, y float32) Locator {
	if len(p.Chars) == 0 {
		return Locator{Page: p.Page}
	}
	if len(p.regions) <= 1 {
		idx, _ := p.hitRangeScore(x, y, 0, len(p.Chars))
		return Locator{Page: p.Page, Offset: idx}
	}
	best := -1
	bestScore := float32(1e18)
	contained := false
	for _, reg := range p.regions {
		if reg.start >= reg.end {
			continue
		}
		if x >= reg.rect.X0 && x <= reg.rect.X1 && y >= reg.rect.Y0 && y <= reg.rect.Y1 {
			contained = true
			idx, sc := p.hitRangeScore(x, y, reg.start, reg.end)
			if sc < bestScore {
				bestScore = sc
				best = idx
			}
		}
	}
	if contained && best >= 0 {
		return Locator{Page: p.Page, Offset: best}
	}
	bestRegDist2 := float32(1e30)
	for _, reg := range p.regions {
		if reg.start >= reg.end {
			continue
		}
		dx, dy := rectPointDist(reg.rect, x, y)
		d2 := dx*dx + dy*dy
		if d2 < bestRegDist2 {
			bestRegDist2 = d2
		}
	}
	for _, reg := range p.regions {
		if reg.start >= reg.end {
			continue
		}
		dx, dy := rectPointDist(reg.rect, x, y)
		d2 := dx*dx + dy*dy
		if d2 <= bestRegDist2+1 {
			idx, sc := p.hitRangeScore(x, y, reg.start, reg.end)
			if sc < bestScore {
				bestScore = sc
				best = idx
			}
		}
	}
	if best < 0 {
		best = 0
	}
	return Locator{Page: p.Page, Offset: best}
}

func (p *PageText) RectOf(from, to Locator) []pdfapi.Rect {
	a := clampInt(from.Offset, 0, len(p.Chars))
	b := clampInt(to.Offset, 0, len(p.Chars))
	if a > b {
		a, b = b, a
	}
	var out []pdfapi.Rect
	var cur pdfapi.Rect
	have := false
	lastLine := -1
	for i := a; i < b; i++ {
		c := p.Chars[i]
		if !have || c.Line != lastLine {
			if have {
				out = append(out, cur)
			}
			cur = c.Rect
			have = true
			lastLine = c.Line
			continue
		}
		cur = cur.Union(c.Rect)
	}
	if have {
		out = append(out, cur)
	}
	return out
}

func absF(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (p *PageText) ContainsPoint(x, y, pad float32) bool {
	if p == nil || len(p.Chars) == 0 {
		return false
	}
	if pad < 0 {
		pad = 0
	}
	for _, ln := range p.lines {
		if x < ln.rect.X0-pad || x > ln.rect.X1+pad || y < ln.rect.Y0-pad || y > ln.rect.Y1+pad {
			continue
		}
		for i := ln.start; i < ln.end; i++ {
			r := p.Chars[i].Rect
			if x >= r.X0-pad && x <= r.X1+pad && y >= r.Y0-pad && y <= r.Y1+pad {
				return true
			}
		}
	}
	return false
}

func (t *TextLayer) HasTextAt(ctx context.Context, page int, x, y, pad float32) bool {
	if t == nil {
		return false
	}
	p, err := t.Page(ctx, page)
	if err != nil {
		return false
	}
	return p.ContainsPoint(x, y, pad)
}

func (t *TextLayer) Columns(ctx context.Context, page int) []pdfapi.Rect {
	if t == nil {
		return nil
	}
	p, err := t.Page(ctx, page)
	if err != nil {
		return nil
	}
	return p.Columns
}

func (t *TextLayer) Hit(ctx context.Context, page int, x, y float32) (Locator, error) {
	p, err := t.Page(ctx, page)
	if err != nil {
		return Locator{}, err
	}
	return p.Hit(x, y), nil
}

func (t *TextLayer) Select(ctx context.Context, a, b Locator) (Selection, error) {
	if b.Before(a) {
		a, b = b, a
	}
	sel := Selection{From: a, To: b, Rects: map[int][]pdfapi.Rect{}}
	var text strings.Builder
	for page := a.Page; page <= b.Page; page++ {
		p, err := t.Page(ctx, page)
		if err != nil {
			return Selection{}, err
		}
		from := 0
		to := len(p.Chars)
		if page == a.Page {
			from = clampInt(a.Offset, 0, len(p.Chars))
		}
		if page == b.Page {
			to = clampInt(b.Offset, 0, len(p.Chars))
		}
		if from >= to {
			continue
		}
		text.WriteString(p.span(from, to))
		if page != b.Page {
			text.WriteByte('\n')
		}
		sel.Rects[page] = p.RectOf(Locator{Page: page, Offset: from}, Locator{Page: page, Offset: to})
	}
	sel.Text = strings.TrimSpace(text.String())
	return sel, nil
}

func (p *PageText) span(from, to int) string {
	var b strings.Builder
	for i := from; i < to && i < len(p.Chars); i++ {
		if i > from && p.Chars[i].Line != p.Chars[i-1].Line {
			if p.lineHyphen[p.Chars[i-1].Line] {
				prev := p.Chars[i-1].R
				next := p.Chars[i].R
				if unicode.IsLetter(prev) && unicode.IsLower(next) {
					b.WriteRune(next)
					continue
				}
				if unicode.IsLetter(prev) && unicode.IsLetter(next) {
					b.WriteByte('-')
					b.WriteRune(next)
					continue
				}
			}
			b.WriteByte('\n')
		}
		b.WriteRune(p.Chars[i].R)
	}
	return b.String()
}

func (p *PageText) charIndex(textRune int) int {
	n, nl := 0, 0
	for _, r := range p.Text {
		if n == textRune {
			break
		}
		if r == '\n' {
			nl++
		}
		n++
	}
	return textRune - nl
}

func (t *TextLayer) Search(ctx context.Context, q string, pages []int, limit int, opt SearchOptions) ([]Hit, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	needle := foldSearch(q, opt)
	if limit <= 0 {
		limit = 200
	}
	var hits []Hit
	for _, page := range pages {
		p, err := t.Page(ctx, page)
		if err != nil {
			return nil, err
		}
		text := p.Text
		hay := foldSearch(text, opt)
		from := 0
		for len(hits) < limit {
			i := strings.Index(hay[from:], needle)
			if i < 0 {
				break
			}
			start := from + i
			from = start + len(needle)
			if start+len(needle) > len(text) {
				break
			}
			if opt.WholeWord && !entireWordAt(text, start, start+len(needle)) {
				continue
			}
			runeStart := p.charIndex(len([]rune(text[:start])))
			runeLen := p.charIndex(len([]rune(text[:start+len(needle)]))) - runeStart
			if runeStart >= len(p.Chars) {
				break
			}
			end := min(runeStart+runeLen, len(p.Chars))
			hits = append(hits, Hit{
				Page:    page,
				Offset:  runeStart,
				Length:  runeLen,
				Snippet: snippet(text, start, start+len(needle)),
				Rects: p.RectOf(Locator{Page: page, Offset: runeStart},
					Locator{Page: page, Offset: end}),
			})
		}
		if len(hits) >= limit {
			break
		}
	}
	return hits, nil
}

func snippet(text string, start, end int) string {
	const pad = 40
	lo := max(0, start-pad)
	hi := min(len(text), end+pad)
	s := text[lo:hi]
	s = strings.ReplaceAll(s, "\n", " ")
	if lo > 0 {
		s = "…" + s
	}
	if hi < len(text) {
		s += "…"
	}
	return s
}

func SelectionText(p *PageText, a, b Locator) string {
	res := ""
	for i := a.Offset; i < b.Offset && i < len(p.Chars); i++ {
		res += string(p.Chars[i].R)
	}
	return strings.TrimSpace(res)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func (p *PageText) TextIn(rects []pdfapi.Rect) string {
	inside := func(c Char) bool {
		cx := (c.Rect.X0 + c.Rect.X1) / 2
		cy := (c.Rect.Y0 + c.Rect.Y1) / 2
		for _, r := range rects {
			if cx >= r.X0 && cx <= r.X1 && cy >= r.Y0 && cy <= r.Y1 {
				return true
			}
		}
		return false
	}
	var words []string
	var word []rune
	in, line := 0, -1
	flush := func() {
		if len(word) > 0 && in*2 >= len(word) {
			words = append(words, string(word))
		}
		word, in = word[:0], 0
	}
	for _, c := range p.Chars {
		if c.Rect.Empty() || unicode.IsSpace(c.R) || c.Line != line {
			flush()
			line = c.Line
			if c.Rect.Empty() || unicode.IsSpace(c.R) {
				continue
			}
		}
		word = append(word, c.R)
		if inside(c) {
			in++
		}
	}
	flush()
	var b strings.Builder
	for i, w := range words {
		if i > 0 && !strings.ContainsRune(",.;:!?)]»”’", []rune(w)[0]) {
			b.WriteByte(' ')
		}
		b.WriteString(w)
	}
	return b.String()
}
