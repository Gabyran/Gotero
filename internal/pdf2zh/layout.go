package pdf2zh

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"gotero/internal/pdf"
	"gotero/internal/pdf/geom"
)

// layoutLine is a visual line extracted from a PDF page with font & math stats.
type layoutLine struct {
	Text        string
	MaskedText  string
	Placeholders []placeholderSpan
	Bounds      geom.Rect
	FontSize    float64
	Bold        bool
	MathChars   int
	TotalChars  int
	AlphaChars  int
	DigitChars  int
}

type placeholderSpan struct {
	Token string
	Raw   string
}

// layoutBlock is a paragraph / heading / protected region on a PDF page.
type layoutBlock struct {
	PageIndex    int
	Bounds       geom.Rect
	Text         string
	MaskedText   string
	Placeholders []placeholderSpan
	FontSize     float64
	Bold         bool
	IsHeading    bool
	IsRefHeader  bool
	Protected    bool
	ProtectWhy   string
}

var mathFontTokens = []string{
	"cmmi", "cmsy", "cmex", "msam", "msbm", "eufm", "eusm", "euex",
	"mathematica", "cambriamath", "stixmath", "stix2math", "asana-math",
	"mtex", "mtsy", "mtsy", "mtextra", "symbol", "math", "lmmath",
	"newcmmath", "xitsmath", "texgyretermesmath", "txsy", "txmi", "pxsy", "pxmi",
	"wasy", "stmary", "bbm", "dsrom", "rsfs",
}

// isMathFont reports whether a PDF font name belongs to a TeX/Unicode math face.
func isMathFont(name string) bool {
	if name == "" {
		return false
	}
	// Strip subset prefix like "ABCDEF+"
	if i := strings.IndexByte(name, '+'); i >= 0 && i < len(name)-1 {
		name = name[i+1:]
	}
	low := strings.ToLower(name)
	// NewCM text fonts (e.g. NewCM10-Regular) are prose, not math (BabelDOC #613).
	if strings.Contains(low, "newcm") && !strings.Contains(low, "math") {
		return false
	}
	for _, tok := range mathFontTokens {
		if strings.Contains(low, tok) {
			return true
		}
	}
	return false
}

func isMathRune(r rune) bool {
	if r >= 0x2200 && r <= 0x22FF { // Mathematical Operators
		return true
	}
	if r >= 0x2A00 && r <= 0x2AFF { // Supplemental Mathematical Operators
		return true
	}
	if r >= 0x27C0 && r <= 0x27EF { // Misc Math Symbols-A
		return true
	}
	if r >= 0x2980 && r <= 0x29FF { // Misc Math Symbols-B
		return true
	}
	if r >= 0x2190 && r <= 0x21FF { // Arrows
		return true
	}
	if r >= 0x0391 && r <= 0x03C9 { // Greek letters
		return true
	}
	if r >= 0x1D400 && r <= 0x1D7FF { // Mathematical Alphanumeric Symbols
		return true
	}
	switch r {
	case '±', '×', '÷', '¬', '°', 'µ', '·':
		return true
	}
	return false
}

var (
	reEqNumber    = regexp.MustCompile(`^\s*[\(\[]\s*\d+(?:\.\d+)?[a-zA-Z]?\s*[\)\]]\s*$`)
	rePageNum     = regexp.MustCompile(`^\s*(?:[-–—]\s*)?\d{1,4}(?:\s*[-–—])?\s*$`)
	reURLOnly     = regexp.MustCompile(`(?i)^\s*(?:https?://|doi:\s*10\.|arxiv:\s*\d|www\.)\S+\s*$`)
	reRefHeading  = regexp.MustCompile(`(?i)^\s*(?:\d+\.?\s*)?(?:references|bibliography|works\s+cited|参考文献)\s*$`)
	reMathInline  = regexp.MustCompile(`(?:[A-Za-z]\s*[=<>≤≥≈≠±]\s*[-+]?\d+(?:\.\d+)?|[∑∏∫∮∂∇√∞≤≥≈≠±×÷∈∉⊂⊃∪∩∀∃→⇒⇔α-ωΑ-Ω]{2,})`)
)

// extractPageBlocks extracts column-ordered prose blocks and marks equations,
// headers/footers, URLs, and short non-prose labels as Protected so the PDF
// rewriter leaves formulas and diagrams untouched.
func extractPageBlocks(tp *pdf.TextPage, pageIndex int) []layoutBlock {
	if tp == nil || len(tp.Chars) == 0 || tp.Width <= 0 || tp.Height <= 0 {
		return nil
	}
	lines := extractLayoutLines(tp)
	if len(lines) == 0 {
		return nil
	}

	// Estimate body font size (median weighted by line length).
	bodySize := medianFontSize(lines)
	if bodySize <= 0 {
		bodySize = 10
	}

	// Sort lines in reading order (supports 2-column academic papers!).
	ordered := orderLinesMultiColumn(lines, tp.Width)

	// Merge adjacent lines into paragraph blocks.
	blocks := mergeLinesToBlocks(ordered, pageIndex, tp.Width, tp.Height, bodySize)

	// Classify protected blocks (formulas, running headers/footers, page numbers, etc.).
	for i := range blocks {
		classifyBlock(&blocks[i], tp.Width, tp.Height, bodySize)
		if !blocks[i].Protected {
			protectInlineMath(&blocks[i])
		}
	}
	return blocks
}

func extractLayoutLines(tp *pdf.TextPage) []layoutLine {
	var out []layoutLine
	for _, tl := range tp.Lines {
		if tl.Start < 0 || tl.End <= tl.Start || tl.End > len(tp.Chars) {
			continue
		}
		var sb strings.Builder
		var bounds geom.Rect
		hasBounds := false
		sizeSum := 0.0
		sizeCount := 0
		boldCount := 0
		mathChars := 0
		totalChars := 0
		alphaChars := 0
		digitChars := 0

		for idx := tl.Start; idx < tl.End; idx++ {
			ch := tp.Chars[idx]
			if ch.Invisible || ch.Ignorable {
				continue
			}
			// Skip strongly rotated / vertical margin annotations (e.g. arXiv stamp).
			if ch.Vertical || ch.Diagonal || (ch.Angle != 0 && ch.Angle != 360) {
				continue
			}
			s := ch.Text
			if s == "" {
				s = ch.Unicode
			}
			if s == "" {
				continue
			}
			if !ch.Bounds.Empty() {
				if !hasBounds {
					bounds = ch.Bounds
					hasBounds = true
				} else {
					bounds = bounds.Union(ch.Bounds)
				}
			}
			if ch.FontSize > 0.5 && ch.FontSize < 144 {
				sizeSum += ch.FontSize
				sizeCount++
			}
			if ch.Bold {
				boldCount++
			}
			mathF := isMathFont(ch.FontName)
			for _, r := range s {
				if unicode.IsSpace(r) {
					continue
				}
				totalChars++
				if mathF || isMathRune(r) {
					mathChars++
				}
				if unicode.IsLetter(r) {
					alphaChars++
				} else if unicode.IsDigit(r) {
					digitChars++
				}
			}
			sb.WriteString(s)
			if ch.Space && !strings.HasSuffix(s, " ") {
				sb.WriteByte(' ')
			}
		}
		text := normalizeSpaces(sb.String())
		if text == "" || !hasBounds || bounds.Width() <= 0 || bounds.Height() <= 0 {
			continue
		}
		fsize := bounds.Height() * 0.85
		if sizeCount > 0 {
			fsize = sizeSum / float64(sizeCount)
		}
		out = append(out, layoutLine{
			Text:       text,
			Bounds:     bounds,
			FontSize:   fsize,
			Bold:       sizeCount > 0 && boldCount*2 >= sizeCount,
			MathChars:  mathChars,
			TotalChars: totalChars,
			AlphaChars: alphaChars,
			DigitChars: digitChars,
		})
	}
	return out
}

func normalizeSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func medianFontSize(lines []layoutLine) float64 {
	var sizes []float64
	for _, l := range lines {
		if l.FontSize > 4 && l.FontSize < 36 && l.TotalChars >= 8 {
			sizes = append(sizes, l.FontSize)
		}
	}
	if len(sizes) == 0 {
		for _, l := range lines {
			if l.FontSize > 0 {
				sizes = append(sizes, l.FontSize)
			}
		}
	}
	if len(sizes) == 0 {
		return 10
	}
	sort.Float64s(sizes)
	return sizes[len(sizes)/2]
}

// orderLinesMultiColumn detects 2-column zones on academic pages (with optional
// full-width title/abstract above) and returns lines in natural reading order.
func orderLinesMultiColumn(lines []layoutLine, pageW float64) []layoutLine {
	if len(lines) <= 1 || pageW <= 0 {
		return lines
	}
	mid := pageW * 0.5
	var leftCnt, rightCnt int
	for _, l := range lines {
		if l.Bounds.Width() > pageW*0.52 {
			continue
		}
		if l.Bounds.X1 <= mid+pageW*0.04 {
			leftCnt++
		} else if l.Bounds.X0 >= mid-pageW*0.04 {
			rightCnt++
		}
	}
	// Single-column page: sort strictly top-to-bottom, left-to-right.
	if leftCnt < 3 || rightCnt < 3 {
		out := append([]layoutLine(nil), lines...)
		sort.SliceStable(out, func(i, j int) bool {
			if math.Abs(out[i].Bounds.Y0-out[j].Bounds.Y0) > 2.5 {
				return out[i].Bounds.Y0 < out[j].Bounds.Y0
			}
			return out[i].Bounds.X0 < out[j].Bounds.X0
		})
		return out
	}

	// Two-column page: partition into full-width bands (e.g. title/abstract/wide figure caption)
	// and alternating left/right column blocks between them.
	sorted := append([]layoutLine(nil), lines...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Bounds.Y0 < sorted[j].Bounds.Y0
	})

	var out, leftBuf, rightBuf []layoutLine
	flushCols := func() {
		sort.SliceStable(leftBuf, func(i, j int) bool { return leftBuf[i].Bounds.Y0 < leftBuf[j].Bounds.Y0 })
		sort.SliceStable(rightBuf, func(i, j int) bool { return rightBuf[i].Bounds.Y0 < rightBuf[j].Bounds.Y0 })
		out = append(out, leftBuf...)
		out = append(out, rightBuf...)
		leftBuf = leftBuf[:0]
		rightBuf = rightBuf[:0]
	}

	for _, l := range sorted {
		spansMid := l.Bounds.X0 < mid-pageW*0.05 && l.Bounds.X1 > mid+pageW*0.05 && l.Bounds.Width() > pageW*0.48
		if spansMid {
			flushCols()
			out = append(out, l)
			continue
		}
		cx := (l.Bounds.X0 + l.Bounds.X1) * 0.5
		if cx < mid {
			leftBuf = append(leftBuf, l)
		} else {
			rightBuf = append(rightBuf, l)
		}
	}
	flushCols()
	return out
}

func mergeLinesToBlocks(lines []layoutLine, pageIndex int, pageW, pageH, bodySize float64) []layoutBlock {
	var blocks []layoutBlock
	var cur *layoutBlock
	var curMath, curTotal int
	var curLines int
	var lastLine layoutLine

	flush := func() {
		if cur == nil {
			return
		}
		cur.Text = strings.TrimSpace(cur.Text)
		if cur.Text != "" {
			if curTotal > 0 && float64(curMath)/float64(curTotal) >= 0.35 {
				cur.Protected = true
				cur.ProtectWhy = "math-ratio"
			}
			blocks = append(blocks, *cur)
		}
		cur = nil
		curMath, curTotal, curLines = 0, 0, 0
	}

	for _, l := range lines {
		// Never merge display equations or pure equation numbers into prose paragraphs.
		lineIsMath := isDisplayMathLine(l, pageW)
		if lineIsMath {
			flush()
			blocks = append(blocks, layoutBlock{
				PageIndex:  pageIndex,
				Bounds:     l.Bounds,
				Text:       l.Text,
				FontSize:   l.FontSize,
				Bold:       l.Bold,
				Protected:  true,
				ProtectWhy: "display-math",
			})
			continue
		}

		if cur == nil {
			b := layoutBlock{
				PageIndex: pageIndex,
				Bounds:    l.Bounds,
				Text:      l.Text,
				FontSize:  l.FontSize,
				Bold:      l.Bold,
			}
			cur = &b
			curMath = l.MathChars
			curTotal = l.TotalChars
			curLines = 1
			lastLine = l
			continue
		}

		if shouldMergeLine(cur, lastLine, l, pageW, bodySize) {
			cur.Text = joinHyphenated(cur.Text, l.Text)
			cur.Bounds = cur.Bounds.Union(l.Bounds)
			cur.FontSize = (cur.FontSize*float64(curLines) + l.FontSize) / float64(curLines+1)
			curMath += l.MathChars
			curTotal += l.TotalChars
			curLines++
			lastLine = l
		} else {
			flush()
			b := layoutBlock{
				PageIndex: pageIndex,
				Bounds:    l.Bounds,
				Text:      l.Text,
				FontSize:  l.FontSize,
				Bold:      l.Bold,
			}
			cur = &b
			curMath = l.MathChars
			curTotal = l.TotalChars
			curLines = 1
			lastLine = l
		}
	}
	flush()
	return blocks
}

func isDisplayMathLine(l layoutLine, pageW float64) bool {
	if reEqNumber.MatchString(l.Text) {
		return true
	}
	if l.TotalChars == 0 {
		return false
	}
	mathRatio := float64(l.MathChars) / float64(l.TotalChars)
	if mathRatio >= 0.45 && l.TotalChars <= 80 {
		return true
	}
	// Centered short line containing '=' or math operators (classic display equation).
	cx := (l.Bounds.X0 + l.Bounds.X1) * 0.5
	centered := math.Abs(cx-pageW*0.5) < pageW*0.18 && l.Bounds.Width() < pageW*0.65
	if centered && (strings.Contains(l.Text, "=") || l.MathChars >= 2) && l.AlphaChars < 28 {
		return true
	}
	return false
}

func shouldMergeLine(cur *layoutBlock, prev, next layoutLine, pageW, bodySize float64) bool {
	// Must be in the same horizontal column band.
	gapY := next.Bounds.Y0 - prev.Bounds.Y1
	lineH := math.Max(prev.Bounds.Height(), next.Bounds.Height())
	if lineH < 6 {
		lineH = bodySize
	}
	if gapY < -lineH*0.5 || gapY > lineH*0.95 {
		return false
	}
	// Font size or bold change signals heading/body transition.
	if math.Abs(prev.FontSize-next.FontSize) > math.Max(1.5, bodySize*0.18) {
		return false
	}
	if prev.Bold != next.Bold {
		return false
	}
	// Check horizontal overlap / left alignment within the same column.
	overlapX := math.Min(cur.Bounds.X1, next.Bounds.X1) - math.Max(cur.Bounds.X0, next.Bounds.X0)
	minW := math.Min(cur.Bounds.Width(), next.Bounds.Width())
	if overlapX < minW*0.25 && math.Abs(prev.Bounds.X0-next.Bounds.X0) > bodySize*3 {
		return false
	}
	// Detect new paragraph indent (first line indented significantly vs previous full line).
	if next.Bounds.X0-cur.Bounds.X0 > bodySize*1.2 && prev.Bounds.Width() < cur.Bounds.Width()*0.82 {
		return false
	}
	// Do not merge across a sharp right-edge drop when previous line ended with sentence punctuation
	// and was noticeably short (end of paragraph).
	if cur.Bounds.Width() > pageW*0.25 && prev.Bounds.Width() < cur.Bounds.Width()*0.72 {
		trimmed := strings.TrimSpace(prev.Text)
		if strings.HasSuffix(trimmed, ".") || strings.HasSuffix(trimmed, ":") || strings.HasSuffix(trimmed, "。") {
			return false
		}
	}
	// Do not merge a reference heading with body lines.
	if reRefHeading.MatchString(prev.Text) || reRefHeading.MatchString(next.Text) {
		return false
	}
	return true
}

func joinHyphenated(a, b string) string {
	a = strings.TrimRight(a, " ")
	b = strings.TrimLeft(b, " ")
	if strings.HasSuffix(a, "-") && len(a) >= 2 && len(b) >= 1 {
		prev := rune(a[len(a)-2])
		first := rune(b[0])
		if unicode.IsLetter(prev) && unicode.IsLower(first) {
			return a[:len(a)-1] + b
		}
	}
	return a + " " + b
}

func classifyBlock(b *layoutBlock, pageW, pageH, bodySize float64) {
	text := strings.TrimSpace(b.Text)
	if text == "" {
		b.Protected = true
		b.ProtectWhy = "empty"
		return
	}
	if reRefHeading.MatchString(text) {
		b.IsRefHeader = true
		b.IsHeading = true
	}
	if b.FontSize >= bodySize*1.15 || (b.Bold && len([]rune(text)) <= 100) {
		b.IsHeading = true
	}
	if b.Protected {
		return
	}
	// Page numbers & running headers/footers in top/bottom 5.5% margin.
	if rePageNum.MatchString(text) {
		b.Protected = true
		b.ProtectWhy = "page-number"
		return
	}
	if (b.Bounds.Y1 < pageH*0.055 || b.Bounds.Y0 > pageH*0.945) && len([]rune(text)) < 90 {
		b.Protected = true
		b.ProtectWhy = "header-footer"
		return
	}
	if reURLOnly.MatchString(text) {
		b.Protected = true
		b.ProtectWhy = "url"
		return
	}
	// Skip very tiny / numeric-only cells (table numbers, axis ticks, figure labels).
	letters, digits, total := 0, 0, 0
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		total++
		if unicode.IsLetter(r) {
			letters++
		} else if unicode.IsDigit(r) {
			digits++
		}
	}
	if total < 4 || letters < 3 {
		b.Protected = true
		b.ProtectWhy = "short-or-numeric"
		return
	}
	if digits > letters*2 && total < 40 {
		b.Protected = true
		b.ProtectWhy = "numeric-cell"
		return
	}
	// Narrow figure/axis labels (very narrow boxes with tiny font).
	if b.Bounds.Width() < pageW*0.08 && b.FontSize < bodySize*0.85 && total < 24 {
		b.Protected = true
		b.ProtectWhy = "figure-label"
		return
	}
}

// protectInlineMath replaces inline math spans with {v0}, {v1}, ... placeholders
// so translators preserve formulas verbatim.
func protectInlineMath(b *layoutBlock) {
	b.MaskedText = b.Text
	matches := reMathInline.FindAllStringIndex(b.Text, -1)
	if len(matches) == 0 {
		return
	}
	var out strings.Builder
	last := 0
	for i, loc := range matches {
		out.WriteString(b.Text[last:loc[0]])
		tok := fmt.Sprintf("{v%d}", i)
		raw := b.Text[loc[0]:loc[1]]
		b.Placeholders = append(b.Placeholders, placeholderSpan{Token: tok, Raw: raw})
		out.WriteString(tok)
		last = loc[1]
	}
	out.WriteString(b.Text[last:])
	b.MaskedText = out.String()
}

// restorePlaceholders restores {v0}, {v1}, ... tokens in translated text.
func restorePlaceholders(translated string, spans []placeholderSpan) string {
	out := translated
	for _, sp := range spans {
		out = strings.ReplaceAll(out, sp.Token, sp.Raw)
		// Handle minor whitespace variations translators sometimes introduce: "{ v0 }"
		inner := strings.TrimSuffix(strings.TrimPrefix(sp.Token, "{"), "}")
		out = strings.ReplaceAll(out, "{ "+inner+" }", sp.Raw)
		out = strings.ReplaceAll(out, "{"+inner+" }", sp.Raw)
		out = strings.ReplaceAll(out, "{ "+inner+"}", sp.Raw)
	}
	return out
}
