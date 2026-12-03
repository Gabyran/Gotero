package mets

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

type attr struct {
	name  string
	value string
}

type node struct {
	name     string
	qname    string
	attrs    []attr
	children []*node
	content  []any
}

func (n *node) textContent() string {
	var b strings.Builder
	for _, part := range n.content {
		switch v := part.(type) {
		case string:
			b.WriteString(v)
		case *node:
			b.WriteString(v.textContent())
		}
	}
	return b.String()
}

func (n *node) innerXML() string {
	var b strings.Builder
	for _, part := range n.content {
		switch v := part.(type) {
		case string:
			b.WriteString(v)
		case *node:
			b.WriteString(v.outerXML())
		}
	}
	return b.String()
}

func (n *node) outerXML() string {
	var b strings.Builder
	b.WriteString("<")
	b.WriteString(n.qname)
	for _, a := range n.attrs {
		b.WriteString(" ")
		b.WriteString(a.name)
		b.WriteString(`="`)
		b.WriteString(a.value)
		b.WriteString(`"`)
	}
	if len(n.content) == 0 {
		b.WriteString("/>")
		return b.String()
	}
	b.WriteString(">")
	b.WriteString(n.innerXML())
	b.WriteString("</")
	b.WriteString(n.qname)
	b.WriteString(">")
	return b.String()
}

func (n *node) attr(name string) string {
	for _, a := range n.attrs {
		if strings.EqualFold(a.name, name) {
			return a.value
		}
	}
	return ""
}

func (n *node) hasAttr(name string) bool {
	for _, a := range n.attrs {
		if strings.EqualFold(a.name, name) {
			return true
		}
	}
	return false
}

func (n *node) descendantsLocal(local string) []*node {
	out := []*node{}
	for _, child := range n.children {
		if child.name == local {
			out = append(out, child)
		}
		out = append(out, child.descendantsLocal(local)...)
	}
	return out
}

func (n *node) selectChain(local string, predicates ...string) []*node {
	current := []*node{n}
	for _, step := range strings.Split(local, " ") {
		next := []*node{}
		for _, parent := range current {
			next = append(next, parent.descendantsLocal(step)...)
		}
		current = next
		if len(current) == 0 {
			return nil
		}
	}
	if len(predicates) > 0 {
		filtered := []*node{}
		for _, candidate := range current {
			ok := true
			for _, raw := range predicates {
				name, value := splitPredicate(raw)
				if !strings.EqualFold(candidate.attr(name), value) {
					ok = false
					break
				}
			}
			if ok {
				filtered = append(filtered, candidate)
			}
		}
		current = filtered
	}
	return current
}

func splitPredicate(raw string) (string, string) {
	raw = strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]")
	raw = strings.TrimPrefix(raw, "@")
	if i := strings.Index(raw, "="); i >= 0 {
		return raw[:i], strings.Trim(raw[i+1:], `"'`)
	}
	return raw, ""
}

func parseXML(text string) (*node, error) {
	decoder := xml.NewDecoder(strings.NewReader(text))
	decoder.Strict = false
	root := &node{}
	stack := []*node{root}
	for {
		token, err := decoder.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			qname := t.Name.Local
			if t.Name.Space != "" {
				qname = t.Name.Space + ":" + t.Name.Local
			}
			child := &node{name: t.Name.Local, qname: qname}
			for _, a := range t.Attr {
				name := a.Name.Local
				if a.Name.Space != "" {
					name = a.Name.Space + ":" + a.Name.Local
				}
				child.attrs = append(child.attrs, attr{name: name, value: a.Value})
			}
			parent := stack[len(stack)-1]
			parent.children = append(parent.children, child)
			parent.content = append(parent.content, child)
			stack = append(stack, child)
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			top := stack[len(stack)-1]
			top.content = append(top.content, string(copyBytes(t)))
		}
	}
	if len(stack) != 1 {
		return nil, errors.New("mets: unbalanced XML")
	}
	return root, nil
}

func copyBytes(data []byte) []byte {
	out := make([]byte, len(data))
	copy(out, data)
	return out
}
