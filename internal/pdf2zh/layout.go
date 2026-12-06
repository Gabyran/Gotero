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

type textAlign uint8

const (
	alignLeft textAlign = iota
	alignCenter
)

type placeholderSpan struct {
	Token string
	Raw   string
}

// layoutLine is a visual line extracted from a PDF page with font, math & char-level stats.
type layoutLine struct {
	Text         string
	MaskedText   string
	Placeholders []placeholderSpan
	Bounds       geom.Rect
	FontSize     float64
	Bold         bool
	MathChars    int
	TotalChars   int
	AlphaChars   int
	DigitChars   int
	LineCount    int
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
	Align        textAlign
	IsHeading    bool
	IsRefHeader  bool
	Protected    bool
	ProtectWhy   string
	LineCount    int
}

var mathFontTokens = []string{
	"cmmi", "cmsy", "cmex", "msam", "msbm", "eufm", "eusm", "euex",
	"mathematica", "cambriamath", "stixmath", "stix2math", "asana-math",
	"mtex", "mtsy", "mtextra", "symbol", "math", "lmmath",
	"newcmmath", "xitsmath", "texgyretermesmath", "txsy", "txmi", "pxsy", "pxmi",
	"wasy", "stmary", "bbm", "dsrom", "rsfs",
}

// isMathFont reports whether a PDF font name belongs to a TeX/Unicode math face.
func isMathFont(name string) bool {
	if name == "" {
		return false
	}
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

func isMathConnectorRune(r rune) bool {
	switch r {
	case '=', '<', '>', '+', '-', '/', '*', '^', '_', '(', ')', '[', ']', '{', '}', '|', ',', '.', ':', ';', ' ':
		return true
	}
	return unicode.IsDigit(r)
}

var (
	reEqNumber   = regexp.MustCompile(`^\s*[\(\[]\s*\d+(?:\.\d+)?[a-zA-Z]?\s*[\)\]]\s*$`)
	rePageNum    = regexp.MustCompile(`^\s*(?:[-–—]\s*)?\d{1,4}(?:\s*[-–—])?\s*$`)
	reURLOnly    = regexp.MustCompile(`(?i)^\s*(?:https?://|doi:\s*10\.|arxiv:\s*\d|www\.)\S+\s*$`)
	reRefHeading = regexp.MustCompile(`(?i)^\s*(?:\d+\.?\s*)?(?:references|bibliography|works\s+cited|参考文献)\s*$`)
	// Strict word-boundary inline math regex: never slices inside multi-letter words
	// like "accuracy > 90" or "BLEU = 27.3".
	reMathInline = regexp.MustCompile(`(?:^|[\s(\[,;])((?:[A-Za-z]\s*[=<>≤≥≈≠±]\s*[-+]?\d+(?:\.\d+)?|[∑∏∫∮∂∇√∞≤≥≈≠±×÷∈∉⊂⊃∪∩∀∃→⇒⇔α-ωΑ-Ω]{2,}))(?:$|[\s)\],;.:])`)
	reStrayToken = regexp.MustCompile(`(?i)[{｛]\s*[vｖＶ]\s*([0-9０-９]+)\s*[}｝]`)
)

// extractPageBlocks extracts column-ordered prose blocks using pure-Go rules.
func extractPageBlocks(tp *pdf.TextPage, pageIndex int) []layoutBlock {
	return extractPageBlocksWithLayout(tp, pageIndex, nil, false)
}

// extractPageBlocksWithLayout extracts prose blocks using DocLayout-YOLO regions
// FIRST (before line merging!) when boxes are provided, falling back to multi-column
// heuristic merging when boxes are absent.
func extractPageBlocksWithLayout(tp *pdf.TextPage, pageIndex int, boxes []LayoutBox, translateTables bool) []layoutBlock {
	if tp == nil || len(tp.Chars) == 0 || tp.Width <= 0 || tp.Height <= 0 {
		return nil
	}
	lines := extractLayoutLines(tp)
	if len(lines) == 0 {
		return nil
	}
	bodySize := medianFontSize(lines)
	if bodySize <= 0 {
		bodySize = 10
	}

	var blocks []layoutBlock
	if len(boxes) > 0 {
		blocks = groupLinesByDocLayout(lines, boxes, pageIndex, tp.Width, tp.Height, bodySize, translateTables)
	} else {
		ordered := orderLinesMultiColumn(lines, tp.Width)
		blocks = mergeLinesToBlocks(ordered, pageIndex, tp.Width, tp.Height, bodySize)
	}

	// Classify protected blocks, detect alignment, and protect inline math.
	for i := range blocks {
		classifyBlock(&blocks[i], tp.Width, tp.Height, bodySize)
		detectBlockAlignment(&blocks[i], tp.Width)
		if !blocks[i].Protected {
			protectInlineMath(&blocks[i])
		}
	}
	return blocks
}

// groupLinesByDocLayout partitions lines by DocLayout-YOLO boxes BEFORE merging:
//   - Protected regions (isolate_formula, formula_caption, figure, abandon, table)
//     immediately reject any overlapping lines so formulas/figures are never merged into prose.
//   - Translatable regions (title, plain text, captions, footnotes) become direct paragraph containers.
func groupLinesByDocLayout(lines []layoutLine, boxes []LayoutBox, pageIndex int, pageW, pageH, bodySize float64, translateTables bool) []layoutBlock {
	// Sort translatable boxes in natural reading order (multi-column aware).
	type boxBucket struct {
		box   LayoutBox
		lines []layoutLine
	}
	var transBuckets []boxBucket
	var protBoxes []LayoutBox
	for _, b := range boxes {
		if b.Class.Protected(translateTables) {
			protBoxes = append(protBoxes, b)
		} else {
			transBuckets = append(transBuckets, boxBucket{box: b})
		}
	}

	var leftover []layoutLine
	for _, l := range lines {
		lArea := l.Bounds.Width() * l.Bounds.Height()
		if lArea <= 0 {
			continue
		}
		// 1. Check protected boxes first (high priority veto).
		rejected := false
		for _, pb := range protBoxes {
			inter := l.Bounds.Intersect(pb.Bounds)
			if !inter.Empty() && (inter.Width()*inter.Height())/lArea >= 0.35 {
				rejected = true
				break
			}
		}
		if rejected {
			continue
		}
		// 2. Assign to best-overlapping translatable DocLayout box.
		bestIdx := -1
		bestRatio := 0.0
		for bi := range transBuckets {
			inter := l.Bounds.Intersect(transBuckets[bi].box.Bounds)
			if inter.Empty() {
				continue
			}
			r := (inter.Width() * inter.Height()) / lArea
			if r > bestRatio {
				bestRatio = r
				bestIdx = bi
			}
		}
		if bestIdx >= 0 && bestRatio >= 0.35 {
			transBuckets[bestIdx].lines = append(transBuckets[bestIdx].lines, l)
		} else {
			leftover = append(leftover, l)
		}
	}

	// Build blocks per DocLayout box in reading order.
	sort.SliceStable(transBuckets, func(i, j int) bool {
		bi, bj := transBuckets[i].box.Bounds, transBuckets[j].box.Bounds
		// Check two-column reading order: full-width above columns, left column before right.
		mid := pageW * 0.5
		iLeft := bi.X1 <= mid+pageW*0.05
		jLeft := bj.X1 <= mid+pageW*0.05
		iRight := bi.X0 >= mid-pageW*0.05
		jRight := bj.X0 >= mid-pageW*0.05
		if iLeft && jRight && math.Abs(bi.Y0-bj.Y0) < pageH*0.65 {
			return true
		}
		if iRight && jLeft && math.Abs(bi.Y0-bj.Y0) < pageH*0.65 {
			return false
		}
		return bi.Y0 < bj.Y0
	})

	var blocks []layoutBlock
	for _, bkt := range transBuckets {
		if len(bkt.lines) == 0 {
			continue
		}
		sort.SliceStable(bkt.lines, func(i, j int) bool {
			if math.Abs(bkt.lines[i].Bounds.Y0-bkt.lines[j].Bounds.Y0) > 2.5 {
				return bkt.lines[i].Bounds.Y0 < bkt.lines[j].Bounds.Y0
			}
			return bkt.lines[i].Bounds.X0 < bkt.lines[j].Bounds.X0
		})
		// Merge lines within this DocLayout box into one or more clean paragraphs.
		sub := mergeLinesToBlocks(bkt.lines, pageIndex, pageW, pageH, bodySize)
		for si := range sub {
			if bkt.box.Class == ClassTitle {
				sub[si].IsHeading = true
			}
		}
		blocks = append(blocks, sub...)
	}

	if len(leftover) > 0 {
		ordered := orderLinesMultiColumn(leftover, pageW)
		blocks = append(blocks, mergeLinesToBlocks(ordered, pageIndex, pageW, pageH, bodySize)...)
	}
	return blocks
}

func extractLayoutLines(tp *pdf.TextPage) []layoutLine {
	var out []layoutLine
	for _, tl := range tp.Lines {
		if tl.Start < 0 || tl.End <= tl.Start || tl.End > len(tp.Chars) {
			continue
		}
		// Collect visible horizontal characters on this line.
		var chars []pdf.TextChar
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
			chars = append(chars, ch)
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
				if mathF || isMathRune(r) || ch.Sup || ch.Sub {
					mathChars++
				}
				if unicode.IsLetter(r) {
					alphaChars++
				} else if unicode.IsDigit(r) {
					digitChars++
				}
			}
		}
		if len(chars) == 0 || !hasBounds || bounds.Width() <= 0 || bounds.Height() <= 0 {
			continue
		}
		rawText, maskedText, spans := buildLineWithCharMath(chars)
		rawText = normalizeSpaces(rawText)
		maskedText = normalizeSpaces(maskedText)
		if rawText == "" {
			continue
		}
		fsize := bounds.Height() * 0.85
		if sizeCount > 0 {
			fsize = sizeSum / float64(sizeCount)
		}
		out = append(out, layoutLine{
			Text:         rawText,
			MaskedText:   maskedText,
			Placeholders: spans,
			Bounds:       bounds,
			FontSize:     fsize,
			Bold:         sizeCount > 0 && boldCount*2 >= sizeCount,
			MathChars:    mathChars,
			TotalChars:   totalChars,
			AlphaChars:   alphaChars,
			DigitChars:   digitChars,
			LineCount:    1,
		})
	}
	return out
}

// buildLineWithCharMath scans character-level FontName, Sup, Sub, and Unicode math
// runes to wrap contiguous inline math expressions cleanly into {vN} placeholders
// without breaking normal prose words.
func buildLineWithCharMath(chars []pdf.TextChar) (rawText, maskedText string, spans []placeholderSpan) {
	isCoreMath := make([]bool, len(chars))
	charStr := make([]string, len(chars))
	for i, ch := range chars {
		s := ch.Text
		if s == "" {
			s = ch.Unicode
		}
		charStr[i] = s
		if isMathFont(ch.FontName) {
			isCoreMath[i] = true
			continue
		}
		if ch.Sup || ch.Sub {
			// Skip pure footnote markers attached to punctuation/words like "word.1"
			// by only marking sup/sub math when adjacent to math/italic/single-letter var.
			if i > 0 && (isCoreMath[i-1] || chars[i-1].Italic || chars[i-1].Sup || chars[i-1].Sub) {
				isCoreMath[i] = true
				continue
			}
		}
		for _, r := range s {
			if isMathRune(r) {
				isCoreMath[i] = true
				break
			}
		}
	}

	// Build raw text and expand core math spans across adjacent connectors (=, +, -, digits, parens).
	var rawSB, maskSB strings.Builder
	for i := 0; i < len(chars); i++ {
		rawSB.WriteString(charStr[i])
		if chars[i].Space && !strings.HasSuffix(charStr[i], " ") {
			rawSB.WriteByte(' ')
		}
	}

	// If no char-level math spans found on this line, return fast.
	hasMath := false
	for _, m := range isCoreMath {
		if m {
			hasMath = true
			break
		}
	}
	if !hasMath {
		return rawSB.String(), rawSB.String(), nil
	}

	// Expand math regions to include immediate connectors & sup/sub tails.
	inMath := make([]bool, len(chars))
	copy(inMath, isCoreMath)
	for i := 0; i < len(chars); i++ {
		if !inMath[i] {
			continue
		}
		// Absorb following sup/sub or short math connectors when followed by another math char.
		for j := i + 1; j < len(chars); j++ {
			if inMath[j] {
				break
			}
			if chars[j].Sup || chars[j].Sub {
				inMath[j] = true
				continue
			}
			rs := []rune(charStr[j])
			if len(rs) == 1 && isMathConnectorRune(rs[0]) && j+1 < len(chars) && isCoreMath[j+1] {
				inMath[j] = true
				continue
			}
			break
		}
	}

	spanIdx := 0
	for i := 0; i < len(chars); {
		if !inMath[i] {
			maskSB.WriteString(charStr[i])
			if chars[i].Space && !strings.HasSuffix(charStr[i], " ") {
				maskSB.WriteByte(' ')
			}
			i++
			continue
		}
		j := i
		var seg strings.Builder
		for j < len(chars) && inMath[j] {
			seg.WriteString(charStr[j])
			if chars[j].Space && j+1 < len(chars) && inMath[j+1] && !strings.HasSuffix(charStr[j], " ") {
				seg.WriteByte(' ')
			}
			j++
		}
		rawSeg := strings.TrimSpace(seg.String())
		// Only create placeholder for meaningful math spans (avoid wrapping lone punctuation).
		if rawSeg != "" && len([]rune(rawSeg)) >= 2 {
			tok := fmt.Sprintf("{v%d}", spanIdx)
			spanIdx++
			spans = append(spans, placeholderSpan{Token: tok, Raw: rawSeg})
			maskSB.WriteString(tok)
		} else {
			maskSB.WriteString(seg.String())
		}
		if j > i && chars[j-1].Space {
			maskSB.WriteByte(' ')
		}
		i = j
	}
	return rawSB.String(), maskSB.String(), spans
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

func appendLineMasked(cur *layoutBlock, l layoutLine) {
	if len(l.Placeholders) == 0 {
		cur.MaskedText = joinHyphenated(cur.MaskedText, l.Text)
		return
	}
	// Re-index line placeholders sequentially into block-level {vK}.
	offset := len(cur.Placeholders)
	masked := l.MaskedText
	// Replace in reverse index order to avoid colliding {v1} inside {v10}.
	for k := len(l.Placeholders) - 1; k >= 0; k-- {
		oldTok := l.Placeholders[k].Token
		newTok := fmt.Sprintf("{v%d}", offset+k)
		masked = strings.ReplaceAll(masked, oldTok, newTok)
	}
	for k, sp := range l.Placeholders {
		cur.Placeholders = append(cur.Placeholders, placeholderSpan{
			Token: fmt.Sprintf("{v%d}", offset+k),
			Raw:   sp.Raw,
		})
	}
	cur.MaskedText = joinHyphenated(cur.MaskedText, masked)
}

func mergeLinesToBlocks(lines []layoutLine, pageIndex int, pageW, pageH, bodySize float64) []layoutBlock {
	var blocks []layoutBlock
	var cur *layoutBlock
	var curMath, curTotal int
	var lastLine layoutLine

	flush := func() {
		if cur == nil {
			return
		}
		cur.Text = strings.TrimSpace(cur.Text)
		cur.MaskedText = strings.TrimSpace(cur.MaskedText)
		if cur.Text != "" {
			if curTotal > 0 && float64(curMath)/float64(curTotal) >= 0.35 {
				cur.Protected = true
				cur.ProtectWhy = "math-ratio"
			}
			blocks = append(blocks, *cur)
		}
		cur = nil
		curMath, curTotal = 0, 0
	}

	for _, l := range lines {
		lineIsMath := isDisplayMathLine(l, cur, pageW)
		if lineIsMath {
			flush()
			blocks = append(blocks, layoutBlock{
				PageIndex:  pageIndex,
				Bounds:     l.Bounds,
				Text:       l.Text,
				MaskedText: l.Text,
				FontSize:   l.FontSize,
				Bold:       l.Bold,
				Protected:  true,
				ProtectWhy: "display-math",
				LineCount:  1,
			})
			continue
		}

		if cur == nil {
			b := layoutBlock{
				PageIndex:    pageIndex,
				Bounds:       l.Bounds,
				Text:         l.Text,
				MaskedText:   l.MaskedText,
				Placeholders: append([]placeholderSpan(nil), l.Placeholders...),
				FontSize:     l.FontSize,
				Bold:         l.Bold,
				LineCount:    1,
			}
			cur = &b
			curMath = l.MathChars
			curTotal = l.TotalChars
			lastLine = l
			continue
		}

		if shouldMergeLine(cur, lastLine, l, pageW, bodySize) {
			cur.Text = joinHyphenated(cur.Text, l.Text)
			appendLineMasked(cur, l)
			cur.Bounds = cur.Bounds.Union(l.Bounds)
			cur.FontSize = (cur.FontSize*float64(cur.LineCount) + l.FontSize) / float64(cur.LineCount+1)
			curMath += l.MathChars
			curTotal += l.TotalChars
			cur.LineCount++
			lastLine = l
		} else {
			flush()
			b := layoutBlock{
				PageIndex:    pageIndex,
				Bounds:       l.Bounds,
				Text:         l.Text,
				MaskedText:   l.MaskedText,
				Placeholders: append([]placeholderSpan(nil), l.Placeholders...),
				FontSize:     l.FontSize,
				Bold:         l.Bold,
				LineCount:    1,
			}
			cur = &b
			curMath = l.MathChars
			curTotal = l.TotalChars
			lastLine = l
		}
	}
	flush()
	return blocks
}

func isDisplayMathLine(l layoutLine, cur *layoutBlock, pageW float64) bool {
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
	// Never treat a left-aligned trailing line of an active prose paragraph as display math.
	if cur != nil && math.Abs(l.Bounds.X0-cur.Bounds.X0) <= l.FontSize*1.2 {
		return false
	}
	// Check column-relative or page-relative centering for standalone display equations.
	cx := (l.Bounds.X0 + l.Bounds.X1) * 0.5
	centeredPage := math.Abs(cx-pageW*0.5) < pageW*0.14 && l.Bounds.Width() < pageW*0.60
	centeredLeftCol := l.Bounds.X1 < pageW*0.52 && math.Abs(cx-pageW*0.27) < pageW*0.09 && l.Bounds.Width() < pageW*0.35
	centeredRightCol := l.Bounds.X0 > pageW*0.48 && math.Abs(cx-pageW*0.73) < pageW*0.09 && l.Bounds.Width() < pageW*0.35
	if (centeredPage || centeredLeftCol || centeredRightCol) && l.MathChars >= 2 && l.AlphaChars < 24 {
		return true
	}
	return false
}

func shouldMergeLine(cur *layoutBlock, prev, next layoutLine, pageW, bodySize float64) bool {
	gapY := next.Bounds.Y0 - prev.Bounds.Y1
	lineH := math.Max(prev.Bounds.Height(), next.Bounds.Height())
	if lineH < 6 {
		lineH = bodySize
	}
	if gapY < -lineH*0.5 || gapY > lineH*0.95 {
		return false
	}
	if math.Abs(prev.FontSize-next.FontSize) > math.Max(1.5, bodySize*0.18) {
		return false
	}
	if prev.Bold != next.Bold {
		return false
	}
	overlapX := math.Min(cur.Bounds.X1, next.Bounds.X1) - math.Max(cur.Bounds.X0, next.Bounds.X0)
	minW := math.Min(cur.Bounds.Width(), next.Bounds.Width())
	if overlapX < minW*0.25 && math.Abs(prev.Bounds.X0-next.Bounds.X0) > bodySize*3 {
		return false
	}
	if next.Bounds.X0-cur.Bounds.X0 > bodySize*1.2 && prev.Bounds.Width() < cur.Bounds.Width()*0.82 {
		return false
	}
	if cur.Bounds.Width() > pageW*0.25 && prev.Bounds.Width() < cur.Bounds.Width()*0.72 {
		trimmed := strings.TrimSpace(prev.Text)
		if strings.HasSuffix(trimmed, ".") || strings.HasSuffix(trimmed, ":") || strings.HasSuffix(trimmed, "。") {
			return false
		}
	}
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
	if strings.Contains(text, "@") && len([]rune(text)) < 180 {
		b.Protected = true
		b.ProtectWhy = "author-email"
		return
	}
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
	if b.Bounds.Width() < pageW*0.08 && b.FontSize < bodySize*0.85 && total < 24 {
		b.Protected = true
		b.ProtectWhy = "figure-label"
		return
	}
}

func detectBlockAlignment(b *layoutBlock, pageW float64) {
	b.Align = alignLeft
	if pageW <= 0 || b.Bounds.Width() > pageW*0.72 {
		return
	}
	cx := (b.Bounds.X0 + b.Bounds.X1) * 0.5
	// Centered full-page heading/title or short caption.
	if b.IsHeading && math.Abs(cx-pageW*0.5) < pageW*0.06 && b.Bounds.X0 > pageW*0.14 {
		b.Align = alignCenter
	}
}

// protectInlineMath supplements char-level math placeholders with strict
// word-boundary regex matching for plain-font inline equations like "x = 0.5".
func protectInlineMath(b *layoutBlock) {
	src := b.MaskedText
	if src == "" {
		src = b.Text
	}
	locs := reMathInline.FindAllStringSubmatchIndex(src, -1)
	if len(locs) == 0 {
		b.MaskedText = src
		return
	}
	var out strings.Builder
	last := 0
	for _, loc := range locs {
		// Group 1 holds the exact math expression without surrounding delimiters.
		start, end := loc[2], loc[3]
		if start < last || end <= start {
			continue
		}
		raw := src[start:end]
		if strings.Contains(raw, "{v") {
			continue
		}
		out.WriteString(src[last:start])
		tok := fmt.Sprintf("{v%d}", len(b.Placeholders))
		b.Placeholders = append(b.Placeholders, placeholderSpan{Token: tok, Raw: raw})
		out.WriteString(tok)
		last = end
	}
	out.WriteString(src[last:])
	b.MaskedText = out.String()
}

// restorePlaceholders restores {v0}, {v1}, ... tokens (including uppercase, spaced,
// and fullwidth variants like "｛ｖ０｝") and strips any stray unmapped token so
// raw "{vN}" never leaks into the translated PDF.
func restorePlaceholders(translated string, spans []placeholderSpan) string {
	if len(spans) == 0 {
		return translated
	}
	out := reStrayToken.ReplaceAllStringFunc(translated, func(match string) string {
		sub := reStrayToken.FindStringSubmatch(match)
		if len(sub) != 2 {
			return match
		}
		idx := 0
		for _, ch := range sub[1] {
			switch {
			case ch >= '０' && ch <= '９':
				idx = idx*10 + int(ch-'０')
			case ch >= '0' && ch <= '9':
				idx = idx*10 + int(ch-'0')
			}
		}
		if idx >= 0 && idx < len(spans) {
			return spans[idx].Raw
		}
		return ""
	})
	return out
}
