package unixref

import (
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
)

type xmlAttr struct {
	name  string
	value string
}

type xmlNode struct {
	name     string
	attrs    []xmlAttr
	children []*xmlNode
	content  []any
}

func (n *xmlNode) textContent() string {
	var b strings.Builder
	for _, part := range n.content {
		switch v := part.(type) {
		case string:
			b.WriteString(v)
		case *xmlNode:
			b.WriteString(v.textContent())
		}
	}
	return b.String()
}

func (n *xmlNode) innerXML() string {
	var b strings.Builder
	for _, part := range n.content {
		switch v := part.(type) {
		case string:
			b.WriteString(v)
		case *xmlNode:
			b.WriteString(v.outerXML())
		}
	}
	return strings.ReplaceAll(b.String(), "\n", "")
}

func (n *xmlNode) outerXML() string {
	var b strings.Builder
	b.WriteString("<")
	b.WriteString(n.name)
	for _, attr := range n.attrs {
		b.WriteString(" ")
		b.WriteString(attr.name)
		b.WriteString(`="`)
		b.WriteString(strings.ReplaceAll(attr.value, `"`, "&quot;"))
		b.WriteString(`"`)
	}
	if len(n.content) == 0 {
		b.WriteString("/>")
		return b.String()
	}
	b.WriteString(">")
	b.WriteString(n.innerXML())
	b.WriteString("</")
	b.WriteString(n.name)
	b.WriteString(">")
	return b.String()
}

func (n *xmlNode) attr(name string) string {
	for _, attr := range n.attrs {
		if attr.name == name {
			return attr.value
		}
	}
	return ""
}

func (n *xmlNode) hasAttr(name string) bool {
	for _, attr := range n.attrs {
		if attr.name == name {
			return true
		}
	}
	return false
}

type xmlStep struct {
	name  string
	attr  string
	value string
	has   bool
	index int
}

func parseStep(raw string) xmlStep {
	s := xmlStep{name: raw}
	i := strings.Index(raw, "[")
	if i < 0 {
		return s
	}
	s.name = raw[:i]
	predicate := strings.TrimSuffix(raw[i+1:], "]")
	if strings.HasPrefix(predicate, "@") {
		if j := strings.Index(predicate, "="); j >= 0 {
			s.attr = predicate[1:j]
			s.value = strings.Trim(predicate[j+1:], `"'`)
		} else {
			s.has = true
			s.attr = predicate[1:]
		}
		return s
	}
	if n, err := strconv.Atoi(strings.TrimSpace(predicate)); err == nil {
		s.index = n
	}
	return s
}

func (n *xmlNode) matches(s xmlStep) bool {
	if n.name != s.name {
		return false
	}
	if s.attr != "" {
		if !n.hasAttr(s.attr) {
			return false
		}
		if !s.has && n.attr(s.attr) != s.value {
			return false
		}
	}
	return true
}

func (n *xmlNode) selectStep(s xmlStep) []*xmlNode {
	out := []*xmlNode{}
	if s.name == "@" || strings.HasPrefix(s.name, "@") {
		return out
	}
	for _, child := range n.children {
		if child.matches(s) {
			out = append(out, child)
		}
	}
	if s.index > 0 {
		if s.index > len(out) {
			return nil
		}
		return out[s.index-1 : s.index]
	}
	return out
}

func descendants(n *xmlNode, s xmlStep, out *[]*xmlNode) {
	for _, child := range n.children {
		if child.matches(s) {
			*out = append(*out, child)
		}
		descendants(child, s, out)
	}
}

func (n *xmlNode) find(path string) []*xmlNode {
	rest := strings.TrimPrefix(path, "/")
	descend := false
	if strings.HasPrefix(rest, "/") {
		descend = true
		rest = strings.TrimPrefix(rest, "/")
	}
	current := []*xmlNode{n}
	for _, raw := range strings.Split(rest, "/") {
		if descend {
			descend = false
			step := parseStep(raw)
			var found []*xmlNode
			for _, node := range current {
				descendants(node, step, &found)
			}
			current = found
			if len(current) == 0 {
				return nil
			}
			continue
		}
		if raw == "" || raw == "." {
			continue
		}
		if strings.HasPrefix(raw, "@") {
			name := raw[1:]
			next := []*xmlNode{}
			for _, node := range current {
				for _, attr := range node.attrs {
					if attr.name == name {
						next = append(next, &xmlNode{name: name, content: []any{attr.value}})
					}
				}
			}
			current = next
			if len(current) == 0 {
				return nil
			}
			continue
		}
		step := parseStep(raw)
		next := []*xmlNode{}
		for _, node := range current {
			next = append(next, node.selectStep(step)...)
		}
		current = next
		if len(current) == 0 {
			return nil
		}
	}
	return current
}

func (n *xmlNode) findOne(path string) *xmlNode {
	found := n.find(path)
	if len(found) == 0 {
		return nil
	}
	return found[0]
}

func text(n *xmlNode, path string) string {
	if n == nil {
		return ""
	}
	found := n.find(path)
	if len(found) == 0 {
		return ""
	}
	values := make([]string, 0, len(found))
	for _, node := range found {
		values = append(values, strings.TrimSpace(node.textContent()))
	}
	return strings.Join(values, ", ")
}

func texts(n *xmlNode, path string) []string {
	if n == nil {
		return nil
	}
	out := []string{}
	for _, found := range n.find(path) {
		out = append(out, found.textContent())
	}
	return out
}

func parseXML(text string) (*xmlNode, error) {
	decoder := xml.NewDecoder(strings.NewReader(text))
	decoder.Strict = false
	root := &xmlNode{}
	stack := []*xmlNode{root}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			node := &xmlNode{name: t.Name.Local}
			for _, attr := range t.Attr {
				name := attr.Name.Local
				if attr.Name.Space != "" && attr.Name.Space != "xmlns" {
					name = attr.Name.Space + ":" + attr.Name.Local
				}
				node.attrs = append(node.attrs, xmlAttr{name: name, value: attr.Value})
			}
			parent := stack[len(stack)-1]
			parent.children = append(parent.children, node)
			parent.content = append(parent.content, node)
			stack = append(stack, node)
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			top := stack[len(stack)-1]
			top.content = append(top.content, string(t))
		}
	}
	if len(stack) != 1 {
		return nil, errors.New("unixref: unbalanced XML")
	}
	return root, nil
}
