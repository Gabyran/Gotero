package flowdoc

import (
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

type style struct {
	display     string
	bold        bool
	italic      bool
	smallCaps   bool
	underline   bool
	strike      bool
	code        bool
	sup         bool
	sub         bool
	pre         bool
	scale       float32
	color       string
	background  string
	align       string
	href        string
	marginLeft  float32
	paddingLeft float32
	firstLine   float32
	breakBefore bool
	rtl         bool
	footnote    bool
}

type spanStyle struct {
	Bold       bool
	Italic     bool
	Underline  bool
	Strike     bool
	Code       bool
	Sup        bool
	Sub        bool
	SmallCaps  bool
	Scale      float32
	Color      string
	Background string
	Href       string
	Footnote   bool
}

func spanStyleOf(s *style) spanStyle {
	if s == nil {
		return spanStyle{Scale: 1}
	}
	return spanStyle{
		Bold:       s.bold,
		Italic:     s.italic,
		Underline:  s.underline,
		Strike:     s.strike,
		Code:       s.code,
		Sup:        s.sup,
		Sub:        s.sub,
		SmallCaps:  s.smallCaps,
		Scale:      s.scale,
		Color:      s.color,
		Background: s.background,
		Href:       s.href,
		Footnote:   s.footnote,
	}
}

type declaration struct {
	prop  string
	value string
}

type pseudo struct {
	name string
	n    int
}

type attrSel struct {
	name  string
	op    string
	value string
}

type selPart struct {
	tag       string
	id        string
	classes   []string
	attrs     []attrSel
	universal bool
	pseudos   []pseudo
}

type cssSelector struct {
	parts []selPart
	combs []byte
	spec  int
}

type cssRule struct {
	sel   cssSelector
	decls []declaration
	order int
}

type stylesheet struct {
	rules     []cssRule
	byTag     map[string][]int
	byClass   map[string][]int
	byID      map[string][]int
	universal []int
	order     int
}

func newStylesheet() *stylesheet {
	return &stylesheet{
		byTag:   map[string][]int{},
		byClass: map[string][]int{},
		byID:    map[string][]int{},
	}
}

func (s *stylesheet) add(selText string, decls []declaration) {
	if len(decls) == 0 {
		return
	}
	for _, one := range splitTop(selText, ',') {
		sel, ok := parseSelector(strings.TrimSpace(one))
		if !ok {
			continue
		}
		rule := cssRule{sel: sel, decls: decls, order: s.order}
		s.order++
		idx := len(s.rules)
		s.rules = append(s.rules, rule)
		right := sel.parts[len(sel.parts)-1]
		switch {
		case right.id != "":
			s.byID[right.id] = append(s.byID[right.id], idx)
		case len(right.classes) > 0:
			s.byClass[right.classes[0]] = append(s.byClass[right.classes[0]], idx)
		case right.tag != "":
			s.byTag[right.tag] = append(s.byTag[right.tag], idx)
		default:
			s.universal = append(s.universal, idx)
		}
	}
}

func (s *stylesheet) matching(n *html.Node) []declaration {
	if s == nil || len(s.rules) == 0 || n.Type != html.ElementNode {
		return nil
	}
	tag := strings.ToLower(n.Data)
	seen := map[int]bool{}
	var ids []int
	pick := func(list []int) {
		for _, i := range list {
			if !seen[i] {
				seen[i] = true
				ids = append(ids, i)
			}
		}
	}
	pick(s.universal)
	pick(s.byTag[tag])
	for _, c := range classesOf(n) {
		pick(s.byClass[c])
	}
	if id, ok := attrOf(n, "id"); ok {
		pick(s.byID[id])
	}
	var matched []int
	for _, i := range ids {
		if matchesSelector(n, s.rules[i].sel) {
			matched = append(matched, i)
		}
	}
	sort.Slice(matched, func(a, b int) bool {
		ra, rb := s.rules[matched[a]], s.rules[matched[b]]
		if ra.sel.spec != rb.sel.spec {
			return ra.sel.spec < rb.sel.spec
		}
		return ra.order < rb.order
	})
	out := make([]declaration, 0, len(matched)*2)
	for _, i := range matched {
		out = append(out, s.rules[i].decls...)
	}
	return out
}

func (b *builder) styleOf(n *html.Node) *style {
	if n == nil || n.Type != html.ElementNode {
		return &style{scale: 1}
	}
	if s, ok := b.styles[n]; ok {
		return s
	}
	var s style
	s.scale = 1
	if p := n.Parent; p != nil && p.Type == html.ElementNode {
		ps := b.styleOf(p)
		s.bold = ps.bold
		s.italic = ps.italic
		s.smallCaps = ps.smallCaps
		s.underline = ps.underline
		s.strike = ps.strike
		s.code = ps.code
		s.pre = ps.pre
		s.scale = ps.scale
		s.color = ps.color
		s.background = ps.background
		s.align = ps.align
		s.href = ps.href
		s.rtl = ps.rtl
		s.footnote = ps.footnote
	}
	tag := strings.ToLower(n.Data)
	if tag == "a" {
		s.href, _ = attrOf(n, "href")
	}
	if v, ok := attrOf(n, "dir"); ok {
		s.rtl = strings.EqualFold(strings.TrimSpace(v), "rtl")
	}
	if isNoteRef(n) {
		s.footnote = true
	}
	if tag == "a" && strings.HasPrefix(strings.TrimSpace(s.href), "#") {
		if hasDescendantTag(n, "sup") || hasAncestorTag(n, "sup") {
			s.footnote = true
		}
	}
	base := s.scale
	applyUA(tag, &s)
	for _, d := range b.sheet.matching(n) {
		applyDeclaration(&s, d, base)
	}
	if v, ok := attrOf(n, "style"); ok {
		for _, d := range parseDeclarations(v) {
			applyDeclaration(&s, d, base)
		}
	}
	b.styles[n] = &s
	return &s
}

func isNoteRef(n *html.Node) bool {
	for _, a := range n.Attr {
		if a.Key == "role" && a.Namespace == "" && strings.EqualFold(strings.TrimSpace(a.Val), "doc-noteref") {
			return true
		}
		if a.Key == "epub:type" || a.Key == "type" && a.Namespace == "epub" {
			if hasToken(a.Val, "noteref") {
				return true
			}
		}
	}
	return false
}

func hasToken(s, tok string) bool {
	for _, f := range strings.Fields(s) {
		if f == tok {
			return true
		}
	}
	return false
}

func hasDescendantTag(n *html.Node, tag string) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && strings.EqualFold(c.Data, tag) {
			return true
		}
		if hasDescendantTag(c, tag) {
			return true
		}
	}
	return false
}

func hasAncestorTag(n *html.Node, tag string) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && strings.EqualFold(p.Data, tag) {
			return true
		}
	}
	return false
}

func applyUA(tag string, s *style) {
	switch tag {
	case "b", "strong":
		s.bold = true
	case "th":
		s.bold = true
		s.align = "center"
	case "i", "em", "cite", "dfn", "var", "address":
		s.italic = true
	case "u", "ins":
		s.underline = true
	case "s", "strike", "del":
		s.strike = true
	case "code", "kbd", "samp", "tt":
		s.code = true
	case "pre":
		s.code = true
		s.pre = true
	case "small":
		s.scale *= 0.85
	case "big":
		s.scale *= 1.2
	case "sup":
		s.sup = true
	case "sub":
		s.sub = true
	case "center":
		s.align = "center"
	case "h1":
		s.bold = true
		s.scale *= 2
	case "h2":
		s.bold = true
		s.scale *= 1.5
	case "h3":
		s.bold = true
		s.scale *= 1.17
	case "h4":
		s.bold = true
	case "h5":
		s.bold = true
		s.scale *= 0.83
	case "h6":
		s.bold = true
		s.scale *= 0.67
	}
}

func applyDeclaration(s *style, d declaration, base float32) {
	prop := strings.ToLower(strings.TrimSpace(d.prop))
	val := strings.TrimSpace(d.value)
	low := strings.ToLower(val)
	if i := strings.Index(low, "!important"); i >= 0 {
		low = strings.TrimSpace(low[:i])
		val = strings.TrimSpace(val[:i])
	}
	switch prop {
	case "display":
		switch low {
		case "none", "block", "inline", "list-item":
			s.display = low
		}
	case "font-weight":
		switch {
		case low == "bold", low == "bolder", low == "700", low == "800", low == "900":
			s.bold = true
		case low == "normal", low == "lighter":
			s.bold = false
		default:
			if n, err := strconv.Atoi(low); err == nil {
				s.bold = n >= 600
			}
		}
	case "font-style":
		switch low {
		case "italic", "oblique":
			s.italic = true
		case "normal":
			s.italic = false
		}
	case "font-variant":
		if strings.Contains(low, "small-caps") {
			s.smallCaps = true
		}
	case "text-decoration", "text-decoration-line":
		for _, part := range strings.Fields(low) {
			switch part {
			case "underline":
				s.underline = true
			case "line-through":
				s.strike = true
			}
		}
	case "background-color":
		switch low {
		case "", "transparent", "inherit", "initial", "none":
		default:
			s.background = val
		}
	case "text-align":
		switch low {
		case "left", "center", "right", "justify", "start", "end":
			if low == "start" {
				low = "left"
			} else if low == "end" {
				low = "right"
			}
			s.align = low
		}
	case "font-size":
		if f, ok := fontSizeScale(low); ok {
			s.scale = base * f
		}
	case "margin-left":
		if f, ok := lengthEm(low); ok {
			s.marginLeft = f
		}
	case "padding-left":
		if f, ok := lengthEm(low); ok {
			s.paddingLeft = f
		}
	case "text-indent":
		if f, ok := lengthEm(low); ok {
			s.firstLine = f
		}
	case "vertical-align":
		switch low {
		case "super":
			s.sup = true
			s.sub = false
		case "sub":
			s.sub = true
			s.sup = false
		}
	case "white-space":
		switch low {
		case "pre", "pre-wrap", "break-spaces":
			s.pre = true
		case "normal", "nowrap", "pre-line":
			s.pre = false
		}
	case "color":
		if low != "" && low != "inherit" && low != "currentcolor" {
			s.color = val
		}
	case "page-break-before", "break-before":
		s.breakBefore = low == "always" || low == "page"
	}
}

func fontSizeScale(v string) (float32, bool) {
	switch v {
	case "xx-small":
		return 0.6, true
	case "x-small":
		return 0.75, true
	case "small":
		return 0.83, true
	case "medium":
		return 1, true
	case "large":
		return 1.2, true
	case "x-large":
		return 1.5, true
	case "xx-large":
		return 2, true
	case "smaller":
		return 0.83, true
	case "larger":
		return 1.2, true
	}
	if strings.HasSuffix(v, "%") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 32)
		if err != nil {
			return 0, false
		}
		return float32(f / 100), true
	}
	if f, ok := lengthEm(v); ok {
		return f, true
	}
	return 0, false
}

func lengthEm(v string) (float32, bool) {
	units := []struct {
		suffix string
		factor float32
	}{
		{"rem", 1},
		{"px", 1.0 / 16},
		{"pt", 4.0 / 3 / 16},
		{"pc", 16.0 / 16},
		{"mm", 3.78 / 16},
		{"cm", 37.8 / 16},
		{"in", 96.0 / 16},
		{"em", 1},
	}
	for _, u := range units {
		if strings.HasSuffix(v, u.suffix) {
			f, err := strconv.ParseFloat(strings.TrimSuffix(v, u.suffix), 32)
			if err != nil {
				return 0, false
			}
			return float32(f) * u.factor, true
		}
	}
	if strings.HasSuffix(v, "%") {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 32)
	if err != nil {
		return 0, false
	}
	return float32(f), true
}

func parseDeclarations(s string) []declaration {
	var out []declaration
	for _, part := range splitTop(s, ';') {
		k, v, ok := strings.Cut(part, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		out = append(out, declaration{prop: k, value: strings.TrimSpace(v)})
	}
	return out
}

func splitTop(s string, sep byte) []string {
	var out []string
	depth := 0
	quote := byte(0)
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		default:
			if c == sep && depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

func stripComments(s string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, "/*")
		if i < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:i])
		j := strings.Index(s[i+2:], "*/")
		if j < 0 {
			break
		}
		s = s[i+2+j+2:]
	}
	return b.String()
}

func parseCSS(text string, sheet *stylesheet) {
	text = stripComments(text)
	for {
		open := strings.IndexByte(text, '{')
		semi := strings.IndexByte(text, ';')
		if semi >= 0 && (open < 0 || semi < open) {
			text = text[semi+1:]
			continue
		}
		if open < 0 {
			return
		}
		prelude := strings.TrimSpace(text[:open])
		rest := text[open+1:]
		depth := 1
		i := 0
		for ; i < len(rest); i++ {
			if rest[i] == '{' {
				depth++
			} else if rest[i] == '}' {
				depth--
				if depth == 0 {
					break
				}
			}
		}
		body := rest[:minInt(i, len(rest))]
		if i < len(rest) {
			text = rest[i+1:]
		} else {
			text = ""
		}
		if strings.HasPrefix(prelude, "@") {
			lower := strings.ToLower(strings.TrimSpace(prelude))
			if strings.HasPrefix(lower, "@media") {
				if mediaApplies(strings.TrimSpace(lower[len("@media"):])) {
					parseCSS(body, sheet)
				}
			}
			continue
		}
		sheet.add(prelude, parseDeclarations(body))
	}
}

func mediaApplies(cond string) bool {
	if cond == "" {
		return true
	}
	for _, q := range strings.Split(cond, ",") {
		q = strings.ToLower(strings.TrimSpace(q))
		if q == "" {
			continue
		}
		if strings.HasPrefix(q, "only ") {
			q = strings.TrimSpace(q[5:])
		}
		if strings.HasPrefix(q, "not ") {
			if strings.HasPrefix(strings.TrimSpace(q[4:]), "print") {
				return true
			}
			continue
		}
		if strings.HasPrefix(q, "print") {
			continue
		}
		return true
	}
	return false
}

func parseSelector(s string) (cssSelector, bool) {
	var sel cssSelector
	var cur strings.Builder
	pending := byte(0)
	flush := func() bool {
		tok := cur.String()
		cur.Reset()
		if tok == "" {
			return true
		}
		part, ok := parseCompound(tok)
		if !ok {
			return false
		}
		if len(sel.parts) > 0 {
			comb := pending
			if comb == 0 {
				comb = ' '
			}
			sel.combs = append(sel.combs, comb)
		}
		sel.parts = append(sel.parts, part)
		pending = ' '
		return true
	}
	bracket := 0
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			cur.WriteByte(c)
			if c == quote {
				quote = 0
			}
			continue
		}
		if bracket > 0 {
			if c == '\'' || c == '"' {
				quote = c
			}
			cur.WriteByte(c)
			if c == ']' {
				bracket--
			}
			continue
		}
		if c == '[' {
			bracket++
			cur.WriteByte(c)
			continue
		}
		switch c {
		case '\\':
			cur.WriteByte(c)
			i++
			if i >= len(s) {
				break
			}
			if isHex(s[i]) {
				n := 0
				for i < len(s) && n < 6 && isHex(s[i]) {
					cur.WriteByte(s[i])
					i++
					n++
				}
				if i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n') {
					cur.WriteByte(s[i])
				} else {
					i--
				}
			} else {
				cur.WriteByte(s[i])
			}
		case ' ', '\t', '\n', '\r', '\f':
			if cur.Len() > 0 {
				if !flush() {
					return sel, false
				}
			}
		case '>', '+':
			if cur.Len() > 0 {
				if !flush() {
					return sel, false
				}
			}
			pending = c
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		if !flush() {
			return sel, false
		}
	}
	if len(sel.parts) == 0 {
		return sel, false
	}
	sel.spec = specificity(sel)
	return sel, true
}

func parseCompound(tok string) (selPart, bool) {
	var part selPart
	i := 0
	start := i
	for i < len(tok) && !isCompoundDelim(tok[i]) {
		i++
	}
	tag := tok[:i]
	if tag == "*" {
		part.universal = true
	} else if tag != "" {
		for j := 0; j < len(tag); j++ {
			c := tag[j]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '\\' || c >= 0x80) {
				return part, false
			}
		}
		part.tag = strings.ToLower(unescapeCSS(tag))
	}
	for i < len(tok) {
		c := tok[i]
		switch c {
		case '.', '#':
			i++
			start = i
			for i < len(tok) && !isCompoundDelim(tok[i]) {
				i++
			}
			if start == i {
				return part, false
			}
			name := unescapeCSS(tok[start:i])
			if c == '.' {
				part.classes = append(part.classes, name)
			} else {
				part.id = name
			}
		case ':':
			if i+1 < len(tok) && tok[i+1] == ':' {
				return part, false
			}
			i++
			start = i
			for i < len(tok) && (tok[i] >= 'a' && tok[i] <= 'z' || tok[i] == '-') {
				i++
			}
			name := tok[start:i]
			p := pseudo{name: name}
			if i < len(tok) && tok[i] == '(' {
				end := strings.IndexByte(tok[i:], ')')
				if end < 0 {
					return part, false
				}
				arg := strings.TrimSpace(tok[i+1 : i+end])
				i += end + 1
				n, err := strconv.Atoi(arg)
				if err != nil {
					return part, false
				}
				p.n = n
			}
			switch name {
			case "first-child", "last-child", "first-of-type", "last-of-type", "only-child", "only-of-type":
			case "nth-child", "nth-of-type":
				if p.n <= 0 {
					return part, false
				}
			default:
				return part, false
			}
			part.pseudos = append(part.pseudos, p)
		case '[':
			end := i + 1
			depth := 1
			q := byte(0)
			for ; end < len(tok); end++ {
				cc := tok[end]
				if q != 0 {
					if cc == q {
						q = 0
					}
					continue
				}
				if cc == '\'' || cc == '"' {
					q = cc
					continue
				}
				if cc == '[' {
					depth++
				}
				if cc == ']' {
					depth--
					if depth == 0 {
						break
					}
				}
			}
			if end >= len(tok) {
				return part, false
			}
			a, ok := parseAttrSelector(tok[i+1 : end])
			if !ok {
				return part, false
			}
			part.attrs = append(part.attrs, a)
			i = end + 1
		default:
			return part, false
		}
	}
	return part, true
}

func isCompoundDelim(c byte) bool {
	return c == '.' || c == '#' || c == ':' || c == '['
}

func specificity(sel cssSelector) int {
	ids, cls, tags := 0, 0, 0
	for _, p := range sel.parts {
		if p.id != "" {
			ids++
		}
		cls += len(p.classes) + len(p.attrs) + len(p.pseudos)
		if p.tag != "" {
			tags++
		}
	}
	return ids*10000 + cls*100 + tags
}

func matchesSelector(n *html.Node, sel cssSelector) bool {
	if n == nil || len(sel.parts) == 0 {
		return false
	}
	last := len(sel.parts) - 1
	if !matchPart(n, sel.parts[last]) {
		return false
	}
	return matchAncestors(n, sel, last)
}

func matchAncestors(n *html.Node, sel cssSelector, idx int) bool {
	if idx == 0 {
		return true
	}
	comb := sel.combs[idx-1]
	prev := sel.parts[idx-1]
	switch comb {
	case '>':
		p := parentElement(n)
		return p != nil && matchPart(p, prev) && matchAncestors(p, sel, idx-1)
	case '+':
		s := previousElement(n)
		return s != nil && matchPart(s, prev) && matchAncestors(s, sel, idx-1)
	default:
		for a := parentElement(n); a != nil; a = parentElement(a) {
			if matchPart(a, prev) && matchAncestors(a, sel, idx-1) {
				return true
			}
		}
		return false
	}
}

func matchPart(n *html.Node, p selPart) bool {
	if n == nil || n.Type != html.ElementNode {
		return false
	}
	if p.tag != "" && p.tag != strings.ToLower(n.Data) {
		return false
	}
	if p.id != "" {
		id, ok := attrOf(n, "id")
		if !ok || id != p.id {
			return false
		}
	}
	if len(p.classes) > 0 {
		have := classesOf(n)
		for _, want := range p.classes {
			found := false
			for _, c := range have {
				if c == want {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	}
	for _, a := range p.attrs {
		if !matchAttr(n, a) {
			return false
		}
	}
	for _, ps := range p.pseudos {
		if !matchPseudo(n, ps) {
			return false
		}
	}
	return true
}

func parseAttrSelector(content string) (attrSel, bool) {
	content = strings.TrimSpace(content)
	var a attrSel
	idx := -1
	if j := strings.Index(content, "~="); j >= 0 {
		a.op = "~="
		idx = j
	} else if j := strings.IndexByte(content, '='); j >= 0 {
		if j > 0 {
			switch content[j-1] {
			case '^', '$', '*', '|', '!':
				return a, false
			}
		}
		a.op = "="
		idx = j
	}
	var name, val string
	if idx >= 0 {
		name = content[:idx]
		val = content[idx+len(a.op):]
	} else {
		name = content
	}
	name = strings.TrimSpace(name)
	if k := strings.LastIndexByte(name, '|'); k >= 0 {
		name = name[k+1:]
	}
	a.name = strings.TrimSpace(unescapeCSS(name))
	if a.name == "" {
		return a, false
	}
	val = strings.TrimSpace(val)
	if len(val) >= 2 {
		if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
			val = val[1 : len(val)-1]
		}
	}
	a.value = unescapeCSS(val)
	return a, true
}

func localAttrName(a html.Attribute) string {
	k := a.Key
	if i := strings.IndexByte(k, ':'); i >= 0 {
		k = k[i+1:]
	}
	return k
}

func matchAttr(n *html.Node, a attrSel) bool {
	for _, at := range n.Attr {
		if localAttrName(at) != a.name {
			continue
		}
		switch a.op {
		case "":
			return true
		case "=":
			if at.Val == a.value {
				return true
			}
		case "~=":
			for _, tok := range strings.Fields(at.Val) {
				if tok == a.value {
					return true
				}
			}
		}
	}
	return false
}

func matchPseudo(n *html.Node, p pseudo) bool {
	parent := parentElement(n)
	if parent == nil {
		return false
	}
	switch p.name {
	case "first-child":
		return previousElement(n) == nil
	case "last-child":
		return nextElement(n) == nil
	case "only-child":
		return previousElement(n) == nil && nextElement(n) == nil
	case "first-of-type":
		return !hasSiblingOfType(n, -1)
	case "last-of-type":
		return !hasSiblingOfType(n, 1)
	case "only-of-type":
		return !hasSiblingOfType(n, -1) && !hasSiblingOfType(n, 1)
	case "nth-child":
		idx := 0
		for c := parent.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			idx++
			if c == n {
				return idx == p.n
			}
		}
		return false
	case "nth-of-type":
		idx := 0
		tag := strings.ToLower(n.Data)
		for c := parent.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || strings.ToLower(c.Data) != tag {
				continue
			}
			idx++
			if c == n {
				return idx == p.n
			}
		}
		return false
	}
	return false
}

func hasSiblingOfType(n *html.Node, dir int) bool {
	tag := strings.ToLower(n.Data)
	for c := sibling(n, dir); c != nil; c = sibling(c, dir) {
		if c.Type == html.ElementNode && strings.ToLower(c.Data) == tag {
			return true
		}
	}
	return false
}

func sibling(n *html.Node, dir int) *html.Node {
	if dir < 0 {
		return n.PrevSibling
	}
	return n.NextSibling
}

func parentElement(n *html.Node) *html.Node {
	if n == nil {
		return nil
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == html.ElementNode {
			return p
		}
	}
	return nil
}

func previousElement(n *html.Node) *html.Node {
	for c := n.PrevSibling; c != nil; c = c.PrevSibling {
		if c.Type == html.ElementNode {
			return c
		}
	}
	return nil
}

func nextElement(n *html.Node) *html.Node {
	for c := n.NextSibling; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			return c
		}
	}
	return nil
}

func attrOf(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func attrNS(n *html.Node, ns, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key && (ns == "" || a.Namespace == ns) {
			return a.Val, true
		}
	}
	return "", false
}

func classesOf(n *html.Node) []string {
	v, ok := attrOf(n, "class")
	if !ok || v == "" {
		return nil
	}
	return strings.Fields(v)
}

func unescapeCSS(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		i++
		j := i
		for j < len(s) && j < i+6 && isHex(s[j]) {
			j++
		}
		if j > i {
			if v, err := strconv.ParseInt(s[i:j], 16, 32); err == nil && v > 0 && v <= 0x10FFFF {
				b.WriteRune(rune(v))
				if j < len(s) && s[j] == ' ' {
					j++
				}
				i = j - 1
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func cssEscape(s string) string {
	const hex = "0123456789abcdef"
	var b strings.Builder
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || r == '-' || r >= 0x80:
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			if i == 0 {
				b.WriteByte('\\')
				b.WriteByte(hex[r>>4])
				b.WriteByte(hex[r&0xF])
				b.WriteByte(' ')
			} else {
				b.WriteRune(r)
			}
		default:
			b.WriteByte('\\')
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
