package note

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

func testMathMeasurer(text string, st MathRunStyle) (float32, float32, float32) {
	n := float32(len([]rune(text)))
	if n == 0 {
		return 0, st.Size * 0.78, st.Size * 0.22
	}
	return n * st.Size * 0.56, st.Size * 0.78, st.Size * 0.22
}

func findTextOps(box MathBox, substr string) []MathDrawOp {
	var out []MathDrawOp
	for _, op := range box.Ops {
		if op.Kind == MathOpText && strings.Contains(op.Text, substr) {
			out = append(out, op)
		}
	}
	return out
}

func findOpsByKind(box MathBox, kind MathOpKind) []MathDrawOp {
	var out []MathDrawOp
	for _, op := range box.Ops {
		if op.Kind == kind {
			out = append(out, op)
		}
	}
	return out
}

func polyBounds(pts [][2]float32) (minX, minY, maxX, maxY float32) {
	minX, minY = float32(math.MaxFloat32), float32(math.MaxFloat32)
	maxX, maxY = -float32(math.MaxFloat32), -float32(math.MaxFloat32)
	for _, pt := range pts {
		if pt[0] < minX {
			minX = pt[0]
		}
		if pt[1] < minY {
			minY = pt[1]
		}
		if pt[0] > maxX {
			maxX = pt[0]
		}
		if pt[1] > maxY {
			maxY = pt[1]
		}
	}
	return minX, minY, maxX, maxY
}

func TestLayoutMathFractionGeometry(t *testing.T) {
	opts := MathLayoutOptions{BaseSize: 14, Block: true, Measure: testMathMeasurer}
	plain := LayoutMath("a+b", opts)
	frac := LayoutMath(`\frac{a+b}{c+d}`, opts)

	if frac.Height <= plain.Height*1.5 {
		t.Fatalf("fraction height %.2f not taller than 1.5x plain %.2f", frac.Height, plain.Height)
	}
	rules := findOpsByKind(frac, MathOpRule)
	if len(rules) != 1 {
		t.Fatalf("got %d fraction rules, want 1", len(rules))
	}
	rule := rules[0]
	if rule.X2-rule.X <= 0 || math.Abs(float64(rule.Y2-rule.Y)) > 0.5 {
		t.Fatalf("expected horizontal fraction rule, got %+v", rule)
	}
	for _, sym := range []string{"a", "b"} {
		ops := findTextOps(frac, sym)
		if len(ops) == 0 {
			t.Fatalf("numerator missing %q", sym)
		}
		if ops[0].Y+ops[0].H > rule.Y+0.5 {
			t.Fatalf("numerator %q bottom %.2f is not above rule y=%.2f", sym, ops[0].Y+ops[0].H, rule.Y)
		}
	}
	for _, sym := range []string{"c", "d"} {
		ops := findTextOps(frac, sym)
		if len(ops) == 0 {
			t.Fatalf("denominator missing %q", sym)
		}
		if ops[0].Y < rule.Y-0.5 {
			t.Fatalf("denominator %q top %.2f is not below rule y=%.2f", sym, ops[0].Y, rule.Y)
		}
	}
}

func TestLayoutMathRadicalAndNthRoot(t *testing.T) {
	opts := MathLayoutOptions{BaseSize: 14, Block: true, Measure: testMathMeasurer}
	sq := LayoutMath(`\sqrt{a^2 + b^2}`, opts)
	polys := findOpsByKind(sq, MathOpPolyline)
	if len(polys) == 0 {
		t.Fatalf("expected radical polyline op, got none")
	}
	pMinX, pMinY, pMaxX, _ := polyBounds(polys[0].Points)
	aOps := findTextOps(sq, "a")
	bOps := findTextOps(sq, "b")
	if len(aOps) == 0 || len(bOps) == 0 {
		t.Fatalf("radicand text missing: a=%v b=%v", aOps, bOps)
	}
	if pMinY > aOps[0].Y+1 {
		t.Fatalf("radical overbar y=%.2f not above radicand y=%.2f", pMinY, aOps[0].Y)
	}
	if pMaxX < bOps[0].X+bOps[0].W {
		t.Fatalf("radical overbar right %.2f does not cover radicand right %.2f", pMaxX, bOps[0].X+bOps[0].W)
	}
	if pMinX >= aOps[0].X {
		t.Fatalf("radical hook minX=%.2f not left of radicand x=%.2f", pMinX, aOps[0].X)
	}

	nth := LayoutMath(`\sqrt[3]{x}`, opts)
	threeOps := findTextOps(nth, "3")
	xOps := findTextOps(nth, "x")
	if len(threeOps) == 0 || len(xOps) == 0 {
		t.Fatalf("nth root missing index or radicand: 3=%v x=%v", threeOps, xOps)
	}
	if threeOps[0].X >= xOps[0].X {
		t.Fatalf("root index x=%.2f not left of radicand x=%.2f", threeOps[0].X, xOps[0].X)
	}
	if threeOps[0].Style.Size >= opts.BaseSize {
		t.Fatalf("root index size %.2f not smaller than base %.2f", threeOps[0].Style.Size, opts.BaseSize)
	}
}

func TestLayoutMathScriptsAndNestedFraction(t *testing.T) {
	opts := MathLayoutOptions{BaseSize: 14, Block: false, Measure: testMathMeasurer}
	box := LayoutMath(`x_{i,j}^{n+1}`, opts)
	for _, op := range box.Ops {
		if op.Kind == MathOpText && (strings.Contains(op.Text, "^") || strings.Contains(op.Text, "_")) {
			t.Fatalf("2D layout emitted raw fallback script syntax %q", op.Text)
		}
	}
	xOp := findTextOps(box, "x")[0]
	nOp := findTextOps(box, "n")[0]
	iOp := findTextOps(box, "i")[0]
	if nOp.Style.Size >= opts.BaseSize || iOp.Style.Size >= opts.BaseSize {
		t.Fatalf("script sizes not shrunk: sup=%.2f sub=%.2f base=%.2f", nOp.Style.Size, iOp.Style.Size, opts.BaseSize)
	}
	xMid := xOp.Y + xOp.H/2
	if nOp.Y+nOp.H/2 >= xMid {
		t.Fatalf("superscript center %.2f not above base midline %.2f", nOp.Y+nOp.H/2, xMid)
	}
	if iOp.Y+iOp.H/2 <= xMid {
		t.Fatalf("subscript center %.2f not below base midline %.2f", iOp.Y+iOp.H/2, xMid)
	}

	gauss := LayoutMath(`e^{-\frac{x^2}{2\sigma^2}}`, opts)
	eOp := findTextOps(gauss, "e")[0]
	rules := findOpsByKind(gauss, MathOpRule)
	if len(rules) != 1 {
		t.Fatalf("expected nested fraction rule in exponent, got %d", len(rules))
	}
	if rules[0].Y >= eOp.Y+eOp.H*0.7 {
		t.Fatalf("exponent fraction rule y=%.2f not elevated above base e (y=%.2f..%.2f)", rules[0].Y, eOp.Y, eOp.Y+eOp.H)
	}
	if len(findTextOps(gauss, "σ")) == 0 {
		t.Fatalf("expected Greek σ in Gaussian exponent")
	}
}

func TestLayoutMathBigOpLimitsBlockVsInline(t *testing.T) {
	blockBox := LayoutMath(`\sum_{i=1}^n x_i`, MathLayoutOptions{BaseSize: 14, Block: true, Measure: testMathMeasurer})
	sumB := findTextOps(blockBox, "∑")[0]
	nB := findTextOps(blockBox, "n")[0]
	eqB := findTextOps(blockBox, "=")[0]
	if nB.Y+nB.H > sumB.Y+1.5 {
		t.Fatalf("block sum upper limit n bottom %.2f not above ∑ top %.2f", nB.Y+nB.H, sumB.Y)
	}
	if eqB.Y < sumB.Y+sumB.H-1.5 {
		t.Fatalf("block sum lower limit top %.2f not below ∑ bottom %.2f", eqB.Y, sumB.Y+sumB.H)
	}

	inlineBox := LayoutMath(`\sum_{i=1}^n x_i`, MathLayoutOptions{BaseSize: 14, Block: false, Measure: testMathMeasurer})
	sumI := findTextOps(inlineBox, "∑")[0]
	nI := findTextOps(inlineBox, "n")[0]
	eqI := findTextOps(inlineBox, "=")[0]
	if nI.X < sumI.X+sumI.W-1 || eqI.X < sumI.X+sumI.W-1 {
		t.Fatalf("inline sum limits should sit beside ∑ (right=%.2f), got n.X=%.2f eq.X=%.2f", sumI.X+sumI.W, nI.X, eqI.X)
	}
}

func TestLayoutMathMatrixCasesAndTallDelimiters(t *testing.T) {
	opts := MathLayoutOptions{BaseSize: 14, Block: true, Measure: testMathMeasurer}
	mat := LayoutMath(`\begin{pmatrix} a & b \\ c & d \end{pmatrix}`, opts)
	aOp := findTextOps(mat, "a")[0]
	bOp := findTextOps(mat, "b")[0]
	cOp := findTextOps(mat, "c")[0]
	dOp := findTextOps(mat, "d")[0]
	if !(aOp.Y < cOp.Y && bOp.Y < dOp.Y) {
		t.Fatalf("matrix rows not vertically separated: a.Y=%.2f c.Y=%.2f", aOp.Y, cOp.Y)
	}
	if !(aOp.X < bOp.X && cOp.X < dOp.X) {
		t.Fatalf("matrix cols not horizontally ordered: a.X=%.2f b.X=%.2f c.X=%.2f d.X=%.2f", aOp.X, bOp.X, cOp.X, dOp.X)
	}
	polys := findOpsByKind(mat, MathOpPolyline)
	if len(polys) < 2 {
		t.Fatalf("pmatrix should draw left and right tall parentheses polylines, got %d", len(polys))
	}

	casesBox := LayoutMath(`\begin{cases} x & x \ge 0 \\ -x & x < 0 \end{cases}`, opts)
	if len(findTextOps(casesBox, "≥")) == 0 {
		t.Fatalf("cases missing ≥ symbol")
	}
	if len(findOpsByKind(casesBox, MathOpPolyline)) == 0 {
		t.Fatalf("cases should draw tall left curly brace polyline")
	}

	tall := LayoutMath(`\left(\frac{a}{b}\right)`, opts)
	tPolys := findOpsByKind(tall, MathOpPolyline)
	tRules := findOpsByKind(tall, MathOpRule)
	if len(tPolys) < 2 || len(tRules) != 1 {
		t.Fatalf("tall \\left(\\frac{a}{b}\\right) got %d polylines, %d rules", len(tPolys), len(tRules))
	}
	lMinX, _, _, _ := polyBounds(tPolys[0].Points)
	_, _, rMaxX, _ := polyBounds(tPolys[len(tPolys)-1].Points)
	if !(lMinX < tRules[0].X && rMaxX > tRules[0].X2) {
		t.Fatalf("tall delimiters [%.2f .. %.2f] do not wrap fraction rule [%.2f .. %.2f]", lMinX, rMaxX, tRules[0].X, tRules[0].X2)
	}
}

func TestLayoutMathAccentsFontsAndStyles(t *testing.T) {
	opts := MathLayoutOptions{BaseSize: 14, Block: false, Measure: testMathMeasurer}
	over := LayoutMath(`\overline{AB}`, opts)
	rules := findOpsByKind(over, MathOpRule)
	aOp := findTextOps(over, "A")[0]
	if len(rules) != 1 || rules[0].Y >= aOp.Y+1 {
		t.Fatalf("overline rule missing or not above A: rules=%+v a=%+v", rules, aOp)
	}

	acc := LayoutMath(`\hat{\theta} + \vec{v}`, opts)
	if len(findTextOps(acc, "θ")) == 0 || len(findTextOps(acc, "v")) == 0 {
		t.Fatalf("accents missing base symbols")
	}
	if len(findOpsByKind(acc, MathOpPolyline)) < 2 {
		t.Fatalf("expected hat and vec accent polylines, got %d", len(findOpsByKind(acc, MathOpPolyline)))
	}

	styled := LayoutMath(`\mathbb{R} \quad \mathbf{W} \quad \text{if } x > 0`, opts)
	if len(findTextOps(styled, "ℝ")) == 0 {
		t.Fatalf("missing blackboard bold ℝ")
	}
	wOp := findTextOps(styled, "W")[0]
	if !wOp.Style.Bold {
		t.Fatalf("\\mathbf{W} should be bold: %+v", wOp.Style)
	}
	ifOp := findTextOps(styled, "if")[0]
	if ifOp.Style.Italic {
		t.Fatalf("\\text{if } should be upright: %+v", ifOp.Style)
	}
	xOp := findTextOps(styled, "x")[0]
	if !xOp.Style.Italic {
		t.Fatalf("math variable x should be italic: %+v", xOp.Style)
	}
}

func TestLayoutMathMalformedDoesNotPanic(t *testing.T) {
	inputs := []string{
		"",
		"   ",
		`\frac{a`,
		`\sqrt{`,
		`\left(x`,
		`\begin{pmatrix} a & b`,
		`\unknown{x}`,
		`{{{{x`,
		`x^^2__3`,
	}
	for _, in := range inputs {
		box := LayoutMath(in, MathLayoutOptions{BaseSize: 14, Block: true, Measure: testMathMeasurer})
		if box.Width < 0 || box.Height < 0 || math.IsNaN(float64(box.Width)) || math.IsNaN(float64(box.Height)) {
			t.Fatalf("malformed input %q produced invalid dimensions: %+v", in, box)
		}
	}
}

func TestNewMathAtomAndBlockStyle(t *testing.T) {
	inline := NewMathAtom("E = mc^2", false)
	if inline.Kind != AtomMath || inline.Block || inline.Latex != "E = mc^2" || inline.HTML != `<span class="math">$E = mc^2$</span>` || inline.Label != "E = mc²" {
		t.Fatalf("unexpected inline atom: %+v", inline)
	}
	att := NewMathAttachment(`\frac{a}{b}`, true)
	a, ok := AtomOf(att)
	if !ok || a.Kind != AtomMath || !a.Block || a.HTML != `<pre class="math">$$\frac{a}{b}$$</pre>` {
		t.Fatalf("unexpected block math attachment: %+v", a)
	}
	st := BlockMathStyle(richtext.ParagraphStyle{Quote: true, QuoteDepth: 2})
	if !IsBlockMathStyle(st) || !st.Quote || st.QuoteDepth != 2 {
		t.Fatalf("unexpected BlockMathStyle: %+v", st)
	}
}
