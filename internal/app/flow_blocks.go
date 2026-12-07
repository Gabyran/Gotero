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
	bg        ui.Color
	line      ui.Color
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

type flowPiece struct {
	text     string
	spans    []ui.Span
	href     string
	footnote bool
	size     float32
	italic   bool
	color    ui.Color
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

func flowColor(s string) (ui.Color, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return ui.Color{}, false
	}
	if strings.HasPrefix(s, "#") {
		h := s[1:]
		if len(h) == 3 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		}
		if len(h) != 6 {
			return ui.Color{}, false
		}
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return ui.Color{}, false
		}
		return ui.RGB(uint8(v>>16), uint8(v>>8), uint8(v)), true
	}
	if strings.HasPrefix(s, "rgb") {
		i := strings.IndexByte(s, '(')
		j := strings.LastIndexByte(s, ')')
		if i < 0 || j < i {
			return ui.Color{}, false
		}
		parts := strings.Split(s[i+1:j], ",")
		if len(parts) < 3 {
			return ui.Color{}, false
		}
		var vals [3]uint8
		for k := 0; k < 3; k++ {
			p := strings.TrimSpace(strings.TrimSuffix(parts[k], "%"))
			f, err := strconv.ParseFloat(p, 32)
			if err != nil {
				return ui.Color{}, false
			}
			if strings.HasSuffix(parts[k], "%") {
				f *= 2.55
			}
			vals[k] = uint8(clampF(float32(f), 0, 255))
		}
		return ui.RGB(vals[0], vals[1], vals[2]), true
	}
	switch s {
	case "black":
		return ui.RGBA(0, 0, 0, 1), true
	case "white":
		return ui.RGBA(255, 255, 255, 1), true
	case "red":
		return ui.RGB(220, 38, 38), true
	case "blue":
		return ui.RGB(37, 99, 235), true
	case "green":
		return ui.RGB(22, 163, 74), true
	case "gray", "grey":
		return ui.RGB(113, 113, 122), true
	}
	return ui.Color{}, false
}

func (r *flowReader) shade(a float32) ui.Color {
	if r.themeDark {
		return ui.RGBA(255, 255, 255, a)
	}
	return ui.RGBA(0, 0, 0, a)
}

func (r *flowReader) muted(l float32) ui.Color {
	fg := r.pageForeground()
	bg := r.pageBackground()
	return fg.Mix(bg, l)
}

func flowAnnotColor(col string, dark bool) ui.Color {
	c := ui.Hex(nreader.ColorHex(col))
	if dark {
		l := lumaColor(c) / 255
		if l < 0.7 {
			t := (0.8 - l) / 0.8
			if t > 1 {
				t = 1
			}
			mix := func(v uint8) uint8 { return uint8(float32(v) + t*(255-float32(v))*0.75) }
			c = ui.RGB(mix(c.R), mix(c.G), mix(c.B))
		}
	}
	return c
}

func flowHighlight(c ui.Color, dark bool) ui.Color {
	if dark {
		return ui.RGBA(c.R, c.G, c.B, 0.34)
	}
	if lumaColor(c) > 190 {
		return ui.RGBA(c.R, c.G, c.B, 0.55)
	}
	return ui.RGBA(c.R, c.G, c.B, 0.32)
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

func (r *flowReader) annotBackground(c ui.Color) ui.Color {
	if !r.themeDark {
		return flowHighlight(c, false)
	}
	bg := r.pageBackground()
	fg := r.pageForeground()
	for _, a := range []float32{0.34, 0.28, 0.22, 0.16, 0.1, 0.05} {
		blend := blendColor(bg, c, a)
		if colorContrast(fg, blend) >= 4.5 {
			return ui.RGBA(c.R, c.G, c.B, a)
		}
	}
	return ui.RGBA(c.R, c.G, c.B, 0.05)
}

func blendColor(bg, fg ui.Color, a float32) ui.Color {
	mix := func(x, y uint8) uint8 {
		return uint8(float32(x)*(1-a) + float32(y)*a + 0.5)
	}
	return ui.RGBA(mix(bg.R, fg.R), mix(bg.G, fg.G), mix(bg.B, fg.B), 1)
}

func colorContrast(a, b ui.Color) float32 {
	l1, l2 := relativeLuminance(a), relativeLuminance(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func relativeLuminance(c ui.Color) float32 {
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
	accent := ui.RGB(191, 133, 0)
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
		col := flowAnnotColor(a.Color, r.themeDark)
		m := flowMark{start: a.start, end: a.end, line: col, underline: a.Type == "underline", note: a.Type == "note"}
		if a.Type != "underline" && a.Type != "note" {
			m.bg = flowHighlight(col, r.themeDark)
		}
		b := ch.doc.BlockAt(a.start)
		if b < 0 {
			continue
		}
		r.marks[b] = append(r.marks[b], m)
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
		m := flowMark{start: h.Start, end: h.End, bg: ui.RGBA(accent.R, accent.G, accent.B, 0.25), current: i == idx}
		if i == idx {
			m.bg = ui.RGBA(accent.R, accent.G, accent.B, 0.55)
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

func (r *flowReader) spanFrom(ch *flowChapter, b flowdoc.Block, sp flowdoc.Span, fg ui.Color) ui.Span {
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
	out := ui.Span{Text: sp.Text, Font: flowSerif, Size: size, Color: fg}
	if b.Kind == flowdoc.KindPre || sp.Code {
		out.Font = flowMono
	}
	switch {
	case b.Kind == flowdoc.KindHeading && b.Level >= 3:
		out.Weight = 600
	case b.Kind == flowdoc.KindHeading:
		out.Weight = 400
	case sp.Bold:
		out.Weight = 600
	}
	if b.Kind == flowdoc.KindCaption {
		out.Font = flowSans
		out.Color = r.muted(0.45)
	}
	if b.Kind == flowdoc.KindQuote {
		out.Color = r.muted(0.25)
	}
	if sp.Italic {
		out.Italic = true
	}
	if sp.Underline {
		out.Underline = true
	}
	if sp.Strike {
		out.Strikethrough = true
	}
	if sp.Sup || sp.Sub {
		out.Size = size * 0.72
		shift := size * 0.38
		if sp.Sub {
			shift = -shift
		}
		out.BaselineShift = shift
	}
	if sp.Code && b.Kind != flowdoc.KindPre {
		out.Size = size * 0.94
		out.Background = r.shade(0.08)
		out.Radius = 3
	}
	if c, ok := flowColor(sp.Background); ok {
		out.Background = c
		out.Radius = 2
	}
	if c, ok := flowColor(sp.Color); ok {
		if !r.themeDark || lumaColor(c) < 200 {
			out.Color = c
		}
	}
	if sp.Href != "" {
		out.Color = r.accent
		out.Underline = true
	}
	return out
}

func (r *flowReader) decorateSpan(sp ui.Span, marks []flowMark, start, end int) ui.Span {
	for _, m := range marks {
		if m.end <= start || m.start >= end {
			continue
		}
		if m.note {
			continue
		}
		if m.bg.A > 0 {
			sp.Background = m.bg
			sp.Radius = 2
		}
		if m.underline {
			sp.Underline = true
			sp.DecorationColor = m.line
			sp.DecorationThickness = 2
		}
		if m.current {
			sp.Weight = max(sp.Weight, 600)
		}
	}
	return sp
}

func (r *flowReader) blockPieces(ch *flowChapter, i int, b flowdoc.Block, fg ui.Color) ([]flowPiece, []flowObject, []int) {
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
	flush := func(spans []ui.Span, href string) {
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
		p := flowPiece{spans: spans, text: sb.String(), href: href, footnote: curFoot}
		last := spans[len(spans)-1]
		p.size, p.italic, p.color = last.Size, last.Italic, last.Color
		pieces = append(pieces, p)
	}
	var cur []ui.Span
	curHref := ""
	emit := func(sp ui.Span, href string) {
		if href != curHref && len(cur) > 0 {
			flush(cur, curHref)
			cur = nil
		}
		curHref = href
		cur = append(cur, sp)
	}
	emitText := func(sp ui.Span, start int) {
		off := start
		for _, r := range sp.Text {
			docAt = append(docAt, off)
			if r > 0xFFFF {
				off += 2
			} else {
				off++
			}
		}
	}
	marker := func(start int) {
		sp := ui.Span{Text: "▏", Font: flowSerif, Size: r.fontSize, Color: r.muted(0.35)}
		emit(sp, "")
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
				flush(cur, curHref)
				cur = nil
			}
			curHref = ""
			obj := flowObject{at: runes, src: sp.Image.Src, alt: sp.Image.Alt, w: w, h: h}
			objects = append(objects, obj)
			pieces = append(pieces, flowPiece{spans: []ui.Span{{Text: "\uFFFC", ObjectWidth: w, ObjectHeight: h}}, text: "\uFFFC"})
			docAt = append(docAt, sp.Start)
			runes++
			continue
		}
		if sp.Text == "" {
			continue
		}
		base := r.spanFrom(ch, b, sp, fg)
		segs := splitMarked(sp.Text, sp.Start, sp.Start+utf16LenString(sp.Text), marks, selFrom, selTo, hasSel)
		for _, seg := range segs {
			if noteMarkAt(marks, seg.start) {
				marker(seg.start)
			}
			out := base
			out.Text = seg.text
			out = r.decorateSpan(out, marks, seg.start, seg.end)
			if hasSel && seg.end > selFrom && seg.start < selTo {
				out.Background = r.selectionColor
				out.Radius = 2
			}
			emit(out, sp.Href)
			curFoot = sp.Footnote
			emitText(out, seg.start)
			runes += len([]rune(seg.text))
		}
	}
	if len(cur) > 0 {
		flush(cur, curHref)
	}
	if len(b.Cells) > 0 {
		pieces = nil
		docAt = nil
		runes = 0
		for ci, cell := range b.Cells {
			if ci > 0 {
				sep := r.spanFrom(ch, b, flowdoc.Span{Text: "    "}, fg)
				if len(pieces) > 0 {
					pieces[len(pieces)-1].spans = append(pieces[len(pieces)-1].spans, sep)
					pieces[len(pieces)-1].text += sep.Text
				}
				runes += 4
			}
			for _, sp := range cell {
				if sp.Text == "" {
					continue
				}
				base := r.spanFrom(ch, b, sp, fg)
				segs := splitMarked(sp.Text, sp.Start, sp.Start+utf16LenString(sp.Text), marks, selFrom, selTo, hasSel)
				for _, seg := range segs {
					out := base
					out.Text = seg.text
					out = r.decorateSpan(out, marks, seg.start, seg.end)
					if hasSel && seg.end > selFrom && seg.start < selTo {
						out.Background = r.selectionColor
						out.Radius = 2
					}
					pieces = append(pieces, flowPiece{spans: []ui.Span{out}, text: out.Text, size: out.Size, italic: out.Italic, color: out.Color, href: sp.Href})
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

func (r *flowReader) blockAlign(b flowdoc.Block) ui.Align {
	switch strings.ToLower(b.Align) {
	case "center":
		return ui.Center
	case "right", "end":
		return ui.End
	}
	if b.RTL {
		return ui.End
	}
	switch b.Kind {
	case flowdoc.KindCaption:
		return ui.Center
	}
	return ui.Start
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

func (r *flowReader) textElement(c *ui.Context, pieces []flowPiece, objects []flowObject, align ui.Align, lineHeight float32) ui.Element {
	return r.textElementRTL(c, pieces, objects, align, lineHeight, false)
}

func (r *flowReader) textElementRTL(c *ui.Context, pieces []flowPiece, objects []flowObject, align ui.Align, lineHeight float32, rtl bool) ui.Element {
	el := ui.RichText(c)
	el.LineHeight(lineHeight)
	el.TextAlign(align)
	if rtl {
		el.Direction(ui.RightToLeft)
	}
	el.Children(func() {
		for _, p := range pieces {
			if p.href != "" {
				var link ui.Element
				if len(p.spans) > 0 {
					link = ui.RichText(c, p.spans...).Cursor(ui.CursorPointer).Tooltip(p.href)
				} else {
					link = ui.Text(c, p.text).FontSize(p.size).Font(flowSerif).TextColor(p.color).Underline().Cursor(ui.CursorPointer).Tooltip(p.href)
					if p.italic {
						link.Italic()
					}
				}
				if p.footnote {
					link.Label("脚注 " + p.href)
					r.footnoteHover(c, link, p.href)
				}
				href := p.href
				if link.Clicked() {
					r.followLink(href)
				}
				continue
			}
			ui.RichText(c, p.spans...)
		}
	})
	if len(objects) > 0 {
		list := objects
		el.DrawObjects(func(p *ui.Painter, at int, rect ui.Rect) {
			for _, o := range list {
				if o.at != at {
					continue
				}
				r.drawObject(p, o, rect)
			}
		})
	}
	return el
}

func (r *flowReader) footnoteHover(c *ui.Context, link ui.Element, href string) {
	if link.Hovered() {
		if r.footHref != href {
			r.footHref = href
			r.footAt = c.Now()
			r.footOpen = false
		}
		if !r.footOpen && c.Now().Sub(r.footAt) >= 300*time.Millisecond {
			text, ok := r.footnoteText(href)
			if ok {
				r.footText = text
				r.footOpen = true
			}
		}
		if !r.footOpen {
			return
		}
		marginPopoverBase(c, link, &r.footOpen, func(panel ui.Element) {
			t := c.Theme()
			panel.Width(300).Padding(10).Gap(4).Background(t.Background).Border(1, t.Border).Radius(8).
				Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.16))
			panel.Children(func() {
				ui.Text(c, r.footText).FontSize(12).MaxLines(6).Ellipsis("…").TextColor(t.Text)
			})
		})
		return
	}
	if r.footHref == href {
		r.footHref = ""
		r.footOpen = false
	}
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
		p.Text(rect.X+6, rect.Y+6, label, 11, r.muted(0.45))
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

func (r *flowReader) blockRow(c *ui.Context, ch *flowChapter, i int, fg ui.Color) {
	if x := r.opts.Extras; x != nil && x.Has != nil && x.After != nil && x.Has(i) {
		outer := ui.Column(c.Key("flow-x-" + strconv.Itoa(i))).Shrink(0)
		outer.Children(func() {
			r.blockRowInner(c, ch, i, fg)
			x.After(c, i)
		})
		rect := outer.Bounds()
		r.rowRects[i+1] = rect
		if r.extraRects == nil {
			r.extraRects = map[int]ui.Rect{}
		}
		r.extraRects[i] = rect
		return
	}
	r.rowRects[i+1] = r.blockRowInner(c, ch, i, fg)
}

func (r *flowReader) blockRowInner(c *ui.Context, ch *flowChapter, i int, fg ui.Color) ui.Rect {
	b := ch.doc.Blocks[i]
	top, right, bottom, left := r.blockPaddingAt(i, b)
	row := ui.Column(c.Key(flowBlockKey{ch: r.cur, i: i})).Padding(top, right, bottom, left).Shrink(0)
	row.Label("正文块 " + strconv.Itoa(i))
	r.renderBlock(c, row, ch, i, b, fg)
	if el, ok := r.frameParas[flowParaKey{Block: i}]; ok {
		el.ContextMenu(func(m *ui.Menu) { r.bodyContextMenu(m) })
		r.captureSelection(flowParaKey{Block: i}, el)
	}
	return row.Bounds()
}

func (r *flowReader) renderBlock(c *ui.Context, row ui.Element, ch *flowChapter, i int, b flowdoc.Block, fg ui.Color) {
	if b.Kind == flowdoc.KindRule {
		row.Children(func() {
			ui.Box(c).Height(1).Background(r.shade(0.25))
		})
		return
	}
	if b.Image != nil {
		r.imageBlock(c, row, ch, b.Image, fg)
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
				r.imageBlock(c, row, ch, sp.Image, fg)
			}
		}
		return
	}
	lineHeight := r.lineHeight()
	if b.Kind == flowdoc.KindHeading {
		lineHeight = 1.27
	}
	if b.Kind == flowdoc.KindTableRow && len(b.Cells) > 0 {
		r.tableRow(c, row, ch, i, b, fg)
		return
	}
	if r.hasLargeInlineImage(ch, b) {
		r.imageFlowBlock(c, row, ch, i, b, fg)
		return
	}
	if b.Kind == flowdoc.KindPre {
		row.Children(func() {
			box := ui.Column(c).Padding(10, 12, 10, 12).Radius(6).Background(r.shade(0.07))
			box.Children(func() {
				pieces, objs, _ := r.blockPieces(ch, i, b, fg)
				r.textElement(c, pieces, objs, ui.Start, lineHeight)
			})
		})
		return
	}
	if b.Kind == flowdoc.KindQuote {
		row.Children(func() {
			bar := ui.Row(c).AlignItems(ui.Stretch).Gap(12).Children(func() {
				ui.Box(c).Width(3).Shrink(0).Background(c.Theme().Border)
				pieces, objs, docAt := r.blockPieces(ch, i, b, fg)
				if len(pieces) == 0 {
					return
				}
				if len(objs) == 0 {
					pieces = r.justifyPieces(c, i, b, pieces, lineHeight)
				}
				el := r.textElementRTL(c, pieces, objs, r.blockAlign(b), lineHeight, b.RTL).Grow(1)
				r.noteParagraph(i, el, pieces, docAt)
			})
			_ = bar
		})
		return
	}
	pieces, objects, docAt := r.blockPieces(ch, i, b, fg)
	if b.Marker != "" {
		pieces, docAt = r.applyMarker(b, pieces, docAt, objects, fg)
	}
	if len(pieces) == 0 {
		return
	}
	if len(objects) == 0 {
		pieces = r.justifyPieces(c, i, b, pieces, lineHeight)
	}
	row.Children(func() {
		el := r.textElementRTL(c, pieces, objects, r.blockAlign(b), lineHeight, b.RTL)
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

func (r *flowReader) applyMarker(b flowdoc.Block, pieces []flowPiece, docAt []int, objects []flowObject, fg ui.Color) ([]flowPiece, []int) {
	markerText := b.Marker + " "
	marker := ui.Span{Text: markerText, Font: flowSerif, Size: r.fontSize, Color: fg}
	at := make([]int, 0, len([]rune(markerText)))
	for range []rune(markerText) {
		at = append(at, b.Start)
	}
	if b.RTL {
		if len(pieces) > 0 {
			pieces[len(pieces)-1].spans = append(pieces[len(pieces)-1].spans, marker)
			pieces[len(pieces)-1].text += markerText
		} else {
			pieces = append(pieces, flowPiece{spans: []ui.Span{marker}, text: markerText, size: r.fontSize, color: fg})
			docAt = append(docAt, at...)
		}
		return pieces, docAt
	}
	pieces = append([]flowPiece{{spans: []ui.Span{marker}, text: markerText, size: r.fontSize, color: fg}}, pieces...)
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
	r.frameParas[flowParaKey{Block: block}] = el
	var sb strings.Builder
	for _, p := range pieces {
		sb.WriteString(p.text)
	}
	b := el.Bounds()
	r.paraRects[block] = b
	r.frameParaRects[flowParaKey{Block: block}] = b
	r.paraIDs[el.ID()] = block
	r.paraText[block] = sb.String()
	r.paraMaps[block] = docAt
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

func (r *flowReader) tableCellSpans(block, j int, b flowdoc.Block, fg ui.Color, scale float32) ([]ui.Span, []int) {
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
		base := r.spanFrom(nil, b, sp, fg)
		if scale != 1 {
			base.Size *= scale
		}
		if b.Header {
			base.Weight = 600
		}
		segs := splitMarked(sp.Text, sp.Start, sp.Start+utf16LenString(sp.Text), marks, selFrom, selTo, hasSel)
		for _, seg := range segs {
			out := base
			out.Text = seg.text
			out = r.decorateSpan(out, marks, seg.start, seg.end)
			if hasSel && seg.end > selFrom && seg.start < selTo {
				out.Background = r.selectionColor
				out.Radius = 2
			}
			spans = append(spans, out)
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

func (r *flowReader) tableCellPieces(block, j int, b flowdoc.Block, fg ui.Color, scale float32) []flowPiece {
	if j < 0 || j >= len(b.Cells) {
		return nil
	}
	marks := r.blockMarks(block)
	selFrom, selTo, hasSel := r.cellSelectionRange(block, j+1, b)
	var pieces []flowPiece
	var cur []ui.Span
	curText := ""
	curHref := ""
	flush := func() {
		if len(cur) == 0 {
			return
		}
		p := flowPiece{spans: cur, text: curText, href: curHref}
		last := cur[len(cur)-1]
		p.size, p.italic, p.color = last.Size, last.Italic, last.Color
		pieces = append(pieces, p)
		cur, curText = nil, ""
	}
	for _, sp := range b.Cells[j] {
		if sp.Text == "" {
			continue
		}
		base := r.spanFrom(nil, b, sp, fg)
		if scale != 1 {
			base.Size *= scale
		}
		if b.Header {
			base.Weight = 600
		}
		segs := splitMarked(sp.Text, sp.Start, sp.Start+utf16LenString(sp.Text), marks, selFrom, selTo, hasSel)
		for _, seg := range segs {
			out := base
			out.Text = seg.text
			out = r.decorateSpan(out, marks, seg.start, seg.end)
			if hasSel && seg.end > selFrom && seg.start < selTo {
				out.Background = r.selectionColor
				out.Radius = 2
			}
			if sp.Href != curHref {
				flush()
				curHref = sp.Href
			}
			cur = append(cur, out)
			curText += out.Text
		}
	}
	flush()
	return pieces
}

func (r *flowReader) tableLayout(c *ui.Context, i int, b flowdoc.Block, fg ui.Color) (int, float32) {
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
			if w, _ := c.MeasureText(0, spans...); w > widths[j] {
				widths[j] = w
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

func (r *flowReader) tableRow(c *ui.Context, row ui.Element, ch *flowChapter, i int, b flowdoc.Block, fg ui.Color) {
	cols, scale := r.tableLayout(c, i, b, fg)
	colW := r.columnWidth()
	cellW := colW / float32(cols)
	aligns := r.tableAligns(i, cols)
	row.Children(func() {
		ui.Row(c).AlignItems(ui.Start).Children(func() {
			for j := 0; j < cols; j++ {
				align := aligns[j]
				if j < len(b.CellAlign) && strings.TrimSpace(b.CellAlign[j]) != "" {
					switch strings.ToLower(b.CellAlign[j]) {
					case "center":
						align = ui.Center
					case "right", "end":
						align = ui.End
					case "left", "start":
						align = ui.Start
					}
				}
				key := flowParaKey{Block: i, Cell: j + 1}
				col := ui.Column(c).Width(cellW).Basis(cellW).Padding(5, 7)
				if j < len(b.CellRowspan) && b.CellRowspan[j] == 0 {
					continue
				}
				col.Children(func() {
					pieces := r.tableCellPieces(i, j, b, fg, scale)
					if len(pieces) == 0 {
						return
					}
					el := r.textElementRTL(c, pieces, nil, align, r.lineHeight(), false)
					el.ContextMenu(func(m *ui.Menu) { r.bodyContextMenu(m) })
					r.frameParas[key] = el
					r.frameParaRects[key] = el.Bounds()
					r.captureSelection(key, el)
				})
			}
		})
		if b.Header {
			ui.Row(c).Height(1).Children(func() {
				for j := 0; j < cols; j++ {
					line := ui.Box(c).Width(cellW).Height(1)
					if j >= len(b.CellRowspan) || b.CellRowspan[j] <= 1 {
						line.Background(r.shade(0.25))
					}
				}
			})
		}
	})
}

func (r *flowReader) tableAligns(i, cols int) []ui.Align {
	blocks := r.blocks()
	start, end := r.tableRun(i)
	out := make([]ui.Align, cols)
	for j := range out {
		out[j] = ui.Start
	}
	for k := start; k <= end; k++ {
		b := blocks[k]
		if b.Header {
			continue
		}
		for j := 0; j < cols && j < len(b.CellAlign); j++ {
			switch strings.ToLower(strings.TrimSpace(b.CellAlign[j])) {
			case "center":
				out[j] = ui.Center
			case "right", "end":
				out[j] = ui.End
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

func (r *flowReader) imageFlowBlock(c *ui.Context, row ui.Element, ch *flowChapter, i int, b flowdoc.Block, fg ui.Color) {
	lineHeight := r.lineHeight()
	var spans []ui.Span
	flush := func() {
		if len(spans) == 0 {
			return
		}
		row.Children(func() {
			r.textElementRTL(c, []flowPiece{{spans: spans, text: spanText(spans), size: r.fontSize}}, nil, r.blockAlign(b), lineHeight, b.RTL)
		})
		spans = nil
	}
	for _, sp := range b.Spans {
		if sp.Image != nil {
			flush()
			img := sp.Image
			row.Children(func() {
				ui.Column(c).Fill().Center().Children(func() {
					r.imageElement(c, ch, img, false)
				})
			})
			continue
		}
		if sp.Text == "" {
			continue
		}
		base := r.spanFrom(ch, b, sp, fg)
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

func (r *flowReader) imageElement(c *ui.Context, ch *flowChapter, img *flowdoc.Image, cover bool) {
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
	if r.srcIsSVG(img.Src) {
		w, h, _ := r.imageBox(ch, img, cover)
		label := img.Alt
		if label == "" {
			label = "SVG 图片"
		}
		ui.Column(c).Width(w).Height(h).Radius(6).Background(r.shade(0.08)).Center().Children(func() {
			ui.Text(c, label).FontSize(12).TextColor(r.muted(0.45))
		})
		return
	}
	w, h, got := r.imageBox(ch, img, cover)
	if w <= 0 || h <= 0 {
		return
	}
	if got == nil || got.failed {
		label := img.Alt
		if label == "" {
			label = "图片打不开"
		}
		ui.Column(c).Width(w).Height(h).Radius(6).Background(r.shade(0.08)).Center().Children(func() {
			ui.Text(c, label).FontSize(12).TextColor(r.muted(0.45))
		})
		return
	}
	bmp := got.bmp
	if bmp == nil {
		ui.Column(c).Width(w).Height(h).Radius(6).Background(r.shade(0.05)).Center().Children(func() {
			label := img.Alt
			if label == "" {
				label = "图片"
			}
			ui.Text(c, label).FontSize(11).TextColor(r.muted(0.4)).SingleLine()
		})
		return
	}
	el := ui.Image(c, bmp).Width(w).Height(h).Radius(4).Fit(ui.Contain).Label("图片 " + clipText(img.Alt, 24))
	if el.Clicked() {
		r.zoomSrc = img.Src
		r.zoomChapter = r.cur
	}
}

func (r *flowReader) imageBlock(c *ui.Context, row ui.Element, ch *flowChapter, img *flowdoc.Image, fg ui.Color) {
	if img == nil || img.Src == "" {
		return
	}
	cover := r.isCoverBlock(0, img)
	row.Children(func() {
		if cover {
			ui.Column(c).Fill().Center().Children(func() {
				r.imageElement(c, ch, img, true)
			})
		} else {
			r.imageElement(c, ch, img, false)
		}
	})
	if img.Alt != "" && !cover {
		row.Children(func() {
			ui.Text(c, img.Alt).FontSize(11).TextColor(fg.Mix(ui.RGBA(0, 0, 0, 0.2), 0.5)).Italic().SingleLine()
		})
	}
}
