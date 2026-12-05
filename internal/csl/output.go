package csl

import (
	"regexp"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

var (
	reLetterApos = regexp.MustCompile(`([\p{L}\p{N}])'([\p{L}\p{N}])`)
)

func typographic(s string) string {
	if !strings.ContainsAny(s, "\"'") {
		return s
	}
	s = reLetterApos.ReplaceAllString(s, "$1\u2019$2")
	if !strings.Contains(s, "\"") {
		return s
	}
	var b strings.Builder
	open := true
	for _, r := range s {
		if r == '"' {
			if open {
				b.WriteRune('\u201c')
			} else {
				b.WriteRune('\u201d')
			}
			open = !open
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

type decoAttr struct {
	name   string
	val    string
	noFlip bool
}

type rt struct {
	text         string
	kids         []*rt
	deco         []decoAttr
	noCase       bool
	noDecor      bool
	isTerm       bool
	rawQuotes    bool
	presetQuote  int
	display      string
	splice       bool
	raw          string
	linkBookmark string
	linkTarget   string
	linkTooltip  string
	linkHidden   []string
}

func expandParts(parts []*rt) []*rt {
	var out []*rt
	for _, p := range parts {
		if p != nil && p.splice {
			out = append(out, expandParts(p.kids)...)
			continue
		}
		out = append(out, p)
	}
	return out
}

func txt(s string) *rt {
	if s == "" {
		return nil
	}
	return &rt{text: s}
}

func (r *rt) empty() bool {
	if r == nil {
		return true
	}
	if r.text != "" {
		return false
	}
	for _, k := range r.kids {
		if !k.empty() {
			return false
		}
	}
	return true
}

func (r *rt) plain() string {
	if r == nil {
		return ""
	}
	var b strings.Builder
	r.writePlain(&b)
	return b.String()
}

func (r *rt) writePlain(b *strings.Builder) {
	if r == nil {
		return
	}
	if r.text != "" {
		b.WriteString(r.text)
	}
	for _, k := range r.kids {
		k.writePlain(b)
	}
}

func (r *rt) addDeco(name, val string) {
	if val == "" {
		return
	}
	r.deco = append(r.deco, decoAttr{name, val, false})
}

func (r *rt) withDeco(name, val string) *rt {
	if r == nil || val == "" {
		return r
	}
	r.deco = append(r.deco, decoAttr{name, val, false})
	return r
}

func concat(parts ...*rt) *rt {
	parts = expandParts(parts)
	var kids []*rt
	for _, p := range parts {
		if p == nil || p.empty() {
			continue
		}
		if len(kids) > 0 {
			prev := kids[len(kids)-1].plain()
			if strings.HasSuffix(prev, " ") {
				trimLeadingSpace(p)
			}
		}
		kids = append(kids, p)
	}
	switch len(kids) {
	case 0:
		return nil
	case 1:
		return kids[0]
	}
	return &rt{kids: kids}
}

func trimLeadingSpace(r *rt) {
	if r == nil {
		return
	}
	if strings.HasPrefix(r.text, " ") {
		r.text = r.text[1:]
		return
	}
	if r.text != "" {
		return
	}
	for _, k := range r.kids {
		if k.empty() {
			continue
		}
		trimLeadingSpace(k)
		return
	}
}

func joinAdjusted(parts []*rt, delim string) *rt {
	parts = expandParts(parts)
	var kids []*rt
	for _, p := range parts {
		if p == nil || p.empty() {
			continue
		}
		if len(kids) > 0 && delim != "" {
			var prev string
			for i := len(kids) - 1; i >= 0; i-- {
				prev = kids[i].plain()
				if prev != "" {
					break
				}
			}
			d := adjustSuffix(prev, delim)
			if d != "" {
				kids = append(kids, &rt{text: d})
				if strings.HasSuffix(d, " ") {
					trimLeadingSpace(p)
					if p.text == "" && len(p.kids) == 0 {
						continue
					}
				}
			}
		}
		kids = append(kids, p)
	}
	switch len(kids) {
	case 0:
		return nil
	case 1:
		return kids[0]
	}
	return &rt{kids: kids}
}

func joinRT(parts []*rt, delim string) *rt {
	parts = expandParts(parts)
	var kids []*rt
	for _, p := range parts {
		if p == nil || p.empty() {
			continue
		}
		if len(kids) > 0 && delim != "" {
			kids = append(kids, &rt{text: delim})
		}
		kids = append(kids, p)
	}
	switch len(kids) {
	case 0:
		return nil
	case 1:
		return kids[0]
	}
	return &rt{kids: kids}
}

const superscripts = "⁰¹²³⁴⁵⁶⁷⁸⁹⁺⁻⁼⁽⁾ⁿⁱ"

var superscriptMap = map[rune]string{
	'ª': "a",
	'²': "2",
	'³': "3",
	'¹': "1",
	'º': "o",
	'ʰ': "h",
	'ʱ': "ɦ",
	'ʲ': "j",
	'ʳ': "r",
	'ʴ': "ɹ",
	'ʵ': "ɻ",
	'ʶ': "ʁ",
	'ʷ': "w",
	'ʸ': "y",
	'ˠ': "ɣ",
	'ˡ': "l",
	'ˢ': "s",
	'ˣ': "x",
	'ˤ': "ʕ",
	'ᴬ': "A",
	'ᴭ': "Æ",
	'ᴮ': "B",
	'ᴰ': "D",
	'ᴱ': "E",
	'ᴲ': "Ǝ",
	'ᴳ': "G",
	'ᴴ': "H",
	'ᴵ': "I",
	'ᴶ': "J",
	'ᴷ': "K",
	'ᴸ': "L",
	'ᴹ': "M",
	'ᴺ': "N",
	'ᴼ': "O",
	'ᴽ': "Ȣ",
	'ᴾ': "P",
	'ᴿ': "R",
	'ᵀ': "T",
	'ᵁ': "U",
	'ᵂ': "W",
	'ᵃ': "a",
	'ᵄ': "ɐ",
	'ᵅ': "ɑ",
	'ᵆ': "ᴂ",
	'ᵇ': "b",
	'ᵈ': "d",
	'ᵉ': "e",
	'ᵊ': "ə",
	'ᵋ': "ɛ",
	'ᵌ': "ɜ",
	'ᵍ': "g",
	'ᵏ': "k",
	'ᵐ': "m",
	'ᵑ': "ŋ",
	'ᵒ': "o",
	'ᵓ': "ɔ",
	'ᵔ': "ᴖ",
	'ᵕ': "ᴗ",
	'ᵖ': "p",
	'ᵗ': "t",
	'ᵘ': "u",
	'ᵙ': "ᴝ",
	'ᵚ': "ɯ",
	'ᵛ': "v",
	'ᵜ': "ᴥ",
	'ᵝ': "β",
	'ᵞ': "γ",
	'ᵟ': "δ",
	'ᵠ': "φ",
	'ᵡ': "χ",
	'⁰': "0",
	'ⁱ': "i",
	'⁴': "4",
	'⁵': "5",
	'⁶': "6",
	'⁷': "7",
	'⁸': "8",
	'⁹': "9",
	'⁺': "+",
	'⁻': "−",
	'⁼': "=",
	'⁽': "(",
	'⁾': ")",
	'ⁿ': "n",
	'℠': "SM",
	'™': "TM",
	'㆒': "一",
	'㆓': "二",
	'㆔': "三",
	'㆕': "四",
	'㆖': "上",
	'㆗': "中",
	'㆘': "下",
	'㆙': "甲",
	'㆚': "乙",
	'㆛': "丙",
	'㆜': "丁",
	'㆝': "天",
	'㆞': "地",
	'㆟': "人",
	'ˀ': "ʔ",
	'ˁ': "ʕ",
	'ۥ': "و",
	'ۦ': "ي",
}

var (
	reDoubleSpace = regexp.MustCompile(`\s\s`)
	reRTFSpecial  = regexp.MustCompile(`([\\{}])`)
	reStripPeriod = regexp.MustCompile(`\.([^a-z]|$)`)
)

func normalizeDeco(r *rt, active map[string]string) {
	if r == nil {
		return
	}
	next := make(map[string]string, len(active))
	for k, v := range active {
		next[k] = v
	}
	var out []decoAttr
	if r.noDecor {
		for _, name := range []string{"font-style", "font-variant", "font-weight"} {
			if cur, ok := next[name]; ok && cur != "" && cur != "normal" {
				out = append(out, decoAttr{name, "normal", false})
				next[name] = "normal"
			}
		}
	}
	for _, d := range r.deco {
		if strings.HasPrefix(d.name, "@") {
			out = append(out, d)
			continue
		}
		cur := next[d.name]
		val := d.val
		if !d.noFlip {
			switch val {
			case "normal", "none", "baseline":
				if cur == "" || cur == val {
					continue
				}
			default:
				if cur == val {
					if f, ok := decoFlips[val]; ok {
						val = f
					}
				}
			}
		}
		out = append(out, decoAttr{d.name, val, d.noFlip})
		next[d.name] = val
	}
	r.deco = out
	for _, k := range r.kids {
		normalizeDeco(k, next)
	}
}

func typographicTree(r *rt, loc *localeSet) {
	if r == nil || loc == nil {
		return
	}
	normalizeDeco(r, map[string]string{})
	openTerm, _ := loc.term("open-quote", "long", false)
	closeTerm, _ := loc.term("close-quote", "long", false)
	innerOpen, _ := loc.term("open-inner-quote", "long", false)
	innerClose, _ := loc.term("close-inner-quote", "long", false)
	if openTerm == "" {
		openTerm, closeTerm = "\u201c", "\u201d"
	}
	if innerOpen == "" {
		innerOpen, innerClose = "\u2018", "\u2019"
	}
	var leaves []leafRef
	collectLeaves(r, &leaves)
	for _, lf := range leaves {
		if !lf.leaf.rawQuotes && lf.leaf.presetQuote == 0 {
			if strings.Contains(lf.leaf.text, "« ") {
				lf.leaf.text = strings.ReplaceAll(lf.leaf.text, "« ", "«\u202f")
			}
			if strings.Contains(lf.leaf.text, " »") {
				lf.leaf.text = strings.ReplaceAll(lf.leaf.text, " »", "\u202f»")
			}
		}
	}
	processQuotes(leaves, openTerm, closeTerm, innerOpen, innerClose)
	adjustPunctuation(leaves)
	if loc.boolOpt("punctuation-in-quote") {
		movePunctuationInQuote(leaves)
	} else {
		swapPunctuationOutOfQuote(leaves)
	}
}

const (
	quoteNone = iota
	quoteOpen
	quoteClose
	quoteApostrophe
	quoteRaw
	quotePresetOpen
	quotePresetClose
)

type quoteChar struct {
	leaf   *rt
	r      rune
	repl   string
	block  int
	raw    bool
	preset int
}

func isSingleQuoteGlyph(r rune) bool {
	return r == '\'' || r == '\u2018' || r == '\u2019'
}

func processQuotes(leaves []leafRef, openTerm, closeTerm, innerOpen, innerClose string) {
	var chars []quoteChar
	for _, lf := range leaves {
		if lf.leaf.presetQuote == 1 || lf.leaf.presetQuote == 2 {
			chars = append(chars, quoteChar{
				leaf:   lf.leaf,
				repl:   lf.leaf.text,
				block:  lf.block,
				preset: lf.leaf.presetQuote,
			})
			continue
		}
		for _, ch := range lf.leaf.text {
			chars = append(chars, quoteChar{
				leaf:  lf.leaf,
				r:     ch,
				block: lf.block,
				raw:   lf.leaf.rawQuotes,
			})
		}
	}
	kinds := make([]int, len(chars))
	pairClose := make([]int, len(chars))
	var stack []int
	for i, qc := range chars {
		if qc.preset == 1 {
			kinds[i] = quotePresetOpen
			continue
		}
		if qc.preset == 2 {
			kinds[i] = quotePresetClose
			continue
		}
		if qc.raw {
			continue
		}
		ch := qc.r
		switch ch {
		case '"', '\'', '\u201c', '\u201d', '\u2018', '\u2019':
		default:
			continue
		}
		prev := rune(0)
		prevWasOpen := false
		if i > 0 && chars[i-1].block == qc.block {
			prev = chars[i-1].r
			prevWasOpen = kinds[i-1] == quoteOpen || kinds[i-1] == quotePresetOpen
		}
		next := rune(0)
		hasNext := i+1 < len(chars) && chars[i+1].block == qc.block && chars[i+1].preset == 0
		if hasNext {
			next = chars[i+1].r
		}
		afterBoundary := prevWasOpen || isQuoteBoundary(prev)
		topMatches := len(stack) > 0 && isSingleQuoteGlyph(chars[stack[len(stack)-1]].r) == isSingleQuoteGlyph(ch)

		switch ch {
		case '\'':
			if !afterBoundary {
				if hasNext && !isApostropheStop(next) && !isSpaceRune(next) {
					kinds[i] = quoteApostrophe
					continue
				}
				if topMatches {
					openIdx := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					kinds[i] = quoteClose
					pairClose[openIdx] = i
					continue
				}
				kinds[i] = quoteApostrophe
				continue
			}
			if hasNext && !isSpaceRune(next) {
				kinds[i] = quoteOpen
				stack = append(stack, i)
				continue
			}
			if topMatches {
				openIdx := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				kinds[i] = quoteClose
				pairClose[openIdx] = i
				continue
			}
			kinds[i] = quoteApostrophe
		case '\u2018', '\u201c':
			kinds[i] = quoteOpen
			stack = append(stack, i)
		case '\u2019', '\u201d':
			if topMatches {
				openIdx := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				kinds[i] = quoteClose
				pairClose[openIdx] = i
			} else {
				kinds[i] = quoteRaw
			}
		case '"':
			if afterBoundary {
				if hasNext && !isSpaceRune(next) {
					kinds[i] = quoteOpen
					stack = append(stack, i)
				} else {
					kinds[i] = quoteRaw
				}
				continue
			}
			if topMatches {
				openIdx := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				kinds[i] = quoteClose
				pairClose[openIdx] = i
			} else {
				kinds[i] = quoteRaw
			}
		}
	}
	for _, idx := range stack {
		if chars[idx].r == '\'' {
			kinds[idx] = quoteApostrophe
		} else {
			kinds[idx] = quoteRaw
		}
	}
	var values []string
	for i := range chars {
		switch kinds[i] {
		case quotePresetOpen:
			val := "true"
			if len(values) > 0 {
				val = flipQuoteValue(values[len(values)-1])
			}
			values = append(values, val)
			if val == "inner" {
				chars[i].repl = innerOpen
			} else {
				chars[i].repl = openTerm
			}
		case quotePresetClose:
			if len(values) == 0 {
				continue
			}
			val := values[len(values)-1]
			values = values[:len(values)-1]
			if chars[i].repl == closeTerm || chars[i].repl == innerClose {
				if val == "inner" {
					chars[i].repl = innerClose
				} else {
					chars[i].repl = closeTerm
				}
			}
		case quoteOpen:
			val := "true"
			if len(values) > 0 {
				val = flipQuoteValue(values[len(values)-1])
			} else if chars[i].r == '\u2018' {
				hasNested := false
				for k := i + 1; k < pairClose[i]; k++ {
					if kinds[k] == quoteOpen || kinds[k] == quotePresetOpen {
						hasNested = true
						break
					}
				}
				if !hasNested {
					val = "inner"
				}
			}
			values = append(values, val)
			if val == "inner" {
				chars[i].repl = innerOpen
			} else {
				chars[i].repl = openTerm
			}
		case quoteClose:
			if len(values) == 0 {
				kinds[i] = quoteRaw
				continue
			}
			val := values[len(values)-1]
			values = values[:len(values)-1]
			if val == "inner" {
				chars[i].repl = innerClose
			} else {
				chars[i].repl = closeTerm
			}
		case quoteApostrophe:
			chars[i].repl = "\u2019"
		}
	}
	applyQuoteChars(chars)
}

func flipQuoteValue(v string) string {
	if v == "true" {
		return "inner"
	}
	return "true"
}

func isApostropheStop(r rune) bool {
	switch r {
	case ',', '.', '?', '!', ':', ';', '"', '\'', '\u201d', '\u2019', ')', ']':
		return true
	}
	return false
}

func isQuoteBoundary(r rune) bool {
	if r == 0 || isSpaceRune(r) {
		return true
	}
	switch r {
	case '(', '[', '{', '\u2014', '\u2013', '-', '/':
		return true
	}
	return false
}

func applyQuoteChars(chars []quoteChar) {
	byLeaf := map[*rt]*strings.Builder{}
	order := make([]*rt, 0, 8)
	for i := range chars {
		b, ok := byLeaf[chars[i].leaf]
		if !ok {
			b = &strings.Builder{}
			byLeaf[chars[i].leaf] = b
			order = append(order, chars[i].leaf)
		}
		if chars[i].repl != "" {
			b.WriteString(chars[i].repl)
		} else {
			b.WriteRune(chars[i].r)
		}
	}
	for _, leaf := range order {
		leaf.text = byLeaf[leaf].String()
	}
}

func swapPunctuationOutOfQuote(leaves []leafRef) {
	for _, lf := range leaves {
		runes := []rune(lf.leaf.text)
		for i := 1; i < len(runes); i++ {
			if !isCloseQuoteRune(runes[i]) {
				continue
			}
			switch runes[i-1] {
			case '.', ',', '!', '?':
				runes[i-1], runes[i] = runes[i], runes[i-1]
			}
		}
		lf.leaf.text = string(runes)
	}
}

func isCloseQuoteRune(r rune) bool {
	switch r {
	case '\u201d', '\u2019', '\u00bb':
		return true
	}
	return false
}

func htmlEscape(s string) string {
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "&", "&#38;")
	s = strings.ReplaceAll(s, "<", "&#60;")
	s = strings.ReplaceAll(s, ">", "&#62;")
	s = reDoubleSpace.ReplaceAllString(s, "\u00a0 ")
	var b strings.Builder
	for _, r := range s {
		if v, ok := superscriptMap[r]; ok {
			b.WriteString("<sup>" + v + "</sup>")
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func rtfEscape(s string) string {
	if s == "" {
		return ""
	}
	s = reRTFSpecial.ReplaceAllString(s, "\\$1")
	var b strings.Builder
	for _, r := range s {
		if v, ok := superscriptMap[r]; ok {
			b.WriteString("\\super " + v + "\\nosupersub{}")
			continue
		}
		if r > 0x7f {
			b.WriteString("\\uc0\\u")
			b.WriteString(itoa(int(r)))
			b.WriteString("{}")
			continue
		}
		if r == '\t' {
			b.WriteString("\\tab{}")
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:])
}

type outFormat struct {
	name     string
	escape   func(string) string
	open     map[string]string
	close    map[string]string
	passthru bool
	linkRTF  bool
}

var formatText = &outFormat{
	name:     "text",
	escape:   func(s string) string { return s },
	open:     map[string]string{},
	close:    map[string]string{},
	passthru: true,
}

var formatHTML = &outFormat{
	name:   "html",
	escape: htmlEscape,
	open: map[string]string{
		"font-style/italic":         "<i>",
		"font-style/oblique":        "<em>",
		"font-style/normal":         "<span style=\"font-style:normal;\">",
		"font-variant/small-caps":   "<span style=\"font-variant:small-caps;\">",
		"font-variant/normal":       "<span style=\"font-variant:normal;\">",
		"font-weight/bold":          "<b>",
		"font-weight/normal":        "<span style=\"font-weight:normal;\">",
		"text-decoration/underline": "<span style=\"text-decoration:underline;\">",
		"text-decoration/none":      "<span style=\"text-decoration:none;\">",
		"vertical-align/sup":        "<sup>",
		"vertical-align/sub":        "<sub>",
		"vertical-align/baseline":   "<span class=\"baseline\">",
	},
	close: map[string]string{
		"font-style/italic":         "</i>",
		"font-style/oblique":        "</em>",
		"font-style/normal":         "</span>",
		"font-variant/small-caps":   "</span>",
		"font-variant/normal":       "</span>",
		"font-weight/bold":          "</b>",
		"font-weight/normal":        "</span>",
		"text-decoration/underline": "</span>",
		"text-decoration/none":      "</span>",
		"vertical-align/sup":        "</sup>",
		"vertical-align/sub":        "</sub>",
		"vertical-align/baseline":   "</span>",
	},
}

var formatRTF = &outFormat{
	name:   "rtf",
	escape: rtfEscape,
	open: map[string]string{
		"font-style/italic":         "{\\i{}",
		"font-style/oblique":        "{\\i{}",
		"font-style/normal":         "{\\i0{}",
		"font-variant/small-caps":   "{\\scaps ",
		"font-variant/normal":       "{\\scaps0{}",
		"font-weight/bold":          "{\\b{}",
		"font-weight/normal":        "{\\b0{}",
		"text-decoration/underline": "{\\ul{}",
		"vertical-align/sup":        "\\super ",
		"vertical-align/sub":        "\\sub ",
	},
	close: map[string]string{
		"font-style/italic":         "}",
		"font-style/oblique":        "}",
		"font-style/normal":         "}",
		"font-variant/small-caps":   "}",
		"font-variant/normal":       "}",
		"font-weight/bold":          "}",
		"font-weight/normal":        "}",
		"text-decoration/underline": "}",
		"vertical-align/sup":        "\\nosupersub{}",
		"vertical-align/sub":        "\\nosupersub{}",
	},
}

var formatRTFLinked = &outFormat{
	name:    "rtf",
	escape:  rtfEscape,
	open:    formatRTF.open,
	close:   formatRTF.close,
	linkRTF: true,
}

func formatByName(name string) *outFormat {
	switch name {
	case "html":
		return formatHTML
	case "rtf":
		return formatRTF
	default:
		return formatText
	}
}

func (r *rt) render(f *outFormat) string {
	return r.rendered(f)
}

func (r *rt) write(b *strings.Builder, f *outFormat) {
	if r == nil {
		return
	}
	if f.linkRTF && len(r.linkHidden) > 0 {
		for _, bk := range r.linkHidden {
			b.WriteString("{\\*\\bkmkstart ")
			b.WriteString(bk)
			b.WriteString("}{\\*\\bkmkend ")
			b.WriteString(bk)
			b.WriteString("}")
		}
	}
	if f.linkRTF && r.linkBookmark != "" {
		b.WriteString("{\\*\\bkmkstart ")
		b.WriteString(r.linkBookmark)
		b.WriteString("}")
	}
	if f.linkRTF && r.linkTarget != "" {
		b.WriteString("{\\field{\\*\\fldinst HYPERLINK \\\\l \"")
		b.WriteString(r.linkTarget)
		b.WriteString("\"")
		if r.linkTooltip != "" {
			b.WriteString(" \\\\o \"")
			b.WriteString(rtfFieldArgEscape(r.linkTooltip))
			b.WriteString("\"")
		}
		b.WriteString("}{\\fldrslt ")
	}
	var opened []string
	dropFontStyle := r.text != "" && !hasRomanesque(r.text)
	anchor := ""
	for _, d := range r.deco {
		if dropFontStyle && d.name == "font-style" {
			continue
		}
		if d.name == "@URL" || d.name == "@DOI" {
			anchor = d.name
			continue
		}
		key := d.name + "/" + d.val
		if o, ok := f.open[key]; ok && o != "" {
			b.WriteString(o)
			opened = append(opened, key)
		}
	}
	if anchor != "" && f.name == "html" {
		var inner strings.Builder
		if r.text != "" {
			inner.WriteString(f.escape(r.text))
		}
		for _, k := range r.kids {
			inner.WriteString(k.rendered(f))
		}
		s := inner.String()
		href := s
		if anchor == "@DOI" && !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
			href = "https://doi.org/" + s
		}
		b.WriteString("<a href=\"" + href + "\">" + s + "</a>")
	} else if anchor != "" && f.linkRTF {
		var inner strings.Builder
		if r.text != "" {
			inner.WriteString(f.escape(r.text))
		}
		for _, k := range r.kids {
			inner.WriteString(k.rendered(f))
		}
		s := inner.String()
		if href := rtfExternalHref(anchor, r.plain()); href != "" {
			b.WriteString("{\\field{\\*\\fldinst HYPERLINK \"")
			b.WriteString(rtfFieldArgEscape(href))
			b.WriteString("\"}{\\fldrslt ")
			b.WriteString(s)
			b.WriteString("}}")
		} else {
			b.WriteString(s)
		}
	} else {
		if r.text != "" {
			b.WriteString(f.escape(r.text))
		}
		for _, k := range r.kids {
			b.WriteString(k.rendered(f))
		}
	}
	for i := len(opened) - 1; i >= 0; i-- {
		if c, ok := f.close[opened[i]]; ok {
			b.WriteString(c)
		}
	}
	if f.linkRTF && r.linkTarget != "" {
		b.WriteString("}}")
	}
	if f.linkRTF && r.linkBookmark != "" {
		b.WriteString("{\\*\\bkmkend ")
		b.WriteString(r.linkBookmark)
		b.WriteString("}")
	}
}

func (r *rt) rendered(f *outFormat) string {
	var b strings.Builder
	r.write(&b, f)
	s := b.String()
	if r.display != "" {
		return displayWrap(r.display, s, f)
	}
	return s
}

func displayWrap(display, s string, f *outFormat) string {
	switch f.name {
	case "html":
		switch display {
		case "block":
			return "\n\n    <div class=\"csl-block\">" + s + "</div>\n"
		case "left-margin":
			return "\n    <div class=\"csl-left-margin\">" + s + "</div>"
		case "right-inline":
			return "<div class=\"csl-right-inline\">" + s + "</div>\n  "
		case "indent":
			return "<div class=\"csl-indent\">" + s + "</div>\n  "
		}
	case "text":
		switch display {
		case "block":
			return "\n" + s
		case "left-margin":
			return s + " "
		case "right-inline":
			return s
		case "indent":
			return "\n    " + s
		}
	case "rtf":
		switch display {
		case "block":
			return "\\line{}" + s + "\\line\r\n"
		case "left-margin":
			return s + "\\tab "
		case "right-inline":
			return s + "\r\n"
		case "indent":
			return "\n\\tab " + s + "\\line\r\n"
		}
	}
	return s
}

func applyStripPeriods(r *rt) {
	if r == nil {
		return
	}
	if r.text != "" {
		r.text = reStripPeriod.ReplaceAllString(r.text, "$1")
	}
	for _, k := range r.kids {
		applyStripPeriods(k)
	}
}

type leafRef struct {
	leaf      *rt
	protected bool
	decorated bool
	block     int
}

func collectLeaves(r *rt, out *[]leafRef) {
	seq := 0
	collectLeavesDeco(r, false, 0, &seq, out)
}

func collectLeavesDeco(r *rt, deco bool, block int, seq *int, out *[]leafRef) {
	if r == nil {
		return
	}
	if r.display != "" {
		*seq++
		block = *seq
	}
	if len(r.deco) > 0 {
		deco = true
	}
	if r.text != "" {
		*out = append(*out, leafRef{leaf: r, decorated: deco, block: block})
	}
	for _, k := range r.kids {
		collectLeavesDeco(k, deco, block, seq, out)
	}
}

func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\u00a0'
}

func isSpaceRune(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', '\u00a0', '\u205f', '\u3000':
		return true
	}
	return r >= 0x2000 && r <= 0x200b
}

var titleSkipWords = map[string]bool{}

func init() {
	for _, w := range strings.Split(skipWordsList, "|") {
		titleSkipWords[strings.ToLower(w)] = true
	}
}

const skipWordsList = "about|above|across|afore|after|against|al|along|alongside|amid|amidst|among|amongst|anenst|apropos|apud|around|as|aside|astride|at|athwart|atop|barring|before|behind|below|beneath|beside|besides|between|beyond|but|by|circa|despite|down|during|et|except|for|forenenst|from|given|in|inside|into|lest|like|modulo|near|next|notwithstanding|of|off|on|onto|out|over|per|plus|pro|qua|sans|since|than|through|thruout|throughout|till|to|toward|towards|under|underneath|until|unto|up|upon|versus|vs.|v.|vs|v|via|vis-à-vis|with|within|without|according to|ahead of|apart from|as for|as of|as per|as regards|aside from|back to|because of|close to|due to|except for|far from|inside of|instead of|near to|next to|on to|out from|out of|outside of|prior to|pursuant to|rather than|regardless of|such as|that of|up to|where as|or|yet|so|and|nor|a|an|the|de|d'|von|van|c|ca"

type caseRune struct {
	leaf      *rt
	protected bool
	ch        rune
}

var caseSeparators = map[rune]bool{
	'-': true, '\u2013': true, '\u2014': true, '/': true,
	'.': true, ',': true, ';': true, '?': true, '!': true, ':': true,
	'\u2018': true, '\u2019': true, '\u201c': true, '\u201d': true,
	'"': true, '[': true, ']': true, '(': true, ')': true,
}

func isCaseSeparator(r rune) bool {
	return caseSeparators[r]
}

func caseTransform(lang string) (func(string) string, func(string) string) {
	tag := language.Make(lang)
	up := cases.Upper(tag)
	low := cases.Lower(tag)
	return up.String, low.String
}

func capitaliseWord(w string) string {
	runes := []rune(w)
	for i, r := range runes {
		if isSpaceRune(r) {
			continue
		}
		if r >= 0x0370 && r <= 0x03ff && i == len(runes)-1 {
			return w
		}
		return string(runes[:i]) + strings.ToUpper(string(r)) + string(runes[i+1:])
	}
	return w
}

func applyTextCase(r *rt, mode string, lang string) {
	if r == nil || mode == "" || mode == "none" {
		return
	}
	if lang == "" {
		lang = "en-US"
	}
	upper, lower := caseTransform(lang)
	var leaves []leafRef
	collectCaseLeaves(r, false, &leaves)
	if len(leaves) == 0 {
		return
	}
	var runes []caseRune
	for _, lf := range leaves {
		for _, ch := range lf.leaf.text {
			runes = append(runes, caseRune{leaf: lf.leaf, protected: lf.protected, ch: ch})
		}
	}
	switch mode {
	case "lowercase":
		for i := range runes {
			if runes[i].protected {
				continue
			}
			runes[i].ch = []rune(lower(string(runes[i].ch)))[0]
		}
	case "uppercase":
		for i := range runes {
			if runes[i].protected {
				continue
			}
			runes[i].ch = []rune(upper(string(runes[i].ch)))[0]
		}
	case "sentence":
		isFirst := true
		n := len(runes)
		for i := 0; i < n; {
			if runes[i].protected || isSpaceRune(runes[i].ch) || isCaseSeparator(runes[i].ch) {
				i++
				continue
			}
			j := i
			for j < n && !runes[j].protected && !isSpaceRune(runes[j].ch) && !isCaseSeparator(runes[j].ch) {
				j++
			}
			word := runeString(runes[i:j])
			low := lower(word)
			wordRunes := []rune(low)
			if isFirst {
				wordRunes = []rune(capitaliseWord(low))
				isFirst = false
			}
			for k := 0; k < len(wordRunes) && i+k < j; k++ {
				runes[i+k].ch = wordRunes[k]
			}
			i = j
		}
	case "capitalize-first", "capitalize-all", "title":
		segs := splitCaseSegments(runes)
		isFirst := true
		afterPunct := false
		lastWord := -1
		lastWordEnd := -1
		for segIdx, sg := range segs {
			if sg.sepPunct {
				afterPunct = true
			}
			nonEmpty := false
			if sg.protected {
				for i := sg.from; i < sg.to; i++ {
					if !isSpaceRune(runes[i].ch) {
						nonEmpty = true
						break
					}
				}
				if nonEmpty {
					lastWord = -1
					isFirst = false
					afterPunct = false
				}
				continue
			}
			wordStart := -1
			wordEnd := -1
			for i := sg.from; i <= sg.to; i++ {
				isEnd := i == sg.to
				var ch rune
				if !isEnd {
					ch = runes[i].ch
				}
				if !isEnd && !isSpaceRune(ch) {
					if wordStart < 0 {
						wordStart = i
					}
					nonEmpty = true
					continue
				}
				if wordStart < 0 {
					continue
				}
				wordEnd = i
				word := runeString(runes[wordStart:wordEnd])
				low := lower(word)
				capIt := false
				switch mode {
				case "capitalize-all":
					capIt = true
				case "capitalize-first":
					capIt = isFirst
				case "title":
					if len([]rune(word)) > 1 && !titleSkipWords[low] {
						capIt = true
					} else if segIdx == 0 && wordEnd == sg.to && sg.followingSep == '-' {
						capIt = true
					} else if isFirst {
						capIt = true
					} else if afterPunct {
						capIt = true
					}
				}
				if capIt && word == low {
					repl := []rune(capitaliseWord(word))
					for m := 0; m < len(repl) && wordStart+m < wordEnd; m++ {
						runes[wordStart+m].ch = repl[m]
					}
				}
				lastWord = wordStart
				lastWordEnd = wordEnd
				afterPunct = false
				isFirst = false
				wordStart = -1
			}
			if nonEmpty {
				isFirst = false
				afterPunct = false
			}
		}
		if mode == "title" && lastWord >= 0 && lastWordEnd > lastWord {
			word := runeString(runes[lastWord:lastWordEnd])
			low := lower(word)
			if len([]rune(word)) > 1 && titleSkipWords[low] {
				repl := []rune(capitaliseWord(word))
				for m := 0; m < len(repl) && lastWord+m < lastWordEnd; m++ {
					runes[lastWord+m].ch = repl[m]
				}
			}
		}
	}
	byLeaf := map[*rt][]rune{}
	order := make([]*rt, 0, len(leaves))
	for _, ru := range runes {
		if _, ok := byLeaf[ru.leaf]; !ok {
			order = append(order, ru.leaf)
		}
		byLeaf[ru.leaf] = append(byLeaf[ru.leaf], ru.ch)
	}
	for _, leaf := range order {
		leaf.text = string(byLeaf[leaf])
	}
}

func runeString(rs []caseRune) string {
	var b strings.Builder
	for _, r := range rs {
		b.WriteRune(r.ch)
	}
	return b.String()
}

func collectCaseLeaves(r *rt, protected bool, out *[]leafRef) {
	if r == nil {
		return
	}
	if r.noCase || r.noDecor {
		protected = true
	}
	if r.text != "" {
		*out = append(*out, leafRef{leaf: r, protected: protected})
	}
	for _, k := range r.kids {
		collectCaseLeaves(k, protected, out)
	}
}

var (
	reDOIorgPrefix = regexp.MustCompile(`https://doi\.org/$`)
	reDOIorgStrip  = regexp.MustCompile(`^https?://doi\.org/`)
	reHTTPPrefix   = regexp.MustCompile(`^https?://`)
)

type caseSegment struct {
	from, to     int
	protected    bool
	sepPunct     bool
	followingSep rune
}

func splitCaseSegments(runes []caseRune) []caseSegment {
	var segs []caseSegment
	n := len(runes)
	sepPunct := false
	lastSep := rune(0)
	i := 0
	for i < n {
		if runes[i].protected {
			start := i
			for i < n && runes[i].protected {
				i++
			}
			segs = append(segs, caseSegment{from: start, to: i, protected: true, sepPunct: sepPunct})
			sepPunct = false
			lastSep = 0
			continue
		}
		if isCaseSeparator(runes[i].ch) {
			if runes[i].ch == '!' || runes[i].ch == '?' || runes[i].ch == ':' {
				sepPunct = true
			}
			lastSep = runes[i].ch
			i++
			continue
		}
		start := i
		for i < n && !runes[i].protected && !isCaseSeparator(runes[i].ch) {
			i++
		}
		seg := caseSegment{from: start, to: i, sepPunct: sepPunct}
		if i < n && !runes[i].protected {
			seg.followingSep = runes[i].ch
		} else if i < n {
			seg.followingSep = lastSep
		}
		segs = append(segs, seg)
		sepPunct = false
		lastSep = 0
	}
	return segs
}

var (
	reRichTags    = regexp.MustCompile(`<[^>]+>`)
	reTrailingAff = regexp.MustCompile("[\"'\u201d\u2019\u00bb\u202f\u00a0 ]+$")
	reSpacesRun   = regexp.MustCompile(`\s+`)
)

func citationPrefixAffix(prefix string) string {
	if prefix == "" {
		return ""
	}
	text := reTrailingAff.ReplaceAllString(reRichTags.ReplaceAllString(prefix, ""), "")
	sp := ""
	last := ""
	if text != "" {
		last = text[len(text)-1:]
	}
	switch {
	case hasRomanesque(last):
		sp = " "
	case last == ":" || last == "." || last == ";" || last == "!" || last == "?":
		sp = " "
	case last == ")" || last == "]" || last == "," || (last >= "0" && last <= "9"):
		sp = " "
	}
	return reSpacesRun.ReplaceAllString(prefix+sp, " ")
}

func citationSuffixAffix(suffix string) string {
	if suffix == "" {
		return ""
	}
	first := suffix[:1]
	if startsRomanesque(first) || first == "[" || first == "(" {
		return " " + suffix
	}
	return suffix
}

var punctMerge = map[rune]map[rune]string{
	'!': {'.': "!", '?': "!?", ':': "!", ',': "!,", ';': "!;"},
	'?': {'!': "?!", '.': "?", ':': "?", ',': "?,", ';': "?;"},
	'.': {'!': ".!", '?': ".?", ':': ".:", ',': ".,", ';': ".;"},
	':': {'!': "!", '?': "?", '.': ":", ',': ":,", ';': ":;"},
	',': {'!': ",!", '?': ",?", ':': ",:", '.': ",.", ';': ",;"},
	';': {'!': "!", '?': "?", ':': ";", ',': ";,", '.': ";"},
}

func isMergeSpace(r rune) bool {
	return r == ' ' || r == '\u00a0'
}

func isPunctRune(r rune) bool {
	_, ok := punctMerge[r]
	return ok
}

type adjRune struct {
	ch    rune
	leaf  int
	deco  bool
	alive bool
}

func adjustPunctuation(leaves []leafRef) {
	var buf []adjRune
	for li, lf := range leaves {
		for _, ch := range lf.leaf.text {
			buf = append(buf, adjRune{ch: ch, leaf: li, deco: lf.decorated, alive: true})
		}
	}
	for pass := 0; pass < 4; pass++ {
		changed := false
		prev := -1
		for i := range buf {
			if !buf[i].alive {
				continue
			}
			if prev >= 0 && buf[prev].leaf != buf[i].leaf {
				if !buf[prev].deco && !buf[i].deco && mergeAt(buf, prev, i) {
					changed = true
					if !buf[prev].alive {
						prev = i
						continue
					}
				}
			}
			if buf[i].alive {
				prev = i
			}
		}
		if !changed {
			break
		}
	}
	var b strings.Builder
	cur := -1
	for i := range buf {
		if buf[i].leaf != cur {
			if cur >= 0 {
				leaves[cur].leaf.text = b.String()
			}
			b.Reset()
			cur = buf[i].leaf
		}
		if buf[i].alive {
			b.WriteRune(buf[i].ch)
		}
	}
	if cur >= 0 {
		leaves[cur].leaf.text = b.String()
	}
}

func mergeAt(buf []adjRune, ai, bi int) bool {
	ac := buf[ai].ch
	bc := buf[bi].ch
	if isMergeSpace(ac) && isMergeSpace(bc) {
		buf[bi].alive = false
		return true
	}
	if isPunctRune(ac) && isPunctRune(bc) {
		if ac == bc {
			buf[bi].alive = false
			return true
		}
		if m, ok := punctMerge[ac][bc]; ok {
			rs := []rune(m)
			buf[ai].ch = rs[0]
			if len(rs) > 1 {
				buf[bi].ch = rs[1]
			} else {
				buf[bi].alive = false
			}
			return true
		}
		return false
	}
	if !isCloseQuoteRune(ac) || !isPunctRune(bc) {
		return false
	}
	j := ai - 1
	for j >= 0 && !buf[j].alive {
		j--
	}
	for j >= 0 && buf[j].alive && isCloseQuoteRune(buf[j].ch) {
		j--
	}
	if j < 0 || !buf[j].alive || !isPunctRune(buf[j].ch) {
		return false
	}
	if buf[j].ch == bc {
		buf[bi].alive = false
		return true
	}
	m, ok := punctMerge[buf[j].ch][bc]
	if !ok || len([]rune(m)) != 1 {
		return false
	}
	buf[bi].alive = false
	buf[j].ch = []rune(m)[0]
	return true
}

func insertPunctuationInsideQuote(r *rt, ch rune) bool {
	if r == nil {
		return false
	}
	if len(r.kids) > 0 {
		for i := len(r.kids) - 1; i >= 0; i-- {
			if insertPunctuationInsideQuote(r.kids[i], ch) {
				return true
			}
		}
		return false
	}
	if r.text == "" {
		return false
	}
	runes := []rune(r.text)
	pos := len(runes)
	for pos > 0 && (isCloseQuoteRune(runes[pos-1]) || runes[pos-1] == '\'' || runes[pos-1] == '"') {
		pos--
	}
	if pos < len(runes) {
		r.text = string(runes[:pos]) + string(ch) + string(runes[pos:])
	} else {
		r.text = r.text + string(ch)
	}
	return true
}

func movePunctuationInQuote(leaves []leafRef) {
	for j := 1; j < len(leaves); j++ {
		next := []rune(leaves[j].leaf.text)
		if len(next) == 0 {
			continue
		}
		switch next[0] {
		case '.', ',', '!', '?':
		default:
			continue
		}
		k := j - 1
		for k >= 0 && leaves[k].leaf.text == "" {
			k--
		}
		if k < 0 {
			continue
		}
		cur := []rune(leaves[k].leaf.text)
		pos := len(cur)
		for pos > 0 && isCloseQuoteRune(cur[pos-1]) {
			pos--
		}
		if pos == len(cur) {
			continue
		}
		leaves[k].leaf.text = string(cur[:pos]) + string(next[0]) + string(cur[pos:])
		leaves[j].leaf.text = string(next[1:])
	}
}
