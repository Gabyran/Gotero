package nreader

import (
	"context"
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

type PageText struct {
	Page  int
	Text  string
	Chars []Char
	Lines int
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

type TextLayer struct {
	doc   pdfapi.Document
	mu    sync.Mutex
	pages map[int]*PageText
	order []int
}

func NewTextLayer(doc pdfapi.Document) *TextLayer {
	return &TextLayer{doc: doc, pages: map[int]*PageText{}}
}

func (t *TextLayer) Page(ctx context.Context, page int) (*PageText, error) {
	t.mu.Lock()
	if p, ok := t.pages[page]; ok {
		t.mu.Unlock()
		return p, nil
	}
	t.mu.Unlock()
	quads, err := t.doc.Text(ctx, page)
	if err != nil {
		return nil, err
	}
	p := buildPageText(page, quads)
	t.mu.Lock()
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
	t.mu.Unlock()
	return p, nil
}

func (t *TextLayer) Forget() {
	t.mu.Lock()
	t.pages = map[int]*PageText{}
	t.order = nil
	t.mu.Unlock()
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

func buildPageText(page int, quads []pdfapi.Quad) *PageText {
	qs := make([]pdfapi.Quad, 0, len(quads))
	for _, q := range quads {
		if strings.TrimSpace(q.Text) == "" || len(q.Rects) == 0 {
			continue
		}
		qs = append(qs, q)
	}
	out := &PageText{Page: page}
	var b strings.Builder
	runeCount := 0
	curLine := -1
	var lastRect pdfapi.Rect
	haveLast := false
	for _, q := range qs {
		runes := []rune(q.Text)
		if len(runes) == 0 {
			continue
		}
		exact := len(q.Rects) == len(runes)
		var cum []float32
		var total float32
		if !exact {
			cum = make([]float32, len(q.Rects)+1)
			for i, r := range q.Rects {
				cum[i+1] = cum[i] + r.W()
			}
			total = cum[len(cum)-1]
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
			gx0, gx1 := lastRect.X1, firstRect.X0
			if gx1 <= gx0 {
				mid := (gx0 + gx1) / 2
				gx0, gx1 = mid, mid+0.6
			}
			out.Chars = append(out.Chars, Char{
				R:      ' ',
				Page:   page,
				Offset: runeCount,
				Line:   curLine,
				Rect:   pdfapi.Rect{X0: gx0, X1: gx1, Y0: min(lastRect.Y0, firstRect.Y0), Y1: max(lastRect.Y1, firstRect.Y1)},
			})
			runeCount++
			b.WriteByte(' ')
		} else {
			if out.Lines > 0 {
				b.WriteByte('\n')
			}
			curLine = out.Lines
			out.Lines++
		}
		if exact {
			for i, r := range runes {
				rc := q.Rects[i]
				if rc.X1 < rc.X0+0.6 {
					rc.X1 = rc.X0 + 0.6
				}
				if rc.Y1 < rc.Y0+0.6 {
					rc.Y1 = rc.Y0 + 0.6
				}
				out.Chars = append(out.Chars, Char{
					R:      r,
					Page:   page,
					Offset: runeCount,
					Line:   curLine,
					Rect:   rc,
				})
				runeCount++
				b.WriteRune(r)
				lastRect = rc
				haveLast = true
			}
			continue
		}
		rectAt := func(x float32) int {
			idx := sort.Search(len(q.Rects), func(i int) bool { return cum[i+1] > x })
			if idx >= len(q.Rects) {
				idx = len(q.Rects) - 1
			}
			return idx
		}
		absX := func(x float32) float32 {
			idx := rectAt(x)
			return q.Rects[idx].X0 + (x - cum[idx])
		}
		n := float32(len(runes))
		for i, r := range runes {
			fx := total * float32(i) / n
			idx := rectAt(fx)
			band := q.Rects[idx]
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
				Offset: runeCount,
				Line:   curLine,
				Rect:   rc,
			})
			runeCount++
			b.WriteRune(r)
			lastRect = rc
			haveLast = true
		}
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

func (p *PageText) Hit(x, y float32) Locator {
	if len(p.Chars) == 0 {
		return Locator{Page: p.Page}
	}
	best := 0
	bestScore := float32(1e18)
	for i, c := range p.Chars {
		dy := float32(0)
		if y < c.Rect.Y0 {
			dy = c.Rect.Y0 - y
		} else if y > c.Rect.Y1 {
			dy = y - c.Rect.Y1
		}
		dx := float32(0)
		if x < c.Rect.X0 {
			dx = c.Rect.X0 - x
		} else if x > c.Rect.X1 {
			dx = x - c.Rect.X1
		}
		score := dy*8 + dx
		if c.R == ' ' {
			score += 0.4
		}
		if score < bestScore {
			bestScore = score
			best = i
		}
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
