package csl

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strings"
)

type node struct {
	name   string
	attrs  map[string]string
	text   string
	kids   []*node
	parent *node
}

func (n *node) attr(k string) string {
	if n == nil {
		return ""
	}
	return n.attrs[k]
}

func (n *node) has(k string) bool {
	if n == nil {
		return false
	}
	_, ok := n.attrs[k]
	return ok
}

func (n *node) boolAttr(k string) bool {
	return n.attr(k) == "true"
}

func (n *node) kid(name string) *node {
	if n == nil {
		return nil
	}
	for _, c := range n.kids {
		if c.name == name {
			return c
		}
	}
	return nil
}

func (n *node) kidsNamed(name string) []*node {
	if n == nil {
		return nil
	}
	var out []*node
	for _, c := range n.kids {
		if c.name == name {
			out = append(out, c)
		}
	}
	return out
}

func (n *node) withAttr(k, v string) *node {
	if v == "" || n.attr(k) == v {
		return n
	}
	out := *n
	out.attrs = map[string]string{k: v}
	for name, value := range n.attrs {
		if name != k {
			out.attrs[name] = value
		}
	}
	return &out
}

func (n *node) up(k string) *node {
	for p := n; p != nil; p = p.parent {
		if p.has(k) {
			return p
		}
	}
	return nil
}

func (n *node) upValue(k string) string {
	if p := n.up(k); p != nil {
		return p.attrs[k]
	}
	return ""
}

const xmlNamespace = "http://www.w3.org/XML/1998/namespace"

var reSelfClosed = regexp.MustCompile(`<([A-Za-z:][^<>]*?)\s*/>`)

func parseTree(data []byte) (*node, error) {
	data = reSelfClosed.ReplaceAll(data, []byte("<${1} __self-closed=\"true\"/>"))
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	var root *node
	var stack []*node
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
			n := &node{name: t.Name.Local, attrs: map[string]string{}}
			for _, a := range t.Attr {
				key := a.Name.Local
				if a.Name.Space == xmlNamespace {
					key = "xml:" + a.Name.Local
				}
				n.attrs[key] = a.Value
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				n.parent = p
				p.kids = append(p.kids, n)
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
				s := string(t)
				if strings.TrimSpace(s) != "" {
					n := stack[len(stack)-1]
					n.text += s
				}
			}
		}
	}
	if root == nil {
		return nil, errors.New("empty xml")
	}
	return root, nil
}

type style struct {
	root                      *node
	class                     string
	version                   string
	defaultLocale             string
	macros                    map[string]*node
	citation                  *node
	bibliography              *node
	localeNodes               []*node
	hasBibliography           bool
	pageRangeFormat           string
	demoteNonDroppingParticle string
	initializeWithHyphen      bool
	uppercaseSubtitles        bool
	usesYearSuffixChecked     bool
	usesYearSuffix            bool
	hasInitWithChecked        bool
	hasInitWith               bool
	maxDisambigChecked        bool
	maxDisambig               int
}

var boolOptionDefaults = map[string]bool{
	"initialize-with-hyphen": true,
}

func newStyle(data []byte) (*style, error) {
	root, err := parseTree(data)
	if err != nil {
		return nil, err
	}
	if root.name != "style" {
		return nil, errors.New("style root element missing")
	}
	s := &style{
		root:                      root,
		class:                     root.attr("class"),
		version:                   root.attr("version"),
		defaultLocale:             root.attr("default-locale"),
		macros:                    map[string]*node{},
		pageRangeFormat:           root.attr("page-range-format"),
		demoteNonDroppingParticle: root.attr("demote-non-dropping-particle"),
		initializeWithHyphen:      root.attr("initialize-with-hyphen") != "false",
		uppercaseSubtitles:        root.attr("uppercase-subtitles") == "true",
	}
	for _, c := range root.kids {
		switch c.name {
		case "macro":
			if name := c.attr("name"); name != "" {
				s.macros[name] = c
			}
		case "citation":
			s.citation = c
		case "bibliography":
			s.bibliography = c
			s.hasBibliography = true
		case "locale":
			s.localeNodes = append(s.localeNodes, c)
		}
	}
	if s.class == "" {
		s.class = "in-text"
	}
	return s, nil
}

func (s *style) isNote() bool {
	return s.class == "note"
}

func (s *style) area(class string) *node {
	if class == "citation" {
		return s.citation
	}
	return s.bibliography
}
