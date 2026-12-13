package app

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/bmp"
	"golang.org/x/image/webp"
	"gotero/internal/flowdoc"
	"gotero/internal/nreader"
	"gotero/internal/platform"
)

var flowSerif = platform.FontStack(runtime.GOOS, platform.FontSerif)

const flowSans = "system-ui, sans-serif"
const flowMono = "monospace"

type flowMark struct {
	start     int
	end       int
	bg        s.Color
	line      s.Color
	underline bool
	note      bool
	current   bool
}

type flowObject struct {
	at  int
	src string
	alt string
	w   float32
	h   float32
}

type flowSpanMeta struct {
	font          string
	size          float32
	weight        s.Weight
	color         s.Color
	bg            s.Color
	hasBG         bool
	radius        float32
	italic        bool
	underline     bool
	strike        bool
	decoColor     s.Color
	hasDecoColor  bool
	decoThick     float32
	baselineShift float32
}

func (m flowSpanMeta) toSpan(text string) ui.Span {
	attrs := []s.Attr{
		s.Font(m.font),
		s.FontSize(m.size),
		s.TextColor(m.color),
	}
	if m.weight != 0 {
		attrs = append(attrs, s.FontWeight(m.weight))
	}
	if m.italic {
		attrs = append(attrs, s.Italic(true))
	}
	if m.underline {
		attrs = append(attrs, s.Underline(true))
	}
	if m.strike {
		attrs = append(attrs, s.Strikethrough(true))
	}
	if m.hasDecoColor {
		attrs = append(attrs, s.DecorationColor(m.decoColor))
	}
	if m.decoThick > 0 {
		attrs = append(attrs, s.DecorationThickness(m.decoThick))
	}
	if m.baselineShift != 0 {
		attrs = append(attrs, s.BaselineShift(m.baselineShift))
	}
	if m.hasBG {
		attrs = append(attrs, s.Background(m.bg))
	}
	if m.radius > 0 {
		attrs = append(attrs, s.Radius(m.radius))
	}
	return ui.Span{Text: text, Style: s.Of(attrs...)}
}

type flowPiece struct {
	text     string
	spans    []ui.Span
	metas    []flowSpanMeta
	href     string
	footnote bool
	size     float32
	italic   bool
	color    s.Color
}

func decodeFlowBitmap(data []byte) (*ui.Bitmap, float32, float32) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err == nil {
		b := img.Bounds()
		return ui.NewBitmap(img), float32(b.Dx()), float32(b.Dy())
	}
	if img, err := webp.Decode(bytes.NewReader(data)); err == nil {
		b := img.Bounds()
		return ui.NewBitmap(img), float32(b.Dx()), float32(b.Dy())
	}
	if img, err := bmp.Decode(bytes.NewReader(data)); err == nil {
		b := img.Bounds()
		return ui.NewBitmap(img), float32(b.Dx()), float32(b.Dy())
	}
	return nil, 0, 0
}

func flowColor(str string) (s.Color, bool) {
	str = strings.TrimSpace(strings.ToLower(str))
	if str == "" {
		return s.Color{}, false
	}
	if strings.HasPrefix(str, "#") {
		h := str[1:]
		if len(h) == 3 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		}
		if len(h) != 6 {
			return s.Color{}, false
		}
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return s.Color{}, false
		}
		return s.RGB(uint8(v>>16), uint8(v>>8), uint8(v)), true
	}
	if strings.HasPrefix(str, "rgb") {
		i := strings.IndexByte(str, '(')
		j := strings.LastIndexByte(str, ')')
		if i < 0 || j < i {
			return s.Color{}, false
		}
		parts := strings.Split(str[i+1:j], ",")
		if len(parts) < 3 {
			return s.Color{}, false
		}
		var vals [3]uint8
		for k := 0; k < 3; k++ {
			p := strings.TrimSpace(strings.TrimSuffix(parts[k], "%"))
			f, err := strconv.ParseFloat(p, 32)
			if err != nil {
				return s.Color{}, false
			}
			if strings.HasSuffix(parts[k], "%") {
				f *= 2.55
			}
			vals[k] = uint8(flowClampF(float32(f), 0, 255))
		}
		return s.RGB(vals[0], vals[1], vals[2]), true
	}
	switch str {
	case "black":
		return s.RGBA(0, 0, 0, 1), true
	case "white":
		return s.RGBA(255, 255, 255, 1), true
	case "red":
		return s.RGB(220, 38, 38), true
	case "blue":
		return s.RGB(37, 99, 235), true
	case "green":
		return s.RGB(22, 163, 74), true
	case "gray", "grey":
		return s.RGB(113, 113, 122), true
	}
	return s.Color{}, false
}

func flowColorContrasts(c, bg s.Color) bool {
	d := flowLumaColor(c) - flowLumaColor(bg)
	if d < 0 {
		d = -d
	}
	return d >= 30
}

func (r *flowReader) shade(a float32) s.Color {
	if r.themeDark {
		return s.RGBA(255, 255, 255, a)
	}
	return s.RGBA(0, 0, 0, a)
}

func (r *flowReader) muted(l float32) s.Color {
	fg := r.pageForeground()
	bg := r.pageBackground()
	return fg.Mix(bg, l)
}

func flowAnnotColor(col string, dark bool) s.Color {
	c := s.Hex(nreader.ColorHex(col))
	if dark {
		l := flowLumaColor(c) / 255
		if l < 0.7 {
			t := (0.8 - l) / 0.8
			if t > 1 {
				t = 1
			}
			mix := func(v uint8) uint8 { return uint8(float32(v) + t*(255-float32(v))*0.75) }
			c = s.RGB(mix(c.R), mix(c.G), mix(c.B))
		}
	}
	return c
}

func flowHighlight(c s.Color, dark bool) s.Color {
	if dark {
		return s.RGBA(c.R, c.G, c.B, 0.34)
	}
	if flowLumaColor(c) > 190 {
		return s.RGBA(c.R, c.G, c.B, 0.55)
	}
	return s.RGBA(c.R, c.G, c.B, 0.32)
}

func headingScale(level int) float32 {
	switch {
	case level <= 1:
		return 1.75
	case level == 2:
		return 1.3
	}
	return 1
}

func (r *flowReader) annotBackground(c s.Color) s.Color {
	if !r.themeDark {
		return flowHighlight(c, false)
	}
	bg := r.pageBackground()
	fg := r.pageForeground()
	for _, a := range []float32{0.34, 0.28, 0.22, 0.16, 0.1, 0.05} {
		blend := blendColor(bg, c, a)
		if colorContrast(fg, blend) >= 4.5 {
			return s.RGBA(c.R, c.G, c.B, a)
		}
	}
	return s.RGBA(c.R, c.G, c.B, 0.05)
}

func blendColor(bg, fg s.Color, a float32) s.Color {
	mix := func(x, y uint8) uint8 {
		return uint8(float32(x)*(1-a) + float32(y)*a + 0.5)
	}
	return s.RGBA(mix(bg.R, fg.R), mix(bg.G, fg.G), mix(bg.B, fg.B), 1)
}

func colorContrast(a, b s.Color) float32 {
	l1, l2 := relativeLuminance(a), relativeLuminance(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func relativeLuminance(c s.Color) float32 {
	lin := func(v uint8) float32 {
		f := float32(v) / 255
		if f <= 0.03928 {
			return f / 12.92
		}
		return powf((f+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func powf(x, y float32) float32 { return float32(math.Pow(float64(x), float64(y))) }

func (r *flowReader) ensureMarks() {
	r.searchMu.Lock()
	hitsVer := r.hitsVer
	r.searchMu.Unlock()
	if !r.marksDirty && r.marksChapter == r.cur && r.marksHits == hitsVer {
		return
	}
	r.marks = map[int][]flowMark{}
	r.marksChapter = r.cur
	r.marksHits = hitsVer
	r.marksDirty = false
	ch := r.currentChapter()
	if ch == nil || ch.doc == nil {
		return
	}
	accent := s.RGB(191, 133, 0)
	r.searchMu.Lock()
	hits := append([]flowHit(nil), r.hits...)
	idx := r.hitIdx
	r.searchMu.Unlock()
	for i := range r.annots {
		a := &r.annots[i]
		r.resolveAnnot(a)
		if !a.ok || a.chapter != r.cur {
			continue
		}
		if a.Type != "highlight" && a.Type != "underline" && a.Type != "note" {
			continue
		}
		col := flowAnnotColor(a.Color, r.themeDark)
		m := flowMark{start: a.start, end: a.end, line: col, underline: a.Type == "underline", note: a.Type == "note"}
		if a.Type != "underline" && a.Type != "note" {
			m.bg = flowHighlight(col, r.themeDark)
		}
		b0 := ch.doc.BlockAt(a.start)
		if b0 < 0 {
			continue
		}
		b1 := b0
		if a.end > a.start {
			if last := ch.doc.BlockAt(a.end - 1); last > b1 {
				b1 = last
			}
		}
		for b := b0; b <= b1; b++ {
			r.marks[b] = append(r.marks[b], m)
		}
	}
	for i, h := range hits {
		if h.Chapter != r.cur {
			continue
		}
		if !r.highlightAll && i != idx {
			continue
		}
		b := ch.doc.BlockAt(h.Start)
		if b < 0 {
			continue
		}
		m := flowMark{start: h.Start, end: h.End, bg: s.RGBA(accent.R, accent.G, accent.B, 0.25), current: i == idx}
		if i == idx {
			m.bg = s.RGBA(accent.R, accent.G, accent.B, 0.55)
		}
		r.marks[b] = append(r.marks[b], m)
	}
}

func (r *flowReader) blockMarks(i int) []flowMark {
	if r.marks == nil {
		return nil
	}
	return r.marks[i]
}

func (r *flowReader) spanSpec(ch *flowChapter, b flowdoc.Block, sp flowdoc.Span, fg s.Color) flowSpanMeta {
	size := r.fontSize
	switch b.Kind {
	case flowdoc.KindHeading:
		size *= headingScale(b.Level)
	case flowdoc.KindCaption:
		size *= 0.85
	case flowdoc.KindTableRow:
		size *= 0.92
	case flowdoc.KindPre:
		size *= 0.92
	}
	if sp.Scale > 0 && sp.Scale != 1 {
		scaled := size * sp.Scale
		if b.Kind == flowdoc.KindHeading && scaled > size {
			scaled = size
		}
		size = scaled
	}
	out := flowSpanMeta{font: flowSerif, size: size, color: fg}
	if b.Kind == flowdoc.KindPre || sp.Code {
		out.font = flowMono
	}
	switch {
	case b.Kind == flowdoc.KindHeading && b.Level >= 3:
		out.weight = 600
	case b.Kind == flowdoc.KindHeading:
		out.weight = 400
	case sp.Bold:
		out.weight = 600
	}
	if b.Kind == flowdoc.KindCaption {
		out.font = flowSans
		out.color = r.muted(0.45)
	}
	if b.Kind == flowdoc.KindQuote {
		out.color = r.muted(0.25)
	}
	if sp.Italic {
		out.italic = true
	}
	if sp.Underline {
		out.underline = true
	}
	if sp.Strike {
		out.strike = true
	}
	if sp.Sup || sp.Sub {
		out.size = size * 0.72
		shift := size * 0.38
		if sp.Sub {
			shift = -shift
		}
		out.baselineShift = shift
	}
	if sp.Code && b.Kind != flowdoc.KindPre {
		out.size = size * 0.94
		out.bg = r.shade(0.08)
		out.hasBG = true
		out.radius = 3
	}
	if c, ok := flowColor(sp.Background); ok {
		out.bg = c
		out.hasBG = true
		out.radius = 2
	}
	if c, ok := flowColor(sp.Color); ok {
		if !r.themeDark || (flowLumaColor(c) < 200 && flowColorContrasts(c, r.pageBackground())) {
			out.color = c
		}
	}
	if sp.Href != "" {
		out.color = r.accent
		out.underline = true
	}
	return out
}

func (r *flowReader) spanFrom(ch *flowChapter, b flowdoc.Block, sp flowdoc.Span, fg s.Color) ui.Span {
	return r.spanSpec(ch, b, sp, fg).toSpan(sp.Text)
}

func (r *flowReader) decorateMeta(meta flowSpanMeta, marks []flowMark, start, end int) flowSpanMeta {
	for _, m := range marks {
		if m.end <= start || m.start >= end {
			continue
		}
		if m.note {
			continue
		}
		if m.bg.A > 0 {
			meta.bg = m.bg
			meta.hasBG = true
			meta.radius = 2
		}
		if m.underline {
			meta.underline = true
			meta.decoColor = m.line
			meta.hasDecoColor = true
			meta.decoThick = 2
		}
		if m.current {
			if meta.weight < 600 {
				meta.weight = 600
			}
		}
	}
	return meta
}

func (r *flowReader) blockPieces(ch *flowChapter, i int, b flowdoc.Block, fg s.Color) ([]flowPiece, []flowObject, []int) {
	marks := r.blockMarks(i)
	selFrom, selTo, hasSel := r.selectionDocRange(i, b)
	var pieces []flowPiece
	var objects []flowObject
	var docAt []int
	runes := 0
	curFoot := false
	maxW := r.columnWidth() - b.Indent*r.fontSize - float32(b.Depth)*r.fontSize
	if maxW < 160 {
		maxW = 160
	}
	flush := func(spans []ui.Span, metas []flowSpanMeta, href string) {
		if len(spans) == 0 {
			return
		}
		var sb strings.Builder
		for _, sp := range spans {
			sb.WriteString(sp.Text)
		}
		if sb.Len() == 0 {
			return
		}
		p := flowPiece{spans: spans, metas: metas, text: sb.String(), href: href, footnote: curFoot}
		if len(metas) > 0 {
			last := metas[len(metas)-1]
			p.size, p.italic, p.color = last.size, last.italic, last.color
		}
		pieces = append(pieces, p)
	}
	var cur []ui.Span
	var curMetas []flowSpanMeta
	curHref := ""
	emit := func(sp ui.Span, meta flowSpanMeta, href string) {
		if href != curHref && len(cur) > 0 {
			flush(cur, curMetas, curHref)
			cur = nil
			curMetas = nil
		}
		curHref = href
		cur = append(cur, sp)
		curMetas = append(curMetas, meta)
	}
	emitText := func(text string, start int) {
		off := start
		for _, ch := range text {
			docAt = append(docAt, off)
			if ch > 0xFFFF {
				off += 2
			} else {
				off++
			}
		}
	}
	marker := func(start int) {
		meta := flowSpanMeta{font: flowSerif, size: r.fontSize, color: r.muted(0.35)}
		sp := meta.toSpan("▏")
		emit(sp, meta, "")
		docAt = append(docAt, start)
		runes++
	}
	for _, sp := range b.Spans {
		if sp.Image != nil {
			img := r.imageFor(ch, sp.Image.Src, sp.Image.Alt)
			w, h := float32(200), float32(120)
			if img != nil && !img.failed && img.w > 0 && img.h > 0 {
				w, h = img.w, img.h
				if w > maxW {
					h = h * maxW / w
					w = maxW
				}
			}
			if len(cur) > 0 {
				flush(cur, curMetas, curHref)
				cur = nil
				curMetas = nil
			}
			curHref = ""
			obj := flowObject{at: runes, src: sp.Image.Src, alt: sp.Image.Alt, w: w, h: h}
			objects = append(objects, obj)
			pieces = append(pieces, flowPiece{
				spans: []ui.Span{{Text: "\uFFFC", ObjectWidth: w, ObjectHeight: h}},
				metas: []flowSpanMeta{{size: r.fontSize}},
				text:  "\uFFFC",
			})
			docAt = append(docAt, sp.Start)
			runes++
			continue
		}
		if sp.Text == "" {
			continue
		}
		base := r.spanSpec(ch, b, sp, fg)
		segs := splitMarked(sp.Text, sp.Start, sp.Start+utf16LenString(sp.Text), marks, selFrom, selTo, hasSel)
		for _, seg := range segs {
			if noteMarkAt(marks, seg.start) {
				marker(seg.start)
			}
			meta := r.decorateMeta(base, marks, seg.start, seg.end)
			if hasSel && seg.end > selFrom && seg.start < selTo {
				meta.bg = r.selectionColor
				meta.hasBG = true
				meta.radius = 2
			}
			out := meta.toSpan(seg.text)
			emit(out, meta, sp.Href)
			curFoot = sp.Footnote
			emitText(seg.text, seg.start)
			runes += len([]rune(seg.text))
		}
	}
	if len(cur) > 0 {
		flush(cur, curMetas, curHref)
	}
	if len(b.Cells) > 0 {
		pieces = nil
		docAt = nil
		runes = 0
		for ci, cell := range b.Cells {
			if ci > 0 {
				sepMeta := r.spanSpec(ch, b, flowdoc.Span{Text: "    "}, fg)
				sep := sepMeta.toSpan("    ")
				if len(pieces) > 0 {
					pieces[len(pieces)-1].spans = append(pieces[len(pieces)-1].spans, sep)
					pieces[len(pieces)-1].metas = append(pieces[len(pieces)-1].metas, sepMeta)
					pieces[len(pieces)-1].text += sep.Text
				}
				runes += 4
			}
			for _, sp := range cell {
				if sp.Text == "" {
					continue
				}
				base := r.spanSpec(ch, b, sp, fg)
				segs := splitMarked(sp.Text, sp.Start, sp.Start+utf16LenString(sp.Text), marks, selFrom, selTo, hasSel)
				for _, seg := range segs {
					meta := r.decorateMeta(base, marks, seg.start, seg.end)
					if hasSel && seg.end > selFrom && seg.start < selTo {
						meta.bg = r.selectionColor
						meta.hasBG = true
						meta.radius = 2
					}
					out := meta.toSpan(seg.text)
					pieces = append(pieces, flowPiece{
						spans:  []ui.Span{out},
						metas:  []flowSpanMeta{meta},
						text:   out.Text,
						size:   meta.size,
						italic: meta.italic,
						color:  meta.color,
						href:   sp.Href,
					})
					runes += len([]rune(out.Text))
				}
			}
		}
	}
	_ = runes
	return pieces, objects, docAt
}

func noteMarkAt(marks []flowMark, at int) bool {
	for _, m := range marks {
		if m.note && m.start == at {
			return true
		}
	}
	return false
}

type markedSeg struct {
	text       string
	start, end int
}

func splitMarked(s string, start, end int, marks []flowMark, selFrom, selTo int, hasSel bool) []markedSeg {
	cuts := []int{0, utf16LenString(s)}
	if hasSel {
		if selFrom > start && selFrom < end {
			cuts = append(cuts, selFrom-start)
		}
		if selTo > start && selTo < end {
			cuts = append(cuts, selTo-start)
		}
	}
	for _, m := range marks {
		if m.start > start && m.start < end {
			cuts = append(cuts, m.start-start)
		}
		if m.end > start && m.end < end {
			cuts = append(cuts, m.end-start)
		}
	}
	sort.Ints(cuts)
	var out []markedSeg
	prev := 0
	for _, c := range cuts {
		if c <= prev {
			continue
		}
		text := utf16Slice(s, prev, c)
		if text != "" {
			out = append(out, markedSeg{text: text, start: start + prev, end: start + c})
		}
		prev = c
	}
	return out
}

func utf16Slice(s string, from, to int) string {
	var b strings.Builder
	units := 0
	for _, r := range s {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		next := units + w
		if next > from && units < to {
			b.WriteRune(r)
		}
		units = next
		if units >= to {
			break
		}
	}
	return b.String()
}

func utf16LenString(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func (r *flowReader) blockAlign(b flowdoc.Block) s.Alignment {
	switch strings.ToLower(b.Align) {
	case "center":
		return s.Center
	case "right", "end":
		return s.End
	}
	if b.RTL {
		return s.End
	}
	switch b.Kind {
	case flowdoc.KindCaption:
		return s.Center
	}
	return s.Start
}

func (r *flowReader) blockPadding(b flowdoc.Block) (top, right, bottom, left float32) {
	em := r.fontSize
	line := em * r.lineHeight()
	switch b.Kind {
	case flowdoc.KindHeading:
		top, bottom = line*1.4, line*0.6
		left, right = 0, 0
	case flowdoc.KindParagraph:
		bottom = em * 0.75
	case flowdoc.KindListItem:
		top, bottom = em*0.12, em*0.12
		left = (b.Indent + float32(b.Depth+1)*1.2) * em
	case flowdoc.KindQuote:
		top, bottom = em*0.35, em*0.45
		left = 0
		right = em * 0.4
	case flowdoc.KindPre:
		top, bottom = em*0.5, em*0.7
	case flowdoc.KindTableRow:
		bottom = em * 0.2
	case flowdoc.KindCaption:
		top, bottom = em*0.2, em*0.9
	case flowdoc.KindImage:
		top, bottom = em*0.4, em*0.7
	case flowdoc.KindRule:
		top, bottom = em*0.7, em*0.7
	default:
		bottom = em * 0.5
	}
	if b.Indent > 0 && b.Kind != flowdoc.KindListItem {
		left += b.Indent * em
	}
	if b.Depth > 0 && b.Kind == flowdoc.KindListItem {
		left = (b.Indent + float32(b.Depth)*1.2) * em
	}
	return
}

func hasInteractivePieces(pieces []flowPiece, objects []flowObject) bool {
	if len(objects) > 0 {
		return true
	}
	for _, p := range pieces {
		if p.href != "" {
			return true
		}
	}
	return false
}

func (r *flowReader) textElementRTL(align s.Alignment, lineHeight float32, rtl bool, build func() ([]flowPiece, []flowObject)) ui.Element {
	sg := r.sig()
	var initPieces []flowPiece
	var initObjects []flowObject
	ui.Untrack(func() int {
		initPieces, initObjects = build()
		return 0
	})
	el := ui.RichText(func() {
		if !hasInteractivePieces(initPieces, initObjects) {
			ui.Spans(func() []ui.Span {
				sg.docRev.Get()
				sg.selRev.Get()
				sg.annotsRev.Get()
				sg.layoutRev.Get()
				sg.themeID.Get()
				sg.themeDark.Get()
				sg.justify.Get()
				if r.justify {
					r.scrollState().Y()
				}
				ps, _ := build()
				var all []ui.Span
				for _, p := range ps {
					all = append(all, p.spans...)
				}
				return all
			})
			return
		}
		ui.Dynamic(func() {
			sg.docRev.Get()
			sg.selRev.Get()
			sg.annotsRev.Get()
			sg.layoutRev.Get()
			sg.themeID.Get()
			sg.themeDark.Get()
			sg.justify.Get()
			if r.justify {
				r.scrollState().Y()
			}
			pieces, objects := build()
			objIdx := 0
			for _, p := range pieces {
				if p.href != "" {
					p := p
					var link ui.Element
					if len(p.spans) > 0 {
						link = ui.Spans(p.spans).Style(s.Cursor(s.CursorPointer))
					} else {
						attrs := []s.Attr{
							s.FontSize(p.size),
							s.Font(flowSerif),
							s.TextColor(p.color),
							s.Underline(true),
							s.Cursor(s.CursorPointer),
						}
						if p.italic {
							attrs = append(attrs, s.Italic(true))
						}
						link = ui.Text(p.text).Style(attrs...)
					}
					link.Tooltip(p.href).OnClick(func() {
						r.followLink(p.href)
					})
					if p.footnote {
						link.Label("脚注 " + p.href)
						r.footnoteHover(link, p.href)
					}
					continue
				}
				if p.text == "\uFFFC" && objIdx < len(objects) {
					o := objects[objIdx]
					objIdx++
					objBox := ui.Box().Style(s.Width(o.w), s.Height(o.h))
					objBox.Draw(func(painter *ui.Painter, rect ui.Rect) {
						r.drawObject(painter, o, rect)
					})
					ui.Effect(func() {
						sg.imgRev.Get()
						objBox.Repaint()
					})
					continue
				}
				ui.Spans(p.spans)
			}
		})
	})
	if rtl {
		el.Direction(ui.RightToLeft)
	}
	el.Style(s.LineHeight(lineHeight), s.TextAlign(align))
	return el
}

func (r *flowReader) footnoteHover(link ui.Element, href string) {
	open := ui.NewSignal(false)
	footText := ui.NewSignal("")
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			if r.footHref == href {
				r.footHref = ""
				r.footOpen = false
			}
			return
		}
		if text, ok := r.footnoteText(href); ok {
			r.footHref = href
			r.footOpen = true
			r.footText = text
			footText.Set(text)
		} else {
			open.Set(false)
		}
	})
	ui.PreviewCardBase(link, func(panel ui.Element) {
		panel.Style(
			motionOverlay,
			s.Width(300), s.Padding(10), s.Gap(4),
			s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Radius(8), s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.16)}),
		)
		panel.Children(func() {
			ui.Text(footText).Style(s.FontSize(12), s.MaxLines(6), s.Ellipsis("…"), s.TextColor(s.Palette.Text))
		})
	}, ui.PreviewCardOptions{
		Delay: 300 * time.Millisecond,
		Open:  open,
	})
}

func (r *flowReader) footnoteText(href string) (string, bool) {
	ch := r.currentChapter()
	if ch == nil || ch.doc == nil {
		return "", false
	}
	return ch.doc.FootnoteText(href)
}

func (r *flowReader) drawObject(p *ui.Painter, o flowObject, rect ui.Rect) {
	ch := r.currentChapter()
	img := r.imageFor(ch, o.src, o.alt)
	if img == nil || img.failed || img.bmp == nil {
		p.Fill(rect, r.shade(0.06), 4)
		label := o.alt
		if label == "" {
			label = "图片"
		}
		lay := p.ShapeText(label, s.FontSize(11), max(rect.W-12, 20))
		p.Text(lay, rect.X+6, rect.Y+6, r.muted(0.45))
		return
	}
	p.Image(img.bmp, rect, ui.Contain)
}

func (r *flowReader) blockPaddingAt(i int, b flowdoc.Block) (top, right, bottom, left float32) {
	top, right, bottom, left = r.blockPadding(b)
	if b.Kind == flowdoc.KindTableRow {
		blocks := r.blocks()
		top = 0
		if i+1 >= len(blocks) || blocks[i+1].Kind != flowdoc.KindTableRow {
			bottom = r.fontSize * 0.9
		} else {
			bottom = 0
		}
	}
	return
}

type flowBlockKey struct {
	ch int
	i  int
}

func (r *flowReader) blockRow(ch *flowChapter, i int) {
	if x := r.opts.Extras; x != nil && x.Has != nil && x.After != nil && x.Has(i) {
		outer := ui.Column().Style(s.NoShrink(true), biBlockPosTransition)
		r.extraEls[i] = outer
		ui.OnCleanup(func() {
			if r.extraEls[i] == outer {
				delete(r.extraEls, i)
			}
		})
		outer.Children(func() {
			r.blockRowInner(ch, i)
			x.After(i)
		})
		return
	}
	r.blockRowInner(ch, i)
}

func (r *flowReader) blockRowInner(ch *flowChapter, i int) {
	b := ch.doc.Blocks[i]
	top, right, bottom, left := r.blockPaddingAt(i, b)
	row := ui.Column().Style(s.Padding(top, right, bottom, left), s.NoShrink(true)).Label("正文块 " + strconv.Itoa(i))
	if r.rowEls == nil {
		r.rowEls = map[int]ui.Element{}
	}
	r.rowEls[i] = row
	ui.OnCleanup(func() {
		if r.rowEls[i] == row {
			delete(r.rowEls, i)
		}
	})
	r.renderBlock(row, ch, i, b)
	if el, ok := r.frameParas[flowParaKey{Block: i}]; ok {
		el.OnMenuPress(func(at ui.Point) {
			r.pointerX, r.pointerY, r.pointerIn = at.X-r.listRect.X, at.Y-r.listRect.Y, true
		})
		el.ContextMenu(func(m *ui.Menu) { r.bodyContextMenu(m) })
	}
}

func (r *flowReader) renderBlock(row ui.Element, ch *flowChapter, i int, b flowdoc.Block) {
	sg := r.sig()
	if b.Kind == flowdoc.KindRule {
		row.Children(func() {
			ui.Box().Style(s.Height(1), s.Dynamic(func() s.Attr {
				sg.themeID.Get()
				sg.themeDark.Get()
				return s.Background(r.shade(0.25))
			}))
		})
		return
	}
	if b.Image != nil {
		r.imageBlock(row, ch, b.Image)
		return
	}
	allImages := len(b.Spans) > 0
	for _, sp := range b.Spans {
		if sp.Image == nil && strings.TrimSpace(sp.Text) != "" {
			allImages = false
			break
		}
	}
	if allImages {
		for _, sp := range b.Spans {
			if sp.Image != nil {
				r.imageBlock(row, ch, sp.Image)
			}
		}
		return
	}
	lineHeight := r.lineHeight()
	if b.Kind == flowdoc.KindHeading {
		lineHeight = 1.27
	}
	if b.Kind == flowdoc.KindTableRow && len(b.Cells) > 0 {
		r.tableRow(row, ch, i, b)
		return
	}
	if r.hasLargeInlineImage(ch, b) {
		r.imageFlowBlock(row, ch, i, b)
		return
	}
	if b.Kind == flowdoc.KindPre {
		row.Children(func() {
			box := ui.Column().Style(s.Padding(10, 12, 10, 12), s.Radius(6), s.Dynamic(func() s.Attr {
				sg.themeID.Get()
				sg.themeDark.Get()
				return s.Background(r.shade(0.07))
			}))
			box.Children(func() {
				r.textElementRTL(s.Start, lineHeight, false, func() ([]flowPiece, []flowObject) {
					ps, objs, _ := r.blockPieces(ch, i, b, r.pageForeground())
					return ps, objs
				})
			})
		})
		return
	}
	if b.Kind == flowdoc.KindQuote {
		pieces, _, docAt := r.blockPieces(ch, i, b, r.pageForeground())
		if len(pieces) == 0 {
			return
		}
		row.Children(func() {
			ui.Row().Style(s.Align(s.Stretch), s.Gap(12)).Children(func() {
				ui.Box().Style(s.Width(3), s.NoShrink(true), s.Background(s.Palette.Border))
				el := r.textElementRTL(r.blockAlign(b), lineHeight, b.RTL, func() ([]flowPiece, []flowObject) {
					ps, objs, _ := r.blockPieces(ch, i, b, r.pageForeground())
					if len(objs) == 0 {
						ps = r.justifyPieces(i, b, ps, lineHeight)
					}
					return ps, objs
				}).Style(s.Grow(1))
				r.noteParagraph(i, el, pieces, docAt)
			})
		})
		return
	}
	pieces, objects, docAt := r.blockPieces(ch, i, b, r.pageForeground())
	if b.Marker != "" {
		pieces, docAt = r.applyMarker(b, pieces, docAt, objects, r.pageForeground())
	}
	if len(pieces) == 0 {
		return
	}
	row.Children(func() {
		el := r.textElementRTL(r.blockAlign(b), lineHeight, b.RTL, func() ([]flowPiece, []flowObject) {
			fg := r.pageForeground()
			ps, objs, da := r.blockPieces(ch, i, b, fg)
			if b.Marker != "" {
				ps, _ = r.applyMarker(b, ps, da, objs, fg)
			}
			if len(objs) == 0 {
				ps = r.justifyPieces(i, b, ps, lineHeight)
			}
			return ps, objs
		})
		r.noteParagraph(i, el, pieces, docAt)
	})
}

func (r *flowReader) selectionDocRange(block int, b flowdoc.Block) (int, int, bool) {
	if r.tool != 0 {
		return 0, 0, false
	}
	rng, ok := r.selRanges[flowParaKey{Block: block}]
	if !ok {
		return 0, 0, false
	}
	text := blockText(b)
	from := b.Start + runeOffsetToUTF16(text, clampInt(rng[0], 0, len([]rune(text))))
	to := b.Start + runeOffsetToUTF16(text, clampInt(rng[1], 0, len([]rune(text))))
	return from, to, to > from
}

func (r *flowReader) applyMarker(b flowdoc.Block, pieces []flowPiece, docAt []int, objects []flowObject, fg s.Color) ([]flowPiece, []int) {
	markerText := b.Marker + " "
	meta := flowSpanMeta{font: flowSerif, size: r.fontSize, color: fg}
	marker := meta.toSpan(markerText)
	at := make([]int, 0, len([]rune(markerText)))
	for range []rune(markerText) {
		at = append(at, b.Start)
	}
	if b.RTL {
		if len(pieces) > 0 {
			pieces[len(pieces)-1].spans = append(pieces[len(pieces)-1].spans, marker)
			pieces[len(pieces)-1].metas = append(pieces[len(pieces)-1].metas, meta)
			pieces[len(pieces)-1].text += markerText
		} else {
			pieces = append(pieces, flowPiece{spans: []ui.Span{marker}, metas: []flowSpanMeta{meta}, text: markerText, size: r.fontSize, color: fg})
			docAt = append(docAt, at...)
		}
		return pieces, docAt
	}
	pieces = append([]flowPiece{{spans: []ui.Span{marker}, metas: []flowSpanMeta{meta}, text: markerText, size: r.fontSize, color: fg}}, pieces...)
	docAt = append(at, docAt...)
	for k := range objects {
		objects[k].at += len([]rune(markerText))
	}
	return pieces, docAt
}

func (r *flowReader) noteParagraph(block int, el ui.Element, pieces []flowPiece, docAt []int) {
	if len(docAt) == 0 {
		return
	}
	key := flowParaKey{Block: block}
	id := el.ID()
	r.frameParas[key] = el
	if r.paraKeyByID == nil {
		r.paraKeyByID = map[uint64]flowParaKey{}
	}
	r.paraKeyByID[id] = key
	var sb strings.Builder
	for _, p := range pieces {
		sb.WriteString(p.text)
	}
	r.paraIDs[id] = block
	r.paraText[block] = sb.String()
	r.paraMaps[block] = docAt
	ui.OnCleanup(func() {
		if r.frameParas[key] == el {
			delete(r.frameParas, key)
			delete(r.frameParaRects, key)
		}
		if r.paraKeyByID[id] == key {
			delete(r.paraKeyByID, id)
		}
		if r.paraIDs[id] == block {
			delete(r.paraIDs, id)
		}
	})
}

func (r *flowReader) tableRun(i int) (int, int) {
	blocks := r.blocks()
	start, end := i, i
	for start > 0 && blocks[start-1].Kind == flowdoc.KindTableRow {
		start--
	}
	for end+1 < len(blocks) && blocks[end+1].Kind == flowdoc.KindTableRow {
		end++
	}
	return start, end
}

func (r *flowReader) tableCellSpans(block, j int, b flowdoc.Block, fg s.Color, scale float32) ([]ui.Span, []int) {
	if j < 0 || j >= len(b.Cells) {
		return nil, nil
	}
	marks := r.blockMarks(block)
	selFrom, selTo, hasSel := r.cellSelectionRange(block, j+1, b)
	var spans []ui.Span
	var docAt []int
	for _, sp := range b.Cells[j] {
		if sp.Text == "" {
			continue
		}
		base := r.spanSpec(nil, b, sp, fg)
		if scale != 1 {
			base.size *= scale
		}
		if b.Header {
			base.weight = 600
		}
		segs := splitMarked(sp.Text, sp.Start, sp.Start+utf16LenString(sp.Text), marks, selFrom, selTo, hasSel)
		for _, seg := range segs {
			meta := r.decorateMeta(base, marks, seg.start, seg.end)
			if hasSel && seg.end > selFrom && seg.start < selTo {
				meta.bg = r.selectionColor
				meta.hasBG = true
				meta.radius = 2
			}
			spans = append(spans, meta.toSpan(seg.text))
			off := seg.start
			for _, ch := range seg.text {
				docAt = append(docAt, off)
				if ch > 0xFFFF {
					off += 2
				} else {
					off++
				}
			}
		}
	}
	docAt = append(docAt, docEndOfCell(b.Cells[j]))
	return spans, docAt
}

func (r *flowReader) cellSelectionRange(block, cell int, b flowdoc.Block) (int, int, bool) {
	if r.tool != 0 {
		return 0, 0, false
	}
	rng, ok := r.selRanges[flowParaKey{Block: block, Cell: cell}]
	if !ok || cell-1 >= len(b.Cells) {
		return 0, 0, false
	}
	text := ""
	for _, sp := range b.Cells[cell-1] {
		text += sp.Text
	}
	total := len([]rune(text))
	_, docAt, ok2 := r.paraContent(flowParaKey{Block: block, Cell: cell})
	if !ok2 || len(docAt) < 2 {
		return 0, 0, false
	}
	start := clampInt(rng[0], 0, total)
	end := clampInt(rng[1], 0, total)
	if end <= start {
		return 0, 0, false
	}
	return docAt[start], docAt[end], true
}

func (r *flowReader) tableCellPieces(block, j int, b flowdoc.Block, fg s.Color, scale float32) []flowPiece {
	if j < 0 || j >= len(b.Cells) {
		return nil
	}
	marks := r.blockMarks(block)
	selFrom, selTo, hasSel := r.cellSelectionRange(block, j+1, b)
	var pieces []flowPiece
	var cur []ui.Span
	var curMetas []flowSpanMeta
	curText := ""
	curHref := ""
	flush := func() {
		if len(cur) == 0 {
			return
		}
		p := flowPiece{spans: cur, metas: curMetas, text: curText, href: curHref}
		if len(curMetas) > 0 {
			last := curMetas[len(curMetas)-1]
			p.size, p.italic, p.color = last.size, last.italic, last.color
		}
		pieces = append(pieces, p)
		cur, curMetas, curText = nil, nil, ""
	}
	for _, sp := range b.Cells[j] {
		if sp.Text == "" {
			continue
		}
		base := r.spanSpec(nil, b, sp, fg)
		if scale != 1 {
			base.size *= scale
		}
		if b.Header {
			base.weight = 600
		}
		segs := splitMarked(sp.Text, sp.Start, sp.Start+utf16LenString(sp.Text), marks, selFrom, selTo, hasSel)
		for _, seg := range segs {
			meta := r.decorateMeta(base, marks, seg.start, seg.end)
			if hasSel && seg.end > selFrom && seg.start < selTo {
				meta.bg = r.selectionColor
				meta.hasBG = true
				meta.radius = 2
			}
			out := meta.toSpan(seg.text)
			if sp.Href != curHref {
				flush()
				curHref = sp.Href
			}
			cur = append(cur, out)
			curMetas = append(curMetas, meta)
			curText += out.Text
		}
	}
	flush()
	return pieces
}

func (r *flowReader) tableLayout(i int, b flowdoc.Block, fg s.Color) (int, float32) {
	start, end := r.tableRun(i)
	blocks := r.blocks()
	cols := 1
	for k := start; k <= end; k++ {
		if n := len(blocks[k].Cells); n > cols {
			cols = n
		}
	}
	colW := r.columnWidth()
	widths := make([]float32, cols)
	for k := start; k <= end; k++ {
		for j, cell := range blocks[k].Cells {
			if j >= cols {
				break
			}
			spans, _ := r.tableCellSpans(k, j, blocks[k], fg, 1)
			if len(spans) == 0 {
				_ = cell
				continue
			}
			if lay := ui.ShapeRichText(spans, s.Of(), 0); lay != nil && lay.Width > widths[j] {
				widths[j] = lay.Width
			}
		}
	}
	return cols, tableScale(cols, widths, colW)
}

func tableScale(cols int, widths []float32, colW float32) float32 {
	total := float32(0)
	for _, w := range widths {
		total += w + 12
	}
	if total > colW || cols >= 7 {
		return 0.85
	}
	return 1
}

func (r *flowReader) tableRow(row ui.Element, ch *flowChapter, i int, b flowdoc.Block) {
	sg := r.sig()
	cols, scale := r.tableLayout(i, b, r.pageForeground())
	colW := r.columnWidth()
	cellW := colW / float32(cols)
	aligns := r.tableAligns(i, cols)
	row.Children(func() {
		ui.Row().Style(s.Align(s.Start)).Children(func() {
			for j := 0; j < cols; j++ {
				j := j
				align := aligns[j]
				if j < len(b.CellAlign) && strings.TrimSpace(b.CellAlign[j]) != "" {
					switch strings.ToLower(b.CellAlign[j]) {
					case "center":
						align = s.Center
					case "right", "end":
						align = s.End
					case "left", "start":
						align = s.Start
					}
				}
				key := flowParaKey{Block: i, Cell: j + 1}
				col := ui.Column().Style(s.Width(cellW), s.Basis(cellW), s.Padding(5, 7))
				if j < len(b.CellRowspan) && b.CellRowspan[j] == 0 {
					continue
				}
				col.Children(func() {
					pieces := r.tableCellPieces(i, j, b, r.pageForeground(), scale)
					if len(pieces) == 0 {
						return
					}
					el := r.textElementRTL(align, r.lineHeight(), false, func() ([]flowPiece, []flowObject) {
						return r.tableCellPieces(i, j, b, r.pageForeground(), scale), nil
					})
					el.OnMenuPress(func(at ui.Point) {
						r.pointerX, r.pointerY, r.pointerIn = at.X-r.listRect.X, at.Y-r.listRect.Y, true
					})
					el.ContextMenu(func(m *ui.Menu) { r.bodyContextMenu(m) })
					id := el.ID()
					r.frameParas[key] = el
					if r.paraKeyByID == nil {
						r.paraKeyByID = map[uint64]flowParaKey{}
					}
					r.paraKeyByID[id] = key
					ui.OnCleanup(func() {
						if r.frameParas[key] == el {
							delete(r.frameParas, key)
							delete(r.frameParaRects, key)
						}
						if r.paraKeyByID[id] == key {
							delete(r.paraKeyByID, id)
						}
					})
				})
			}
		})
		if b.Header {
			ui.Row().Style(s.Height(1)).Children(func() {
				for j := 0; j < cols; j++ {
					line := ui.Box().Style(s.Width(cellW), s.Height(1))
					if j >= len(b.CellRowspan) || b.CellRowspan[j] <= 1 {
						line.Style(s.Dynamic(func() s.Attr {
							sg.themeID.Get()
							sg.themeDark.Get()
							return s.Background(r.shade(0.25))
						}))
					}
				}
			})
		}
	})
}

func (r *flowReader) tableAligns(i, cols int) []s.Alignment {
	blocks := r.blocks()
	start, end := r.tableRun(i)
	out := make([]s.Alignment, cols)
	for j := range out {
		out[j] = s.Start
	}
	for k := start; k <= end; k++ {
		b := blocks[k]
		if b.Header {
			continue
		}
		for j := 0; j < cols && j < len(b.CellAlign); j++ {
			switch strings.ToLower(strings.TrimSpace(b.CellAlign[j])) {
			case "center":
				out[j] = s.Center
			case "right", "end":
				out[j] = s.End
			}
		}
		break
	}
	return out
}

func (r *flowReader) hasLargeInlineImage(ch *flowChapter, b flowdoc.Block) bool {
	limit := r.fontSize * r.lineHeight() * 2
	for _, sp := range b.Spans {
		if sp.Image == nil {
			continue
		}
		_, h, _ := r.imageBox(ch, sp.Image, false)
		if h > limit {
			return true
		}
	}
	return false
}

func (r *flowReader) imageFlowBlock(row ui.Element, ch *flowChapter, i int, b flowdoc.Block) {
	lineHeight := r.lineHeight()
	var spans []ui.Span
	flush := func() {
		if len(spans) == 0 {
			return
		}
		chunk := append([]ui.Span(nil), spans...)
		row.Children(func() {
			r.textElementRTL(r.blockAlign(b), lineHeight, b.RTL, func() ([]flowPiece, []flowObject) {
				return []flowPiece{{spans: chunk, text: spanText(chunk), size: r.fontSize}}, nil
			})
		})
		spans = nil
	}
	for _, sp := range b.Spans {
		if sp.Image != nil {
			flush()
			img := sp.Image
			row.Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					r.imageElement(ch, img, false)
				})
			})
			continue
		}
		if sp.Text == "" {
			continue
		}
		base := r.spanFrom(ch, b, sp, r.pageForeground())
		spans = append(spans, base)
	}
	flush()
}

func spanText(spans []ui.Span) string {
	var sb strings.Builder
	for _, sp := range spans {
		sb.WriteString(sp.Text)
	}
	return sb.String()
}

func (r *flowReader) isCoverBlock(i int, img *flowdoc.Image) bool {
	if r.kind != flowEPUB || r.cur != 0 || img == nil {
		return false
	}
	content := 0
	for _, b := range r.blocks() {
		if b.Kind == flowdoc.KindHeading || b.Kind == flowdoc.KindCaption {
			continue
		}
		content++
	}
	return content == 1
}

func (r *flowReader) imageBox(ch *flowChapter, img *flowdoc.Image, cover bool) (float32, float32, *flowImage) {
	maxW := r.columnWidth()
	got := r.imageFor(ch, img.Src, img.Alt)
	w, h := float32(0), float32(0)
	if got != nil {
		w, h = got.w, got.h
	}
	if w <= 0 || h <= 0 {
		w = min(maxW*0.6, 420)
		h = w * 0.75
	}
	if w > maxW {
		h = h * maxW / w
		w = maxW
	}
	if cover {
		maxH := r.listRect.H - flowTopInset - flowBottomInset - 24
		if maxH > 80 && h > maxH {
			w = w * maxH / h
			h = maxH
		}
		if w > maxW {
			w = maxW
		}
	}
	return w, h, got
}

func (r *flowReader) imageElement(ch *flowChapter, img *flowdoc.Image, cover bool) {
	if img == nil || img.Src == "" {
		return
	}
	if info := r.imageInfo(ch, img.Src); info != nil {
		if img.Alt == "" {
			img = &flowdoc.Image{Src: img.Src, Alt: info.Alt, Width: info.Width, Height: info.Height, Inline: info.Inline}
		}
	}
	if cover || r.isCoverBlock(0, img) {
		cover = true
	}
	sg := r.sig()
	if r.srcIsSVG(img.Src) {
		w, h, _ := r.imageBox(ch, img, cover)
		label := img.Alt
		if label == "" {
			label = "SVG 图片"
		}
		ui.Column().Style(
			s.Width(w), s.Height(h), s.Radius(6),
			s.Align(s.Center), s.Justify(s.Center),
			s.Dynamic(func() s.Attr {
				sg.themeID.Get()
				sg.themeDark.Get()
				return s.Background(r.shade(0.08))
			}),
		).Children(func() {
			ui.Text(label).Style(s.FontSize(12), s.Dynamic(func() s.Attr {
				sg.themeID.Get()
				sg.themeDark.Get()
				return s.TextColor(r.muted(0.45))
			}))
		})
		return
	}
	ui.Dynamic(func() {
		sg.imgRev.Get()
		sg.themeID.Get()
		sg.themeDark.Get()
		w, h, got := r.imageBox(ch, img, cover)
		if w <= 0 || h <= 0 {
			return
		}
		if got == nil || got.failed {
			label := img.Alt
			if label == "" {
				label = "图片打不开"
			}
			ui.Column().Style(
				s.Width(w), s.Height(h), s.Radius(6),
				s.Background(r.shade(0.08)), s.Align(s.Center), s.Justify(s.Center),
			).Children(func() {
				ui.Text(label).Style(s.FontSize(12), s.TextColor(r.muted(0.45)))
			})
			return
		}
		bmp := got.bmp
		if bmp == nil {
			ui.Column().Style(
				s.Width(w), s.Height(h), s.Radius(6),
				s.Background(r.shade(0.05)), s.Align(s.Center), s.Justify(s.Center),
			).Children(func() {
				label := img.Alt
				if label == "" {
					label = "图片"
				}
				ui.Text(label).Style(s.FontSize(11), s.TextColor(r.muted(0.4)), s.SingleLine(true))
			})
			return
		}
		ui.Image(bmp).Fit(ui.Contain).Style(s.Width(w), s.Height(h), s.Radius(4)).
			Label("图片 " + flowClipText(img.Alt, 24)).
			OnClick(func() {
				r.openImageZoom(img.Src)
			})
	})
}

func (r *flowReader) imageBlock(row ui.Element, ch *flowChapter, img *flowdoc.Image) {
	if img == nil || img.Src == "" {
		return
	}
	sg := r.sig()
	cover := r.isCoverBlock(0, img)
	row.Children(func() {
		if cover {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				r.imageElement(ch, img, true)
			})
		} else {
			r.imageElement(ch, img, false)
		}
	})
	if img.Alt != "" && !cover {
		row.Children(func() {
			ui.Text(img.Alt).Style(
				s.FontSize(11), s.Italic(true), s.SingleLine(true),
				s.Dynamic(func() s.Attr {
					sg.themeID.Get()
					sg.themeDark.Get()
					return s.TextColor(r.pageForeground().Mix(s.RGBA(0, 0, 0, 0.2), 0.5))
				}),
			)
		})
	}
}
