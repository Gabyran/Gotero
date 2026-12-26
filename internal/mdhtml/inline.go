package mdhtml

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type delim struct {
	node     *html.Node
	ch       byte
	length   int
	canOpen  bool
	canClose bool
	dead     bool
}

type inlineParser struct {
	st     *state
	parent *html.Node
	s      string
	i      int
	buf    strings.Builder
	delims []*delim
}

func (r *renderer) inline(parent *html.Node, text string) {
	p := &inlineParser{st: r.st, parent: parent, s: text}
	p.run()
}

func (p *inlineParser) run() {
	s := p.s
	for p.i < len(s) {
		c := s[p.i]
		switch c {
		case '\\':
			if p.st.opts.Math && p.i+1 < len(s) {
				if s[p.i+1] == '(' && p.bracketMath("\\)", "math-inline") {
					continue
				}
				if s[p.i+1] == '[' && p.bracketMath("\\]", "math-block") {
					continue
				}
			}
			if p.i+1 < len(s) && isASCIIPunct(s[p.i+1]) {
				p.flush()
				p.addText(string(s[p.i+1]))
				p.i += 2
				continue
			}
			p.buf.WriteByte(c)
			p.i++
		case '`':
			if !p.codeSpan() {
				n := 0
				for p.i+n < len(s) && s[p.i+n] == '`' {
					n++
				}
				p.buf.WriteString(strings.Repeat("`", n))
				p.i += n
			}
		case '$':
			if !p.mathSpan() {
				p.buf.WriteByte(c)
				p.i++
			}
		case '<':
			if !p.angle() {
				p.buf.WriteByte(c)
				p.i++
			}
		case '&':
			if !p.entity() {
				p.buf.WriteByte(c)
				p.i++
			}
		case '!':
			if strings.HasPrefix(s[p.i:], "![") && p.image() {
				continue
			}
			p.buf.WriteByte(c)
			p.i++
		case '[':
			if p.linkOrRef() {
				continue
			}
			p.buf.WriteByte(c)
			p.i++
		case '*', '_', '~':
			p.delimiterRun(c)
		case '=':
			if strings.HasPrefix(s[p.i:], "==") {
				p.delimiterRun(c)
				continue
			}
			p.buf.WriteByte(c)
			p.i++
		case '\n':
			p.lineBreak()
		default:
			p.buf.WriteByte(c)
			p.i++
		}
	}
	p.flush()
	processEmphasis(p.parent, p.delims)
}

func (p *inlineParser) flush() {
	if p.buf.Len() == 0 {
		return
	}
	p.parent.AppendChild(&html.Node{Type: html.TextNode, Data: p.buf.String()})
	p.buf.Reset()
}

func (p *inlineParser) addText(s string) {
	if s == "" {
		return
	}
	if last := p.parent.LastChild; last != nil && last.Type == html.TextNode {
		last.Data += s
		return
	}
	p.parent.AppendChild(&html.Node{Type: html.TextNode, Data: s})
}

func (p *inlineParser) codeSpan() bool {
	s := p.s
	n := 0
	for p.i+n < len(s) && s[p.i+n] == '`' {
		n++
	}
	j := p.i + n
	for j < len(s) {
		if s[j] != '`' {
			j++
			continue
		}
		k := 0
		for j+k < len(s) && s[j+k] == '`' {
			k++
		}
		if k == n {
			content := s[p.i+n : j]
			content = strings.ReplaceAll(content, "\n", " ")
			if len(content) >= 2 && strings.HasPrefix(content, " ") && strings.HasSuffix(content, " ") && strings.TrimSpace(content) != "" {
				content = content[1 : len(content)-1]
			}
			p.flush()
			code := element("code")
			code.AppendChild(&html.Node{Type: html.TextNode, Data: content})
			p.parent.AppendChild(code)
			p.i = j + k
			return true
		}
		j += k
	}
	return false
}

func (p *inlineParser) bracketMath(closeDelim, class string) bool {
	s := p.s
	rest := s[p.i+2:]
	searchFrom := 0
	for searchFrom < len(rest) {
		rel := strings.Index(rest[searchFrom:], closeDelim)
		if rel < 0 {
			return false
		}
		idx := searchFrom + rel
		bs := 0
		for j := idx - 1; j >= 0 && rest[j] == '\\'; j-- {
			bs++
		}
		if bs%2 == 1 {
			searchFrom = idx + 1
			continue
		}
		content := strings.TrimSpace(rest[:idx])
		if content == "" {
			return false
		}
		p.flush()
		span := element("span", "class", class)
		span.AppendChild(&html.Node{Type: html.TextNode, Data: content})
		p.parent.AppendChild(span)
		p.i += 2 + idx + len(closeDelim)
		return true
	}
	return false
}

func (p *inlineParser) mathSpan() bool {
	s := p.s
	if strings.HasPrefix(s[p.i:], "$$") {
		rest := s[p.i+2:]
		idx := strings.Index(rest, "$$")
		if idx < 0 {
			return false
		}
		content := strings.ReplaceAll(rest[:idx], "\n", " ")
		if p.st.opts.Math {
			content = strings.TrimSpace(content)
			if content == "" {
				return false
			}
			p.flush()
			span := element("span", "class", "math-block")
			span.AppendChild(&html.Node{Type: html.TextNode, Data: content})
			p.parent.AppendChild(span)
			p.i += 2 + idx + 2
			return true
		}
		p.flush()
		code := element("code")
		code.AppendChild(&html.Node{Type: html.TextNode, Data: content})
		p.parent.AppendChild(code)
		p.i += 2 + idx + 2
		return true
	}
	rest := s[p.i+1:]
	if rest == "" || rest[0] == ' ' || rest[0] == '\n' {
		return false
	}
	for k := 0; k < len(rest); k++ {
		if rest[k] == '\\' {
			k++
			continue
		}
		if rest[k] == '$' {
			if k == 0 || rest[k-1] == ' ' || rest[k-1] == '\n' || rest[k-1] == '\t' {
				continue
			}
			p.flush()
			var el *html.Node
			if p.st.opts.Math {
				el = element("span", "class", "math-inline")
			} else {
				el = element("code")
			}
			el.AppendChild(&html.Node{Type: html.TextNode, Data: rest[:k]})
			p.parent.AppendChild(el)
			p.i += 1 + k + 1
			return true
		}
	}
	return false
}

func (p *inlineParser) angle() bool {
	s := p.s
	if strings.HasPrefix(s[p.i:], "<!--") {
		if end := strings.Index(s[p.i:], "-->"); end >= 0 {
			return p.rawHTML(s[p.i : p.i+end+3])
		}
		return false
	}
	end := strings.IndexByte(s[p.i:], '>')
	if end < 0 {
		return false
	}
	inner := s[p.i+1 : p.i+end]
	if strings.ContainsAny(inner, " \n\t") && !strings.HasPrefix(inner, "/") {
		if !strings.Contains(inner, "=") {
			return false
		}
	}
	if isAutolink(inner) {
		p.flush()
		href := inner
		if isEmailAutolink(inner) {
			href = "mailto:" + inner
		}
		a := element("a", "href", normalizeURL(href))
		a.AppendChild(&html.Node{Type: html.TextNode, Data: inner})
		p.parent.AppendChild(a)
		p.i += end + 1
		return true
	}
	if isHTMLTag(inner) {
		snippet := s[p.i : p.i+end+1]
		if name, ok := tagName(inner); ok {
			low := strings.ToLower(snippet)
			if !strings.HasPrefix(low, "</") && !strings.HasSuffix(strings.TrimSpace(snippet), "/>") && !voidTags[name] {
				closing := "</" + name + ">"
				if idx := strings.Index(strings.ToLower(s[p.i+end+1:]), closing); idx >= 0 {
					snippet = s[p.i : p.i+end+1+idx+len(closing)]
				}
			}
		}
		return p.rawHTML(snippet)
	}
	return false
}

var voidTags = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true,
	"img": true, "input": true, "link": true, "meta": true, "param": true,
	"source": true, "track": true, "wbr": true,
}

func tagName(inner string) (string, bool) {
	inner = strings.TrimSpace(inner)
	if strings.HasPrefix(inner, "/") {
		return "", false
	}
	if inner == "" {
		return "", false
	}
	n := 0
	for n < len(inner) {
		c := inner[n]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' {
			n++
			continue
		}
		break
	}
	if n == 0 {
		return "", false
	}
	return strings.ToLower(inner[:n]), true
}

func isAutolink(inner string) bool {
	if isEmailAutolink(inner) {
		return true
	}
	idx := strings.IndexByte(inner, ':')
	if idx < 2 || idx > 32 {
		return false
	}
	scheme := inner[:idx]
	for i, r := range scheme {
		if i == 0 {
			if !unicode.IsLetter(r) {
				return false
			}
			continue
		}
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

func isEmailAutolink(inner string) bool {
	if strings.ContainsAny(inner, " \t\n") {
		return false
	}
	at := strings.IndexByte(inner, '@')
	if at <= 0 || at == len(inner)-1 {
		return false
	}
	host := inner[at+1:]
	if !strings.Contains(host, ".") {
		return false
	}
	return true
}

func isHTMLTag(inner string) bool {
	if inner == "" {
		return false
	}
	if strings.HasPrefix(inner, "/") {
		inner = inner[1:]
	}
	if inner == "" || inner[0] == '!' || inner[0] == '?' {
		return false
	}
	n := 0
	for n < len(inner) {
		c := inner[n]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' {
			n++
			continue
		}
		break
	}
	if n == 0 {
		return false
	}
	rest := inner[n:]
	if rest == "" {
		return true
	}
	switch rest[0] {
	case ' ', '\t', '\n', '\r', '>', '/', '=':
		return true
	}
	return false
}

func (p *inlineParser) rawHTML(snippet string) bool {
	nodes, err := html.ParseFragment(strings.NewReader(snippet), &html.Node{
		Type:     html.ElementNode,
		Data:     "body",
		DataAtom: atom.Body,
	})
	if err != nil {
		return false
	}
	p.flush()
	for _, n := range nodes {
		if !cleanInlineHTML(n) {
			continue
		}
		p.parent.AppendChild(n)
	}
	p.i += len(snippet)
	return true
}

func cleanInlineHTML(n *html.Node) bool {
	if n.Type == html.ElementNode {
		tag := strings.ToLower(n.Data)
		if tag == "script" || tag == "style" {
			return false
		}
	}
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if !cleanInlineHTML(c) {
			n.RemoveChild(c)
		}
		c = next
	}
	return true
}

func (p *inlineParser) entity() bool {
	s := p.s
	end := strings.IndexByte(s[p.i:], ';')
	if end < 2 || end > 32 {
		return false
	}
	raw := s[p.i : p.i+end+1]
	dec := html.UnescapeString(raw)
	if dec == raw {
		return false
	}
	p.buf.WriteString(dec)
	p.i += end + 1
	return true
}

func (p *inlineParser) image() bool {
	label, dest, title, end, ok := p.parseLink(p.i + 1)
	if !ok {
		return false
	}
	p.flush()
	alt := plainText(label)
	raw := html.UnescapeString(dest)
	src := raw
	if p.st.opts.ResolveImage != nil && !isRemoteURL(src) {
		if resolved, w, h, found := p.st.opts.ResolveImage(src); found {
			src = resolved
			img := element("img", "src", normalizeURL(src), "alt", alt)
			if title != "" {
				img.Attr = append(img.Attr, html.Attribute{Key: "title", Val: title})
			}
			if w > 0 {
				img.Attr = append(img.Attr, html.Attribute{Key: "width", Val: itoa(w)})
			}
			if h > 0 {
				img.Attr = append(img.Attr, html.Attribute{Key: "height", Val: itoa(h)})
			}
			p.parent.AppendChild(img)
			p.i = end
			return true
		}
		if !strings.HasPrefix(src, "data:") && !strings.HasPrefix(src, "#") {
			p.addText("［图片：" + alt + "］")
			p.i = end
			return true
		}
	}
	img := element("img", "src", normalizeURL(src), "alt", alt)
	if title != "" {
		img.Attr = append(img.Attr, html.Attribute{Key: "title", Val: title})
	}
	p.parent.AppendChild(img)
	p.i = end
	return true
}

func isRemoteURL(src string) bool {
	low := strings.ToLower(src)
	for _, p := range []string{"http://", "https://", "data:", "mailto:", "//"} {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	return false
}

func (p *inlineParser) linkOrRef() bool {
	s := p.s
	if strings.HasPrefix(s[p.i:], "[^") {
		if end := strings.IndexByte(s[p.i:], ']'); end > 2 {
			label := normalizeLabel(s[p.i+2 : p.i+end])
			if _, ok := p.st.footDefs[label]; ok {
				p.flush()
				num := p.st.footNumber(label)
				a := element("a", "href", "#fn-"+itoa(num), "role", "doc-noteref")
				sup := element("sup")
				sup.AppendChild(&html.Node{Type: html.TextNode, Data: itoa(num)})
				a.AppendChild(sup)
				p.parent.AppendChild(a)
				p.i += end + 1
				return true
			}
		}
	}
	if strings.HasPrefix(s[p.i:], "[[") {
		if end := strings.Index(s[p.i:], "]]"); end > 2 {
			inner := s[p.i+2 : p.i+end]
			target, alias := inner, inner
			if k := strings.IndexByte(inner, '|'); k >= 0 {
				target, alias = inner[:k], inner[k+1:]
			}
			p.flush()
			a := element("a", "href", "#"+slugify(target))
			a.AppendChild(&html.Node{Type: html.TextNode, Data: strings.TrimSpace(alias)})
			p.parent.AppendChild(a)
			p.i += end + 2
			return true
		}
	}
	label, dest, title, end, ok := p.parseLink(p.i)
	if !ok {
		return false
	}
	container := &html.Node{Type: html.DocumentNode}
	sub := &inlineParser{st: p.st, parent: container, s: label}
	sub.run()
	if hasLink(container) {
		return false
	}
	p.flush()
	a := element("a", "href", normalizeURL(html.UnescapeString(dest)))
	if title != "" {
		a.Attr = append(a.Attr, html.Attribute{Key: "title", Val: title})
	}
	for c := container.FirstChild; c != nil; {
		next := c.NextSibling
		container.RemoveChild(c)
		a.AppendChild(c)
		c = next
	}
	p.parent.AppendChild(a)
	p.i = end
	return true
}

func hasLink(n *html.Node) bool {
	if n.Type == html.ElementNode && n.Data == "a" {
		return true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if hasLink(c) {
			return true
		}
	}
	return false
}

func (p *inlineParser) parseLink(at int) (label, dest, title string, end int, ok bool) {
	s := p.s
	if at >= len(s) || s[at] != '[' {
		return "", "", "", 0, false
	}
	close, ok := p.labelEnd(at)
	if !ok {
		return "", "", "", 0, false
	}
	label = s[at+1 : close]
	rest := close + 1
	if rest < len(s) && s[rest] == '(' {
		dest, title, next, ok := parseDest(s, rest)
		if ok {
			return label, dest, title, next, true
		}
	}
	if rest < len(s) && s[rest] == '[' {
		if e := strings.IndexByte(s[rest:], ']'); e > 0 {
			refLabel := s[rest+1 : rest+e]
			if strings.TrimSpace(refLabel) == "" {
				refLabel = label
			}
			if ref, found := p.st.refs[normalizeLabel(unescapeLabel(refLabel))]; found {
				return label, ref.dest, ref.title, rest + e + 1, true
			}
			return "", "", "", 0, false
		}
	}
	if ref, found := p.st.refs[normalizeLabel(unescapeLabel(label))]; found {
		return label, ref.dest, ref.title, close + 1, true
	}
	return "", "", "", 0, false
}

func parseDest(s string, at int) (string, string, int, bool) {
	i := at + 1
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n') {
		i++
	}
	var dest strings.Builder
	if i < len(s) && s[i] == '<' {
		i++
		for i < len(s) && s[i] != '>' {
			if s[i] == '\n' {
				return "", "", 0, false
			}
			if s[i] == '\\' && i+1 < len(s) {
				dest.WriteByte(s[i+1])
				i += 2
				continue
			}
			dest.WriteByte(s[i])
			i++
		}
		if i >= len(s) {
			return "", "", 0, false
		}
		i++
	} else {
		depth := 0
		for i < len(s) {
			c := s[i]
			if c == '\\' && i+1 < len(s) {
				if isASCIIPunct(s[i+1]) {
					dest.WriteByte(s[i+1])
					i += 2
					continue
				}
				dest.WriteByte(c)
				i++
				continue
			}
			if c == '(' {
				depth++
			} else if c == ')' {
				if depth == 0 {
					break
				}
				depth--
			} else if c == ' ' || c == '\t' || c == '\n' {
				break
			}
			dest.WriteByte(c)
			i++
		}
	}
	var title string
	j := i
	for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n') {
		j++
	}
	if j < len(s) && (s[j] == '"' || s[j] == '\'' || s[j] == '(') {
		open := s[j]
		closeCh := open
		if open == '(' {
			closeCh = ')'
		}
		j++
		var tb strings.Builder
		for j < len(s) && s[j] != closeCh {
			if s[j] == '\\' && j+1 < len(s) {
				tb.WriteByte(s[j+1])
				j += 2
				continue
			}
			tb.WriteByte(s[j])
			j++
		}
		if j < len(s) {
			title = html.UnescapeString(tb.String())
			j++
			for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n') {
				j++
			}
		}
	}
	if j >= len(s) || s[j] != ')' {
		return "", "", 0, false
	}
	return dest.String(), title, j + 1, true
}

func (p *inlineParser) delimiterRun(c byte) {
	s := p.s
	n := 0
	for p.i+n < len(s) && s[p.i+n] == c {
		n++
	}
	if (c == '~' || c == '=') && n < 2 {
		p.buf.WriteString(strings.Repeat(string(c), n))
		p.i += n
		return
	}
	before := ' '
	if p.i > 0 {
		before, _ = utf8.DecodeLastRuneInString(s[:p.i])
	}
	after := ' '
	if p.i+n < len(s) {
		after, _ = utf8.DecodeRuneInString(s[p.i+n:])
	}
	left := !isSpaceRune(after) && (!isPunctRune(after) || isSpaceRune(before) || isPunctRune(before))
	right := !isSpaceRune(before) && (!isPunctRune(before) || isSpaceRune(after) || isPunctRune(after))
	var canOpen, canClose bool
	if c == '_' {
		canOpen = left && (!right || isPunctRune(before))
		canClose = right && (!left || isPunctRune(after))
	} else {
		canOpen = left
		canClose = right
	}
	p.flush()
	text := strings.Repeat(string(c), n)
	node := &html.Node{Type: html.TextNode, Data: text}
	p.parent.AppendChild(node)
	p.delims = append(p.delims, &delim{node: node, ch: c, length: n, canOpen: canOpen, canClose: canClose})
	p.i += n
}

func (p *inlineParser) lineBreak() {
	hard := false
	if p.buf.Len() >= 2 {
		v := p.buf.String()
		if strings.HasSuffix(v, "  ") {
			trimmed := strings.TrimRight(v, " ")
			p.buf.Reset()
			p.buf.WriteString(trimmed)
			hard = true
		}
	}
	if !hard {
		if v := p.buf.String(); strings.HasSuffix(v, "\\") {
			p.buf.Reset()
			p.buf.WriteString(strings.TrimSuffix(v, "\\"))
			hard = true
		}
	}
	if !hard {
		text := p.buf.String()
		p.buf.Reset()
		p.buf.WriteString(strings.TrimRight(text, " \t"))
	}
	p.flush()
	if hard {
		p.parent.AppendChild(element("br"))
		p.addText("\n")
	} else {
		p.addText("\n")
	}
	p.i++
}

func processEmphasis(parent *html.Node, ds []*delim) {
	for i := 0; i < len(ds); i++ {
		c := ds[i]
		if c.dead || !c.canClose {
			continue
		}
		for {
			if c.dead || c.length == 0 {
				break
			}
			if !processCloser(parent, ds, i) {
				break
			}
		}
	}
}

func processCloser(parent *html.Node, ds []*delim, i int) bool {
	c := ds[i]
	{
		if c.dead || !c.canClose {
			return false
		}
		var o *delim
		oi := -1
		for j := i - 1; j >= 0; j-- {
			d := ds[j]
			if d.dead || d.ch != c.ch || !d.canOpen {
				continue
			}
			if (d.canClose || c.canOpen) && (d.length+c.length)%3 == 0 && (d.length%3 != 0 || c.length%3 != 0) {
				continue
			}
			o, oi = d, j
			break
		}
		if o == nil {
			return false
		}
		use := 1
		if o.length >= 2 && c.length >= 2 {
			use = 2
		}
		if c.ch == '~' || c.ch == '=' {
			use = 2
		}
		if use > o.length || use > c.length {
			return false
		}
		tag := "em"
		if use == 2 {
			tag = "strong"
		}
		switch c.ch {
		case '~':
			tag = "del"
		case '=':
			tag = "mark"
		}
		el := element(tag)
		node := o.node.NextSibling
		for node != nil && node != c.node {
			next := node.NextSibling
			parent.RemoveChild(node)
			el.AppendChild(node)
			node = next
		}
		parent.InsertBefore(el, c.node)
		for j := oi + 1; j < i; j++ {
			ds[j].dead = true
		}
		o.length -= use
		c.length -= use
		o.node.Data = strings.Repeat(string(o.ch), o.length)
		c.node.Data = strings.Repeat(string(c.ch), c.length)
		if o.length == 0 {
			parent.RemoveChild(o.node)
			o.dead = true
		}
		if c.length == 0 {
			parent.RemoveChild(c.node)
			c.dead = true
		}
		return true
	}
}

func (p *inlineParser) labelEnd(at int) (int, bool) {
	s := p.s
	depth := 1
	for i := at + 1; i < len(s); {
		switch s[i] {
		case '\\':
			i += 2
		case '`':
			n := 0
			for i+n < len(s) && s[i+n] == '`' {
				n++
			}
			j := i + n
			found := false
			for j < len(s) {
				if s[j] != '`' {
					j++
					continue
				}
				k := 0
				for j+k < len(s) && s[j+k] == '`' {
					k++
				}
				if k == n {
					i = j + k
					found = true
					break
				}
				j += k
			}
			if !found {
				i += n
			}
		case '<':
			if end := strings.IndexByte(s[i:], '>'); end >= 0 {
				inner := s[i+1 : i+end]
				if isAutolink(inner) || isHTMLTag(inner) || strings.HasPrefix(inner, "!--") {
					i += end + 1
					continue
				}
			}
			i++
		case '[':
			depth++
			i++
		case ']':
			depth--
			if depth == 0 {
				return i, true
			}
			i++
		default:
			i++
		}
	}
	return 0, false
}

func normalizeURL(s string) string {
	if s == "" || strings.HasPrefix(s, "#") {
		return s
	}
	u, err := url.Parse(s)
	if err != nil {
		return escapeURL(s)
	}
	return u.String()
}

func escapeURL(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			b.WriteByte(c)
			continue
		}
		switch c {
		case ' ', '"', '<', '>', '\\', '`', '[', ']', '{', '}', '|', '^':
			b.WriteString("%" + hexByte(c))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func hexByte(c byte) string {
	const digits = "0123456789ABCDEF"
	return string([]byte{digits[c>>4], digits[c&0xF]})
}

func element(tag string, attrs ...string) *html.Node {
	n := &html.Node{Type: html.ElementNode, Data: tag}
	if a := atom.Lookup([]byte(tag)); a != 0 {
		n.DataAtom = a
	}
	for i := 0; i+1 < len(attrs); i += 2 {
		n.Attr = append(n.Attr, html.Attribute{Key: attrs[i], Val: attrs[i+1]})
	}
	return n
}

func isSpaceRune(r rune) bool {
	return unicode.IsSpace(r)
}

func isPunctRune(r rune) bool {
	if strings.ContainsRune("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", r) {
		return true
	}
	return unicode.IsPunct(r)
}

func isASCIIPunct(c byte) bool {
	return strings.IndexByte("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", c) >= 0
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
