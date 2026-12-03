package tei

import (
	"strings"
)

type attr struct {
	name  string
	value string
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
