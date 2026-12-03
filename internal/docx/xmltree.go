package docx

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
)

type xnode struct {
	name  xml.Name
	attrs []xml.Attr
	kids  []*xnode
	text  string
}

func parseXML(data []byte) (*xnode, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var root *xnode
	var stack []*xnode
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &xnode{name: t.Name, attrs: append([]xml.Attr(nil), t.Attr...)}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.kids = append(parent.kids, n)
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
				stack[len(stack)-1].text += string(t)
			}
		}
	}
	if root == nil {
		return nil, ErrCorrupt
	}
	return root, nil
}

func parseXMLString(s string) (*xnode, error) {
	return parseXML([]byte(s))
}

func (n *xnode) local() string {
	if n == nil {
		return ""
	}
	return n.name.Local
}

func (n *xnode) child(local string) *xnode {
	if n == nil {
		return nil
	}
	for _, k := range n.kids {
		if k.name.Local == local {
			return k
		}
	}
	return nil
}

func (n *xnode) childAny(locals ...string) *xnode {
	for _, local := range locals {
		if c := n.child(local); c != nil {
			return c
		}
	}
	return nil
}

func (n *xnode) all(local string) []*xnode {
	if n == nil {
		return nil
	}
	var out []*xnode
	for _, k := range n.kids {
		if k.name.Local == local {
			out = append(out, k)
		}
	}
	return out
}

func (n *xnode) attr(local string) (string, bool) {
	if n == nil {
		return "", false
	}
	for _, a := range n.attrs {
		if a.Name.Local == local {
			return a.Value, true
		}
	}
	return "", false
}

func (n *xnode) attrOr(local, def string) string {
	if v, ok := n.attr(local); ok {
		return v
	}
	return def
}

func (n *xnode) val() string {
	return n.attrOr("val", "")
}

func (n *xnode) textValue() string {
	if n == nil {
		return ""
	}
	return strings.TrimSpace(n.text)
}

func (n *xnode) descendants(local string) []*xnode {
	if n == nil {
		return nil
	}
	var out []*xnode
	var walk func(*xnode)
	walk = func(x *xnode) {
		for _, k := range x.kids {
			if k.name.Local == local {
				out = append(out, k)
			}
			walk(k)
		}
	}
	walk(n)
	return out
}

func (n *xnode) firstDescendant(locals ...string) *xnode {
	for _, local := range locals {
		if d := n.firstOf(local); d != nil {
			return d
		}
	}
	return nil
}

func (n *xnode) firstOf(local string) *xnode {
	if n == nil {
		return nil
	}
	for _, k := range n.kids {
		if k.name.Local == local {
			return k
		}
		if d := k.firstOf(local); d != nil {
			return d
		}
	}
	return nil
}

func kidsOf(n *xnode, locals ...string) []*xnode {
	if n == nil {
		return nil
	}
	var out []*xnode
	for _, k := range n.kids {
		for _, local := range locals {
			if k.name.Local == local {
				out = append(out, k)
				break
			}
		}
	}
	return out
}

func isOnOff(n *xnode) (bool, bool) {
	if n == nil {
		return false, false
	}
	v, ok := n.attr("val")
	if !ok {
		return true, true
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "0", "false", "off", "no":
		return false, true
	}
	return true, true
}
