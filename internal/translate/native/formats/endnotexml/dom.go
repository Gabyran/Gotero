package endnotexml

import (
	"encoding/xml"
	"io"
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
			if len(stack) > 0 || root == nil {
				return nil, err
			}
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &xnode{name: t.Name.Local}
			for _, a := range t.Attr {
				n.attrs = append(n.attrs, attr{a.Name.Local, a.Value})
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.childs = append(p.childs, xchild{el: n})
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
				p := stack[len(stack)-1]
				p.childs = append(p.childs, xchild{text: string(t)})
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

func (n *xnode) firstElement(name string) *xnode {
	for _, c := range n.childs {
		if c.el != nil && c.el.name == name {
			return c.el
		}
	}
	return nil
}

func (n *xnode) descendants(name string) []*xnode {
	var out []*xnode
	var walk func(*xnode)
	walk = func(cur *xnode) {
		for _, c := range cur.childs {
			if c.el == nil {
				continue
			}
			if name == "" || c.el.name == name {
				out = append(out, c.el)
			}
			walk(c.el)
		}
	}
	if n != nil {
		walk(n)
	}
	return out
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
		"\n", "&#xD;",
	)
	attrEscaper = strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		"\"", "&quot;",
		"\t", "&#x9;",
		"\r", "&#xD;",
		"\n", "&#xD;",
	)
	plainEscaper = strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		"\r", "&#xD;",
	)
)

func (e *elem) write(sb *strings.Builder, escape func(string) string) {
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
			sb.WriteString(escape(v))
		case *elem:
			v.write(sb, escape)
		}
	}
	sb.WriteString("</")
	sb.WriteString(e.name)
	sb.WriteString(">")
}
