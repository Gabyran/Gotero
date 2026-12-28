package citavi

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

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

func evalPred(n *xnode, pred string) bool {
	pred = strings.TrimSpace(pred)
	if strings.HasPrefix(pred, "not(") && strings.HasSuffix(pred, ")") {
		return !evalPred(n, pred[4:len(pred)-1])
	}
	if strings.HasPrefix(pred, "contains(text(),") && strings.HasSuffix(pred, ")") {
		inner := pred[len("contains(text(),") : len(pred)-1]
		return strings.Contains(n.text(), unquote(inner))
	}
	if strings.HasPrefix(pred, "starts-with(text(),") && strings.HasSuffix(pred, ")") {
		inner := pred[len("starts-with(text(),") : len(pred)-1]
		return strings.HasPrefix(n.text(), unquote(inner))
	}
	if strings.HasPrefix(pred, "text()") {
		rest := strings.TrimPrefix(pred, "text()")
		if strings.HasPrefix(rest, "=") {
			return n.text() == unquote(strings.TrimPrefix(rest, "="))
		}
		return false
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
	if i := strings.Index(pred, "="); i >= 0 {
		for _, c := range n.elements() {
			if c.name == localName(pred[:i]) {
				return c.text() == unquote(pred[i+1:])
			}
		}
		return false
	}
	for _, c := range n.elements() {
		if c.name == localName(pred) {
			return true
		}
	}
	return false
}

type doc struct {
	root *xnode
}

func (d *doc) query(nodes []*xnode, path string) []*xnode {
	desc := false
	abs := false
	switch {
	case strings.HasPrefix(path, ".//"):
		desc = true
		path = path[3:]
	case strings.HasPrefix(path, "//"):
		desc = true
		abs = true
		path = path[2:]
	case strings.HasPrefix(path, "./"):
		path = path[2:]
	}
	var steps []step
	for _, part := range strings.Split(path, "/") {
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
		if strings.HasPrefix(st.name, "@") {
			return nil
		}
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
			return nil
		}
	}
	return current
}

func (d *doc) text(nodes []*xnode, path string) string {
	if i := strings.LastIndex(path, "/@"); i >= 0 {
		values := d.attrs(nodes, path[:i], path[i+2:])
		if len(values) == 0 {
			return ""
		}
		return strings.Join(values, ", ")
	}
	if strings.HasPrefix(path, "@") {
		values := d.attrs(nodes, "", path[1:])
		if len(values) == 0 {
			return ""
		}
		return strings.Join(values, ", ")
	}
	found := d.query(nodes, path)
	if len(found) == 0 {
		return ""
	}
	parts := make([]string, 0, len(found))
	for _, n := range found {
		parts = append(parts, n.text())
	}
	return strings.Join(parts, ", ")
}

func (d *doc) attrs(nodes []*xnode, path, name string) []string {
	targets := nodes
	if path != "" {
		targets = d.query(nodes, path)
	}
	var out []string
	for _, n := range targets {
		if v, ok := n.attr(name); ok {
			out = append(out, v)
		}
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
