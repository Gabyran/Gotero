package pubmedxml

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

type node struct {
	name     string
	attrs    map[string]string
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

func (n *node) attr(name string) (string, bool) {
	v, ok := n.attrs[name]
	return v, ok
}

func (n *node) childrenNamed(name string) []*node {
	out := []*node{}
	for _, child := range n.children {
		if child.name == name {
			out = append(out, child)
		}
	}
	return out
}

type step struct {
	name  string
	attr  string
	value string
	any   bool
}

func parseStep(raw string) step {
	s := step{name: raw}
	if i := strings.Index(raw, "["); i >= 0 {
		s.name = raw[:i]
		predicate := strings.TrimSuffix(raw[i+1:], "]")
		predicate = strings.TrimPrefix(predicate, "@")
		if j := strings.Index(predicate, "="); j >= 0 {
			s.attr = predicate[:j]
			s.value = strings.Trim(predicate[j+1:], `"'`)
		} else {
			s.attr = predicate
			s.any = true
		}
	}
	return s
}

func matches(n *node, s step) bool {
	if n.name != s.name {
		return false
	}
	if s.attr == "" {
		return true
	}
	v, ok := n.attrs[s.attr]
	if !ok {
		return false
	}
	if s.any {
		return true
	}
	return v == s.value
}

func descendantsNamed(n *node, name string, out *[]*node) {
	for _, child := range n.children {
		if child.name == name {
			*out = append(*out, child)
		}
		descendantsNamed(child, name, out)
	}
}

func (n *node) find(path string) []*node {
	if strings.HasPrefix(path, "//") {
		var found []*node
		descendantsNamed(n, parseStep(path[2:]).name, &found)
		return found
	}
	current := []*node{n}
	for _, raw := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if raw == "" {
			continue
		}
		s := parseStep(raw)
		next := []*node{}
		for _, parent := range current {
			for _, child := range parent.children {
				if matches(child, s) {
					next = append(next, child)
				}
			}
		}
		current = next
		if len(current) == 0 {
			return nil
		}
	}
	return current
}

func (n *node) findOne(path string) *node {
	found := n.find(path)
	if len(found) == 0 {
		return nil
	}
	return found[0]
}

func text(n *node, path string) string {
	if n == nil {
		return ""
	}
	found := n.findOne(path)
	if found == nil {
		return ""
	}
	return found.textContent()
}

func parseXML(text string) (*node, error) {
	decoder := xml.NewDecoder(strings.NewReader(text))
	decoder.Strict = false
	root := &node{attrs: map[string]string{}}
	stack := []*node{root}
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
			attrs := map[string]string{}
			for _, attr := range t.Attr {
				attrs[attr.Name.Local] = attr.Value
			}
			child := &node{name: t.Name.Local, attrs: attrs}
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
			top.content = append(top.content, string(t))
		}
	}
	if len(stack) != 1 {
		return nil, errors.New("pubmedxml: unbalanced XML")
	}
	return root, nil
}
