package dspace

import (
	"encoding/xml"
	"errors"
	"io"
	"strconv"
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

type predicate struct {
	attr   string
	value  string
	negate bool
	hasVal bool
}

type step struct {
	name       string
	predicates []predicate
	index      int
}

func parseStep(raw string) step {
	s := step{name: raw}
	open := strings.Index(raw, "[")
	if open < 0 {
		return s
	}
	s.name = raw[:open]
	rest := raw[open:]
	for len(rest) > 0 && rest[0] == '[' {
		end := strings.Index(rest, "]")
		if end < 0 {
			break
		}
		body := rest[1:end]
		rest = rest[end+1:]
		for _, expression := range strings.Split(body, " and ") {
			expression = strings.TrimSpace(expression)
			if expression == "" {
				continue
			}
			if idx, err := strconv.Atoi(expression); err == nil {
				s.index = idx
				continue
			}
			pred := predicate{}
			if strings.HasPrefix(expression, "not(") {
				pred.negate = true
				expression = strings.TrimSuffix(strings.TrimPrefix(expression, "not("), ")")
			}
			if !strings.HasPrefix(expression, "@") {
				continue
			}
			expression = strings.TrimPrefix(expression, "@")
			if eq := strings.Index(expression, "="); eq >= 0 {
				pred.attr = expression[:eq]
				pred.value = strings.Trim(expression[eq+1:], `"'`)
				pred.hasVal = true
			} else {
				pred.attr = expression
			}
			s.predicates = append(s.predicates, pred)
		}
	}
	return s
}

func (n *xmlNode) matches(s step) bool {
	if s.name != "*" && n.name != s.name {
		return false
	}
	for _, pred := range s.predicates {
		value, ok := n.attrs[strings.ToLower(pred.attr)]
		matched := ok
		if matched && pred.hasVal {
			matched = value == pred.value
		}
		if pred.negate {
			matched = !matched
		}
		if !matched {
			return false
		}
	}
	return true
}

func (n *xmlNode) selectStep(s step) []*xmlNode {
	out := []*xmlNode{}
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

func descendants(n *xmlNode, s step, out *[]*xmlNode) {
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
		if raw == "" || raw == "." {
			continue
		}
		if strings.HasPrefix(raw, "@") {
			name := raw[1:]
			next := []*xmlNode{}
			for _, node := range current {
				if value, ok := node.attrs[strings.ToLower(name)]; ok {
					next = append(next, &xmlNode{name: name, content: []any{value}})
				}
			}
			current = next
			if len(current) == 0 {
				return nil
			}
			continue
		}
		s := parseStep(raw)
		next := []*xmlNode{}
		for _, node := range current {
			if descend {
				descendants(node, s, &next)
				continue
			}
			next = append(next, node.selectStep(s)...)
		}
		descend = false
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

func valueOf(n *xmlNode, path string) string {
	if n == nil {
		return ""
	}
	found := n.findOne(path)
	if found == nil {
		return ""
	}
	return strings.TrimSpace(found.textContent())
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
			top.content = append(top.content, string(copyBytes(t)))
		}
	}
	if len(stack) != 1 {
		return nil, errors.New("dspace: unbalanced XML")
	}
	return root, nil
}

func copyBytes(data []byte) []byte {
	out := make([]byte, len(data))
	copy(out, data)
	return out
}
