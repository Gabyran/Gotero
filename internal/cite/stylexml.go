package cite

import (
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"sort"
	"strings"
)

type xmlNode struct {
	name       string
	attrs      map[string]string
	parent     *xmlNode
	kids       []*xmlNode
	openFrom   int
	openTo     int
	closeFrom  int
	closeTo    int
	selfClosed bool
}

func (n *xmlNode) kid(name string) *xmlNode {
	for _, k := range n.kids {
		if k.name == name {
			return k
		}
	}
	return nil
}

func (n *xmlNode) each(fn func(*xmlNode)) {
	fn(n)
	for _, k := range n.kids {
		k.each(fn)
	}
}

func parseXMLNodes(text string) (*xmlNode, error) {
	dec := xml.NewDecoder(strings.NewReader(text))
	var root, current *xmlNode
	for {
		from := int(dec.InputOffset())
		token, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		to := int(dec.InputOffset())
		switch t := token.(type) {
		case xml.StartElement:
			n := &xmlNode{name: t.Name.Local, attrs: map[string]string{}, parent: current, openFrom: from, openTo: to}
			for _, a := range t.Attr {
				n.attrs[a.Name.Local] = a.Value
			}
			if current != nil {
				current.kids = append(current.kids, n)
			} else {
				root = n
			}
			current = n
		case xml.EndElement:
			current.closeFrom, current.closeTo = from, to
			current.selfClosed = from == to
			current = current.parent
		}
	}
	if root == nil {
		return nil, errors.New("cite: empty style")
	}
	return root, nil
}

type styleSheet struct {
	text  string
	root  *xmlNode
	edits []textEdit
	tags  map[*xmlNode]string
}

type textEdit struct {
	from, to int
	text     string
}

func newStyleSheet(text string) (*styleSheet, error) {
	root, err := parseXMLNodes(text)
	if err != nil {
		return nil, err
	}
	if root.name != "style" {
		return nil, errors.New("cite: not a CSL style")
	}
	return &styleSheet{text: text, root: root, tags: map[*xmlNode]string{}}, nil
}

func (d *styleSheet) openTag(n *xmlNode) string {
	if tag, ok := d.tags[n]; ok {
		return tag
	}
	return d.text[n.openFrom:n.openTo]
}

func attrPattern(name string) *regexp.Regexp {
	return regexp.MustCompile(`\s+` + regexp.QuoteMeta(name) + `\s*=\s*("[^"]*"|'[^']*')`)
}

func (d *styleSheet) removeAttr(n *xmlNode, name string) {
	if _, ok := n.attrs[name]; !ok {
		return
	}
	delete(n.attrs, name)
	d.tags[n] = attrPattern(name).ReplaceAllLiteralString(d.openTag(n), "")
}

func (d *styleSheet) setAttr(n *xmlNode, name, value string) {
	d.removeAttr(n, name)
	n.attrs[name] = value
	tag := d.openTag(n)
	end := strings.LastIndex(tag, ">")
	if strings.HasSuffix(tag, "/>") {
		end = len(tag) - 2
	}
	d.tags[n] = strings.TrimRight(tag[:end], " \t\r\n") + " " + name + `="` + escapeXML(value) + `"` + tag[end:]
}

func (d *styleSheet) prepend(n *xmlNode, content string) {
	if !n.selfClosed {
		d.edits = append(d.edits, textEdit{n.openTo, n.openTo, content})
		return
	}
	tag := d.openTag(n)
	d.tags[n] = strings.TrimRight(strings.TrimSuffix(tag, "/>"), " \t\r\n") + ">" + content + "</" + n.name + ">"
}

func (d *styleSheet) append(n *xmlNode, content string) {
	if n.selfClosed {
		d.prepend(n, content)
		return
	}
	d.edits = append(d.edits, textEdit{n.closeFrom, n.closeFrom, content})
}

func (d *styleSheet) replaceBody(n *xmlNode, content string) {
	d.edits = append(d.edits, textEdit{n.openTo, n.closeFrom, content})
}

func (d *styleSheet) remove(n *xmlNode) {
	d.edits = append(d.edits, textEdit{n.openFrom, n.closeTo, ""})
}

func (d *styleSheet) String() string {
	edits := append([]textEdit{}, d.edits...)
	for n, tag := range d.tags {
		edits = append(edits, textEdit{n.openFrom, n.openTo, tag})
	}
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].from != edits[j].from {
			return edits[i].from < edits[j].from
		}
		return edits[i].to < edits[j].to
	})
	var b strings.Builder
	at := 0
	for _, e := range edits {
		if e.from < at {
			continue
		}
		b.WriteString(d.text[at:e.from])
		b.WriteString(e.text)
		at = e.to
	}
	b.WriteString(d.text[at:])
	return b.String()
}

func escapeXML(text string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(text))
	return b.String()
}
