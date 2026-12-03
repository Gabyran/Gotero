package marc

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

const marcNamespace = "http://www.loc.gov/MARC21/slim"

type xmlNode struct {
	prefix   string
	local    string
	uri      string
	attrs    map[string]string
	children []*xmlNode
	content  []any
}

func (n *xmlNode) fullText() string {
	var b strings.Builder
	for _, part := range n.content {
		switch v := part.(type) {
		case string:
			b.WriteString(v)
		case *xmlNode:
			b.WriteString(v.fullText())
		}
	}
	return b.String()
}

func (n *xmlNode) child(local string) *xmlNode {
	for _, child := range n.children {
		if child.local == local {
			return child
		}
	}
	return nil
}

func (n *xmlNode) childrenNamed(local string) []*xmlNode {
	out := []*xmlNode{}
	for _, child := range n.children {
		if child.local == local {
			out = append(out, child)
		}
	}
	return out
}

func descendants(n *xmlNode, local string, out *[]*xmlNode) {
	for _, child := range n.children {
		if child.local == local {
			*out = append(*out, child)
		}
		descendants(child, local, out)
	}
}

func parseXMLTree(text string) (*xmlNode, error) {
	decoder := xml.NewDecoder(strings.NewReader(text))
	decoder.Strict = false
	root := &xmlNode{attrs: map[string]string{}}
	nodes := []*xmlNode{root}
	scopes := []map[string]string{{"xml": "http://www.w3.org/XML/1998/namespace"}}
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
			scope := map[string]string{}
			for k, v := range scopes[len(scopes)-1] {
				scope[k] = v
			}
			attrs := map[string]string{}
			for _, attr := range t.Attr {
				switch {
				case attr.Name.Space == "xmlns":
					scope[attr.Name.Local] = attr.Value
				case attr.Name.Space == "" && attr.Name.Local == "xmlns":
					scope[""] = attr.Value
				case attr.Name.Space != "":
					attrs[attr.Name.Space+":"+attr.Name.Local] = attr.Value
				default:
					attrs[attr.Name.Local] = attr.Value
				}
			}
			node := &xmlNode{
				prefix: t.Name.Space,
				local:  t.Name.Local,
				attrs:  attrs,
			}
			node.uri = scope[t.Name.Space]
			parent := nodes[len(nodes)-1]
			parent.children = append(parent.children, node)
			parent.content = append(parent.content, node)
			nodes = append(nodes, node)
			scopes = append(scopes, scope)
		case xml.EndElement:
			if len(nodes) > 1 {
				nodes = nodes[:len(nodes)-1]
				scopes = scopes[:len(scopes)-1]
			}
		case xml.CharData:
			top := nodes[len(nodes)-1]
			top.content = append(top.content, string(t))
		}
	}
	if len(nodes) != 1 {
		return nil, errors.New("marc: unbalanced XML")
	}
	return root, nil
}

func newItem() map[string]any {
	return map[string]any{
		"creators": []any{},
		"tags":     []any{},
		"notes":    []any{},
	}
}

func stripNonSorting(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0x80 && r <= 0x9F {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func parseMARCXMLTree(root *xmlNode) []*record {
	var recordNodes []*xmlNode
	descendants(root, "record", &recordNodes)
	records := []*record{}
	for _, node := range recordNodes {
		if node.uri != marcNamespace {
			continue
		}
		datafields := node.childrenNamed("datafield")
		if len(datafields) == 0 {
			continue
		}
		rec := newRecord()
		if leader := node.child("leader"); leader != nil {
			rec.leader = leader.fullText()
		}
		for _, datafield := range datafields {
			var tag strings.Builder
			for _, subfield := range datafield.childrenNamed("subfield") {
				text := subfield.fullText()
				if text == "" {
					continue
				}
				tag.WriteString(subfieldDelim)
				tag.WriteString(subfield.attrs["code"])
				tag.WriteString(stripNonSorting(text))
			}
			rec.addField(datafield.attrs["tag"], datafield.attrs["ind1"]+datafield.attrs["ind2"], tag.String())
		}
		records = append(records, rec)
	}
	return records
}
