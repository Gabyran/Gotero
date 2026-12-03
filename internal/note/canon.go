package note

import (
	"sort"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/unicode/norm"
)

type seg struct {
	text  string
	marks string
	atom  bool
}

type canon struct {
	out  []string
	head string
	segs []seg
	open bool
	pre  int
}

func Canon(s string) string {
	nodes, attrs, _ := unwrap(s)
	var c canon
	for _, n := range nodes {
		c.block(n, "")
	}
	c.flush()
	var head []string
	for _, a := range attrs {
		head = append(head, a.Key+"="+a.Val)
	}
	sort.Strings(head)
	return norm.NFC.String(strings.Join(head, " ") + "\n" + strings.Join(c.out, "\n"))
}

func (c *canon) begin(head string) {
	c.flush()
	c.head, c.open = head, true
}

func (c *canon) flush() {
	if !c.open {
		return
	}
	segs := c.segs
	if c.pre == 0 {
		segs = tidy(segs)
	}
	var b strings.Builder
	b.WriteString(c.head + "|")
	for _, s := range segs {
		if s.atom {
			b.WriteString("{" + s.text + "}")
		} else {
			b.WriteString("[" + s.marks + "]" + s.text)
		}
	}
	c.out = append(c.out, b.String())
	c.head, c.segs, c.open = "", nil, false
}

func tidy(segs []seg) []seg {
	var out []seg
	for _, s := range segs {
		if s.atom {
			if s.text == "br" && len(out) > 0 && !out[len(out)-1].atom {
				out[len(out)-1].text = strings.TrimRight(out[len(out)-1].text, " ")
			}
			out = append(out, s)
			continue
		}
		if len(out) > 0 {
			last := &out[len(out)-1]
			if last.atom && last.text == "br" || !last.atom && strings.HasSuffix(last.text, " ") {
				s.text = strings.TrimLeft(s.text, " ")
			}
		} else {
			s.text = strings.TrimLeft(s.text, " ")
		}
		if s.text == "" {
			continue
		}
		if len(out) > 0 && !out[len(out)-1].atom && out[len(out)-1].marks == s.marks {
			out[len(out)-1].text += s.text
			continue
		}
		out = append(out, s)
	}
	for len(out) > 0 && !out[len(out)-1].atom {
		last := &out[len(out)-1]
		last.text = strings.TrimRight(last.text, " ")
		if last.text != "" {
			break
		}
		out = out[:len(out)-1]
	}
	var keep []seg
	for _, s := range out {
		if s.atom || s.text != "" {
			keep = append(keep, s)
		}
	}
	return keep
}

func (c *canon) block(n *xhtml.Node, ctx string) {
	switch n.Type {
	case xhtml.TextNode:
		if !c.open && blank(n.Data) {
			return
		}
	case xhtml.ElementNode:
	default:
		return
	}
	if n.Type == xhtml.TextNode || inlineTag(n) {
		if !c.open {
			c.begin(ctx + "p")
		}
		c.inline(n, nil)
		return
	}
	switch n.DataAtom {
	case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		c.begin(ctx + n.Data + blockAttrs(n))
		c.inlines(n, nil)
		c.flush()
	case atom.Pre:
		if len(n.Attr) > 0 {
			c.raw(n, ctx)
			return
		}
		c.begin(ctx + "pre")
		c.pre++
		c.inlines(n, nil)
		c.flush()
		c.pre--
	case atom.Blockquote:
		if len(n.Attr) > 0 {
			c.raw(n, ctx)
			return
		}
		c.flush()
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			c.block(k, ctx+"bq>")
		}
		c.flush()
	case atom.Div:
		if len(n.Attr) > 0 {
			c.raw(n, ctx)
			return
		}
		c.flush()
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			c.block(k, ctx)
		}
		c.flush()
	case atom.Ul, atom.Ol:
		if len(n.Attr) > 0 {
			c.raw(n, ctx)
			return
		}
		c.flush()
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			c.block(k, ctx+n.Data+">")
		}
		c.flush()
	case atom.Li:
		if len(n.Attr) > 0 {
			c.raw(n, ctx)
			return
		}
		c.flush()
		start := len(c.out)
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			sub := ctx + "li>"
			if len(c.out) == start && !c.open {
				sub = ctx + "li^>"
			}
			c.block(k, sub)
		}
		c.flush()
		if len(c.out) == start {
			c.out = append(c.out, ctx+"li^>p|")
		}
	default:
		c.raw(n, ctx)
	}
}

func (c *canon) raw(n *xhtml.Node, ctx string) {
	c.flush()
	var b strings.Builder
	xhtml.Render(&b, n)
	c.out = append(c.out, ctx+"raw|"+b.String())
}

func blockAttrs(n *xhtml.Node) string {
	var parts []string
	for _, a := range n.Attr {
		v := a.Val
		if a.Key == "style" {
			v = normStyle(v)
			if v == "" || v == "text-align: left" || v == "text-align: start" {
				continue
			}
		}
		parts = append(parts, a.Key+"="+v)
	}
	if len(parts) == 0 {
		return ""
	}
	sort.Strings(parts)
	return "(" + strings.Join(parts, " ") + ")"
}

func normStyle(s string) string {
	var out []string
	for _, d := range strings.Split(s, ";") {
		name, val, ok := strings.Cut(d, ":")
		if !ok {
			continue
		}
		out = append(out, strings.ToLower(strings.TrimSpace(name))+": "+strings.ToLower(strings.TrimSpace(val)))
	}
	sort.Strings(out)
	return strings.Join(out, "; ")
}

func inlineTag(n *xhtml.Node) bool {
	switch n.DataAtom {
	case atom.B, atom.Strong, atom.I, atom.Em, atom.Cite, atom.Dfn, atom.U, atom.S, atom.Strike, atom.Del,
		atom.Sup, atom.Sub, atom.Code, atom.Tt, atom.Kbd, atom.Samp, atom.Var, atom.A, atom.Span, atom.Br, atom.Img:
		return true
	}
	return false
}

func (c *canon) inlines(n *xhtml.Node, marks []string) {
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		c.inline(k, marks)
	}
}

func (c *canon) inline(n *xhtml.Node, marks []string) {
	switch n.Type {
	case xhtml.TextNode:
		text := n.Data
		if c.pre == 0 {
			text = collapse(text)
		}
		c.segs = append(c.segs, seg{text: text, marks: markKey(marks)})
		return
	case xhtml.ElementNode:
	default:
		return
	}
	if !inlineTag(n) {
		var b strings.Builder
		xhtml.Render(&b, n)
		c.segs = append(c.segs, seg{text: b.String(), atom: true})
		return
	}
	extra := func(allowed ...string) {
		for _, a := range n.Attr {
			ok := false
			for _, k := range allowed {
				ok = ok || a.Key == k
			}
			if !ok {
				marks = append(marks, n.Data+"["+a.Key+"="+a.Val+"]")
			}
		}
	}
	switch n.DataAtom {
	case atom.Br:
		c.segs = append(c.segs, seg{text: "br", atom: true})
		return
	case atom.Img:
		var parts []string
		for _, a := range n.Attr {
			parts = append(parts, a.Key+"="+a.Val)
		}
		sort.Strings(parts)
		c.segs = append(c.segs, seg{text: "img " + strings.Join(parts, " "), atom: true})
		return
	case atom.B, atom.Strong:
		marks = append(marks, "strong")
		extra()
	case atom.I, atom.Em, atom.Cite, atom.Dfn:
		marks = append(marks, "em")
		extra()
	case atom.U:
		marks = append(marks, "u")
		extra()
	case atom.S, atom.Strike, atom.Del:
		marks = append(marks, "strike")
		extra()
	case atom.Sup, atom.Sub, atom.Code:
		marks = append(marks, n.Data)
		extra()
	case atom.Tt, atom.Kbd, atom.Samp, atom.Var:
		marks = append(marks, "code")
		extra()
	case atom.A:
		href, _ := attrOf(n, "href")
		marks = append(marks, "a="+strings.TrimSpace(href))
		extra("href", "rel", "target")
	case atom.Span:
		for _, a := range n.Attr {
			if a.Key != "style" {
				marks = append(marks, "span["+a.Key+"="+a.Val+"]")
				continue
			}
			for _, d := range strings.Split(normStyle(a.Val), "; ") {
				switch d {
				case "":
				case "text-decoration: line-through":
					marks = append(marks, "strike")
				case "text-decoration: underline":
					marks = append(marks, "u")
				case "font-weight: bold", "font-weight: 700":
					marks = append(marks, "strong")
				case "font-style: italic":
					marks = append(marks, "em")
				default:
					marks = append(marks, "style["+d+"]")
				}
			}
		}
	}
	c.inlines(n, marks)
}

func collapse(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if isSpace(r) {
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}

func markKey(marks []string) string {
	set := map[string]bool{}
	for _, m := range marks {
		set[m] = true
	}
	out := make([]string, 0, len(set))
	for m := range set {
		out = append(out, m)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}
