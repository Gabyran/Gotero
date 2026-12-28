package rdfcore

import (
	"bytes"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
)

type xmlAttr struct {
	uri   string
	local string
	value string
}

type xmlElement struct {
	uri      string
	space    string
	local    string
	attrs    []xmlAttr
	children []xmlNode
	lang     string
}

type xmlNode struct {
	text string
	el   *xmlElement
}

func (e *xmlElement) attr(uri, local string) string {
	for _, a := range e.attrs {
		if a.uri == uri && a.local == local {
			return a.value
		}
	}
	return ""
}

func (e *xmlElement) hasAttr(uri, local string) bool {
	for _, a := range e.attrs {
		if a.uri == uri && a.local == local {
			return true
		}
	}
	return false
}

type xmlParser struct {
	store  *Store
	bnodes map[string]*BNode
}

func (s *Store) ParseXML(data []byte) error {
	root, err := buildXMLTree(data)
	if err != nil {
		return err
	}
	p := &xmlParser{store: s, bnodes: map[string]*BNode{}}
	p.document(root)
	return nil
}

func buildXMLTree(data []byte) (*xmlElement, error) {
	if bytes.IndexByte(data, '<') < 0 {
		return nil, io.EOF
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	var stack []*xmlElement
	var root *xmlElement
	var defaultNS []string
	appendChild := func(n xmlNode) {
		if len(stack) == 0 {
			return
		}
		parent := stack[len(stack)-1]
		if n.el == nil {
			if len(parent.children) > 0 {
				last := &parent.children[len(parent.children)-1]
				if last.el == nil {
					last.text += n.text
					return
				}
			}
		}
		parent.children = append(parent.children, n)
	}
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
			ns := ""
			if len(defaultNS) > 0 {
				ns = defaultNS[len(defaultNS)-1]
			}
			for _, a := range t.Attr {
				if a.Name.Space == "" && a.Name.Local == "xmlns" {
					ns = a.Value
				}
			}
			space := t.Name.Space
			if space == "" {
				space = ns
			}
			el := &xmlElement{uri: space + t.Name.Local, space: space, local: t.Name.Local}
			for _, a := range t.Attr {
				if a.Name.Space == "" && a.Name.Local == "xmlns" {
					continue
				}
				if a.Name.Space == "xmlns" {
					continue
				}
				el.attrs = append(el.attrs, xmlAttr{uri: a.Name.Space, local: a.Name.Local, value: a.Value})
			}
			lang := ""
			if len(stack) > 0 {
				lang = stack[len(stack)-1].lang
			}
			for _, a := range el.attrs {
				if a.uri == XMLNS && a.local == "lang" {
					lang = a.value
				}
			}
			el.lang = lang
			appendChild(xmlNode{el: el})
			if root == nil && len(stack) == 0 {
				root = el
			}
			stack = append(stack, el)
			defaultNS = append(defaultNS, ns)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			if len(defaultNS) > 0 {
				defaultNS = defaultNS[:len(defaultNS)-1]
			}
		case xml.CharData:
			appendChild(xmlNode{text: string(t)})
		}
	}
	if root == nil {
		return nil, io.ErrUnexpectedEOF
	}
	return root, nil
}

func joinURI(given string) string {
	return given
}

func (p *xmlParser) bnodeFor(id string) *BNode {
	if b, ok := p.bnodes[id]; ok {
		return b
	}
	b := p.store.NewBlank()
	p.bnodes[id] = b
	return b
}

func (p *xmlParser) document(root *xmlElement) {
	if root.uri != RDFNS+"RDF" {
		p.nodeAt(root)
		return
	}
	for _, child := range root.children {
		if child.el == nil {
			continue
		}
		p.nodeAt(child.el)
	}
}

func (p *xmlParser) nodeTerm(el *xmlElement) Term {
	if about := el.attr(RDFNS, "about"); about != "" {
		return NewSym(joinURI(about))
	}
	if id := el.attr(RDFNS, "ID"); el.hasAttr(RDFNS, "ID") && id != "" {
		return NewSym(joinURI("#" + id))
	}
	if el.hasAttr(RDFNS, "nodeID") {
		return p.bnodeFor(el.attr(RDFNS, "nodeID"))
	}
	return p.store.NewBlank()
}

func (p *xmlParser) nodeAt(el *xmlElement) Term {
	subject := p.nodeTerm(el)
	p.nodeBody(subject, el)
	return subject
}

func (p *xmlParser) nodeBody(subject Term, el *xmlElement) {
	if el.uri != RDFNS+"Description" {
		p.store.Add(subject, NewSym(RDFNS+"type"), NewSym(joinURI(el.uri)))
	}
	props := p.propertyAttrs(el)
	for i := len(props) - 1; i >= 0; i-- {
		a := props[i]
		if el.uri == RDFNS+"Description" && a.uri == RDFNS && a.local == "type" {
			p.store.Add(subject, NewSym(RDFNS+"type"), NewSym(joinURI(a.value)))
			continue
		}
		var obj Term = &Lit{Value: a.value, Lang: el.lang}
		if a.uri == RDFNS && a.local == "type" {
			obj = NewSym(joinURI(a.value))
		}
		p.store.Add(subject, NewSym(a.uri+a.local), obj)
	}
	p.properties(subject, el)
}

func (p *xmlParser) propertyAttrs(el *xmlElement) []xmlAttr {
	var out []xmlAttr
	for _, a := range el.attrs {
		if a.uri == XMLNS {
			continue
		}
		if a.uri == RDFNS {
			switch a.local {
			case "about", "ID", "nodeID", "resource", "parseType", "datatype", "li":
				continue
			}
		}
		out = append(out, a)
	}
	return out
}

func (p *xmlParser) literal(el *xmlElement, value string) *Lit {
	if dt := el.attr(RDFNS, "datatype"); el.hasAttr(RDFNS, "datatype") {
		return &Lit{Value: value, Datatype: joinURI(dt)}
	}
	return &Lit{Value: value, Lang: el.lang}
}

func singleText(el *xmlElement) (string, bool) {
	if len(el.children) == 1 && el.children[0].el == nil {
		return el.children[0].text, true
	}
	return "", false
}

func (p *xmlParser) properties(subject Term, el *xmlElement) {
	if text, ok := singleText(el); ok {
		p.store.Add(subject, NewSym(RDFNS+"value"), &Lit{Value: text, Lang: el.lang})
		return
	}
	counter := 1
	for _, child := range el.children {
		if child.el == nil {
			continue
		}
		p.property(subject, child.el, &counter)
	}
}

func (p *xmlParser) property(subject Term, el *xmlElement, counter *int) {
	pred := el.uri
	if pred == RDFNS+"li" {
		pred = RDFNS + "_" + strconv.Itoa(*counter)
		*counter++
	}
	predTerm := NewSym(pred)

	switch el.attr(RDFNS, "parseType") {
	case "Resource":
		b := p.store.NewBlank()
		p.store.Add(subject, predTerm, b)
		p.properties(b, el)
		return
	case "Collection":
		list := p.store.NewBlank()
		p.store.Add(subject, predTerm, list)
		p.store.Add(list, NewSym(RDFNS+"type"), NewSym(RDFNS+"List"))
		idx := 1
		for _, child := range el.children {
			if child.el == nil {
				continue
			}
			obj := p.nodeTerm(child.el)
			p.store.Add(list, NewSym(RDFNS+"_"+strconv.Itoa(idx)), obj)
			idx++
			p.nodeBody(obj, child.el)
		}
		return
	case "Literal":
		text := ""
		for _, child := range el.children {
			if child.el == nil {
				text += child.text
			} else {
				text += innerXML(child.el)
			}
		}
		p.store.Add(subject, predTerm, &Lit{Value: text, Datatype: RDFNS + "XMLLiteral"})
		return
	}

	if el.hasAttr(RDFNS, "resource") || el.hasAttr(RDFNS, "nodeID") || len(p.propertyAttrs(el)) > 0 {
		var obj Term
		if el.hasAttr(RDFNS, "resource") {
			obj = NewSym(joinURI(el.attr(RDFNS, "resource")))
		} else if el.hasAttr(RDFNS, "nodeID") {
			obj = p.bnodeFor(el.attr(RDFNS, "nodeID"))
		} else {
			obj = p.store.NewBlank()
		}
		p.store.Add(subject, predTerm, obj)
		props := p.propertyAttrs(el)
		for i := len(props) - 1; i >= 0; i-- {
			a := props[i]
			var value Term
			if a.uri == RDFNS && a.local == "type" {
				value = NewSym(joinURI(a.value))
			} else {
				value = &Lit{Value: a.value, Lang: el.lang}
			}
			p.store.Add(obj, NewSym(a.uri+a.local), value)
		}
		p.properties(obj, el)
		return
	}

	if len(el.children) == 0 {
		p.store.Add(subject, predTerm, &Lit{Value: ""})
		return
	}
	if text, ok := singleText(el); ok {
		p.store.Add(subject, predTerm, p.literal(el, text))
		return
	}
	for _, child := range el.children {
		if child.el == nil {
			continue
		}
		obj := p.nodeTerm(child.el)
		p.store.Add(subject, predTerm, obj)
		p.nodeBody(obj, child.el)
	}
}

func innerXML(el *xmlElement) string {
	var b strings.Builder
	b.WriteString("<")
	if el.uri != "" {
		b.WriteString(el.uri)
	}
	b.WriteString(el.local)
	for _, a := range el.attrs {
		b.WriteString(" " + a.local + "=\"" + a.value + "\"")
	}
	b.WriteString(">")
	for _, child := range el.children {
		if child.el == nil {
			b.WriteString(child.text)
		} else {
			b.WriteString(innerXML(child.el))
		}
	}
	b.WriteString("</" + el.local + ">")
	return b.String()
}

func ResourceURI(store *Store, t Term) string {
	switch x := t.(type) {
	case *Sym:
		return x.URI
	case *Lit:
		return x.Value
	}
	if t == nil {
		return ""
	}
	for _, v := range store.Targets(t, RDFNS+"value") {
		return v.Text()
	}
	return t.NT()
}
