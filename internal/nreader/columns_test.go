package nreader

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/pdfapi"
)

func exactLineQuad(text string, x0, y0, charW, h float32) pdfapi.Quad {
	runes := []rune(text)
	rects := make([]pdfapi.Rect, len(runes))
	x := x0
	for i := range runes {
		rects[i] = pdfapi.Rect{X0: x, Y0: y0, X1: x + charW, Y1: y0 + h}
		x += charW
	}
	return pdfapi.Quad{Text: text, Rects: rects, Size: h}
}

func gluedTwoColQuad(left, right string, leftX, rightX, y0, charW, h float32) pdfapi.Quad {
	lr := []rune(left)
	rr := []rune(right)
	rects := make([]pdfapi.Rect, 0, len(lr)+1+len(rr))
	x := leftX
	for range lr {
		rects = append(rects, pdfapi.Rect{X0: x, Y0: y0, X1: x + charW, Y1: y0 + h})
		x += charW
	}
	leftEnd := x
	rects = append(rects, pdfapi.Rect{X0: leftEnd, Y0: y0, X1: rightX, Y1: y0 + h})
	x = rightX
	for range rr {
		rects = append(rects, pdfapi.Rect{X0: x, Y0: y0, X1: x + charW, Y1: y0 + h})
		x += charW
	}
	return pdfapi.Quad{Text: left + " " + right, Rects: rects, Size: h}
}

func TestTwoColumnInterleavedSelectionStaysInColumn(t *testing.T) {
	// Reproduce the reported bug: PDF emits left-column and right-column lines
	// interleaved row-by-row (L1, R1, L2, R2, ...).
	leftLines := []string{
		"argued that evaluative audience",
		"root of the human concern",
		"for reputation management",
		"a variety of cues indicating",
		"such as images of eyes or a",
	}
	rightLines := []string{
		"children through movement",
		"system (Hattori et al., 2020)",
		"adults use eye-gaze to detect",
		"the hypothesis that children",
		"reputation management cues",
	}
	var quads []pdfapi.Quad
	for i := range leftLines {
		y := float32(100 + i*14)
		quads = append(quads, exactLineQuad(leftLines[i], 50, y, 6, 10))
		quads = append(quads, exactLineQuad(rightLines[i], 310, y, 6, 10))
	}
	p := buildPageText(0, quads)
	tl := &TextLayer{pages: map[int]*PageText{0: p}}

	// Full page text must read left column completely before right column.
	wantText := strings.Join(append(leftLines, rightLines...), "\n")
	if p.Text != wantText {
		t.Fatalf("page text order wrong:\ngot:\n%s\nwant:\n%s", p.Text, wantText)
	}

	// Drag from 'd' in left line 0 down to end of left line 4.
	from := p.Hit(50+5*6+2, 105)          // 'd' in "argued"
	to := p.Hit(50+27*6+2, 100+4*14+5)    // past end of "such as images of eyes or a"
	sel, err := tl.Select(context.Background(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sel.Text, "children") || strings.Contains(sel.Text, "Hattori") || strings.Contains(sel.Text, "eye-gaze") {
		t.Fatalf("left-column drag leaked right-column text:\n%s", sel.Text)
	}
	if !strings.HasPrefix(sel.Text, "d that evaluative audience") || !strings.HasSuffix(sel.Text, "such as images of eyes or a") {
		t.Fatalf("left-column selection = %q", sel.Text)
	}
	for _, r := range sel.Rects[0] {
		if r.X1 > 295 {
			t.Fatalf("left-column selection rect crossed into right column: %+v", r)
		}
	}

	// Drag inside right column only.
	rFrom := p.Hit(312, 105)
	rTo := p.Hit(480, 100+3*14+5)
	rSel, err := tl.Select(context.Background(), rFrom, rTo)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rSel.Text, "evaluative") || strings.Contains(rSel.Text, "reputation management\n") {
		t.Fatalf("right-column drag leaked left-column text:\n%s", rSel.Text)
	}
	for _, r := range rSel.Rects[0] {
		if r.X0 < 305 {
			t.Fatalf("right-column selection rect crossed into left column: %+v", r)
		}
	}

	// Drag across bottom of left column into top of right column selects both cleanly in reading order.
	crossFrom := p.Hit(52, 100+3*14+5)
	crossTo := p.Hit(380, 100+1*14+5)
	crossSel, err := tl.Select(context.Background(), crossFrom, crossTo)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(crossSel.Text, "a variety of cues indicating\nsuch as images of eyes or a\nchildren through movement") {
		t.Fatalf("cross-column selection = %q", crossSel.Text)
	}
}

func TestTwoColumnGluedSameBaselineQuads(t *testing.T) {
	// PDF emitted left and right column at identical Y baseline, so pdfengine
	// produced a single Quad per row with a wide gutter space rect in the middle.
	leftLines := []string{
		"First line of the left column",
		"Second line of left column",
		"Third line of the left col",
		"Fourth line of left column",
	}
	rightLines := []string{
		"First line of right column",
		"Second line of right col",
		"Third line of right column",
		"Fourth line of right col",
	}
	var quads []pdfapi.Quad
	for i := range leftLines {
		quads = append(quads, gluedTwoColQuad(leftLines[i], rightLines[i], 50, 310, float32(100+i*14), 6, 10))
	}
	p := buildPageText(0, quads)
	tl := &TextLayer{pages: map[int]*PageText{0: p}}

	want := strings.Join(append(leftLines, rightLines...), "\n")
	if p.Text != want {
		t.Fatalf("glued two-col page text:\ngot:\n%s\nwant:\n%s", p.Text, want)
	}

	from := p.Hit(52, 105)
	to := p.Hit(240, 100+2*14+5)
	sel, err := tl.Select(context.Background(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sel.Text, "right") {
		t.Fatalf("left selection leaked right column: %q", sel.Text)
	}
	for _, r := range sel.Rects[0] {
		if r.X1 > 295 {
			t.Fatalf("selection bridged gutter: %+v", r)
		}
	}
}

func TestTwoColumnWithSpanningTitleMiddleCaptionAndFooter(t *testing.T) {
	var quads []pdfapi.Quad
	// Full-width title + abstract (including short last line of abstract).
	quads = append(quads,
		exactLineQuad("Full Width Paper Title Spanning Across Both Columns", 50, 40, 9, 14),
		exactLineQuad("Abstract: This paper investigates multi-column reading order in PDFs.", 50, 70, 6.5, 10),
		exactLineQuad("Keywords: layout.", 50, 84, 6.5, 10), // short last line of abstract
	)
	// Upper two-column section (interleaved).
	for i := 0; i < 4; i++ {
		y := float32(114 + i*14)
		quads = append(quads,
			exactLineQuad("Upper left column text line", 50, y, 6, 10),
			exactLineQuad("Upper right column text line", 310, y, 6, 10),
		)
	}
	// Short left-aligned heading immediately above a full-width figure caption.
	quads = append(quads,
		exactLineQuad("2. Results", 50, 190, 6, 10),
		exactLineQuad("Figure 1: A wide caption spanning from left column across to right column.", 50, 204, 6.5, 10),
	)
	// Lower two-column section (interleaved).
	for i := 0; i < 4; i++ {
		y := float32(234 + i*14)
		quads = append(quads,
			exactLineQuad("Lower left column text line", 50, y, 6, 10),
			exactLineQuad("Lower right column text line", 310, y, 6, 10),
		)
	}
	// Full-width footer.
	quads = append(quads, exactLineQuad("Copyright 2026 Academic Press — All Rights Reserved Across Page", 50, 320, 6.5, 10))

	p := buildPageText(0, quads)
	lines := strings.Split(p.Text, "\n")
	wantOrder := []string{
		"Full Width Paper Title Spanning Across Both Columns",
		"Abstract: This paper investigates multi-column reading order in PDFs.",
		"Keywords: layout.",
		"Upper left column text line",
		"Upper left column text line",
		"Upper left column text line",
		"Upper left column text line",
		"Upper right column text line",
		"Upper right column text line",
		"Upper right column text line",
		"Upper right column text line",
		"2. Results",
		"Figure 1: A wide caption spanning from left column across to right column.",
		"Lower left column text line",
		"Lower left column text line",
		"Lower left column text line",
		"Lower left column text line",
		"Lower right column text line",
		"Lower right column text line",
		"Lower right column text line",
		"Lower right column text line",
		"Copyright 2026 Academic Press — All Rights Reserved Across Page",
	}
	if len(lines) != len(wantOrder) {
		t.Fatalf("got %d lines, want %d:\n%s", len(lines), len(wantOrder), p.Text)
	}
	for i, w := range wantOrder {
		if lines[i] != w {
			t.Fatalf("line %d = %q, want %q\nfull:\n%s", i, lines[i], w, p.Text)
		}
	}
}

func TestThreeColumnInterleavedOrder(t *testing.T) {
	var quads []pdfapi.Quad
	for i := 0; i < 4; i++ {
		y := float32(80 + i*14)
		quads = append(quads,
			exactLineQuad("Col one text line", 30, y, 6, 10),
			exactLineQuad("Col two text line", 200, y, 6, 10),
			exactLineQuad("Col three text ln", 370, y, 6, 10),
		)
	}
	p := buildPageText(0, quads)
	lines := strings.Split(p.Text, "\n")
	if len(lines) != 12 {
		t.Fatalf("lines = %d: %q", len(lines), p.Text)
	}
	for i := 0; i < 4; i++ {
		if !strings.HasPrefix(lines[i], "Col one") {
			t.Fatalf("line %d = %q, want Col one", i, lines[i])
		}
		if !strings.HasPrefix(lines[4+i], "Col two") {
			t.Fatalf("line %d = %q, want Col two", 4+i, lines[4+i])
		}
		if !strings.HasPrefix(lines[8+i], "Col three") {
			t.Fatalf("line %d = %q, want Col three", 8+i, lines[8+i])
		}
	}
}

func TestTwoColumnOffCenterGutter(t *testing.T) {
	// Asymmetric binding margin: left col [90..330], right col [355..560].
	// Page midpoint (306) falls inside the left column; gutter must still be detected at [330..355].
	var quads []pdfapi.Quad
	for i := 0; i < 5; i++ {
		y := float32(100 + i*14)
		quads = append(quads,
			exactLineQuad("Left column with wide binding margin", 90, y, 6.5, 10),
			exactLineQuad("Right column near outer edge here", 355, y, 6, 10),
		)
	}
	p := buildPageText(0, quads)
	lines := strings.Split(p.Text, "\n")
	if len(lines) != 10 {
		t.Fatalf("lines = %d", len(lines))
	}
	for i := 0; i < 5; i++ {
		if !strings.HasPrefix(lines[i], "Left column") {
			t.Fatalf("line %d = %q, want Left column", i, lines[i])
		}
		if !strings.HasPrefix(lines[5+i], "Right column") {
			t.Fatalf("line %d = %q, want Right column", 5+i, lines[5+i])
		}
	}
}

func TestHitStaysInColumnAcrossShortLineAndParagraphGap(t *testing.T) {
	// Left column has a short paragraph ending ("end.") and a paragraph gap (Y=142..166)
	// while the right column has dense continuous lines right across those Y values.
	quads := []pdfapi.Quad{
		// Left column paragraph 1 (Y=100, 114, 128)
		exactLineQuad("Left paragraph first full line here", 50, 100, 6, 10),
		exactLineQuad("Left paragraph second full line ok", 50, 114, 6, 10),
		exactLineQuad("end.", 50, 128, 6, 10), // short line X=[50..74]
		// Paragraph gap Y=[138..166]
		exactLineQuad("Left paragraph two starts right here", 50, 166, 6, 10),
		exactLineQuad("Left paragraph two continues onward", 50, 180, 6, 10),
		// Right column continuous (Y=100, 114, 128, 142, 156, 170)
		exactLineQuad("Right column line one continuous", 300, 100, 6, 10),
		exactLineQuad("Right column line two continuous", 300, 114, 6, 10),
		exactLineQuad("Right column line three right here", 300, 128, 6, 10),
		exactLineQuad("Right column line four in gap band", 300, 142, 6, 10),
		exactLineQuad("Right column line five in gap band", 300, 156, 6, 10),
		exactLineQuad("Right column line six continues on", 300, 170, 6, 10),
	}
	p := buildPageText(0, quads)
	tl := &TextLayer{pages: map[int]*PageText{0: p}}

	// Cursor at (220, 133): empty space to right of "end." (X=74), closer to Right Col (X=300, dx=80)
	// than to "end." (dx=146), yet strictly inside Left Column X=[50..266].
	from := p.Hit(52, 105)
	toShort := p.Hit(220, 133)
	sel, err := tl.Select(context.Background(), from, toShort)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sel.Text, "Right column") {
		t.Fatalf("Hit at short-line tail jumped into right column:\n%s", sel.Text)
	}
	if !strings.HasSuffix(sel.Text, "end.") {
		t.Fatalf("selection across short line did not end at 'end.': %q", sel.Text)
	}

	// Cursor at (240, 150): inside left column's paragraph gap while Right Col has text at Y=[142..152].
	toGap := p.Hit(240, 150)
	selGap, err := tl.Select(context.Background(), from, toGap)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(selGap.Text, "Right column") {
		t.Fatalf("Hit in left-column paragraph gap jumped into right column:\n%s", selGap.Text)
	}
}

func TestSingleColumnNoFalsePositiveSplits(t *testing.T) {
	t.Run("justified wide space on one line", func(t *testing.T) {
		// One justified line has a 14pt space while surrounding lines span across it.
		q0 := exactLineQuad("Normal full width line of single column prose text.", 50, 100, 6, 10)
		q1 := gluedTwoColQuad("Justified", "single column line continues here.", 50, 118, 114, 6, 10)
		q2 := exactLineQuad("Another full width line of single column prose text.", 50, 128, 6, 10)
		q3 := exactLineQuad("Final full width line of single column prose text.", 50, 142, 6, 10)
		p := buildPageText(0, []pdfapi.Quad{q0, q1, q2, q3})
		if p.Lines != 4 {
			t.Fatalf("justified line was falsely split: lines=%d text=%q", p.Lines, p.Text)
		}
	})

	t.Run("flush-right equation numbers", func(t *testing.T) {
		quads := []pdfapi.Quad{
			exactLineQuad("Introductory paragraph spanning full width of page.", 50, 100, 6, 10),
			exactLineQuad("E = mc^2", 220, 120, 6, 10),
			exactLineQuad("(1)", 500, 120, 6, 10),
			exactLineQuad("F = ma", 220, 140, 6, 10),
			exactLineQuad("(2)", 500, 140, 6, 10),
			exactLineQuad("Closing paragraph spanning full width of page.", 50, 160, 6, 10),
		}
		p := buildPageText(0, quads)
		want := "Introductory paragraph spanning full width of page.\nE = mc^2\n(1)\nF = ma\n(2)\nClosing paragraph spanning full width of page."
		if p.Text != want {
			t.Fatalf("equation numbers reordered:\ngot:\n%s\nwant:\n%s", p.Text, want)
		}
	})

	t.Run("numeric data table stays row-ordered", func(t *testing.T) {
		quads := []pdfapi.Quad{
			exactLineQuad("Base", 80, 100, 6, 10),
			exactLineQuad("27.3", 220, 100, 6, 10),
			exactLineQuad("65M", 340, 100, 6, 10),
			exactLineQuad("Big", 80, 114, 6, 10),
			exactLineQuad("28.4", 220, 114, 6, 10),
			exactLineQuad("213M", 340, 114, 6, 10),
			exactLineQuad("Ours", 80, 128, 6, 10),
			exactLineQuad("29.1", 220, 128, 6, 10),
			exactLineQuad("180M", 340, 128, 6, 10),
		}
		p := buildPageText(0, quads)
		want := "Base\n27.3\n65M\nBig\n28.4\n213M\nOurs\n29.1\n180M"
		if p.Text != want {
			t.Fatalf("numeric table was scrambled:\ngot:\n%s\nwant:\n%s", p.Text, want)
		}
	})

	t.Run("numbered list bullets stay attached", func(t *testing.T) {
		quads := []pdfapi.Quad{
			exactLineQuad("1.", 50, 100, 6, 10),
			exactLineQuad("First bullet item spanning across the page width.", 85, 100, 6, 10),
			exactLineQuad("2.", 50, 114, 6, 10),
			exactLineQuad("Second bullet item spanning across the page width.", 85, 114, 6, 10),
			exactLineQuad("3.", 50, 128, 6, 10),
			exactLineQuad("Third bullet item spanning across the page width.", 85, 128, 6, 10),
		}
		p := buildPageText(0, quads)
		if !strings.HasPrefix(p.Text, "1.\nFirst bullet") {
			t.Fatalf("list numbers detached:\n%s", p.Text)
		}
	})
}

func TestTwoColumnWithVerticalMarginStamp(t *testing.T) {
	// Sideways arXiv-style margin stamp along X=[15..27], Y=[120..360] alongside 2 columns.
	stampRunes := []rune("arXiv:2612.00001v1")
	stampRects := make([]pdfapi.Rect, len(stampRunes))
	for i := range stampRunes {
		y := float32(350 - i*12)
		stampRects[i] = pdfapi.Rect{X0: 15, Y0: y, X1: 27, Y1: y + 10}
	}
	quads := []pdfapi.Quad{{Text: string(stampRunes), Rects: stampRects, Size: 10}}
	for i := 0; i < 4; i++ {
		y := float32(100 + i*14)
		quads = append(quads,
			exactLineQuad("Left column body sentence", 60, y, 6, 10),
			exactLineQuad("Right column body sentence", 310, y, 6, 10),
		)
	}
	p := buildPageText(0, quads)
	tl := &TextLayer{pages: map[int]*PageText{0: p}}

	from := p.Hit(62, 105)
	to := p.Hit(220, 100+3*14+5)
	sel, err := tl.Select(context.Background(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sel.Text, "arXiv") || strings.Contains(sel.Text, "Right column") {
		t.Fatalf("left-column selection polluted by stamp or right column:\n%s", sel.Text)
	}
}

func TestTwoColumnCJKInterleavedAndGlued(t *testing.T) {
	left := []string{
		"本文探讨多栏排版文档的文本选择算法",
		"在学术论文中常见的双栏和三栏版面",
		"往往在底层内容流中按行交错输出文本",
		"因此需要基于栏间留白恢复真实阅读顺序",
	}
	right := []string{
		"实验表明该方法在复杂版面下表现稳定",
		"即使存在通栏标题插图与页脚也能准确切分",
		"拖动选择单栏文本时不会串选相邻栏内容",
		"同时兼容中英文混排与不对称装订页边距",
	}
	var quads []pdfapi.Quad
	for i := range left {
		// No space rune between left and right — tests direct X-gap split too.
		lr := []rune(left[i])
		rr := []rune(right[i])
		y := float32(100 + i*16)
		rects := make([]pdfapi.Rect, 0, len(lr)+len(rr))
		x := float32(50)
		for range lr {
			rects = append(rects, pdfapi.Rect{X0: x, Y0: y, X1: x + 10, Y1: y + 10})
			x += 10
		}
		x = 260
		for range rr {
			rects = append(rects, pdfapi.Rect{X0: x, Y0: y, X1: x + 10, Y1: y + 10})
			x += 10
		}
		quads = append(quads, pdfapi.Quad{Text: left[i] + right[i], Rects: rects, Size: 10})
	}
	p := buildPageText(0, quads)
	want := strings.Join(append(left, right...), "\n")
	if p.Text != want {
		t.Fatalf("CJK two-column text:\ngot:\n%s\nwant:\n%s", p.Text, want)
	}
}
