package note

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type mathNodeKind uint8

const (
	mnSeq mathNodeKind = iota
	mnText
	mnIdent
	mnOp
	mnBigOp
	mnScript
	mnFrac
	mnSqrt
	mnAccent
	mnDelim
	mnMatrix
	mnStyle
	mnStack
	mnSpace
	mnBoxed
	mnColor
)

type mathStyleMode uint8

const (
	msDefault mathStyleMode = iota
	msUpright
	msBold
	msItalic
	msSans
	msMono
	msBB
	msCal
)

type mathNode struct {
	kind   mathNodeKind
	text   string
	items  []*mathNode
	base   *mathNode
	sub    *mathNode
	sup    *mathNode
	num    *mathNode
	den    *mathNode
	bar    bool
	left   string
	right  string
	accent string
	limits int8
	rows   [][]*mathNode
	align  string
	style  mathStyleMode
	space  float32
}

var extraLatexSymbols = map[string]string{
	"varkappa": "ϰ",
	"hbar":     "ℏ", "ell": "ℓ", "Re": "ℜ", "Im": "ℑ", "aleph": "ℵ", "wp": "℘",
	"imath": "ı", "jmath": "ȷ",
	"longrightarrow": "⟶", "longleftarrow": "⟵", "longleftrightarrow": "⟷",
	"Longrightarrow": "⟹", "Longleftarrow": "⟸", "Longleftrightarrow": "⟺",
	"nearrow": "↗", "searrow": "↘", "swarrow": "↙", "nwarrow": "↖",
	"hookrightarrow": "↪", "hookleftarrow": "↩",
	"rightharpoonup": "⇀", "rightharpoondown": "⇁", "rightleftharpoons": "⇌",
	"Updownarrow": "⇕", "Uparrow": "⇑", "Downarrow": "⇓",
	"lesssim": "≲", "gtrsim": "≳", "triangleq": "≜", "doteq": "≐", "asymp": "≍",
	"bowtie": "⋈", "prec": "≺", "succ": "≻", "preceq": "≼", "succeq": "≽",
	"subsetneq": "⊊", "supsetneq": "⊋", "sqsubset": "⊏", "sqsubseteq": "⊑",
	"sqsupset": "⊐", "sqsupseteq": "⊒", "mid": "∣", "nmid": "∤", "nparallel": "∦",
	"dashv": "⊣", "bigoplus": "⨁", "bigotimes": "⨂", "bigodot": "⨀",
	"bigcup": "⋃", "bigcap": "⋂", "bigsqcup": "⨆", "bigvee": "⋁", "bigwedge": "⋀",
	"odot": "⊙", "ominus": "⊖", "oslash": "⊘", "dagger": "†", "ddagger": "‡",
	"wr": "≀", "diamond": "⋄", "triangle": "△", "triangledown": "▽",
	"triangleleft": "◁", "triangleright": "▷", "square": "□", "blacksquare": "■",
	"clubsuit": "♣", "diamondsuit": "♢", "heartsuit": "♡", "spadesuit": "♠",
	"checkmark": "✓", "colon": ":", "Vert": "‖", "vert": "|",
	"argmax": "arg max", "argmin": "arg min", "softmax": "softmax",
	"tr": "tr", "rank": "rank", "diag": "diag", "var": "Var", "cov": "Cov", "mod": "mod",
	"backslash": `\`,
}

var mathBigOps = map[string]struct {
	sym    string
	limits bool
}{
	"sum":       {"∑", true},
	"prod":      {"∏", true},
	"coprod":    {"∐", true},
	"bigcup":    {"⋃", true},
	"bigcap":    {"⋂", true},
	"bigoplus":  {"⨁", true},
	"bigotimes": {"⨂", true},
	"bigodot":   {"⨀", true},
	"bigsqcup":  {"⨆", true},
	"bigvee":    {"⋁", true},
	"bigwedge":  {"⋀", true},
	"int":       {"∫", false},
	"iint":      {"∬", false},
	"iiint":     {"∭", false},
	"oint":      {"∮", false},
	"lim":       {"lim", true},
	"limsup":    {"lim sup", true},
	"liminf":    {"lim inf", true},
	"max":       {"max", true},
	"min":       {"min", true},
	"sup":       {"sup", true},
	"inf":       {"inf", true},
	"argmax":    {"arg max", true},
	"argmin":    {"arg min", true},
}

var mathFuncNames = map[string]bool{
	"sin": true, "cos": true, "tan": true, "cot": true, "sec": true, "csc": true,
	"arcsin": true, "arccos": true, "arctan": true,
	"sinh": true, "cosh": true, "tanh": true,
	"log": true, "ln": true, "lg": true, "exp": true,
	"arg": true, "det": true, "dim": true, "gcd": true,
	"hom": true, "ker": true, "deg": true, "Pr": true,
	"softmax": true, "tr": true, "rank": true, "diag": true, "var": true, "cov": true, "mod": true,
}

var mathRelBinOps = map[string]bool{
	"+": true, "-": true, "=": true, "<": true, ">": true,
	"≤": true, "≥": true, "≠": true, "≈": true, "≡": true,
	"∼": true, "≃": true, "≅": true, "∝": true, "≪": true, "≫": true,
	"±": true, "∓": true, "×": true, "÷": true, "·": true, "∗": true,
	"∘": true, "⊕": true, "⊗": true, "⊙": true, "⊖": true, "⊘": true,
	"→": true, "←": true, "↔": true, "⇒": true, "⇐": true, "⇔": true, "↦": true,
	"⟶": true, "⟵": true, "⟷": true, "⟹": true, "⟸": true, "⟺": true,
	"∈": true, "∉": true, "∋": true, "⊂": true, "⊃": true, "⊆": true, "⊇": true,
	"∪": true, "∩": true, "∖": true, "∧": true, "∨": true, "⊢": true, "⊨": true,
	"≲": true, "≳": true, "≜": true, "≐": true, "≺": true, "≻": true, "≼": true, "≽": true,
	"∣": true, "∥": true, "⊥": true,
}

var bbRunes = map[rune]rune{
	'A': '𝔸', 'B': '𝔹', 'C': 'ℂ', 'D': '𝔻', 'E': '𝔼', 'F': '𝔽', 'G': '𝔾',
	'H': 'ℍ', 'I': '𝕀', 'J': '𝕁', 'K': '𝕂', 'L': '𝕃', 'M': '𝕄', 'N': 'ℕ',
	'O': '𝕆', 'P': 'ℙ', 'Q': 'ℚ', 'R': 'ℝ', 'S': '𝕊', 'T': '𝕋', 'U': '𝕌',
	'V': '𝕍', 'W': '𝕎', 'X': '𝕏', 'Y': '𝕐', 'Z': 'ℤ',
}

var calRunes = map[rune]rune{
	'A': '𝒜', 'B': 'ℬ', 'C': '𝒞', 'D': '𝒟', 'E': 'ℰ', 'F': 'ℱ', 'G': '𝒢',
	'H': 'ℋ', 'I': 'ℐ', 'J': '𝒥', 'K': '𝒦', 'L': 'ℒ', 'M': 'ℳ', 'N': '𝒩',
	'O': '𝒪', 'P': '𝒫', 'Q': '𝒬', 'R': 'ℛ', 'S': '𝒮', 'T': '𝒯', 'U': '𝒰',
	'V': '𝒱', 'W': '𝒲', 'X': '𝒳', 'Y': '𝒴', 'Z': '𝒵',
}

func lookupLatexSymbol(cmd string) (string, bool) {
	if sym, ok := latexSymbols[cmd]; ok {
		return sym, true
	}
	sym, ok := extraLatexSymbols[cmd]
	return sym, ok
}

type mathASTParser struct {
	s     string
	i     int
	depth int
}

func parseMathAST(src string) *mathNode {
	p := &mathASTParser{s: src}
	return p.parseSeq(false, "")
}

func (p *mathASTParser) eof() bool {
	return p.i >= len(p.s)
}

func (p *mathASTParser) skipSpaces() {
	for p.i < len(p.s) {
		r, w := utf8.DecodeRuneInString(p.s[p.i:])
		if !unicode.IsSpace(r) {
			break
		}
		p.i += w
	}
}

func (p *mathASTParser) readIdent() string {
	start := p.i
	for p.i < len(p.s) {
		c := p.s[p.i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			p.i++
			continue
		}
		break
	}
	return p.s[start:p.i]
}

func (p *mathASTParser) readRawBraced() (string, bool) {
	p.skipSpaces()
	if p.eof() || p.s[p.i] != '{' {
		return "", false
	}
	start := p.i + 1
	p.i++
	depth := 1
	for p.i < len(p.s) && depth > 0 {
		ch := p.s[p.i]
		if ch == '\\' && p.i+1 < len(p.s) {
			p.i += 2
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				inner := p.s[start:p.i]
				p.i++
				return inner, true
			}
		}
		p.i++
	}
	return p.s[start:], true
}

func (p *mathASTParser) readRawBracketed() (string, bool) {
	p.skipSpaces()
	if p.eof() || p.s[p.i] != '[' {
		return "", false
	}
	start := p.i + 1
	p.i++
	depth := 1
	for p.i < len(p.s) && depth > 0 {
		ch := p.s[p.i]
		if ch == '\\' && p.i+1 < len(p.s) {
			p.i += 2
			continue
		}
		if ch == '[' {
			depth++
		} else if ch == ']' {
			depth--
			if depth == 0 {
				inner := p.s[start:p.i]
				p.i++
				return inner, true
			}
		}
		p.i++
	}
	return p.s[start:], true
}

func (p *mathASTParser) peekCmd() (string, int) {
	if p.eof() || p.s[p.i] != '\\' || p.i+1 >= len(p.s) {
		return "", p.i
	}
	j := p.i + 1
	c := p.s[j]
	if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
		k := j
		for k < len(p.s) && ((p.s[k] >= 'a' && p.s[k] <= 'z') || (p.s[k] >= 'A' && p.s[k] <= 'Z')) {
			k++
		}
		return p.s[j:k], k
	}
	return p.s[j : j+1], j + 1
}

func (p *mathASTParser) parseSeq(stopOnRight bool, endEnv string) *mathNode {
	if p.depth > 64 {
		return &mathNode{kind: mnSeq}
	}
	p.depth++
	defer func() { p.depth-- }()

	var items []*mathNode
	var overIdx = -1
	var overBar = true

	for !p.eof() {
		p.skipSpaces()
		if p.eof() {
			break
		}
		ch := p.s[p.i]
		if ch == '}' {
			break
		}
		if ch == '&' && endEnv != "" {
			break
		}
		if ch == '\\' {
			cmd, nextIdx := p.peekCmd()
			if stopOnRight && cmd == "right" {
				break
			}
			if endEnv != "" && (cmd == `\` || cmd == "cr" || cmd == "end") {
				break
			}
			if cmd == "over" || cmd == "choose" {
				p.i = nextIdx
				overIdx = len(items)
				overBar = cmd == "over"
				continue
			}
		}
		atom := p.parseAtom()
		if atom == nil {
			continue
		}
		atom = p.attachScripts(atom)
		items = append(items, atom)
	}

	if overIdx >= 0 {
		num := &mathNode{kind: mnSeq, items: items[:overIdx]}
		den := &mathNode{kind: mnSeq, items: items[overIdx:]}
		frac := &mathNode{kind: mnFrac, num: num, den: den, bar: overBar}
		if !overBar {
			return &mathNode{kind: mnDelim, left: "(", right: ")", base: frac}
		}
		return frac
	}
	if len(items) == 1 {
		return items[0]
	}
	return &mathNode{kind: mnSeq, items: items}
}

func (p *mathASTParser) attachScripts(base *mathNode) *mathNode {
	var sub, sup *mathNode
	var limitsOverride int8
	var primes strings.Builder

	for !p.eof() {
		p.skipSpaces()
		if p.eof() {
			break
		}
		if p.s[p.i] == '\\' {
			cmd, nextIdx := p.peekCmd()
			if cmd == "limits" {
				limitsOverride = 1
				p.i = nextIdx
				continue
			}
			if cmd == "nolimits" {
				limitsOverride = -1
				p.i = nextIdx
				continue
			}
		}
		if p.s[p.i] == '\'' {
			p.i++
			primes.WriteRune('′')
			continue
		}
		if p.s[p.i] == '^' {
			p.i++
			arg := p.parseArg()
			if sup == nil {
				sup = arg
			} else {
				sup = &mathNode{kind: mnSeq, items: []*mathNode{sup, arg}}
			}
			continue
		}
		if p.s[p.i] == '_' {
			p.i++
			arg := p.parseArg()
			if sub == nil {
				sub = arg
			} else {
				sub = &mathNode{kind: mnSeq, items: []*mathNode{sub, arg}}
			}
			continue
		}
		break
	}

	if primes.Len() > 0 {
		pr := &mathNode{kind: mnText, text: primes.String()}
		if sup == nil {
			sup = pr
		} else {
			sup = &mathNode{kind: mnSeq, items: []*mathNode{pr, sup}}
		}
	}
	if limitsOverride != 0 && base.kind == mnBigOp {
		base.limits = limitsOverride
	}
	if sub == nil && sup == nil {
		return base
	}
	return &mathNode{kind: mnScript, base: base, sub: sub, sup: sup}
}

func (p *mathASTParser) parseArg() *mathNode {
	p.skipSpaces()
	if p.eof() {
		return &mathNode{kind: mnSeq}
	}
	if p.s[p.i] == '{' {
		inner, _ := p.readRawBraced()
		return parseMathAST(inner)
	}
	return p.parseAtom()
}

func (p *mathASTParser) parseDelimChar() string {
	p.skipSpaces()
	if p.eof() {
		return "."
	}
	if p.s[p.i] == '\\' {
		p.i++
		if p.eof() {
			return "."
		}
		c := p.s[p.i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			cmd := p.readIdent()
			switch cmd {
			case "langle":
				return "⟨"
			case "rangle":
				return "⟩"
			case "lfloor":
				return "⌊"
			case "rfloor":
				return "⌋"
			case "lceil":
				return "⌈"
			case "rceil":
				return "⌉"
			case "Vert", "lVert", "rVert":
				return "‖"
			case "vert", "lvert", "rvert":
				return "|"
			case "lbrace":
				return "{"
			case "rbrace":
				return "}"
			case "lbrack":
				return "["
			case "rbrack":
				return "]"
			default:
				if sym, ok := lookupLatexSymbol(cmd); ok {
					return sym
				}
				return cmd
			}
		}
		p.i++
		switch c {
		case '{':
			return "{"
		case '}':
			return "}"
		case '|':
			return "‖"
		default:
			return string(c)
		}
	}
	r, w := utf8.DecodeRuneInString(p.s[p.i:])
	p.i += w
	return string(r)
}

func (p *mathASTParser) parseAtom() *mathNode {
	p.skipSpaces()
	if p.eof() {
		return nil
	}
	ch := p.s[p.i]
	switch ch {
	case '{':
		inner, _ := p.readRawBraced()
		return parseMathAST(inner)
	case '}':
		p.i++
		return nil
	case '^', '_':
		return &mathNode{kind: mnText, text: ""}
	case '\\':
		return p.parseCommand()
	}

	if ch >= '0' && ch <= '9' {
		start := p.i
		for p.i < len(p.s) && ((p.s[p.i] >= '0' && p.s[p.i] <= '9') || (p.s[p.i] == '.' && p.i+1 < len(p.s) && p.s[p.i+1] >= '0' && p.s[p.i+1] <= '9')) {
			p.i++
		}
		return &mathNode{kind: mnText, text: p.s[start:p.i]}
	}
	if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
		p.i++
		return &mathNode{kind: mnIdent, text: string(ch)}
	}
	r, w := utf8.DecodeRuneInString(p.s[p.i:])
	p.i += w
	s := string(r)
	if s == "-" {
		return &mathNode{kind: mnOp, text: "−"}
	}
	if mathRelBinOps[s] {
		return &mathNode{kind: mnOp, text: s}
	}
	return &mathNode{kind: mnText, text: s}
}

func (p *mathASTParser) parseCommand() *mathNode {
	p.i++
	if p.eof() {
		return &mathNode{kind: mnText, text: `\`}
	}
	next := p.s[p.i]
	switch next {
	case '\\':
		p.i++
		return &mathNode{kind: mnSpace, space: 0.35}
	case ',', ' ':
		p.i++
		return &mathNode{kind: mnSpace, space: 0.18}
	case ':', '>':
		p.i++
		return &mathNode{kind: mnSpace, space: 0.24}
	case ';':
		p.i++
		return &mathNode{kind: mnSpace, space: 0.30}
	case '!':
		p.i++
		return &mathNode{kind: mnSpace, space: -0.14}
	case '|':
		p.i++
		return &mathNode{kind: mnText, text: "‖"}
	case '$', '%', '&', '_', '#', '{', '}':
		p.i++
		return &mathNode{kind: mnText, text: string(next)}
	}
	if !((next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z')) {
		r, w := utf8.DecodeRuneInString(p.s[p.i:])
		p.i += w
		return &mathNode{kind: mnText, text: string(r)}
	}
	cmd := p.readIdent()

	switch cmd {
	case "frac", "dfrac", "tfrac", "cfrac":
		num := p.parseArg()
		den := p.parseArg()
		return &mathNode{kind: mnFrac, num: num, den: den, bar: true}
	case "binom", "dbinom", "tbinom":
		num := p.parseArg()
		den := p.parseArg()
		return &mathNode{kind: mnDelim, left: "(", right: ")", base: &mathNode{kind: mnFrac, num: num, den: den, bar: false}}
	case "sqrt":
		var idx *mathNode
		if opt, ok := p.readRawBracketed(); ok {
			idx = parseMathAST(opt)
		}
		body := p.parseArg()
		return &mathNode{kind: mnSqrt, base: body, sup: idx}
	case "text", "mbox", "textrm", "operatorname":
		if inner, ok := p.readRawBraced(); ok {
			return &mathNode{kind: mnText, text: unescapeMathText(inner)}
		}
		return &mathNode{kind: mnStyle, style: msUpright, base: p.parseArg()}
	case "mathrm":
		return &mathNode{kind: mnStyle, style: msUpright, base: p.parseArg()}
	case "mathbf", "boldsymbol", "bm", "textbf":
		return &mathNode{kind: mnStyle, style: msBold, base: p.parseArg()}
	case "mathit", "textit":
		return &mathNode{kind: mnStyle, style: msItalic, base: p.parseArg()}
	case "mathsf", "textsf":
		return &mathNode{kind: mnStyle, style: msSans, base: p.parseArg()}
	case "mathtt", "texttt":
		return &mathNode{kind: mnStyle, style: msMono, base: p.parseArg()}
	case "mathbb":
		return &mathNode{kind: mnStyle, style: msBB, base: p.parseArg()}
	case "mathcal", "mathscr":
		return &mathNode{kind: mnStyle, style: msCal, base: p.parseArg()}
	case "hat", "widehat", "bar", "overline", "underline", "tilde", "widetilde", "vec", "dot", "ddot":
		return &mathNode{kind: mnAccent, accent: cmd, base: p.parseArg()}
	case "overset", "stackrel":
		top := p.parseArg()
		base := p.parseArg()
		return &mathNode{kind: mnStack, base: base, sup: top}
	case "underset":
		bot := p.parseArg()
		base := p.parseArg()
		return &mathNode{kind: mnStack, base: base, sub: bot}
	case "left":
		leftD := p.parseDelimChar()
		body := p.parseSeq(true, "")
		rightD := "."
		p.skipSpaces()
		if cmd2, nextIdx := p.peekCmd(); cmd2 == "right" {
			p.i = nextIdx
			rightD = p.parseDelimChar()
		}
		return &mathNode{kind: mnDelim, left: leftD, right: rightD, base: body}
	case "right":
		return &mathNode{kind: mnText, text: p.parseDelimChar()}
	case "big", "Big", "bigg", "Bigg", "bigl", "bigr", "Bigl", "Bigr", "biggl", "biggr", "Biggl", "Biggr", "bigm", "Bigm":
		return &mathNode{kind: mnText, text: p.parseDelimChar()}
	case "begin":
		return p.parseEnvironment()
	case "end":
		p.readRawBraced()
		return nil
	case "quad":
		return &mathNode{kind: mnSpace, space: 1.0}
	case "qquad":
		return &mathNode{kind: mnSpace, space: 2.0}
	case "enspace":
		return &mathNode{kind: mnSpace, space: 0.5}
	case "thinspace":
		return &mathNode{kind: mnSpace, space: 0.18}
	case "phantom":
		p.parseArg()
		return &mathNode{kind: mnSpace, space: 0.5}
	case "displaystyle", "textstyle", "scriptstyle", "scriptscriptstyle", "limits", "nolimits", "notag", "nonumber":
		return nil
	case "boxed":
		return &mathNode{kind: mnBoxed, base: p.parseArg()}
	case "color", "textcolor":
		col, _ := p.readRawBraced()
		col = strings.TrimSpace(col)
		if cmd == "textcolor" {
			return &mathNode{kind: mnColor, text: col, base: p.parseArg()}
		}
		if !p.eof() && p.s[p.i] == '{' {
			return &mathNode{kind: mnColor, text: col, base: p.parseArg()}
		}
		return nil
	case "pmod":
		arg := p.parseArg()
		return &mathNode{kind: mnSeq, items: []*mathNode{
			{kind: mnSpace, space: 0.4},
			{kind: mnText, text: "(mod "},
			arg,
			{kind: mnText, text: ")"},
		}}
	}

	if bo, ok := mathBigOps[cmd]; ok {
		lim := int8(-1)
		if bo.limits {
			lim = 1
		}
		return &mathNode{kind: mnBigOp, text: bo.sym, limits: lim}
	}
	if mathFuncNames[cmd] {
		sym, _ := lookupLatexSymbol(cmd)
		if sym == "" {
			sym = cmd
		}
		return &mathNode{kind: mnText, text: sym}
	}
	if sym, ok := lookupLatexSymbol(cmd); ok {
		if mathRelBinOps[sym] {
			return &mathNode{kind: mnOp, text: sym}
		}
		if isLowerGreek(sym) {
			return &mathNode{kind: mnIdent, text: sym}
		}
		return &mathNode{kind: mnText, text: sym}
	}
	if inner, ok := p.readRawBraced(); ok {
		return &mathNode{kind: mnText, text: `\` + cmd + "{" + inner + "}"}
	}
	return &mathNode{kind: mnText, text: `\` + cmd}
}

func isLowerGreek(s string) bool {
	r, w := utf8.DecodeRuneInString(s)
	return w == len(s) && r >= 'α' && r <= 'ω'
}

func (p *mathASTParser) parseEnvironment() *mathNode {
	envName, ok := p.readRawBraced()
	if !ok {
		return &mathNode{kind: mnSeq}
	}
	envName = strings.TrimSpace(envName)
	if envName == "array" {
		p.readRawBraced()
	}
	if envName == "equation" || envName == "equation*" {
		body := p.parseSeq(false, envName)
		p.consumeEndEnv()
		return body
	}

	var rows [][]*mathNode
	var curRow []*mathNode
	for !p.eof() {
		cell := p.parseSeq(false, envName)
		curRow = append(curRow, cell)
		p.skipSpaces()
		if p.eof() {
			break
		}
		if p.s[p.i] == '&' {
			p.i++
			continue
		}
		if p.s[p.i] == '\\' {
			cmd, nextIdx := p.peekCmd()
			if cmd == `\` || cmd == "cr" {
				p.i = nextIdx
				p.readRawBracketed()
				rows = append(rows, curRow)
				curRow = nil
				continue
			}
			if cmd == "end" {
				p.consumeEndEnv()
				break
			}
		}
		break
	}
	if len(curRow) > 0 {
		rows = append(rows, curRow)
	}

	var leftD, rightD, align string
	switch envName {
	case "pmatrix":
		leftD, rightD, align = "(", ")", "center"
	case "bmatrix":
		leftD, rightD, align = "[", "]", "center"
	case "Bmatrix":
		leftD, rightD, align = "{", "}", "center"
	case "vmatrix":
		leftD, rightD, align = "|", "|", "center"
	case "Vmatrix":
		leftD, rightD, align = "‖", "‖", "center"
	case "cases", "dcases":
		leftD, rightD, align = "{", ".", "left"
	case "aligned", "align", "align*", "split", "eqnarray", "eqnarray*":
		leftD, rightD, align = ".", ".", "align"
	case "gathered", "gather", "gather*", "multline", "multline*":
		leftD, rightD, align = ".", ".", "center"
	default:
		leftD, rightD, align = ".", ".", "center"
	}
	return &mathNode{kind: mnMatrix, rows: rows, left: leftD, right: rightD, align: align}
}

func (p *mathASTParser) consumeEndEnv() {
	p.skipSpaces()
	if cmd, nextIdx := p.peekCmd(); cmd == "end" {
		p.i = nextIdx
		p.readRawBraced()
	}
}
