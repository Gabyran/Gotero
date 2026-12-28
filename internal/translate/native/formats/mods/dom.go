package mods

import (
	"encoding/xml"
	"io"
	"strconv"
	"strings"
)

type attr struct {
	name  string
	value string
}

type xchild struct {
	text string
	el   *xnode
}

type xnode struct {
	name   string
	space  string
	attrs  []attr
	childs []xchild
}

func parseXML(text string) (*xnode, error) {
	if strings.IndexByte(text, '<') < 0 {
		return nil, io.EOF
	}
	dec := xml.NewDecoder(strings.NewReader(text))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	var root *xnode
	var stack []*xnode
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if root != nil {
				break
			}
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &xnode{name: t.Name.Local, space: t.Name.Space}
			for _, a := range t.Attr {
				n.attrs = append(n.attrs, attr{a.Name.Local, a.Value})
			}
			if len(stack) > 0 {
				stack[len(stack)-1].childs = append(stack[len(stack)-1].childs, xchild{el: n})
			} else if root == nil {
				root = n
			}
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].childs = append(stack[len(stack)-1].childs, xchild{text: string(t)})
			}
		}
	}
	return root, nil
}

func (n *xnode) text() string {
	if n == nil {
		return ""
	}
	var sb strings.Builder
	n.writeText(&sb)
	return sb.String()
}

func (n *xnode) writeText(sb *strings.Builder) {
	for _, c := range n.childs {
		if c.el != nil {
			c.el.writeText(sb)
		} else {
			sb.WriteString(c.text)
		}
	}
}

func (n *xnode) elements() []*xnode {
	out := make([]*xnode, 0, len(n.childs))
	for _, c := range n.childs {
		if c.el != nil {
			out = append(out, c.el)
		}
	}
	return out
}

func (n *xnode) attr(name string) (string, bool) {
	for _, a := range n.attrs {
		if a.name == name {
			return a.value, true
		}
	}
	return "", false
}

func (n *xnode) descendants() []*xnode {
	var out []*xnode
	var walk func(*xnode)
	walk = func(cur *xnode) {
		for _, c := range cur.childs {
			if c.el == nil {
				continue
			}
			out = append(out, c.el)
			walk(c.el)
		}
	}
	if n != nil {
		walk(n)
	}
	return out
}

type step struct {
	name  string
	preds []string
}

func parseStep(s string) step {
	i := strings.Index(s, "[")
	if i < 0 {
		return step{name: s}
	}
	st := step{name: s[:i]}
	rest := s[i:]
	for len(rest) > 0 && rest[0] == '[' {
		depth := 0
		j := 0
		for ; j < len(rest); j++ {
			if rest[j] == '[' {
				depth++
			} else if rest[j] == ']' {
				depth--
				if depth == 0 {
					break
				}
			}
		}
		if j >= len(rest) {
			break
		}
		st.preds = append(st.preds, rest[1:j])
		rest = rest[j+1:]
	}
	return st
}

func localName(name string) string {
	if i := strings.Index(name, ":"); i >= 0 {
		return name[i+1:]
	}
	return name
}

func splitAlternatives(path string) []string {
	return strings.Split(path, "|")
}

func evalPred(n *xnode, pred string) bool {
	pred = strings.TrimSpace(pred)
	if strings.HasPrefix(pred, "not(") && strings.HasSuffix(pred, ")") {
		return !evalPred(n, pred[4:len(pred)-1])
	}
	if i := strings.Index(pred, " or "); i >= 0 {
		return evalPred(n, pred[:i]) || evalPred(n, pred[i+4:])
	}
	if strings.HasPrefix(pred, "text()") {
		rest := strings.TrimPrefix(pred, "text()")
		if strings.HasPrefix(rest, "=") {
			return n.text() == unquote(strings.TrimPrefix(rest, "="))
		}
		return false
	}
	if strings.HasPrefix(pred, "contains(") && strings.HasSuffix(pred, ")") {
		inner := pred[len("contains(") : len(pred)-1]
		parts := strings.SplitN(inner, ",", 2)
		if len(parts) != 2 {
			return false
		}
		value, ok := n.attr(localName(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(parts[0]), "@"))))
		if !ok {
			return false
		}
		return strings.Contains(value, unquote(strings.TrimSpace(parts[1])))
	}
	if strings.HasPrefix(pred, "@") {
		body := pred[1:]
		if i := strings.Index(body, "="); i >= 0 {
			value, ok := n.attr(localName(body[:i]))
			return ok && value == unquote(body[i+1:])
		}
		_, ok := n.attr(localName(body))
		return ok
	}
	for _, c := range n.elements() {
		if c.name == localName(pred) {
			return true
		}
	}
	return false
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

type doc struct {
	root *xnode
}

func (d *doc) xpath(nodes []*xnode, path string) []*xnode {
	var out []*xnode
	for _, alt := range splitAlternatives(path) {
		alt = strings.TrimSpace(alt)
		desc := false
		abs := false
		switch {
		case strings.HasPrefix(alt, ".//"):
			desc = true
			alt = alt[3:]
		case strings.HasPrefix(alt, "//"):
			desc = true
			abs = true
			alt = alt[2:]
		case strings.HasPrefix(alt, "/"):
			abs = true
			alt = alt[1:]
		}
		var steps []step
		for _, part := range strings.Split(alt, "/") {
			if part == "" {
				continue
			}
			steps = append(steps, parseStep(part))
		}
		current := nodes
		if abs {
			current = []*xnode{d.root}
		}
		for i, st := range steps {
			var cands []*xnode
			for _, ctx := range current {
				var pool []*xnode
				switch {
				case i == 0 && abs && desc:
					pool = append([]*xnode{ctx}, ctx.descendants()...)
				case i == 0 && abs:
					pool = []*xnode{ctx}
				case i == 0 && desc:
					pool = ctx.descendants()
				default:
					pool = ctx.elements()
				}
				for _, c := range pool {
					if st.name == "*" || c.name == localName(st.name) {
						cands = append(cands, c)
					}
				}
			}
			for _, pred := range st.preds {
				pred = strings.TrimSpace(pred)
				if n, err := strconv.Atoi(pred); err == nil {
					if n >= 1 && n <= len(cands) {
						cands = cands[n-1 : n]
					} else {
						cands = nil
					}
					continue
				}
				var kept []*xnode
				for _, c := range cands {
					if evalPred(c, pred) {
						kept = append(kept, c)
					}
				}
				cands = kept
			}
			current = cands
			if len(current) == 0 {
				break
			}
		}
		out = append(out, current...)
	}
	return out
}

func (d *doc) getElementByID(id string) *xnode {
	if id == "" || d.root == nil {
		return nil
	}
	for _, n := range append([]*xnode{d.root}, d.root.descendants()...) {
		if v, ok := n.attr("id"); ok && v == id {
			return n
		}
	}
	return nil
}

type elem struct {
	name  string
	attrs []attr
	kids  []any
}

func newElem(name string) *elem {
	return &elem{name: name}
}

func (e *elem) set(name, value string) *elem {
	e.attrs = append(e.attrs, attr{name, value})
	return e
}

func (e *elem) add(child *elem) *elem {
	e.kids = append(e.kids, child)
	return e
}

func (e *elem) addText(text string) *elem {
	if text != "" {
		e.kids = append(e.kids, text)
	}
	return e
}

var (
	textEscaper = strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		"\r", "&#xD;",
	)
	attrEscaper = strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		"\"", "&quot;",
		"\t", "&#x9;",
		"\r", "&#xD;",
		"\n", "&#xA;",
	)
)

func (e *elem) write(sb *strings.Builder) {
	sb.WriteString("<")
	sb.WriteString(e.name)
	for _, a := range e.attrs {
		sb.WriteString(" ")
		sb.WriteString(a.name)
		sb.WriteString("=\"")
		sb.WriteString(attrEscaper.Replace(a.value))
		sb.WriteString("\"")
	}
	if len(e.kids) == 0 {
		sb.WriteString("/>")
		return
	}
	sb.WriteString(">")
	for _, k := range e.kids {
		switch v := k.(type) {
		case string:
			sb.WriteString(textEscaper.Replace(v))
		case *elem:
			v.write(sb)
		}
	}
	sb.WriteString("</")
	sb.WriteString(e.name)
	sb.WriteString(">")
}
