package app

import (
	"hash/fnv"
	"strings"
	"unicode"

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
	top := r.blockTop(block) - r.scroll.Y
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

func (r *flowReader) justifyPieces(c *ui.Context, block int, b flowdoc.Block, pieces []flowPiece, lineHeight float32) []flowPiece {
	if c == nil || !r.justifyBlock(b) || r.selDrag || !r.blockOnScreen(block) || !r.blockWraps(block) {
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
	out, ok := r.justifyBuild(c, b, pieces, width, lineHeight)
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
		for _, sp := range p.spans {
			h.Write([]byte(sp.Text))
			put(uint64(int64(uint32(sp.Size * 100))))
			put(uint64(sp.Weight))
			var flags uint64
			if sp.Italic {
				flags |= 1
			}
			if sp.Underline {
				flags |= 2
			}
			if sp.Strikethrough {
				flags |= 4
			}
			put(flags)
			put(uint64(sp.BaselineShift*100 + 1<<20))
			put(uint64(sp.Color.R)<<24 | uint64(sp.Color.G)<<16 | uint64(sp.Color.B)<<8 | uint64(sp.Color.A))
			put(uint64(sp.Background.R)<<24 | uint64(sp.Background.G)<<16 | uint64(sp.Background.B)<<8 | uint64(sp.Background.A))
			put(uint64(sp.DecorationColor.R)<<24 | uint64(sp.DecorationColor.G)<<16 | uint64(sp.DecorationColor.B)<<8 | uint64(sp.DecorationColor.A))
			put(uint64(int64(uint32(sp.DecorationThickness * 100))))
		}
	}
	return h.Sum64()
}

type flowJustifyChar struct {
	r    rune
	link bool
}

func (r *flowReader) justifyBuild(c *ui.Context, b flowdoc.Block, pieces []flowPiece, width, lineHeight float32) ([]flowPiece, bool) {
	var all []ui.Span
	var chars []flowJustifyChar
	for _, p := range pieces {
		if p.href != "" {
			base := ui.Span{Text: p.text, Font: flowSerif, Size: p.size, Color: p.color, Italic: p.italic, Underline: true}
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
	t := c.Theme()
	base := ui.Font{Family: t.Font, Size: t.FontSize, LineHeight: lineHeight}
	lay := ui.ShapeRichTextWith(all, base, ui.TextShape{Width: width})
	if lay == nil {
		return nil, false
	}
	lines := lay.Lines()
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
		slack := target - ln.Rect.W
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
		for _, sp := range p.spans {
			np.spans = append(np.spans, flowSpacedSpans(sp, spacing, at)...)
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
			verify = append(verify, ui.Span{Text: p.text, Font: flowSerif, Size: p.size, Italic: p.italic, Underline: true})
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
	l2 := lay2.Lines()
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
		n.LetterSpacing = cur
		n.NoLetterSpacing = cur == 0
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
