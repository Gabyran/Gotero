package contextobject

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

type xmlNode struct {
	name     string
	attrs    map[string]string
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

func (n *xmlNode) attr(name string) string {
	return n.attrs[strings.ToLower(name)]
}

func (n *xmlNode) hasAttr(name string) bool {
	_, ok := n.attrs[strings.ToLower(name)]
	return ok
}

func parseXML(text string) (*xmlNode, error) {
	decoder := xml.NewDecoder(strings.NewReader(text))
	decoder.Strict = false
	root := &xmlNode{attrs: map[string]string{}}
	stack := []*xmlNode{root}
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
			node := &xmlNode{name: t.Name.Local, attrs: map[string]string{}}
			if t.Name.Space != "" {
				node.name = t.Name.Space + ":" + t.Name.Local
			}
			for _, attr := range t.Attr {
				name := attr.Name.Local
				if attr.Name.Space != "" && attr.Name.Space != "xmlns" {
					name = attr.Name.Space + ":" + attr.Name.Local
				}
				node.attrs[strings.ToLower(name)] = attr.Value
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
		return nil, errors.New("contextobject: unbalanced XML")
	}
	return root, nil
}

func matches(n *xmlNode, name string) bool {
	if name == "*" {
		return true
	}
	return n.name == name
}

func (n *xmlNode) descendants(name string) []*xmlNode {
	out := []*xmlNode{}
	for _, child := range n.children {
		if matches(child, name) {
			out = append(out, child)
		}
		out = append(out, child.descendants(name)...)
	}
	return out
}

func (n *xmlNode) childrenNamed(name string) []*xmlNode {
	out := []*xmlNode{}
	for _, child := range n.children {
		if matches(child, name) {
			out = append(out, child)
		}
	}
	return out
}

func (n *xmlNode) find(path string) []*xmlNode {
	rest := strings.TrimSuffix(path, "/")
	deep := false
	if strings.Contains(rest, "//") {
		deep = true
		rest = strings.Replace(rest, "//", "/", 1)
	}
	rest = strings.TrimPrefix(rest, "./")
	rest = strings.TrimPrefix(rest, "/")
	current := []*xmlNode{n}
	for _, raw := range strings.Split(rest, "/") {
		if raw == "" || raw == "." {
			continue
		}
		if strings.HasPrefix(raw, "@") {
			name := raw[1:]
			next := []*xmlNode{}
			for _, node := range current {
				if node.hasAttr(name) {
					next = append(next, &xmlNode{name: name, content: []any{node.attr(name)}})
				}
			}
			current = next
			if len(current) == 0 {
				return nil
			}
			continue
		}
		next := []*xmlNode{}
		for _, node := range current {
			if deep {
				next = append(next, node.descendants(raw)...)
				continue
			}
			next = append(next, node.childrenNamed(raw)...)
		}
		deep = false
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

func textOf(n *xmlNode, path string) string {
	if n == nil {
		return ""
	}
	found := n.findOne(path)
	if found == nil {
		return ""
	}
	return strings.TrimSpace(found.textContent())
}
