package app

import (
	"runtime"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/note"
	"gotero/internal/platform"
)

type preparedMathBox struct {
	box     note.MathBox
	layouts []*ui.TextLayout
}

func mathRunStyleAttr(st note.MathRunStyle) s.Attr {
	font := flowSerif
	switch st.Font {
	case note.MathFontSans:
		font = platform.FontStack(runtime.GOOS, platform.FontSans)
	case note.MathFontMono:
		font = platform.FontStack(runtime.GOOS, platform.FontMono)
	}
	attrs := []s.Attr{s.Font(font), s.FontSize(st.Size)}
	if st.Italic {
		attrs = append(attrs, s.Italic(true))
	}
	if st.Bold {
		attrs = append(attrs, s.FontWeight(700))
	}
	return s.Of(attrs...)
}

func shapeMathMeasure(text string, st note.MathRunStyle) (float32, float32, float32) {
	l := ui.ShapeText(text, mathRunStyleAttr(st), 0)
	if len(l.Lines) > 0 && l.Lines[0].Baseline > 0 {
		asc := l.Lines[0].Baseline
		desc := max(l.Height-asc, 0)
		return l.Width, asc, desc
	}
	return l.Width, l.Height * 0.78, l.Height * 0.22
}

func prepareMathBox(latex string, baseSize float32, block bool) preparedMathBox {
	box := note.LayoutMath(latex, note.MathLayoutOptions{
		BaseSize: baseSize,
		Block:    block,
		Measure:  shapeMathMeasure,
	})
	layouts := make([]*ui.TextLayout, len(box.Ops))
	for i, op := range box.Ops {
		if op.Kind == note.MathOpText {
			layouts[i] = ui.ShapeText(op.Text, mathRunStyleAttr(op.Style), 0)
		}
	}
	return preparedMathBox{box: box, layouts: layouts}
}

func paintMathBox(p *ui.Painter, mb preparedMathBox, r ui.Rect, padX float32, fg s.Color) {
	if len(mb.box.Ops) == 0 {
		return
	}
	draw := func(ox, oy float32) {
		for i, op := range mb.box.Ops {
			col := fg
			if op.Style.Color != "" {
				if parsed, ok := note.ParseCSSColor(op.Style.Color); ok {
					col = parsed
				}
			}
			switch op.Kind {
			case note.MathOpText:
				if l := mb.layouts[i]; l != nil {
					p.Text(l, ox+op.X, oy+op.Y, col)
				}
			case note.MathOpRule:
				p.Line(ox+op.X, oy+op.Y, ox+op.X2, oy+op.Y2, op.Stroke, col)
			case note.MathOpPolyline:
				if len(op.Points) >= 2 {
					pts := make([][2]float32, len(op.Points))
					for k, pt := range op.Points {
						pts[k] = [2]float32{ox + pt[0], oy + pt[1]}
					}
					p.StrokePolyline(pts, op.Stroke, col)
				}
			}
		}
	}
	ox := r.X + (r.W-mb.box.Width)/2
	oy := r.Y + (r.H-mb.box.Height)/2
	availW := max(r.W-padX*2, 1)
	if mb.box.Width > availW && mb.box.Width > 0 {
		scale := availW / mb.box.Width
		cx := r.X + r.W/2
		cy := r.Y + r.H/2
		p.Transform(ui.Scaling(scale, scale).Around(cx, cy), func() {
			draw(ox, oy)
		})
		return
	}
	draw(ox, oy)
}

func dressMathAttachment(e *noteEditor, at *richtext.Attachment, a *note.Atom) {
	display := note.RenderMathUnicode(a.Latex)
	if strings.TrimSpace(display) == "" {
		display = a.Latex
	}
	at.Name = display

	baseSize := float32(noteFontSize)
	if e != nil {
		baseSize = e.textSize()
	}
	mathSize := max(baseSize, 13.5)
	padX := float32(6)
	padY := float32(2)
	radius := float32(4)
	if a.Block {
		mathSize = max(baseSize*1.12, 15.0)
		padX = 16
		padY = 10
		radius = 6
	}

	mb := prepareMathBox(a.Latex, mathSize, a.Block)
	if a.Block {
		w := float32(376)
		if e != nil {
			w = e.cardCitationWidth()
		}
		at.Width = w
		at.Height = max(mb.box.Height+padY*2, 34)
	} else {
		at.Width = max(mb.box.Width+padX*2, 20)
		at.Height = max(mb.box.Height+padY*2, 18)
	}

	block := a.Block
	at.Draw = func(p *ui.Painter, r ui.Rect) {
		th := p.Theme()
		mt := margin(th)
		fg := th.Text
		if !fg.IsSet() {
			fg = s.Hex("#1f2328")
		}
		drawRect := r
		if !block {
			drawRect.Y += 2
		}
		if block {
			p.Fill(drawRect, mt.Fill.Alpha(0.75), radius)
			p.Border(drawRect, mt.Separator, 1, radius)
		} else {
			p.Fill(drawRect, mt.Fill.Alpha(0.60), radius)
		}
		paintMathBox(p, mb, drawRect, padX, fg)
	}
}

func dressReadOnlyNoteAtoms(txt richtext.Text) {
	for _, p := range txt.Paragraphs() {
		for _, r := range p.Runs {
			at := r.Attributes.Attachment
			a, ok := note.AtomOf(at)
			if !ok {
				continue
			}
			switch a.Kind {
			case note.AtomMath:
				dressMathAttachment(nil, at, a)
			case note.AtomHR:
				at.Width = 360
				at.Height = 14
				at.Draw = func(p *ui.Painter, rect ui.Rect) {
					p.Fill(ui.Rect{X: rect.X, Y: rect.Y + rect.H/2, W: rect.W, H: 1}, p.Theme().TextMuted.Alpha(0.28), 0)
				}
			}
		}
	}
}

type paraSpan struct {
	para  richtext.Paragraph
	start int
	end   int
	text  string
	plain bool
}

func collectParaSpans(txt richtext.Text) []paraSpan {
	var out []paraSpan
	pos := 0
	for _, p := range txt.Paragraphs() {
		var b strings.Builder
		plain := !p.Style.CodeBlock && p.Style.Row == richtext.NoRow
		n := 0
		for _, r := range p.Runs {
			if r.Attributes.Attachment != nil || r.Attributes.Code || r.Attributes.Link != "" {
				plain = false
			}
			b.WriteString(r.Text)
			n += utf8.RuneCountInString(r.Text)
		}
		out = append(out, paraSpan{
			para:  p,
			start: pos,
			end:   pos + n,
			text:  b.String(),
			plain: plain,
		})
		pos += n + 1
	}
	return out
}

type multiParaMathMatch struct {
	startIdx int
	endIdx   int
	openOff  int
	closeEnd int
	latex    string
}

func findFirstUnescapedSeq(s, seq string, from int) int {
	for i := from; i < len(s); {
		k := strings.Index(s[i:], seq)
		if k < 0 {
			return -1
		}
		pos := i + k
		if !isBackslashEscaped(s, pos) {
			return pos
		}
		i = pos + 1
	}
	return -1
}

func countUnescapedSeq(s, seq string) int {
	count := 0
	for i := 0; i < len(s); {
		pos := findFirstUnescapedSeq(s, seq, i)
		if pos < 0 {
			break
		}
		count++
		i = pos + len(seq)
	}
	return count
}

func findMultiParaOpen(s string) (openIdx int, openSeq, closeSeq string, ok bool) {
	idxDollar := findFirstUnescapedSeq(s, "$$", 0)
	idxBracket := findFirstUnescapedSeq(s, `\[`, 0)
	switch {
	case idxDollar >= 0 && (idxBracket < 0 || idxDollar <= idxBracket):
		openIdx, openSeq, closeSeq = idxDollar, "$$", "$$"
	case idxBracket >= 0:
		openIdx, openSeq, closeSeq = idxBracket, `\[`, `\]`
	default:
		return 0, "", "", false
	}
	prefix := s[:openIdx]
	for _, tk := range note.SplitMathTokens(prefix) {
		if tk.Math {
			return 0, "", "", false
		}
	}
	if strings.ContainsAny(prefix, "$") {
		for i := 0; i < len(prefix); i++ {
			if prefix[i] == '$' && !isBackslashEscaped(prefix, i) {
				return 0, "", "", false
			}
		}
	}
	if findFirstUnescapedSeq(s, closeSeq, openIdx+len(openSeq)) >= 0 {
		return 0, "", "", false
	}
	return openIdx, openSeq, closeSeq, true
}

func findMultiParaTypedMath(spans []paraSpan) (multiParaMathMatch, bool) {
	for i := 0; i < len(spans); i++ {
		if !spans[i].plain {
			continue
		}
		openIdx, openSeq, closeSeq, ok := findMultiParaOpen(spans[i].text)
		if !ok {
			continue
		}
		rest := strings.TrimSpace(spans[i].text[openIdx+len(openSeq):])
		var lines []string
		if rest != "" {
			lines = append(lines, rest)
		}
		for j := i + 1; j < len(spans); j++ {
			if !spans[j].plain || spans[j].para.Style.Quote != spans[i].para.Style.Quote || spans[j].para.Style.QuoteDepth != spans[i].para.Style.QuoteDepth {
				break
			}
			lineText := spans[j].text
			closeIdx := findFirstUnescapedSeq(lineText, closeSeq, 0)
			if closeIdx >= 0 {
				if openSeq == "$$" && countUnescapedSeq(lineText, "$$") >= 2 {
					break
				}
				if openSeq == `\[` && findFirstUnescapedSeq(lineText, `\[`, 0) >= 0 && findFirstUnescapedSeq(lineText, `\[`, 0) < closeIdx {
					break
				}
				before := strings.TrimSpace(lineText[:closeIdx])
				if before != "" {
					lines = append(lines, before)
				}
				inner := strings.TrimSpace(strings.Join(lines, "\n"))
				if inner != "" {
					return multiParaMathMatch{
						startIdx: i,
						endIdx:   j,
						openOff:  spans[i].start + utf8.RuneCountInString(spans[i].text[:openIdx]),
						closeEnd: spans[j].start + utf8.RuneCountInString(lineText[:closeIdx+len(closeSeq)]),
						latex:    strings.ReplaceAll(inner, "\u2028", "\n"),
					}, true
				}
				break
			}
			lines = append(lines, strings.TrimSpace(lineText))
		}
	}
	return multiParaMathMatch{}, false
}

type singleParaMathMatch struct {
	paraStart int
	paraEnd   int
	paraStyle richtext.ParagraphStyle
	tokStart  int
	tokEnd    int
	attrs     richtext.Attributes
	latex     string
	block     bool
}

func findSingleParaTypedMath(spans []paraSpan) (singleParaMathMatch, bool) {
	for _, ps := range spans {
		if ps.para.Style.CodeBlock {
			continue
		}
		runPos := ps.start
		segStart := -1
		var segBuf strings.Builder
		var segAttrs richtext.Attributes

		checkSeg := func() (singleParaMathMatch, bool) {
			if segStart < 0 || segBuf.Len() == 0 {
				segStart = -1
				segBuf.Reset()
				return singleParaMathMatch{}, false
			}
			seg := segBuf.String()
			start := segStart
			attrs := segAttrs
			segStart = -1
			segBuf.Reset()
			if !strings.ContainsAny(seg, "$\\") {
				return singleParaMathMatch{}, false
			}
			toks := note.SplitMathTokens(seg)
			hasMath := false
			for _, tk := range toks {
				if tk.Math {
					hasMath = true
					break
				}
			}
			if !hasMath {
				return singleParaMathMatch{}, false
			}
			cursorByte := 0
			for _, tk := range toks {
				if !tk.Math {
					cursorByte += len(tk.Text)
					continue
				}
				tokStartByte := cursorByte
				tokEndByte := matchTokenEndByte(seg, tokStartByte, tk)
				tokStartRune := start + utf8.RuneCountInString(seg[:tokStartByte])
				tokEndRune := start + utf8.RuneCountInString(seg[:tokEndByte])
				return singleParaMathMatch{
					paraStart: ps.start,
					paraEnd:   ps.end,
					paraStyle: ps.para.Style,
					tokStart:  tokStartRune,
					tokEnd:    tokEndRune,
					attrs:     attrs,
					latex:     tk.Text,
					block:     tk.Block,
				}, true
			}
			return singleParaMathMatch{}, false
		}

		for _, r := range ps.para.Runs {
			rn := utf8.RuneCountInString(r.Text)
			if r.Attributes.Attachment != nil || r.Attributes.Code || r.Attributes.Link != "" {
				if m, ok := checkSeg(); ok {
					return m, true
				}
				runPos += rn
				continue
			}
			if segStart < 0 {
				segStart = runPos
				segAttrs = r.Attributes
			}
			segBuf.WriteString(r.Text)
			runPos += rn
		}
		if m, ok := checkSeg(); ok {
			return m, true
		}
	}
	return singleParaMathMatch{}, false
}

func matchTokenEndByte(seg string, startByte int, tk note.MathToken) int {
	rest := seg[startByte:]
	switch {
	case strings.HasPrefix(rest, "$$"):
		if idx := strings.Index(rest[2:], "$$"); idx >= 0 {
			return startByte + 2 + idx + 2
		}
	case strings.HasPrefix(rest, `\[`):
		j := 2
		for j < len(rest) {
			k := strings.Index(rest[j:], `\]`)
			if k < 0 {
				break
			}
			end := j + k
			if !isBackslashEscaped(rest, end) {
				return startByte + end + 2
			}
			j = end + 1
		}
	case strings.HasPrefix(rest, `\(`):
		j := 2
		for j < len(rest) {
			k := strings.Index(rest[j:], `\)`)
			if k < 0 {
				break
			}
			end := j + k
			if !isBackslashEscaped(rest, end) {
				return startByte + end + 2
			}
			j = end + 1
		}
	case strings.HasPrefix(rest, "$"):
		for j := 1; j < len(rest); j++ {
			if rest[j] == '$' && !isBackslashEscaped(rest, j) {
				return startByte + j + 1
			}
		}
	}
	return startByte + len(rest)
}

func isBackslashEscaped(s string, pos int) bool {
	n := 0
	for i := pos - 1; i >= 0 && s[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}

func (e *noteEditor) convertTypedMath() bool {
	if e == nil || e.doc == nil || e.note == nil || e.note.ReadOnly || e.viewOnly {
		return false
	}
	initial := ui.Untrack(e.doc.Text)
	if !strings.ContainsAny(initial.String(), "$\\") {
		return false
	}
	spans0 := collectParaSpans(initial)
	_, hasMulti := findMultiParaTypedMath(spans0)
	_, hasSingle := findSingleParaTypedMath(spans0)
	if !hasMulti && !hasSingle {
		return false
	}

	e.doc.BreakUndoCoalescing()
	converted := false
	maxSteps := max(64, initial.Len()+1)
	e.doc.Edit(func(ed *richtext.Edit) {
		_, caret := ed.Selection()
		adjustCaret := func(start, oldEnd, newLen int) {
			oldLen := oldEnd - start
			if caret >= oldEnd {
				caret += newLen - oldLen
			} else if caret > start {
				caret = start + newLen
			}
		}
		for step := 0; step < maxSteps; step++ {
			curText := ed.Text()
			spans := collectParaSpans(curText)
			if mm, ok := findMultiParaTypedMath(spans); ok {
				att := note.NewMathAttachment(mm.latex, true)
				a, _ := note.AtomOf(att)
				dressMathAttachment(e, att, a)
				baseSt := spans[mm.startIdx].para.Style
				prefix := curText.Slice(spans[mm.startIdx].start, mm.openOff).String()
				suffix := curText.Slice(mm.closeEnd, spans[mm.endIdx].end).String()
				hasPre := strings.TrimSpace(prefix) != ""
				hasSuf := strings.TrimSpace(suffix) != ""
				if !hasPre && !hasSuf {
					startOff := spans[mm.startIdx].start
					endOff := spans[mm.endIdx].end
					ed.ReplaceString(startOff, endOff, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
					ed.FormatParagraphs(startOff, startOff, func(ps *richtext.ParagraphStyle) {
						*ps = note.BlockMathStyle(baseSt)
					})
					adjustCaret(startOff, endOff, 1)
				} else {
					replaceStart := mm.openOff
					replaceEnd := mm.closeEnd
					var inserted int
					mathPos := replaceStart
					if hasPre {
						ed.ReplaceString(replaceStart, replaceEnd, "\n", richtext.Attributes{})
						mathPos = replaceStart + 1
						ed.ReplaceString(mathPos, mathPos, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
						inserted = 2
					} else {
						ed.ReplaceString(replaceStart, replaceEnd, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
						inserted = 1
					}
					if hasSuf {
						ed.ReplaceString(mathPos+1, mathPos+1, "\n", richtext.Attributes{})
						inserted++
					}
					ed.FormatParagraphs(mathPos, mathPos, func(ps *richtext.ParagraphStyle) {
						*ps = note.BlockMathStyle(baseSt)
					})
					adjustCaret(replaceStart, replaceEnd, inserted)
				}
				converted = true
				continue
			}
			if m, ok := findSingleParaTypedMath(spans); ok {
				inTable := m.paraStyle.Row != richtext.NoRow
				block := m.block && !inTable
				latex := strings.ReplaceAll(m.latex, "\u2028", "\n")
				att := note.NewMathAttachment(latex, block)
				a, _ := note.AtomOf(att)
				dressMathAttachment(e, att, a)

				if !block {
					attrs := m.attrs
					attrs.Attachment = att
					ed.ReplaceString(m.tokStart, m.tokEnd, string(richtext.ObjectReplacement), attrs)
					adjustCaret(m.tokStart, m.tokEnd, 1)
					converted = true
					continue
				}

				prefix := curText.Slice(m.paraStart, m.tokStart).String()
				suffix := curText.Slice(m.tokEnd, m.paraEnd).String()
				hasPre := strings.TrimSpace(prefix) != ""
				hasSuf := strings.TrimSpace(suffix) != ""
				if !hasPre && !hasSuf {
					ed.ReplaceString(m.paraStart, m.paraEnd, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
					ed.FormatParagraphs(m.paraStart, m.paraStart, func(ps *richtext.ParagraphStyle) {
						*ps = note.BlockMathStyle(m.paraStyle)
					})
					adjustCaret(m.paraStart, m.paraEnd, 1)
					converted = true
					continue
				}

				replaceStart := m.tokStart
				replaceEnd := m.tokEnd
				var inserted int
				mathPos := replaceStart
				if hasPre {
					ed.ReplaceString(replaceStart, replaceEnd, "\n", richtext.Attributes{})
					mathPos = replaceStart + 1
					ed.ReplaceString(mathPos, mathPos, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
					inserted = 2
				} else {
					ed.ReplaceString(replaceStart, replaceEnd, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
					inserted = 1
				}
				if hasSuf {
					ed.ReplaceString(mathPos+1, mathPos+1, "\n", richtext.Attributes{})
					inserted++
				}
				ed.FormatParagraphs(mathPos, mathPos, func(ps *richtext.ParagraphStyle) {
					*ps = note.BlockMathStyle(m.paraStyle)
				})
				adjustCaret(replaceStart, replaceEnd, inserted)
				converted = true
				continue
			}
			break
		}
		if converted {
			maxPos := ed.Text().Len()
			if caret < 0 {
				caret = 0
			}
			if caret > maxPos {
				caret = maxPos
			}
			ed.Select(caret, caret)
		}
	})
	return converted
}

func (e *noteEditor) mathAtSelection() (*note.Atom, int, bool) {
	if e == nil || e.doc == nil {
		return nil, -1, false
	}
	a, z := e.doc.Selection()
	if a > z {
		a, z = z, a
	}
	txt := ui.Untrack(e.doc.Text)
	runes := []rune(txt.String())
	if z == a+1 && a >= 0 && a < len(runes) && runes[a] == richtext.ObjectReplacement {
		if at, ok := note.AtomOf(txt.AttributesAt(a).Attachment); ok && at.Kind == note.AtomMath {
			return at, a, true
		}
	}
	if a == z {
		for _, idx := range []int{a, a - 1} {
			if idx >= 0 && idx < len(runes) && runes[idx] == richtext.ObjectReplacement {
				if at, ok := note.AtomOf(txt.AttributesAt(idx).Attachment); ok && at.Kind == note.AtomMath {
					return at, idx, true
				}
			}
		}
	}
	return nil, -1, false
}

func (e *noteEditor) blockMathAtCaret() (*note.Atom, int, bool) {
	if e == nil || e.doc == nil {
		return nil, -1, false
	}
	a, z := e.doc.Selection()
	if a != z {
		return nil, -1, false
	}
	txt := ui.Untrack(e.doc.Text)
	for _, ps := range collectParaSpans(txt) {
		if a < ps.start || a > ps.end {
			continue
		}
		if ps.end-ps.start == 1 && len(ps.para.Runs) == 1 {
			if at, ok := note.AtomOf(ps.para.Runs[0].Attributes.Attachment); ok && at.Kind == note.AtomMath && at.Block {
				return at, ps.start, true
			}
		}
		break
	}
	return nil, -1, false
}

func stripUserMathInput(raw string) (string, bool) {
	t := strings.TrimSpace(raw)
	switch {
	case len(t) >= 4 && strings.HasPrefix(t, "$$") && strings.HasSuffix(t, "$$"):
		return strings.TrimSpace(t[2 : len(t)-2]), true
	case len(t) >= 4 && strings.HasPrefix(t, `\[`) && strings.HasSuffix(t, `\]`):
		return strings.TrimSpace(t[2 : len(t)-2]), true
	case len(t) >= 4 && strings.HasPrefix(t, `\(`) && strings.HasSuffix(t, `\)`):
		return strings.TrimSpace(t[2 : len(t)-2]), false
	case len(t) >= 2 && strings.HasPrefix(t, "$") && strings.HasSuffix(t, "$"):
		return strings.TrimSpace(t[1 : len(t)-1]), false
	}
	return t, false
}

func (e *noteEditor) openMathPopover() {
	if e == nil || e.doc == nil {
		return
	}
	es := e.sig()
	if atom, pos, ok := e.mathAtSelection(); ok {
		e.openMathEditPopover(atom, pos)
		return
	}
	a, z := e.doc.Selection()
	if a > z {
		a, z = z, a
	}
	initial := ""
	block := false
	if z > a {
		sel := ui.Untrack(e.doc.Text).Slice(a, z).String()
		if !strings.ContainsRune(sel, richtext.ObjectReplacement) {
			initial, block = stripUserMathInput(sel)
		}
	}
	e.mathPos = -1
	e.mathLatex = initial
	e.mathBlock = block
	e.mathOpen = true
	es.mathEditing.Set(false)
	es.mathLatex.Set(initial)
	es.mathBlock.Set(block)
	es.mathOpen.Set(true)
}

func (e *noteEditor) openMathEditPopover(atom *note.Atom, pos int) {
	if e == nil || atom == nil {
		return
	}
	es := e.sig()
	e.mathPos = pos
	e.mathLatex = atom.Latex
	e.mathBlock = atom.Block
	e.mathOpen = true
	es.mathEditing.Set(true)
	es.mathLatex.Set(atom.Latex)
	es.mathBlock.Set(atom.Block)
	es.mathOpen.Set(true)
}

func (e *noteEditor) closeMathPopover() {
	if e == nil {
		return
	}
	e.mathOpen = false
	e.mathPos = -1
	if e.sigs != nil {
		e.sigs.mathOpen.Set(false)
		e.sigs.mathEditing.Set(false)
	}
}

func (e *noteEditor) commitMathFormula(c *ui.Context) {
	if e == nil || e.doc == nil {
		return
	}
	es := e.sig()
	raw := es.mathLatex.Peek()
	latex, inferredBlock := stripUserMathInput(raw)
	block := es.mathBlock.Peek() || inferredBlock
	if latex == "" {
		if e.mathPos >= 0 {
			e.deleteEditingMath(c)
		} else {
			e.closeMathPopover()
		}
		return
	}

	att := note.NewMathAttachment(latex, block)
	atom, _ := note.AtomOf(att)
	dressMathAttachment(e, att, atom)

	editPos := e.mathPos
	e.doc.Edit(func(ed *richtext.Edit) {
		txt := ed.Text()
		var start, end int
		if editPos >= 0 && editPos < txt.Len() {
			start, end = editPos, editPos+1
		} else {
			start, end = ed.Selection()
			if start > end {
				start, end = end, start
			}
		}
		spans := collectParaSpans(txt)
		var paraStart, paraEnd int
		var paraStyle richtext.ParagraphStyle
		for _, ps := range spans {
			if start >= ps.start && start <= ps.end {
				paraStart, paraEnd, paraStyle = ps.start, ps.end, ps.para.Style
				break
			}
		}
		inTable := paraStyle.Row != richtext.NoRow
		if !block || inTable {
			ed.ReplaceString(start, end, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
			if note.IsBlockMathStyle(paraStyle) {
				ed.FormatParagraphs(start, start, func(ps *richtext.ParagraphStyle) {
					ps.ID = ""
				})
			}
			ed.Select(start+1, start+1)
			return
		}
		prefix := txt.Slice(paraStart, start).String()
		suffix := txt.Slice(end, paraEnd).String()
		hasPre := strings.TrimSpace(prefix) != ""
		hasSuf := strings.TrimSpace(suffix) != ""
		if !hasPre && !hasSuf {
			ed.ReplaceString(paraStart, paraEnd, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
			ed.FormatParagraphs(paraStart, paraStart, func(ps *richtext.ParagraphStyle) {
				*ps = note.BlockMathStyle(paraStyle)
			})
			ed.Select(paraStart+1, paraStart+1)
			return
		}
		mathPos := start
		if hasPre {
			ed.ReplaceString(start, end, "\n", richtext.Attributes{})
			mathPos = start + 1
			ed.ReplaceString(mathPos, mathPos, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
		} else {
			ed.ReplaceString(start, end, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
		}
		if hasSuf {
			ed.ReplaceString(mathPos+1, mathPos+1, "\n", richtext.Attributes{})
		}
		ed.FormatParagraphs(mathPos, mathPos, func(ps *richtext.ParagraphStyle) {
			*ps = note.BlockMathStyle(paraStyle)
		})
		ed.Select(mathPos+1, mathPos+1)
	})
	e.closeMathPopover()
	e.onEditorChange(c)
}

func (e *noteEditor) deleteEditingMath(c *ui.Context) {
	if e == nil || e.doc == nil || e.mathPos < 0 {
		e.closeMathPopover()
		return
	}
	pos := e.mathPos
	e.doc.Edit(func(ed *richtext.Edit) {
		if pos >= 0 && pos < ed.Text().Len() {
			ed.ReplaceString(pos, pos+1, "", richtext.Attributes{})
			ed.Select(pos, pos)
		}
	})
	e.closeMathPopover()
	e.onEditorChange(c)
}

func (e *noteEditor) mathMenu(ed ui.Element, readOnly bool) {
	if readOnly {
		return
	}
	es := e.sig()
	ed.OnClick(func() {
		if es.mathOpen.Peek() {
			return
		}
		a, z := e.doc.Selection()
		if a > z {
			a, z = z, a
		}
		if z == a+1 {
			if atom, pos, ok := e.mathAtSelection(); ok {
				e.openMathEditPopover(atom, pos)
				return
			}
		}
		if atom, pos, ok := e.blockMathAtCaret(); ok {
			e.openMathEditPopover(atom, pos)
		}
	})
}
