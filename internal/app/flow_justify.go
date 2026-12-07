package app

import (
	"hash/fnv"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/flowdoc"
)

type flowJustifyEntry struct {
	sig    uint64
	pieces []flowPiece
}

const flowJustifySlack = 0.75

func (r *flowReader) justifyBlock(b flowdoc.Block) bool {
	if !r.justify || b.RTL {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(b.Align), "justify") {
		return false
	}
	switch b.Kind {
	case flowdoc.KindParagraph, flowdoc.KindListItem, flowdoc.KindQuote:
		return true
	}
	return false
}

func (r *flowReader) blockOnScreen(block int) bool {
	if r.layout == nil || r.listRect.H <= 0 || block < 0 || block >= len(r.layout.heights) {
		return false
	}
	top := r.blockTop(block) - r.scrollY()
	bottom := top + r.blockHeight(block)
	margin := r.fontSize * r.lineHeight() * 2
	return bottom >= -margin && top <= r.listRect.H+margin
}

func (r *flowReader) blockWraps(block int) bool {
	if r.layout == nil || block < 0 || block >= len(r.layout.heights) {
		return false
	}
	top, _, bottom, _ := r.blockPadding(r.blocks()[block])
	return float64(r.blockHeight(block)) > float64(r.fontSize*1.5+top+bottom)
}

func (r *flowReader) textWidth(b flowdoc.Block) float32 {
	left, right := float32(0), float32(0)
	if b.Kind == flowdoc.KindQuote {
		left, right = 0, r.fontSize*0.4
	} else if b.Indent > 0 && b.Kind != flowdoc.KindListItem {
		left = b.Indent * r.fontSize
	}
	if b.Depth > 0 && b.Kind == flowdoc.KindListItem {
		left = (b.Indent + float32(b.Depth)*1.2) * r.fontSize
	}
	w := r.columnWidth() - left - right
	if b.Kind == flowdoc.KindQuote {
		w -= 15
	}
	return w
}

func (r *flowReader) justifyPieces(block int, b flowdoc.Block, pieces []flowPiece, lineHeight float32) []flowPiece {
	if !r.justifyBlock(b) || r.selDrag || !r.blockOnScreen(block) || !r.blockWraps(block) {
		return pieces
	}
	width := r.textWidth(b)
	if width < 60 {
		return pieces
	}
	sig := r.justifySig(pieces, width)
	if r.justifyCache != nil {
		if e, ok := r.justifyCache[block]; ok && e.sig == sig {
			return e.pieces
		}
	}
	out, ok := r.justifyBuild(b, pieces, width, lineHeight)
	if r.justifyCache == nil || len(r.justifyCache) > 400 {
		r.justifyCache = map[int]flowJustifyEntry{}
	}
	if ok {
		r.justifyCache[block] = flowJustifyEntry{sig: sig, pieces: out}
		return out
	}
	delete(r.justifyCache, block)
	return pieces
}

func (r *flowReader) justifySig(pieces []flowPiece, width float32) uint64 {
	h := fnv.New64a()
	var buf [8]byte
	put := func(v uint64) {
		for i := range buf {
			buf[i] = byte(v >> (8 * i))
		}
		h.Write(buf[:])
	}
	put(uint64(int64(r.cur)))
	put(uint64(int64(uint32(r.fontSize * 100))))
	put(uint64(int64(uint32(width * 100))))
	for _, p := range pieces {
		h.Write([]byte(p.href))
		put(uint64(int64(uint32(p.size * 100))))
		for i, sp := range p.spans {
			h.Write([]byte(sp.Text))
			if i < len(p.metas) {
				m := p.metas[i]
				put(uint64(int64(uint32(m.size * 100))))
				put(uint64(m.weight))
				var flags uint64
				if m.italic {
					flags |= 1
				}
				if m.underline {
					flags |= 2
				}
				if m.strike {
					flags |= 4
				}
				if m.hasBG {
					flags |= 8
				}
				put(flags)
				put(uint64(m.baselineShift*100 + 1<<20))
				put(uint64(m.color.R)<<24 | uint64(m.color.G)<<16 | uint64(m.color.B)<<8 | uint64(m.color.A))
				put(uint64(m.bg.R)<<24 | uint64(m.bg.G)<<16 | uint64(m.bg.B)<<8 | uint64(m.bg.A))
				put(uint64(m.decoColor.R)<<24 | uint64(m.decoColor.G)<<16 | uint64(m.decoColor.B)<<8 | uint64(m.decoColor.A))
				put(uint64(int64(uint32(m.decoThick * 100))))
			}
		}
	}
	return h.Sum64()
}

type flowJustifyChar struct {
	r    rune
	link bool
}

func (r *flowReader) justifyBuild(b flowdoc.Block, pieces []flowPiece, width, lineHeight float32) ([]flowPiece, bool) {
	var all []ui.Span
	var chars []flowJustifyChar
	for _, p := range pieces {
		if p.href != "" {
			st := s.Of(s.Font(flowSerif), s.FontSize(p.size), s.TextColor(p.color), s.Underline(true))
			if p.italic {
				st = s.Of(st, s.Italic(true))
			}
			base := ui.Span{Text: p.text, Style: st}
			all = append(all, base)
			for _, ch := range p.text {
				chars = append(chars, flowJustifyChar{r: ch, link: true})
			}
			continue
		}
		for _, sp := range p.spans {
			if sp.ObjectWidth > 0 {
				return nil, false
			}
			if sp.Text == "" {
				continue
			}
			all = append(all, sp)
			for _, ch := range sp.Text {
				chars = append(chars, flowJustifyChar{r: ch})
			}
		}
	}
	if len(chars) < 2 {
		return nil, false
	}
	t := ui.Untrack(func() *ui.Theme { return ui.Current().Theme() })
	base := s.Of(s.Font(t.Font), s.FontSize(t.FontSize), s.LineHeight(lineHeight))
	lay := ui.ShapeRichTextWith(all, base, ui.TextShape{Width: width})
	if lay == nil {
		return nil, false
	}
	lines := lay.Lines
	if len(lines) < 2 {
		return nil, false
	}
	spacing := make([]float32, len(chars))
	target := width - flowJustifySlack
	touched := false
	for li, ln := range lines {
		if li == len(lines)-1 {
			break
		}
		start, end := ln.Start, ln.End
		if start < 0 || end > len(chars) || end <= start {
			continue
		}
		if end < len(chars) && chars[end].r == '\n' {
			continue
		}
		slack := target - ln.Width
		if slack <= 0.2 {
			continue
		}
		var gaps []int
		for i := start; i < end; i++ {
			if chars[i].link {
				continue
			}
			if chars[i].r == ' ' {
				if i+1 < end {
					gaps = append(gaps, i)
				}
				continue
			}
			if i+1 < end && flowJustifyGap(chars[i].r, chars[i+1].r) {
				gaps = append(gaps, i)
			}
		}
		if len(gaps) == 0 {
			continue
		}
		extra := slack / float32(len(gaps))
		if limit := 0.9 * r.fontSize; extra > limit {
			extra = limit
		}
		for _, i := range gaps {
			spacing[i] = extra
		}
		touched = true
	}
	if !touched {
		return nil, false
	}
	out := make([]flowPiece, 0, len(pieces))
	at := 0
	for _, p := range pieces {
		if p.href != "" {
			out = append(out, p)
			at += len([]rune(p.text))
			continue
		}
		np := p
		np.spans = nil
		np.metas = nil
		for i, sp := range p.spans {
			var meta flowSpanMeta
			if i < len(p.metas) {
				meta = p.metas[i]
			}
			spaced := flowSpacedSpans(sp, spacing, at)
			for _, nsp := range spaced {
				np.spans = append(np.spans, nsp)
				np.metas = append(np.metas, meta)
			}
			at += len([]rune(sp.Text))
		}
		out = append(out, np)
	}
	var textA, textB strings.Builder
	for _, p := range pieces {
		textA.WriteString(p.text)
	}
	verify := make([]ui.Span, 0, len(all))
	for _, p := range out {
		if p.href != "" {
			st := s.Of(s.Font(flowSerif), s.FontSize(p.size), s.Underline(true))
			if p.italic {
				st = s.Of(st, s.Italic(true))
			}
			verify = append(verify, ui.Span{Text: p.text, Style: st})
			continue
		}
		verify = append(verify, p.spans...)
	}
	textB.WriteString(spanText(verify))
	if textA.String() != textB.String() {
		return nil, false
	}
	lay2 := ui.ShapeRichTextWith(verify, base, ui.TextShape{Width: width})
	if lay2 == nil {
		return nil, false
	}
	l2 := lay2.Lines
	if len(l2) != len(lines) {
		return nil, false
	}
	for i := range lines {
		if l2[i].Start != lines[i].Start || l2[i].End != lines[i].End {
			return nil, false
		}
	}
	return out, true
}

func flowSpacedSpans(sp ui.Span, spacing []float32, at int) []ui.Span {
	if sp.Text == "" {
		return nil
	}
	var out []ui.Span
	var sb strings.Builder
	cur := float32(-1)
	flush := func() {
		if sb.Len() == 0 {
			return
		}
		n := sp
		n.Text = sb.String()
		n.Style = s.Of(sp.Style, s.LetterSpacing(cur))
		out = append(out, n)
		sb.Reset()
	}
	i := 0
	for _, r := range sp.Text {
		v := float32(0)
		if at+i < len(spacing) {
			v = spacing[at+i]
		}
		if cur < 0 {
			cur = v
		} else if !flowSameSpacing(cur, v) {
			flush()
			cur = v
		}
		sb.WriteRune(r)
		i++
	}
	flush()
	return out
}

func flowSameSpacing(a, b float32) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 0.01
}

func flowJustifyGap(a, b rune) bool {
	if a == ' ' || b == ' ' || a == '\n' || b == '\n' {
		return false
	}
	if unicode.IsSpace(a) || unicode.IsSpace(b) {
		return false
	}
	wa, wb := flowWide(a), flowWide(b)
	if !wa && !wb {
		return false
	}
	if flowNoGapBefore(b) || flowNoGapAfter(a) {
		return false
	}
	if wa && wb {
		return true
	}
	other := a
	if wa {
		other = b
	}
	return unicode.IsLetter(other) || unicode.IsDigit(other)
}

func flowWide(r rune) bool {
	switch {
	case r >= 0x2E80 && r <= 0x9FFF:
		return true
	case r >= 0xAC00 && r <= 0xD7AF:
		return true
	case r >= 0xF900 && r <= 0xFAFF:
		return true
	case r >= 0xFF00 && r <= 0xFF60:
		return true
	case r >= 0x3000 && r <= 0x303F:
		return true
	}
	return false
}

func flowNoGapBefore(r rune) bool {
	switch r {
	case '。', '，', '、', '；', '：', '？', '！', '）', '】', '》', '」', '』', '〕', '〉', '…', '—', '～', '％', '·', '”', '’':
		return true
	}
	return false
}

func flowNoGapAfter(r rune) bool {
	switch r {
	case '（', '【', '《', '「', '『', '〔', '〈', '“', '‘':
		return true
	}
	return false
}
