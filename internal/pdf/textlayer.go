package pdf

import (
	"context"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/text"
)

type Quad [4]geom.Point

func (q Quad) Bounds() geom.Rect {
	r := geom.Rect{X0: q[0].X, Y0: q[0].Y, X1: q[0].X, Y1: q[0].Y}
	for _, p := range q[1:] {
		r.X0 = math.Min(r.X0, p.X)
		r.Y0 = math.Min(r.Y0, p.Y)
		r.X1 = math.Max(r.X1, p.X)
		r.Y1 = math.Max(r.Y1, p.Y)
	}
	return r
}

type TextRange struct{ Start, End int }

func (r TextRange) Len() int { return r.End - r.Start }

type TextChar struct {
	Text         string
	Unicode      string
	Quad         Quad
	Bounds       geom.Rect
	InlineBounds geom.Rect
	FontName     string
	FontSize     float64
	Bold, Italic bool
	Sup, Sub     bool
	Baseline     float64
	Angle        int
	Vertical     bool
	Diagonal     bool
	Space        bool
	WordEnd      bool
	LineEnd      bool
	ParagraphEnd bool
	Ignorable    bool
	Invisible    bool
}

type TextWord struct {
	TextRange
	Text   string
	Bounds geom.Rect
}

type TextLine struct {
	TextRange
	Words    TextRange
	Bounds   geom.Rect
	Vertical bool
}

type TextBlock struct {
	TextRange
	Lines  TextRange
	Bounds geom.Rect
}

type TextPage struct {
	Width, Height float64
	Chars         []TextChar
	Words         []TextWord
	Lines         []TextLine
	Blocks        []TextBlock
	raw           []text.Char
	m, inv        geom.Matrix
}

type SearchOptions struct {
	CaseSensitive bool
	WholeWord     bool
	Diacritics    bool
}

type TextMatch struct {
	TextRange
	Quads []Quad
}

func (p *Page) TextPage(ctx context.Context) (*TextPage, error) {
	chars, err := p.Chars(ctx)
	if err != nil {
		return nil, err
	}
	t := newTextPage(chars, p.Transform(0), p.Rotate)
	t.Width, t.Height = p.Size()
	return t, nil
}

func newTextPage(chars []text.Char, m geom.Matrix, rotate int) *TextPage {
	inv, _ := m.Invert()
	t := &TextPage{raw: chars, m: m, inv: inv, Chars: make([]TextChar, len(chars))}
	for i := range chars {
		c := &chars[i]
		var q Quad
		for k := range q {
			q[k] = m.Apply(geom.Point{X: c.Quad[2*k], Y: c.Quad[2*k+1]})
		}
		angle := ((c.Rotation-rotate)%360 + 360) % 360
		bounds := t.userRect(c.Rect)
		inline := t.userRect(c.InlineRect)
		if inline.Width() <= 0 || inline.Height() <= 0 {
			inline = bounds
		}
		t.Chars[i] = TextChar{
			Text:         c.C,
			Unicode:      c.U,
			Quad:         q,
			Bounds:       bounds,
			InlineBounds: inline,
			FontName:     c.FontName,
			FontSize:     c.FontSize,
			Bold:         c.Bold,
			Italic:       c.Italic,
			Sup:          c.Sup,
			Sub:          c.Sub,
			Baseline:     c.Baseline,
			Angle:        angle,
			Vertical:     !c.Diagonal && angle%180 == 90,
			Diagonal:     c.Diagonal,
			Space:        c.SpaceAfter,
			WordEnd:      c.WordBreakAfter || c.SpaceAfter || c.LineBreakAfter || c.ParagraphBreakAfter,
			LineEnd:      c.LineBreakAfter || c.ParagraphBreakAfter,
			ParagraphEnd: c.ParagraphBreakAfter,
			Ignorable:    c.Ignorable,
			Invisible:    c.Invisible,
		}
	}
	t.group()
	return t
}

func (t *TextPage) userRect(r [4]float64) geom.Rect {
	return t.m.TransformRect(geom.Rect{X0: r[0], Y0: r[1], X1: r[2], Y1: r[3]})
}

func (t *TextPage) group() {
	n := len(t.Chars)
	ws, ls, bs := 0, 0, 0
	lw, bl := 0, 0
	var wb, lb, bb geom.Rect
	first := func(b *geom.Rect, r geom.Rect, empty bool) {
		if empty {
			*b = r
		} else {
			*b = b.Union(r)
		}
	}
	for i := 0; i < n; i++ {
		c := &t.Chars[i]
		first(&wb, c.Bounds, i == ws)
		first(&lb, c.Bounds, i == ls)
		first(&bb, c.Bounds, i == bs)
		last := i == n-1
		if c.WordEnd || last {
			if s := t.joinText(ws, i+1, false); s != "" {
				t.Words = append(t.Words, TextWord{TextRange: TextRange{ws, i + 1}, Text: s, Bounds: wb})
			}
			ws = i + 1
		}
		if c.LineEnd || last {
			if len(t.Words) > lw {
				t.Lines = append(t.Lines, TextLine{TextRange: TextRange{ls, i + 1}, Words: TextRange{lw, len(t.Words)}, Bounds: lb, Vertical: c.Vertical})
			}
			ls, lw, ws = i+1, len(t.Words), i+1
		}
		if c.ParagraphEnd || last {
			if len(t.Lines) > bl {
				t.Blocks = append(t.Blocks, TextBlock{TextRange: TextRange{bs, i + 1}, Lines: TextRange{bl, len(t.Lines)}, Bounds: bb})
			}
			bs, bl = i+1, len(t.Lines)
		}
	}
}

func (t *TextPage) joinText(start, end int, spaces bool) string {
	var b strings.Builder
	for i := start; i < end; i++ {
		c := &t.Chars[i]
		if c.Ignorable {
			continue
		}
		b.WriteString(c.Text)
		if spaces && i < end-1 && c.Space && !c.LineEnd {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

func (t *TextPage) Raw() []text.Char { return t.raw }

func (t *TextPage) String() string {
	var b strings.Builder
	for bi, bl := range t.Blocks {
		if bi > 0 {
			b.WriteString("\n\n")
		}
		for li := bl.Lines.Start; li < bl.Lines.End; li++ {
			if li > bl.Lines.Start {
				b.WriteByte('\n')
			}
			l := t.Lines[li]
			b.WriteString(t.joinText(l.Start, l.End, true))
		}
	}
	return b.String()
}

func (t *TextPage) clamp(r TextRange) TextRange {
	r.Start = max(0, min(r.Start, len(t.raw)))
	r.End = max(r.Start, min(r.End, len(t.raw)))
	return r
}

func (t *TextPage) RangeText(r TextRange) string {
	r = t.clamp(r)
	var b strings.Builder
	for _, c := range t.raw[r.Start:r.End] {
		if c.Ignorable {
			continue
		}
		b.WriteString(c.C)
		if c.SpaceAfter || c.LineBreakAfter || c.ParagraphBreakAfter {
			b.WriteByte(' ')
		}
	}
	return strings.TrimSpace(b.String())
}

func (t *TextPage) RangeUserRects(r TextRange) [][4]float64 {
	r = t.clamp(r)
	var out [][4]float64
	var cur [4]float64
	open := false
	for _, c := range t.raw[r.Start:r.End] {
		ir := c.InlineRect
		if !open {
			cur, open = ir, true
		}
		cur = [4]float64{math.Min(cur[0], ir[0]), math.Min(cur[1], ir[1]), math.Max(cur[2], ir[2]), math.Max(cur[3], ir[3])}
		if c.LineBreakAfter {
			out = append(out, cur)
			open = false
		}
	}
	if open {
		out = append(out, cur)
	}
	return out
}

func (t *TextPage) RangeQuads(r TextRange) []Quad {
	r = t.clamp(r)
	var out []Quad
	start := r.Start
	for i := r.Start; i < r.End; i++ {
		c := &t.raw[i]
		if !c.LineBreakAfter && i < r.End-1 {
			continue
		}
		if c.Diagonal {
			a, z := &t.Chars[start], &t.Chars[i]
			out = append(out, Quad{a.Quad[0], z.Quad[1], z.Quad[2], a.Quad[3]})
		} else {
			for _, ur := range t.RangeUserRects(TextRange{start, i + 1}) {
				out = append(out, rectQuad(t.userRect(ur)))
			}
		}
		start = i + 1
	}
	return out
}

func rectQuad(r geom.Rect) Quad {
	return Quad{{X: r.X0, Y: r.Y0}, {X: r.X1, Y: r.Y0}, {X: r.X1, Y: r.Y1}, {X: r.X0, Y: r.Y1}}
}

func (t *TextPage) toUser(p geom.Point) [4]float64 {
	u := t.inv.Apply(p)
	return [4]float64{u.X, u.Y, u.X, u.Y}
}

func (t *TextPage) toUserRect(r geom.Rect) [4]float64 {
	u := t.inv.TransformRect(r.Normalize())
	return [4]float64{u.X0, u.Y0, u.X1, u.Y1}
}

func rectsDist(a, b [4]float64) float64 {
	left := b[2] < a[0]
	right := a[2] < b[0]
	bottom := b[3] < a[1]
	top := a[3] < b[1]
	switch {
	case top && left:
		return math.Hypot(a[0]-b[2], a[3]-b[1])
	case left && bottom:
		return math.Hypot(a[0]-b[2], a[1]-b[3])
	case bottom && right:
		return math.Hypot(a[2]-b[0], a[1]-b[3])
	case right && top:
		return math.Hypot(a[2]-b[0], a[3]-b[1])
	case left:
		return a[0] - b[2]
	case right:
		return b[0] - a[2]
	case bottom:
		return a[1] - b[3]
	case top:
		return b[1] - a[3]
	}
	return 0
}

func ClosestOffset(chars []text.Char, r [4]float64) int {
	dist, idx := math.Inf(1), 0
	for i := range chars {
		if d := rectsDist(chars[i].Rect, r); d < dist {
			dist, idx = d, i
		}
	}
	return idx
}

func (t *TextPage) ClosestChar(p geom.Point) int {
	if len(t.raw) == 0 {
		return -1
	}
	return ClosestOffset(t.raw, t.toUser(p))
}

func (t *TextPage) CharAt(p geom.Point) int {
	u := t.toUser(p)
	for i := range t.raw {
		if rectsDist(t.raw[i].Rect, u) == 0 {
			return i
		}
	}
	return -1
}

func (t *TextPage) OffsetAt(p geom.Point) int {
	if len(t.raw) == 0 {
		return 0
	}
	u := t.toUser(p)
	i := ClosestOffset(t.raw, u)
	c := &t.raw[i]
	cx, cy := (c.Rect[0]+c.Rect[2])/2, (c.Rect[1]+c.Rect[3])/2
	var after bool
	switch c.Rotation {
	case 90:
		after = u[1] > cy
	case 180:
		after = u[0] < cx
	case 270:
		after = u[1] < cy
	default:
		after = u[0] > cx
	}
	if after {
		i++
	}
	return i
}

func (t *TextPage) SelectPoints(a, b geom.Point) TextRange {
	x, y := t.OffsetAt(a), t.OffsetAt(b)
	return TextRange{min(x, y), max(x, y)}
}

func quickIntersect(r1, r2 [4]float64) bool {
	return !(r2[0] > r1[2] || r2[2] < r1[0] || r2[1] > r1[3] || r2[3] < r1[1])
}

func centerRect(r [4]float64) [4]float64 {
	x, y := r[0]+(r[2]-r[0])/2, r[1]+(r[3]-r[1])/2
	return [4]float64{x, y, x, y}
}

func RangeByRects(chars []text.Char, rects [][4]float64) (TextRange, bool) {
	hit := func(c *text.Char) bool {
		cr := centerRect(c.Rect)
		for _, r := range rects {
			if quickIntersect(cr, r) {
				return true
			}
		}
		return false
	}
	start := -1
	for i := range chars {
		if hit(&chars[i]) {
			start = i
			break
		}
	}
	if start < 0 {
		return TextRange{}, false
	}
	end := start
	for i := len(chars) - 1; i >= start; i-- {
		if hit(&chars[i]) {
			end = i
			break
		}
	}
	return TextRange{start, end + 1}, true
}

func (t *TextPage) SelectRect(r geom.Rect) (TextRange, bool) {
	return RangeByRects(t.raw, [][4]float64{t.toUserRect(r)})
}

func (t *TextPage) WordAt(p geom.Point) (TextWord, bool) {
	i := t.CharAt(p)
	if i < 0 {
		return TextWord{}, false
	}
	for _, w := range t.Words {
		if i >= w.Start && i < w.End {
			return w, true
		}
	}
	return TextWord{}, false
}

func (t *TextPage) LineAt(p geom.Point) (TextLine, bool) {
	i := t.CharAt(p)
	if i < 0 {
		return TextLine{}, false
	}
	for _, l := range t.Lines {
		if i >= l.Start && i < l.End {
			return l, true
		}
	}
	return TextLine{}, false
}

func foldText(s string, opt SearchOptions) string {
	if !opt.Diacritics {
		s = norm.NFKD.String(s)
		s = strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Mn, r) {
				return -1
			}
			return r
		}, s)
	}
	if !opt.CaseSensitive {
		s = strings.ToLower(s)
	}
	return s
}

func isCJK(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || (r >= 0x3000 && r <= 0x303f) || (r >= 0xff00 && r <= 0xffef)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
}

func (t *TextPage) Search(query string, opt SearchOptions) []TextMatch {
	q := foldText(strings.Join(strings.Fields(query), " "), opt)
	if q == "" || len(t.raw) == 0 {
		return nil
	}
	var b strings.Builder
	var idx []int32
	put := func(s string, ci int) {
		b.WriteString(s)
		for range len(s) {
			idx = append(idx, int32(ci))
		}
	}
	for i := range t.raw {
		c := &t.raw[i]
		if c.Ignorable {
			continue
		}
		lineEnd := c.LineBreakAfter || c.ParagraphBreakAfter
		if lineEnd && (c.C == "-" || c.C == "­" || c.C == "‐") && i+1 < len(t.raw) {
			continue
		}
		put(foldText(c.C, opt), i)
		if i+1 < len(t.raw) && (c.SpaceAfter || lineEnd) && !(lineEnd && !c.SpaceAfter && isCJK(c.C) && isCJK(t.raw[i+1].C)) {
			put(" ", -1)
		}
	}
	hay := b.String()
	var out []TextMatch
	for pos := 0; pos < len(hay); {
		k := strings.Index(hay[pos:], q)
		if k < 0 {
			break
		}
		s, e := pos+k, pos+k+len(q)
		pos = e
		if opt.WholeWord {
			pr, _ := utf8.DecodeLastRuneInString(hay[:s])
			nr, _ := utf8.DecodeRuneInString(hay[e:])
			fr, _ := utf8.DecodeRuneInString(hay[s:e])
			lr, _ := utf8.DecodeLastRuneInString(hay[s:e])
			if (s > 0 && isWordRune(pr) && isWordRune(fr)) || (e < len(hay) && isWordRune(nr) && isWordRune(lr)) {
				continue
			}
		}
		first, last := -1, -1
		for j := s; j < e; j++ {
			if idx[j] >= 0 {
				if first < 0 {
					first = int(idx[j])
				}
				last = int(idx[j])
			}
		}
		if first < 0 {
			continue
		}
		r := TextRange{first, last + 1}
		out = append(out, TextMatch{TextRange: r, Quads: t.RangeQuads(r)})
	}
	return out
}
