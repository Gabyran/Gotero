package note

import (
	"strings"
	"unicode/utf8"
)

type MathFontKind uint8

const (
	MathFontSerif MathFontKind = iota
	MathFontSans
	MathFontMono
)

type MathRunStyle struct {
	Size   float32
	Font   MathFontKind
	Italic bool
	Bold   bool
	Color  string
}

type MathMeasureFunc func(text string, st MathRunStyle) (width, ascent, descent float32)

type MathLayoutOptions struct {
	BaseSize float32
	Block    bool
	Measure  MathMeasureFunc
}

type MathOpKind uint8

const (
	MathOpText MathOpKind = iota
	MathOpRule
	MathOpPolyline
)

type MathDrawOp struct {
	Kind   MathOpKind
	X, Y   float32
	W, H   float32
	X2, Y2 float32
	Stroke float32
	Text   string
	Style  MathRunStyle
	Points [][2]float32
}

type MathBox struct {
	Width   float32
	Height  float32
	Ascent  float32
	Descent float32
	Ops     []MathDrawOp
}

type layoutBox struct {
	w    float32
	asc  float32
	desc float32
	ops  []MathDrawOp
}

func (b layoutBox) h() float32 {
	return b.asc + b.desc
}

func (b *layoutBox) addBox(child layoutBox, dx, dy float32) {
	for _, op := range child.ops {
		shifted := op
		shifted.X += dx
		shifted.Y += dy
		shifted.X2 += dx
		shifted.Y2 += dy
		if len(op.Points) > 0 {
			pts := make([][2]float32, len(op.Points))
			for i, pt := range op.Points {
				pts[i] = [2]float32{pt[0] + dx, pt[1] + dy}
			}
			shifted.Points = pts
		}
		b.ops = append(b.ops, shifted)
	}
}

type mathLayouter struct {
	measure MathMeasureFunc
}

type layoutEnv struct {
	size    float32
	display bool
	mode    mathStyleMode
	color   string
}

func defaultMathMeasure(text string, st MathRunStyle) (float32, float32, float32) {
	n := float32(utf8.RuneCountInString(text))
	if n == 0 {
		return 0, st.Size * 0.78, st.Size * 0.22
	}
	return n * st.Size * 0.56, st.Size * 0.78, st.Size * 0.22
}

func LayoutMath(latex string, opts MathLayoutOptions) MathBox {
	baseSize := opts.BaseSize
	if baseSize <= 0 {
		baseSize = 14
	}
	measure := opts.Measure
	if measure == nil {
		measure = defaultMathMeasure
	}
	trimmed := strings.TrimSpace(latex)
	if trimmed == "" {
		return MathBox{Height: baseSize, Ascent: baseSize * 0.78, Descent: baseSize * 0.22}
	}
	ast := parseMathAST(trimmed)
	lay := &mathLayouter{measure: measure}
	lb := lay.layout(ast, layoutEnv{size: baseSize, display: opts.Block, mode: msDefault})
	if lb.asc < 0 {
		lb.asc = 0
	}
	if lb.desc < 0 {
		lb.desc = 0
	}
	var finalOps []MathDrawOp
	if len(lb.ops) > 0 {
		finalOps = make([]MathDrawOp, len(lb.ops))
		for i, op := range lb.ops {
			shifted := op
			shifted.Y += lb.asc
			shifted.Y2 += lb.asc
			if len(op.Points) > 0 {
				pts := make([][2]float32, len(op.Points))
				for k, pt := range op.Points {
					pts[k] = [2]float32{pt[0], pt[1] + lb.asc}
				}
				shifted.Points = pts
			}
			finalOps[i] = shifted
		}
	}
	return MathBox{
		Width:   lb.w,
		Height:  lb.asc + lb.desc,
		Ascent:  lb.asc,
		Descent: lb.desc,
		Ops:     finalOps,
	}
}

func (l *mathLayouter) runStyle(env layoutEnv, isIdent bool) MathRunStyle {
	st := MathRunStyle{Size: env.size, Font: MathFontSerif, Color: env.color}
	switch env.mode {
	case msUpright:
		st.Italic = false
	case msBold:
		st.Bold = true
	case msItalic:
		st.Italic = true
	case msSans:
		st.Font = MathFontSans
	case msMono:
		st.Font = MathFontMono
	case msBB, msCal:
		st.Italic = false
	default:
		st.Italic = isIdent
	}
	return st
}

func transformStyleText(text string, mode mathStyleMode) string {
	switch mode {
	case msBB:
		var b strings.Builder
		for _, r := range text {
			if m, ok := bbRunes[r]; ok {
				b.WriteRune(m)
			} else {
				b.WriteRune(r)
			}
		}
		return b.String()
	case msCal:
		var b strings.Builder
		for _, r := range text {
			if m, ok := calRunes[r]; ok {
				b.WriteRune(m)
			} else {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	return text
}

func (l *mathLayouter) textBox(text string, st MathRunStyle) layoutBox {
	if text == "" {
		return layoutBox{asc: st.Size * 0.72, desc: st.Size * 0.18}
	}
	w, asc, desc := l.measure(text, st)
	if w < 0 {
		w = 0
	}
	if asc <= 0 {
		asc = st.Size * 0.78
	}
	if desc < 0 {
		desc = st.Size * 0.22
	}
	return layoutBox{
		w:    w,
		asc:  asc,
		desc: desc,
		ops: []MathDrawOp{{
			Kind:  MathOpText,
			X:     0,
			Y:     -asc,
			W:     w,
			H:     asc + desc,
			Text:  text,
			Style: st,
		}},
	}
}

func (l *mathLayouter) layout(n *mathNode, env layoutEnv) layoutBox {
	if n == nil {
		return layoutBox{}
	}
	switch n.kind {
	case mnSeq:
		return l.layoutSeq(n.items, env)
	case mnText:
		txt := transformStyleText(n.text, env.mode)
		return l.textBox(txt, l.runStyle(env, false))
	case mnIdent:
		txt := transformStyleText(n.text, env.mode)
		return l.textBox(txt, l.runStyle(env, true))
	case mnOp:
		return l.textBox(n.text, l.runStyle(env, false))
	case mnSpace:
		w := n.space * env.size
		if w < -env.size*0.3 {
			w = -env.size * 0.3
		}
		return layoutBox{w: w}
	case mnBigOp:
		return l.layoutBigOp(n, env)
	case mnStyle:
		childEnv := env
		childEnv.mode = n.style
		return l.layout(n.base, childEnv)
	case mnScript:
		return l.layoutScript(n, env)
	case mnFrac:
		return l.layoutFrac(n, env)
	case mnSqrt:
		return l.layoutSqrt(n, env)
	case mnAccent:
		return l.layoutAccent(n, env)
	case mnDelim:
		return l.layoutDelim(n, env)
	case mnMatrix:
		return l.layoutMatrix(n, env)
	case mnStack:
		return l.layoutStack(n, env)
	case mnBoxed:
		return l.layoutBoxed(n, env)
	case mnColor:
		childEnv := env
		childEnv.color = n.text
		return l.layout(n.base, childEnv)
	}
	return layoutBox{}
}

func (l *mathLayouter) layoutBoxed(n *mathNode, env layoutEnv) layoutBox {
	body := l.layout(n.base, env)
	padX := max(env.size*0.28, 3.5)
	padY := max(env.size*0.22, 3.0)
	stroke := max(env.size*0.065, 1.0)
	w := body.w + padX*2
	topY := -body.asc - padY
	botY := body.desc + padY
	var out layoutBox
	out.w = w
	out.asc = body.asc + padY + stroke/2
	out.desc = body.desc + padY + stroke/2
	out.addBox(body, padX, 0)
	out.ops = append(out.ops, MathDrawOp{
		Kind:   MathOpPolyline,
		Stroke: stroke,
		Style:  MathRunStyle{Color: env.color},
		Points: [][2]float32{
			{stroke / 2, topY},
			{w - stroke/2, topY},
			{w - stroke/2, botY},
			{stroke / 2, botY},
			{stroke / 2, topY},
		},
	})
	return out
}

func isBigOpNode(n *mathNode) bool {
	if n == nil {
		return false
	}
	if n.kind == mnBigOp {
		return true
	}
	return n.kind == mnScript && n.base != nil && n.base.kind == mnBigOp
}

func isRelationOp(sym string) bool {
	switch sym {
	case "=", "<", ">", "≤", "≥", "≠", "≈", "≡", "∼", "≃", "≅", "∝", "≪", "≫",
		"→", "←", "↔", "⇒", "⇐", "⇔", "↦", "⟶", "⟵", "⟷", "⟹", "⟸", "⟺",
		"∈", "∉", "∋", "⊂", "⊃", "⊆", "⊇", "⊢", "⊨", "≲", "≳", "≜", "≐",
		"≺", "≻", "≼", "≽", "∣", "∥", "⊥":
		return true
	}
	return false
}

func isShortLowerIdent(n *mathNode) bool {
	if n == nil || n.kind != mnIdent || len(n.text) != 1 {
		return false
	}
	switch n.text[0] {
	case 'a', 'c', 'e', 'g', 'm', 'n', 'o', 'p', 'q', 'r', 's', 'u', 'v', 'w', 'x', 'y', 'z':
		return true
	}
	return false
}

func isFuncTextNode(n *mathNode) bool {
	if n == nil || n.kind != mnText || len(n.text) < 2 {
		return false
	}
	for i := 0; i < len(n.text); i++ {
		c := n.text[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			return false
		}
	}
	return mathFuncNames[n.text]
}

func (l *mathLayouter) layoutSeq(items []*mathNode, env layoutEnv) layoutBox {
	var out layoutBox
	var x float32
	for idx, it := range items {
		isBinOp := it.kind == mnOp
		isUnary := false
		if isBinOp && (it.text == "−" || it.text == "+" || it.text == "±" || it.text == "∓") {
			if idx == 0 {
				isUnary = true
			} else {
				prev := items[idx-1]
				if prev.kind == mnOp || isBigOpNode(prev) || (prev.kind == mnText && (prev.text == "(" || prev.text == "[" || prev.text == "{" || prev.text == "," || prev.text == ";" || prev.text == ":")) {
					isUnary = true
				}
			}
		}
		opGap := env.size * 0.18
		if isBinOp && isRelationOp(it.text) {
			opGap = env.size * 0.25
		}
		if isBinOp && !isUnary && x > 0 {
			x += opGap
		} else if idx > 0 {
			prev := items[idx-1]
			if isBigOpNode(prev) {
				x += env.size * 0.18
			} else if (prev.kind == mnMatrix || prev.kind == mnDelim) && (it.kind == mnMatrix || it.kind == mnDelim) {
				x += env.size * 0.14
			} else if isFuncTextNode(prev) && (it.kind == mnIdent || it.kind == mnScript) {
				x += env.size * 0.16
			}
		}
		child := l.layout(it, env)
		out.addBox(child, x, 0)
		x += child.w
		if x < 0 {
			x = 0
		}
		if child.asc > out.asc {
			out.asc = child.asc
		}
		if child.desc > out.desc {
			out.desc = child.desc
		}
		if isBinOp && !isUnary && idx < len(items)-1 {
			x += opGap
		}
		if it.kind == mnText && (it.text == "," || it.text == ";") && idx < len(items)-1 {
			x += env.size * 0.16
		}
	}
	out.w = x
	return out
}

func (l *mathLayouter) layoutBigOp(n *mathNode, env layoutEnv) layoutBox {
	opSize := env.size
	isSymbol := utf8.RuneCountInString(n.text) == 1
	if isSymbol {
		if env.display {
			opSize = env.size * 1.48
		} else {
			opSize = env.size * 1.16
		}
	}
	st := MathRunStyle{Size: opSize, Font: MathFontSerif}
	b := l.textBox(n.text, st)
	if !isSymbol {
		return b
	}
	axis := env.size * 0.28
	mid := (b.asc - b.desc) / 2
	shiftY := mid - axis
	var out layoutBox
	out.addBox(b, 0, shiftY)
	out.w = b.w
	out.asc = b.asc - shiftY
	out.desc = b.desc + shiftY
	return out
}

func (l *mathLayouter) layoutScript(n *mathNode, env layoutEnv) layoutBox {
	base := l.layout(n.base, env)
	scriptSize := max(env.size*0.68, 8.0)
	scriptEnv := layoutEnv{size: scriptSize, display: false, mode: env.mode, color: env.color}

	var supBox, subBox layoutBox
	hasSup := n.sup != nil
	hasSub := n.sub != nil
	if hasSup {
		supBox = l.layout(n.sup, scriptEnv)
	}
	if hasSub {
		subBox = l.layout(n.sub, scriptEnv)
	}

	stackLimits := env.display && n.base != nil && n.base.kind == mnBigOp && n.base.limits >= 0
	if stackLimits {
		w := base.w
		if hasSup && supBox.w > w {
			w = supBox.w
		}
		if hasSub && subBox.w > w {
			w = subBox.w
		}
		gap := max(env.size*0.12, 1.5)
		var out layoutBox
		out.w = w
		out.addBox(base, (w-base.w)/2, 0)
		out.asc = base.asc
		out.desc = base.desc
		if hasSup {
			supY := -base.asc - gap - supBox.desc
			out.addBox(supBox, (w-supBox.w)/2, supY)
			out.asc = base.asc + gap + supBox.h()
		}
		if hasSub {
			subY := base.desc + gap + subBox.asc
			out.addBox(subBox, (w-subBox.w)/2, subY)
			out.desc = base.desc + gap + subBox.h()
		}
		return out
	}

	gapX := max(env.size*0.04, 0.5)
	sx := base.w + gapX
	var supShift, subShift float32
	if hasSup {
		supShift = max(base.asc*0.52, env.size*0.38)
		if minSup := supBox.desc + env.size*0.24; supShift < minSup {
			supShift = minSup
		}
	}
	if hasSub {
		subShift = max(base.desc+env.size*0.20, env.size*0.24)
		if minSub := subBox.asc - env.size*0.15; subShift < minSub {
			subShift = minSub
		}
	}
	if hasSup && hasSub {
		supBottom := -supShift + supBox.desc
		subTop := subShift - subBox.asc
		minGap := max(env.size*0.10, 1.2)
		if overlap := supBottom + minGap - subTop; overlap > 0 {
			supShift += overlap / 2
			subShift += overlap / 2
		}
	}

	var out layoutBox
	out.addBox(base, 0, 0)
	out.asc = base.asc
	out.desc = base.desc
	var maxScriptW float32
	if hasSup {
		out.addBox(supBox, sx, -supShift)
		if supBox.w > maxScriptW {
			maxScriptW = supBox.w
		}
		if a := supShift + supBox.asc; a > out.asc {
			out.asc = a
		}
	}
	if hasSub {
		out.addBox(subBox, sx, subShift)
		if subBox.w > maxScriptW {
			maxScriptW = subBox.w
		}
		if d := subShift + subBox.desc; d > out.desc {
			out.desc = d
		}
	}
	out.w = sx + maxScriptW
	return out
}

func (l *mathLayouter) layoutFrac(n *mathNode, env layoutEnv) layoutBox {
	scale := float32(0.76)
	if env.display {
		scale = 0.88
	}
	childSize := max(env.size*scale, 8.5)
	childEnv := layoutEnv{size: childSize, display: false, mode: env.mode}
	num := l.layout(n.num, childEnv)
	den := l.layout(n.den, childEnv)

	axis := env.size * 0.28
	ruleH := max(env.size*0.06, 0.9)
	gap := max(env.size*0.16, 1.8)
	padX := max(env.size*0.16, 2.0)

	innerW := max(num.w, den.w)
	totalW := innerW + padX*2

	numY := -axis - ruleH/2 - gap - num.desc
	denY := -axis + ruleH/2 + gap + den.asc

	var out layoutBox
	out.w = totalW
	out.addBox(num, (totalW-num.w)/2, numY)
	out.addBox(den, (totalW-den.w)/2, denY)
	if n.bar {
		out.ops = append(out.ops, MathDrawOp{
			Kind:   MathOpRule,
			X:      padX * 0.25,
			Y:      -axis,
			X2:     totalW - padX*0.25,
			Y2:     -axis,
			Stroke: ruleH,
		})
	}
	out.asc = max(axis+ruleH/2+gap+num.h(), axis+ruleH/2)
	out.desc = max(den.h()+gap+ruleH/2-axis, 0)
	return out
}

func (l *mathLayouter) layoutSqrt(n *mathNode, env layoutEnv) layoutBox {
	body := l.layout(n.base, env)
	hookW := max(env.size*0.56, 7.5)
	stroke := max(env.size*0.065, 0.95)
	topGap := max(env.size*0.16, 2.0)
	rightPad := max(env.size*0.14, 1.8)

	topY := -body.asc - topGap - stroke/2
	botY := body.desc + 0.6
	midY := (topY + botY) * 0.35

	var idxBox layoutBox
	var hasIdx bool
	var hookX float32
	if n.sup != nil {
		hasIdx = true
		idxSize := max(env.size*0.58, 7.5)
		idxBox = l.layout(n.sup, layoutEnv{size: idxSize, display: false, mode: env.mode})
		if extra := idxBox.w - hookW*0.35; extra > 0 {
			hookX = extra
		}
	}

	bodyX := hookX + hookW
	totalW := bodyX + body.w + rightPad

	var out layoutBox
	out.w = totalW
	if hasIdx {
		idxY := midY - env.size*0.14 - idxBox.desc
		out.addBox(idxBox, max(hookX+hookW*0.32-idxBox.w, 0), idxY)
	}
	out.addBox(body, bodyX, 0)
	out.ops = append(out.ops, MathDrawOp{
		Kind:   MathOpPolyline,
		Stroke: stroke,
		Points: [][2]float32{
			{hookX, midY + env.size*0.08},
			{hookX + hookW*0.24, midY},
			{hookX + hookW*0.52, botY},
			{hookX + hookW, topY},
			{totalW, topY},
		},
	})
	out.asc = -topY + stroke/2 + 0.8
	if hasIdx {
		idxTop := -(midY - env.size*0.14 - idxBox.desc - idxBox.asc)
		if idxTop > out.asc {
			out.asc = idxTop
		}
	}
	out.desc = max(botY+stroke/2, body.desc)
	return out
}

func (l *mathLayouter) layoutAccent(n *mathNode, env layoutEnv) layoutBox {
	body := l.layout(n.base, env)
	stroke := max(env.size*0.06, 0.9)
	gap := max(env.size*0.08, 1.1)
	topAsc := body.asc
	if isShortLowerIdent(n.base) && n.accent != "overline" {
		topAsc = body.asc * 0.74
	}
	var out layoutBox
	out.w = body.w
	out.addBox(body, 0, 0)
	out.asc = body.asc
	out.desc = body.desc

	switch n.accent {
	case "overline", "bar":
		y := -topAsc - gap - stroke/2
		out.ops = append(out.ops, MathDrawOp{
			Kind:   MathOpRule,
			X:      0,
			Y:      y,
			X2:     body.w,
			Y2:     y,
			Stroke: stroke,
		})
		out.asc = max(body.asc, topAsc+gap+stroke+0.8)
	case "underline":
		y := body.desc + gap + stroke/2
		out.ops = append(out.ops, MathDrawOp{
			Kind:   MathOpRule,
			X:      0,
			Y:      y,
			X2:     body.w,
			Y2:     y,
			Stroke: stroke,
		})
		out.desc = body.desc + gap + stroke + 0.8
	case "hat", "widehat":
		accW := min(max(body.w*0.72, env.size*0.36), body.w)
		if n.accent == "widehat" {
			accW = body.w
		}
		x0 := (body.w - accW) / 2
		h := max(env.size*0.16, 2.0)
		baseY := -topAsc - gap
		out.ops = append(out.ops, MathDrawOp{
			Kind:   MathOpPolyline,
			Stroke: stroke,
			Points: [][2]float32{
				{x0, baseY},
				{x0 + accW/2, baseY - h},
				{x0 + accW, baseY},
			},
		})
		out.asc = max(body.asc, topAsc+gap+h+stroke)
	case "vec":
		accW := max(body.w*0.85, env.size*0.42)
		x0 := (body.w - accW) / 2
		head := max(env.size*0.14, 1.8)
		y := -topAsc - gap - head*0.65
		out.ops = append(out.ops, MathDrawOp{
			Kind:   MathOpPolyline,
			Stroke: stroke,
			Points: [][2]float32{
				{x0, y},
				{x0 + accW, y},
				{x0 + accW - head, y - head*0.65},
				{x0 + accW, y},
				{x0 + accW - head, y + head*0.65},
			},
		})
		out.asc = max(body.asc, topAsc+gap+head*1.3+stroke)
	case "tilde", "widetilde":
		accW := min(max(body.w*0.76, env.size*0.40), body.w)
		if n.accent == "widetilde" {
			accW = body.w
		}
		x0 := (body.w - accW) / 2
		midY := -topAsc - gap - env.size*0.08
		amp := max(env.size*0.08, 1.0)
		out.ops = append(out.ops, MathDrawOp{
			Kind:   MathOpPolyline,
			Stroke: stroke,
			Points: [][2]float32{
				{x0, midY + amp*0.4},
				{x0 + accW*0.28, midY - amp},
				{x0 + accW*0.72, midY + amp},
				{x0 + accW, midY - amp*0.4},
			},
		})
		out.asc = max(body.asc, topAsc+gap+env.size*0.08+amp+stroke)
	case "dot", "ddot":
		r := max(env.size*0.055, 0.8)
		y := -topAsc - gap - r
		cx := body.w / 2
		if n.accent == "dot" {
			out.ops = append(out.ops, MathDrawOp{Kind: MathOpRule, X: cx - r, Y: y, X2: cx + r, Y2: y, Stroke: r * 2})
		} else {
			sep := max(env.size*0.12, 1.6)
			out.ops = append(out.ops,
				MathDrawOp{Kind: MathOpRule, X: cx - sep - r, Y: y, X2: cx - sep + r, Y2: y, Stroke: r * 2},
				MathDrawOp{Kind: MathOpRule, X: cx + sep - r, Y: y, X2: cx + sep + r, Y2: y, Stroke: r * 2},
			)
		}
		out.asc = max(body.asc, topAsc+gap+r*2+0.8)
	}
	return out
}

func (l *mathLayouter) layoutDelim(n *mathNode, env layoutEnv) layoutBox {
	body := l.layout(n.base, env)
	return l.wrapDelims(body, n.left, n.right, env)
}

func (l *mathLayouter) wrapDelims(body layoutBox, leftD, rightD string, env layoutEnv) layoutBox {
	topY := -body.asc - 1.0
	botY := body.desc + 1.0
	spanH := botY - topY
	tall := spanH > env.size*1.45

	var out layoutBox
	var x float32
	if leftD != "" && leftD != "." {
		lb := l.makeDelimBox(leftD, topY, botY, tall, env)
		out.addBox(lb, x, 0)
		x += lb.w + env.size*0.08
		if lb.asc > out.asc {
			out.asc = lb.asc
		}
		if lb.desc > out.desc {
			out.desc = lb.desc
		}
	}
	out.addBox(body, x, 0)
	x += body.w
	if body.asc > out.asc {
		out.asc = body.asc
	}
	if body.desc > out.desc {
		out.desc = body.desc
	}
	if rightD != "" && rightD != "." {
		x += env.size * 0.08
		rb := l.makeDelimBox(rightD, topY, botY, tall, env)
		out.addBox(rb, x, 0)
		x += rb.w
		if rb.asc > out.asc {
			out.asc = rb.asc
		}
		if rb.desc > out.desc {
			out.desc = rb.desc
		}
	}
	out.w = x
	return out
}

func (l *mathLayouter) makeDelimBox(d string, topY, botY float32, tall bool, env layoutEnv) layoutBox {
	if !tall {
		return l.textBox(d, MathRunStyle{Size: env.size, Font: MathFontSerif})
	}
	stroke := max(env.size*0.065, 1.0)
	spanH := botY - topY
	midY := (topY + botY) / 2
	w := max(env.size*0.36, 4.5)
	var ops []MathDrawOp

	switch d {
	case "(":
		pts := make([][2]float32, 0, 13)
		for k := 0; k <= 12; k++ {
			t := float64(k) / 12.0
			u := 2*t - 1
			px := float32(0.15 + 0.85*u*u) * w
			py := topY + float32(t)*spanH
			pts = append(pts, [2]float32{px, py})
		}
		ops = append(ops, MathDrawOp{Kind: MathOpPolyline, Stroke: stroke, Points: pts})
	case ")":
		pts := make([][2]float32, 0, 13)
		for k := 0; k <= 12; k++ {
			t := float64(k) / 12.0
			u := 2*t - 1
			px := float32(0.85-0.85*u*u) * w
			py := topY + float32(t)*spanH
			pts = append(pts, [2]float32{px, py})
		}
		ops = append(ops, MathDrawOp{Kind: MathOpPolyline, Stroke: stroke, Points: pts})
	case "[":
		ops = append(ops, MathDrawOp{
			Kind:   MathOpPolyline,
			Stroke: stroke,
			Points: [][2]float32{{w, topY}, {w * 0.25, topY}, {w * 0.25, botY}, {w, botY}},
		})
	case "]":
		ops = append(ops, MathDrawOp{
			Kind:   MathOpPolyline,
			Stroke: stroke,
			Points: [][2]float32{{0, topY}, {w * 0.75, topY}, {w * 0.75, botY}, {0, botY}},
		})
	case "{":
		w = max(env.size*0.48, 6.0)
		curl := min(spanH*0.14, env.size*0.45)
		ops = append(ops, MathDrawOp{
			Kind:   MathOpPolyline,
			Stroke: stroke,
			Points: [][2]float32{
				{w, topY},
				{w * 0.58, topY + curl*0.35},
				{w * 0.52, topY + curl},
				{w * 0.52, midY - curl*0.8},
				{w * 0.42, midY - curl*0.25},
				{w * 0.08, midY},
				{w * 0.42, midY + curl*0.25},
				{w * 0.52, midY + curl*0.8},
				{w * 0.52, botY - curl},
				{w * 0.58, botY - curl*0.35},
				{w, botY},
			},
		})
	case "}":
		w = max(env.size*0.48, 6.0)
		curl := min(spanH*0.14, env.size*0.45)
		ops = append(ops, MathDrawOp{
			Kind:   MathOpPolyline,
			Stroke: stroke,
			Points: [][2]float32{
				{0, topY},
				{w * 0.42, topY + curl*0.35},
				{w * 0.48, topY + curl},
				{w * 0.48, midY - curl*0.8},
				{w * 0.58, midY - curl*0.25},
				{w * 0.92, midY},
				{w * 0.58, midY + curl*0.25},
				{w * 0.48, midY + curl*0.8},
				{w * 0.48, botY - curl},
				{w * 0.42, botY - curl*0.35},
				{0, botY},
			},
		})
	case "|":
		w = max(env.size*0.24, 3.0)
		ops = append(ops, MathDrawOp{Kind: MathOpPolyline, Stroke: stroke, Points: [][2]float32{{w / 2, topY}, {w / 2, botY}}})
	case "‖":
		w = max(env.size*0.40, 5.0)
		ops = append(ops,
			MathDrawOp{Kind: MathOpPolyline, Stroke: stroke, Points: [][2]float32{{w * 0.28, topY}, {w * 0.28, botY}}},
			MathDrawOp{Kind: MathOpPolyline, Stroke: stroke, Points: [][2]float32{{w * 0.72, topY}, {w * 0.72, botY}}},
		)
	case "⟨":
		ops = append(ops, MathDrawOp{Kind: MathOpPolyline, Stroke: stroke, Points: [][2]float32{{w, topY}, {w * 0.15, midY}, {w, botY}}})
	case "⟩":
		ops = append(ops, MathDrawOp{Kind: MathOpPolyline, Stroke: stroke, Points: [][2]float32{{0, topY}, {w * 0.85, midY}, {0, botY}}})
	case "⌊":
		ops = append(ops, MathDrawOp{Kind: MathOpPolyline, Stroke: stroke, Points: [][2]float32{{w * 0.25, topY}, {w * 0.25, botY}, {w, botY}}})
	case "⌋":
		ops = append(ops, MathDrawOp{Kind: MathOpPolyline, Stroke: stroke, Points: [][2]float32{{w * 0.75, topY}, {w * 0.75, botY}, {0, botY}}})
	case "⌈":
		ops = append(ops, MathDrawOp{Kind: MathOpPolyline, Stroke: stroke, Points: [][2]float32{{w, topY}, {w * 0.25, topY}, {w * 0.25, botY}}})
	case "⌉":
		ops = append(ops, MathDrawOp{Kind: MathOpPolyline, Stroke: stroke, Points: [][2]float32{{0, topY}, {w * 0.75, topY}, {w * 0.75, botY}}})
	default:
		return l.textBox(d, MathRunStyle{Size: env.size, Font: MathFontSerif})
	}
	return layoutBox{w: w, asc: max(-topY, 0), desc: max(botY, 0), ops: ops}
}

func (l *mathLayouter) layoutMatrix(n *mathNode, env layoutEnv) layoutBox {
	if len(n.rows) == 0 {
		return layoutBox{}
	}
	cellEnv := env
	if !env.display {
		cellEnv.size = max(env.size*0.88, 9.0)
	}
	ncols := 0
	for _, r := range n.rows {
		if len(r) > ncols {
			ncols = len(r)
		}
	}
	if ncols == 0 {
		return layoutBox{}
	}

	cells := make([][]layoutBox, len(n.rows))
	colW := make([]float32, ncols)
	rowAsc := make([]float32, len(n.rows))
	rowDesc := make([]float32, len(n.rows))

	for ri, r := range n.rows {
		cells[ri] = make([]layoutBox, ncols)
		rowAsc[ri] = cellEnv.size * 0.72
		rowDesc[ri] = cellEnv.size * 0.22
		for ci, cell := range r {
			cb := l.layout(cell, cellEnv)
			cells[ri][ci] = cb
			if cb.w > colW[ci] {
				colW[ci] = cb.w
			}
			if cb.asc > rowAsc[ri] {
				rowAsc[ri] = cb.asc
			}
			if cb.desc > rowDesc[ri] {
				rowDesc[ri] = cb.desc
			}
		}
	}

	colGap := cellEnv.size * 0.70
	if n.align == "align" {
		colGap = cellEnv.size * 0.30
	} else if n.align == "left" {
		colGap = cellEnv.size * 0.90
	}
	rowGap := cellEnv.size * 0.36

	var totalW float32
	for ci, w := range colW {
		if ci > 0 {
			totalW += colGap
		}
		totalW += w
	}
	var totalH float32
	for ri := range n.rows {
		if ri > 0 {
			totalH += rowGap
		}
		totalH += rowAsc[ri] + rowDesc[ri]
	}

	axis := env.size * 0.28
	startY := -axis - totalH/2

	var body layoutBox
	body.w = totalW
	curY := startY
	for ri := range n.rows {
		baseY := curY + rowAsc[ri]
		var curX float32
		for ci := 0; ci < ncols; ci++ {
			cb := cells[ri][ci]
			var cellX float32
			switch n.align {
			case "left":
				cellX = curX
			case "align":
				if ci%2 == 0 {
					cellX = curX + (colW[ci] - cb.w)
				} else {
					cellX = curX
				}
			default:
				cellX = curX + (colW[ci]-cb.w)/2
			}
			body.addBox(cb, cellX, baseY)
			curX += colW[ci] + colGap
		}
		curY += rowAsc[ri] + rowDesc[ri] + rowGap
	}
	body.asc = max(-startY, 0)
	body.desc = max(startY+totalH, 0)
	return l.wrapDelims(body, n.left, n.right, env)
}

func (l *mathLayouter) layoutStack(n *mathNode, env layoutEnv) layoutBox {
	base := l.layout(n.base, env)
	subEnv := layoutEnv{size: max(env.size*0.68, 8.0), display: false, mode: env.mode}
	gap := max(env.size*0.10, 1.2)
	var topBox, botBox layoutBox
	hasTop := n.sup != nil
	hasBot := n.sub != nil
	w := base.w
	if hasTop {
		topBox = l.layout(n.sup, subEnv)
		if topBox.w > w {
			w = topBox.w
		}
	}
	if hasBot {
		botBox = l.layout(n.sub, subEnv)
		if botBox.w > w {
			w = botBox.w
		}
	}
	var out layoutBox
	out.w = w
	out.addBox(base, (w-base.w)/2, 0)
	out.asc = base.asc
	out.desc = base.desc
	if hasTop {
		topY := -base.asc - gap - topBox.desc
		out.addBox(topBox, (w-topBox.w)/2, topY)
		out.asc = base.asc + gap + topBox.h()
	}
	if hasBot {
		botY := base.desc + gap + botBox.asc
		out.addBox(botBox, (w-botBox.w)/2, botY)
		out.desc = base.desc + gap + botBox.h()
	}
	return out
}
