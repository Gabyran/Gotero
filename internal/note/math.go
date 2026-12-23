package note

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type MathToken struct {
	Text  string
	Math  bool
	Block bool
}

var latexSymbols = map[string]string{
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ",
	"epsilon": "ε", "varepsilon": "ε", "zeta": "ζ", "eta": "η",
	"theta": "θ", "vartheta": "ϑ", "iota": "ι", "kappa": "κ",
	"lambda": "λ", "mu": "μ", "nu": "ν", "xi": "ξ",
	"pi": "π", "varpi": "ϖ", "rho": "ρ", "varrho": "ϱ",
	"sigma": "σ", "varsigma": "ς", "tau": "τ", "upsilon": "υ",
	"phi": "φ", "varphi": "ϕ", "chi": "χ", "psi": "ψ", "omega": "ω",
	"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ",
	"Xi": "Ξ", "Pi": "Π", "Sigma": "Σ", "Upsilon": "Υ",
	"Phi": "Φ", "Psi": "Ψ", "Omega": "Ω",

	"sum": "∑", "prod": "∏", "coprod": "∐",
	"int": "∫", "iint": "∬", "iiint": "∭", "oint": "∮",
	"infty": "∞", "partial": "∂", "nabla": "∇",

	"le": "≤", "leq": "≤", "ge": "≥", "geq": "≥",
	"neq": "≠", "ne": "≠", "approx": "≈", "equiv": "≡",
	"sim": "∼", "simeq": "≃", "cong": "≅", "propto": "∝",
	"ll": "≪", "gg": "≫",

	"pm": "±", "mp": "∓", "times": "×", "div": "÷",
	"cdot": "·", "ast": "∗", "star": "⋆", "circ": "∘",
	"bullet": "•", "oplus": "⊕", "otimes": "⊗",

	"to": "→", "rightarrow": "→", "leftarrow": "←", "gets": "←",
	"leftrightarrow": "↔", "Rightarrow": "⇒", "implies": "⇒",
	"Leftarrow": "⇐", "Leftrightarrow": "⇔", "iff": "⇔",
	"mapsto": "↦", "uparrow": "↑", "downarrow": "↓",

	"in": "∈", "notin": "∉", "ni": "∋",
	"subset": "⊂", "supset": "⊃", "subseteq": "⊆", "supseteq": "⊇",
	"cup": "∪", "cap": "∩", "setminus": "∖",
	"emptyset": "∅", "varnothing": "∅",

	"forall": "∀", "exists": "∃", "nexists": "∄",
	"neg": "¬", "lnot": "¬", "land": "∧", "wedge": "∧",
	"lor": "∨", "vee": "∨", "top": "⊤", "bot": "⊥",
	"vdash": "⊢", "models": "⊨", "therefore": "∴", "because": "∵",

	"angle": "∠", "perp": "⊥", "parallel": "∥", "degree": "°", "prime": "′",
	"ldots": "…", "cdots": "⋯", "vdots": "⋮", "ddots": "⋱", "dots": "…",
	"langle": "⟨", "rangle": "⟩", "lfloor": "⌊", "rfloor": "⌋", "lceil": "⌈", "rceil": "⌉",
	"quad": " ", "qquad": "  ",

	"sin": "sin", "cos": "cos", "tan": "tan", "cot": "cot", "sec": "sec", "csc": "csc",
	"arcsin": "arcsin", "arccos": "arccos", "arctan": "arctan",
	"sinh": "sinh", "cosh": "cosh", "tanh": "tanh",
	"log": "log", "ln": "ln", "lg": "lg", "exp": "exp",
	"lim": "lim", "limsup": "limsup", "liminf": "liminf",
	"sup": "sup", "inf": "inf", "max": "max", "min": "min",
	"arg": "arg", "det": "det", "dim": "dim", "gcd": "gcd",
	"hom": "hom", "ker": "ker", "deg": "deg", "Pr": "Pr",
}

var supRunes = map[rune]rune{
	'0': '⁰', '1': '¹', '2': '²', '3': '³', '4': '⁴',
	'5': '⁵', '6': '⁶', '7': '⁷', '8': '⁸', '9': '⁹',
	'+': '⁺', '-': '⁻', '=': '⁼', '(': '⁽', ')': '⁾',
	'a': 'ᵃ', 'b': 'ᵇ', 'c': 'ᶜ', 'd': 'ᵈ', 'e': 'ᵉ',
	'f': 'ᶠ', 'g': 'ᵍ', 'h': 'ʰ', 'i': 'ⁱ', 'j': 'ʲ',
	'k': 'ᵏ', 'l': 'ˡ', 'm': 'ᵐ', 'n': 'ⁿ', 'o': 'ᵒ',
	'p': 'ᵖ', 'r': 'ʳ', 's': 'ˢ', 't': 'ᵗ', 'u': 'ᵘ',
	'v': 'ᵛ', 'w': 'ʷ', 'x': 'ˣ', 'y': 'ʸ', 'z': 'ᶻ',
	'A': 'ᴬ', 'B': 'ᴮ', 'D': 'ᴰ', 'E': 'ᴱ', 'G': 'ᴳ',
	'H': 'ᴴ', 'I': 'ᴵ', 'J': 'ᴶ', 'K': 'ᴷ', 'L': 'ᴸ',
	'M': 'ᴹ', 'N': 'ᴺ', 'O': 'ᴼ', 'P': 'ᴾ', 'R': 'ᴿ',
	'T': 'ᵀ', 'U': 'ᵁ', 'V': 'ⱽ', 'W': 'ᵂ',
	'β': 'ᵝ', 'γ': 'ᵞ', 'δ': 'ᵟ', 'θ': 'ᶿ', 'φ': 'ᵠ', 'χ': 'ᵡ',
}

var subRunes = map[rune]rune{
	'0': '₀', '1': '₁', '2': '₂', '3': '₃', '4': '₄',
	'5': '₅', '6': '₆', '7': '₇', '8': '₈', '9': '₉',
	'+': '₊', '-': '₋', '=': '₌', '(': '₍', ')': '₎',
	'a': 'ₐ', 'e': 'ₑ', 'h': 'ₕ', 'i': 'ᵢ', 'j': 'ⱼ',
	'k': 'ₖ', 'l': 'ₗ', 'm': 'ₘ', 'n': 'ₙ', 'o': 'ₒ',
	'p': 'ₚ', 'r': 'ᵣ', 's': 'ₛ', 't': 'ₜ', 'u': 'ᵤ',
	'v': 'ᵥ', 'x': 'ₓ',
	'β': 'ᵦ', 'γ': 'ᵧ', 'ρ': 'ᵨ', 'φ': 'ᵩ', 'χ': 'ᵪ',
}

func isMathEscaped(s string, pos int) bool {
	n := 0
	for i := pos - 1; i >= 0 && s[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}

func nextIsWhitespace(s string, after int) bool {
	if after >= len(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s[after:])
	return unicode.IsSpace(r)
}

func prevIsWhitespace(s string, pos int) bool {
	if pos <= 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:pos])
	return unicode.IsSpace(r)
}

func appendPlainMathToken(out []MathToken, s string) []MathToken {
	if s == "" {
		return out
	}
	if n := len(out); n > 0 && !out[n-1].Math {
		out[n-1].Text += s
		return out
	}
	return append(out, MathToken{Text: s})
}

func findNextMathOpener(text string, from int) int {
	for i := from; i < len(text); i++ {
		if text[i] == '$' {
			return i
		}
		if text[i] == '\\' && i+1 < len(text) && (text[i+1] == '(' || text[i+1] == '[') {
			return i
		}
	}
	return -1
}

func SplitMathTokens(text string) []MathToken {
	if text == "" {
		return nil
	}
	var out []MathToken
	i := 0
	for i < len(text) {
		pos := findNextMathOpener(text, i)
		if pos < 0 {
			out = appendPlainMathToken(out, text[i:])
			break
		}
		if isMathEscaped(text, pos) {
			out = appendPlainMathToken(out, text[i:pos+1])
			i = pos + 1
			continue
		}
		if text[pos] == '\\' {
			isBlock := text[pos+1] == '['
			closeSeq := `\)`
			if isBlock {
				closeSeq = `\]`
			}
			matched := false
			j := pos + 2
			for j < len(text) {
				k := strings.Index(text[j:], closeSeq)
				if k < 0 {
					break
				}
				end := j + k
				if isMathEscaped(text, end) {
					j = end + 1
					continue
				}
				rawInner := text[pos+2 : end]
				if !isBlock && (strings.Contains(rawInner, "\n\n") || strings.Contains(rawInner, "\r\n\r\n")) {
					break
				}
				inner := strings.TrimSpace(rawInner)
				if inner != "" {
					out = appendPlainMathToken(out, text[i:pos])
					out = append(out, MathToken{Text: inner, Math: true, Block: isBlock})
					i = end + 2
					matched = true
				}
				break
			}
			if !matched {
				out = appendPlainMathToken(out, text[i:pos+2])
				i = pos + 2
			}
			continue
		}
		if pos+1 < len(text) && text[pos+1] == '$' {
			matched := false
			j := pos + 2
			for j < len(text) {
				k := strings.Index(text[j:], "$$")
				if k < 0 {
					break
				}
				end := j + k
				if isMathEscaped(text, end) {
					j = end + 1
					continue
				}
				inner := strings.TrimSpace(text[pos+2 : end])
				if inner != "" {
					out = appendPlainMathToken(out, text[i:pos])
					out = append(out, MathToken{Text: inner, Math: true, Block: true})
					i = end + 2
					matched = true
				}
				break
			}
			if !matched {
				out = appendPlainMathToken(out, text[i:pos+2])
				i = pos + 2
			}
			continue
		}
		if nextIsWhitespace(text, pos+1) {
			out = appendPlainMathToken(out, text[i:pos+1])
			i = pos + 1
			continue
		}
		matched := false
		for j := pos + 1; j < len(text); j++ {
			if text[j] == '\n' || text[j] == '\r' {
				break
			}
			if text[j] == '$' && !isMathEscaped(text, j) {
				followedByDigit := j+1 < len(text) && text[j+1] >= '0' && text[j+1] <= '9'
				if j > pos+1 && !prevIsWhitespace(text, j) && !followedByDigit {
					out = appendPlainMathToken(out, text[i:pos])
					out = append(out, MathToken{Text: text[pos+1 : j], Math: true})
					i = j + 1
					matched = true
				}
				break
			}
		}
		if !matched {
			out = appendPlainMathToken(out, text[i:pos+1])
			i = pos + 1
		}
	}
	return out
}

func RenderMathUnicode(latex string) string {
	return strings.TrimSpace(renderMathInner(latex))
}

func renderMathInner(latex string) string {
	r := &mathParser{s: latex}
	return r.parse()
}

type mathParser struct {
	s string
	i int
}

func (p *mathParser) eof() bool {
	return p.i >= len(p.s)
}

func (p *mathParser) skipSpaces() {
	for p.i < len(p.s) {
		r, w := utf8.DecodeRuneInString(p.s[p.i:])
		if !unicode.IsSpace(r) {
			break
		}
		p.i += w
	}
}

func (p *mathParser) readBraced() (string, bool) {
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

func (p *mathParser) readBracketed() (string, bool) {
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

func (p *mathParser) readIdent() string {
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

func (p *mathParser) readArg() string {
	p.skipSpaces()
	if p.eof() {
		return ""
	}
	if p.s[p.i] == '{' {
		inner, _ := p.readBraced()
		return inner
	}
	if p.s[p.i] == '\\' {
		start := p.i
		p.i++
		if p.eof() {
			return `\`
		}
		c := p.s[p.i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			p.readIdent()
		} else {
			p.i++
		}
		return p.s[start:p.i]
	}
	r, w := utf8.DecodeRuneInString(p.s[p.i:])
	p.i += w
	return string(r)
}

func (p *mathParser) parse() string {
	var b strings.Builder
	pendingSpace := false
	flushSpace := func() {
		if pendingSpace && b.Len() > 0 && !strings.HasSuffix(b.String(), " ") {
			b.WriteByte(' ')
		}
		pendingSpace = false
	}

	for !p.eof() {
		ch := p.s[p.i]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			p.i++
			pendingSpace = true
			continue
		}
		switch ch {
		case '{':
			flushSpace()
			inner, _ := p.readBraced()
			b.WriteString(renderMathInner(inner))
		case '}':
			p.i++
		case '^':
			flushSpace()
			p.i++
			b.WriteString(formatSup(strings.TrimSpace(renderMathInner(p.readArg()))))
		case '_':
			flushSpace()
			p.i++
			b.WriteString(formatSub(strings.TrimSpace(renderMathInner(p.readArg()))))
		case '\\':
			flushSpace()
			p.i++
			if p.eof() {
				b.WriteByte('\\')
				continue
			}
			next := p.s[p.i]
			switch next {
			case '\\':
				p.i++
				b.WriteByte(' ')
			case '$', '%', '&', '_', '#', '{', '}':
				p.i++
				b.WriteByte(next)
			case ',', ';', ':':
				p.i++
				b.WriteByte(' ')
			case '!':
				p.i++
			default:
				if (next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') {
					cmd := p.readIdent()
					p.emitCommand(&b, cmd)
				} else {
					r, w := utf8.DecodeRuneInString(p.s[p.i:])
					p.i += w
					b.WriteRune(r)
				}
			}
		default:
			flushSpace()
			r, w := utf8.DecodeRuneInString(p.s[p.i:])
			p.i += w
			b.WriteRune(r)
		}
	}
	if pendingSpace && b.Len() > 0 {
		b.WriteByte(' ')
	}
	return b.String()
}

func (p *mathParser) emitCommand(b *strings.Builder, cmd string) {
	switch cmd {
	case "frac", "dfrac", "tfrac":
		num := strings.TrimSpace(renderMathInner(p.readArg()))
		den := strings.TrimSpace(renderMathInner(p.readArg()))
		b.WriteString(wrapFracTerm(num))
		b.WriteByte('/')
		b.WriteString(wrapFracTerm(den))
	case "sqrt":
		if opt, ok := p.readBracketed(); ok {
			b.WriteString(formatSup(strings.TrimSpace(renderMathInner(opt))))
		}
		body := strings.TrimSpace(renderMathInner(p.readArg()))
		b.WriteString("√(")
		b.WriteString(body)
		b.WriteByte(')')
	case "text", "mbox":
		p.skipSpaces()
		if p.i < len(p.s) && p.s[p.i] == '{' {
			inner, _ := p.readBraced()
			b.WriteString(unescapeMathText(inner))
		} else {
			b.WriteString(renderMathInner(p.readArg()))
		}
	case "mathrm", "mathbf", "mathit", "mathsf", "mathtt", "mathcal", "mathbb", "operatorname":
		b.WriteString(renderMathInner(p.readArg()))
	case "hat":
		emitCombining(b, strings.TrimSpace(renderMathInner(p.readArg())), '\u0302')
	case "bar", "overline":
		emitCombining(b, strings.TrimSpace(renderMathInner(p.readArg())), '\u0304')
	case "tilde":
		emitCombining(b, strings.TrimSpace(renderMathInner(p.readArg())), '\u0303')
	case "vec":
		emitCombining(b, strings.TrimSpace(renderMathInner(p.readArg())), '\u20d7')
	case "dot":
		emitCombining(b, strings.TrimSpace(renderMathInner(p.readArg())), '\u0307')
	case "ddot":
		emitCombining(b, strings.TrimSpace(renderMathInner(p.readArg())), '\u0308')
	case "left", "right":
		p.skipSpaces()
		if !p.eof() {
			if p.s[p.i] == '.' {
				p.i++
			} else if p.s[p.i] == '\\' && p.i+1 < len(p.s) {
				p.i++
				b.WriteByte(p.s[p.i])
				p.i++
			} else {
				r, w := utf8.DecodeRuneInString(p.s[p.i:])
				p.i += w
				b.WriteRune(r)
			}
		}
	default:
		if sym, ok := latexSymbols[cmd]; ok {
			b.WriteString(sym)
			return
		}
		b.WriteByte('\\')
		b.WriteString(cmd)
		if !p.eof() && p.s[p.i] == '{' {
			inner, _ := p.readBraced()
			b.WriteByte('{')
			b.WriteString(renderMathInner(inner))
			b.WriteByte('}')
		}
	}
}

func emitCombining(b *strings.Builder, body string, comb rune) {
	if utf8.RuneCountInString(body) == 1 {
		b.WriteString(body)
		b.WriteRune(comb)
		return
	}
	b.WriteString(body)
}

func unescapeMathText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case '$', '%', '&', '_', '#', '{', '}':
				b.WriteByte(s[i+1])
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func mapScript(s string, table map[rune]rune) (string, bool) {
	if s == "" {
		return "", true
	}
	var b strings.Builder
	for _, r := range s {
		m, ok := table[r]
		if !ok {
			return "", false
		}
		b.WriteRune(m)
	}
	return b.String(), true
}

func formatSup(s string) string {
	if s == "" {
		return ""
	}
	if mapped, ok := mapScript(s, supRunes); ok {
		return mapped
	}
	if utf8.RuneCountInString(s) == 1 {
		return "^" + s
	}
	return "^(" + s + ")"
}

func formatSub(s string) string {
	if s == "" {
		return ""
	}
	if mapped, ok := mapScript(s, subRunes); ok {
		return mapped
	}
	if utf8.RuneCountInString(s) == 1 {
		return "_" + s
	}
	return "_(" + s + ")"
}

func isSupOrSubRune(r rune) bool {
	for _, m := range supRunes {
		if r == m {
			return true
		}
	}
	for _, m := range subRunes {
		if r == m {
			return true
		}
	}
	return false
}

func isSimpleFracTerm(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || isSupOrSubRune(r) || r == '.' {
			continue
		}
		return false
	}
	return true
}

func wrapFracTerm(s string) string {
	if isSimpleFracTerm(s) {
		return s
	}
	return "(" + s + ")"
}

func stripMathDelims(s string, block bool) (string, bool) {
	t := strings.TrimSpace(s)
	if block {
		if len(t) >= 4 && strings.HasPrefix(t, "$$") && strings.HasSuffix(t, "$$") {
			return t[2 : len(t)-2], true
		}
		if len(t) >= 4 && strings.HasPrefix(t, `\[`) && strings.HasSuffix(t, `\]`) {
			return strings.TrimSpace(t[2 : len(t)-2]), true
		}
		if len(t) >= 2 && strings.HasPrefix(t, "$") && strings.HasSuffix(t, "$") {
			return t[1 : len(t)-1], true
		}
		if len(t) >= 4 && strings.HasPrefix(t, `\(`) && strings.HasSuffix(t, `\)`) {
			return strings.TrimSpace(t[2 : len(t)-2]), true
		}
		return s, false
	}
	if len(t) >= 2 && strings.HasPrefix(t, "$") && strings.HasSuffix(t, "$") {
		return t[1 : len(t)-1], true
	}
	if len(t) >= 4 && strings.HasPrefix(t, `\(`) && strings.HasSuffix(t, `\)`) {
		return strings.TrimSpace(t[2 : len(t)-2]), true
	}
	return s, false
}

func plainParagraphLines(n *xhtml.Node) (string, bool) {
	if n == nil || n.Type != xhtml.ElementNode || n.DataAtom != atom.P || len(n.Attr) > 0 {
		return "", false
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case xhtml.TextNode:
			b.WriteString(c.Data)
		case xhtml.ElementNode:
			if c.DataAtom == atom.Br {
				b.WriteByte('\n')
				continue
			}
			return "", false
		default:
			return "", false
		}
	}
	return b.String(), true
}

func extractSingleParaBlockMath(n *xhtml.Node) (string, bool) {
	raw, ok := plainParagraphLines(n)
	if !ok || !strings.Contains(raw, "\n") {
		return "", false
	}
	t := strings.TrimSpace(raw)
	for _, pair := range [][2]string{{"$$", "$$"}, {`\[`, `\]`}} {
		open, closeSeq := pair[0], pair[1]
		if len(t) > len(open)+len(closeSeq) && strings.HasPrefix(t, open) && strings.HasSuffix(t, closeSeq) {
			inner := strings.TrimSpace(t[len(open) : len(t)-len(closeSeq)])
			if inner != "" && !strings.Contains(inner, closeSeq) {
				return inner, true
			}
		}
	}
	return "", false
}

func matchMultiParaBlockMath(nodes []*xhtml.Node, start int) (string, int, bool) {
	firstRaw, ok := plainParagraphLines(nodes[start])
	if !ok {
		return "", 0, false
	}
	first := strings.TrimSpace(firstRaw)
	var open, closeSeq string
	switch {
	case strings.HasPrefix(first, "$$"):
		open, closeSeq = "$$", "$$"
	case strings.HasPrefix(first, `\[`):
		open, closeSeq = `\[`, `\]`
	default:
		return "", 0, false
	}
	rest := strings.TrimSpace(first[len(open):])
	if rest != "" && strings.Contains(rest, closeSeq) {
		return "", 0, false
	}
	var lines []string
	if rest != "" {
		lines = append(lines, rest)
	}
	for i := start + 1; i < len(nodes); i++ {
		if nodes[i].Type == xhtml.TextNode && blank(nodes[i].Data) {
			continue
		}
		raw, ok := plainParagraphLines(nodes[i])
		if !ok {
			return "", 0, false
		}
		trimmed := strings.TrimSpace(raw)
		if strings.HasSuffix(trimmed, closeSeq) {
			before := strings.TrimSpace(trimmed[:len(trimmed)-len(closeSeq)])
			if before != "" {
				lines = append(lines, before)
			}
			inner := strings.TrimSpace(strings.Join(lines, "\n"))
			if inner == "" {
				return "", 0, false
			}
			return inner, i + 1, true
		}
		lines = append(lines, strings.TrimSpace(raw))
	}
	return "", 0, false
}

func formatMathHTML(latex string, block bool) string {
	var b strings.Builder
	if block {
		b.WriteString(`<pre class="math">$$`)
	} else {
		b.WriteString(`<span class="math">$`)
	}
	escText(&b, latex)
	if block {
		b.WriteString(`$$</pre>`)
	} else {
		b.WriteString(`$</span>`)
	}
	return b.String()
}

func normalizeMathHTML(stored string) string {
	nodes, attrs, version := unwrap(stored)
	var b strings.Builder
	b.WriteString("<div")
	for _, a := range attrs {
		fmt.Fprintf(&b, ` %s="%s"`, a.Key, escAttr(a.Val))
	}
	if version != "" {
		fmt.Fprintf(&b, ` data-schema-version="%s"`, escAttr(version))
	}
	b.WriteString(">")
	writeMathNormalizedNodes(&b, nodes, false)
	b.WriteString("</div>")
	return b.String()
}

func writeMathNormalizedNodes(b *strings.Builder, nodes []*xhtml.Node, inRaw bool) {
	for i := 0; i < len(nodes); {
		if !inRaw {
			if latex, end, ok := matchMultiParaBlockMath(nodes, i); ok {
				b.WriteString(formatMathHTML(latex, true))
				i = end
				continue
			}
			if latex, ok := extractSingleParaBlockMath(nodes[i]); ok {
				b.WriteString(formatMathHTML(latex, true))
				i++
				continue
			}
		}
		writeMathNormalized(b, nodes[i], inRaw)
		i++
	}
}

func hasBlockMathDescendant(n *xhtml.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.TextNode {
			for _, tok := range SplitMathTokens(c.Data) {
				if tok.Math && tok.Block {
					return true
				}
			}
		} else if c.Type == xhtml.ElementNode {
			switch c.DataAtom {
			case atom.Code, atom.Tt, atom.Kbd, atom.Samp, atom.Var, atom.Pre:
				continue
			}
			if c.DataAtom == atom.Span && (hasClass(c, "math") || hasClass(c, "citation")) {
				continue
			}
			if hasBlockMathDescendant(c) {
				return true
			}
		}
	}
	return false
}

func writeMathNormalized(b *strings.Builder, n *xhtml.Node, inRaw bool) {
	switch n.Type {
	case xhtml.TextNode:
		if inRaw {
			escText(b, n.Data)
			return
		}
		for _, tok := range SplitMathTokens(n.Data) {
			if tok.Math {
				b.WriteString(formatMathHTML(tok.Text, tok.Block))
			} else {
				escText(b, tok.Text)
			}
		}
	case xhtml.ElementNode:
		if !inRaw && (n.DataAtom == atom.Span || n.DataAtom == atom.Pre) && hasClass(n, "math") {
			block := n.DataAtom == atom.Pre
			latex, _ := stripMathDelims(textOf(n), block)
			b.WriteString("<" + n.Data)
			for _, a := range n.Attr {
				fmt.Fprintf(b, ` %s="%s"`, a.Key, escAttr(a.Val))
			}
			b.WriteString(">")
			if block {
				b.WriteString("$$")
			} else {
				b.WriteString("$")
			}
			escText(b, latex)
			if block {
				b.WriteString("$$")
			} else {
				b.WriteString("$")
			}
			b.WriteString("</" + n.Data + ">")
			return
		}
		if !inRaw && n.DataAtom == atom.P && hasBlockMathDescendant(n) {
			var openTag strings.Builder
			openTag.WriteString("<p")
			for _, a := range n.Attr {
				fmt.Fprintf(&openTag, ` %s="%s"`, a.Key, escAttr(a.Val))
			}
			openTag.WriteString(">")
			var seg strings.Builder
			flushSeg := func() {
				if strings.TrimSpace(seg.String()) != "" {
					b.WriteString(openTag.String())
					b.WriteString(seg.String())
					b.WriteString("</p>")
				}
				seg.Reset()
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == xhtml.TextNode {
					for _, tok := range SplitMathTokens(c.Data) {
						if tok.Math && tok.Block {
							flushSeg()
							b.WriteString(formatMathHTML(tok.Text, true))
						} else if tok.Math {
							seg.WriteString(formatMathHTML(tok.Text, false))
						} else {
							escText(&seg, tok.Text)
						}
					}
					continue
				}
				writeMathNormalized(&seg, c, false)
			}
			flushSeg()
			return
		}
		b.WriteString("<" + n.Data)
		for _, a := range n.Attr {
			fmt.Fprintf(b, ` %s="%s"`, a.Key, escAttr(a.Val))
		}
		b.WriteString(">")
		switch n.DataAtom {
		case atom.Img, atom.Br, atom.Hr, atom.Wbr, atom.Input:
			return
		}
		childRaw := inRaw
		if !childRaw {
			switch n.DataAtom {
			case atom.Pre, atom.Code, atom.Tt, atom.Kbd, atom.Samp, atom.Var:
				childRaw = true
			case atom.Span:
				if hasClass(n, "math") || hasClass(n, "citation") {
					childRaw = true
				}
			}
		}
		writeMathNormalizedNodes(b, children(n), childRaw)
		b.WriteString("</" + n.Data + ">")
	}
}
