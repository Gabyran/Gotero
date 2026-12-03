package note

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	AtomCitation = "citation"
	AtomImage    = "image"

	tagAnnotation = "annotation:"

	CitationFontSize = 13.5
	markAtom         = 0xF0000
)

type Atom struct {
	Kind       string
	HTML       string
	Label      string
	Key        string
	Annotation string
	Width      float32
	Height     float32
}

func AnnotationTag(class, data string) string {
	return tagAnnotation + class + ":" + data
}

func ParseAnnotationTag(tag string) (class, data string, ok bool) {
	rest, ok := strings.CutPrefix(tag, tagAnnotation)
	if !ok {
		return "", "", false
	}
	class, data, ok = strings.Cut(rest, ":")
	return class, data, ok
}

func AtomOf(at *richtext.Attachment) (*Atom, bool) {
	if at == nil {
		return nil, false
	}
	a, ok := at.Data.(*Atom)
	return a, ok
}

func (n *Note) Attr(key string) string {
	for _, a := range n.attrs {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func (n *Note) SetAttr(key, val string) {
	for i, a := range n.attrs {
		if a.Key == key {
			n.attrs[i].Val = val
			return
		}
	}
	n.attrs = append(n.attrs, xhtml.Attribute{Key: key, Val: val})
}

func Fragment(html string) (richtext.Text, bool) {
	n := Parse(`<div data-schema-version="` + SchemaVersion + `">` + html + `</div>`)
	return n.Text, !n.ReadOnly
}

func annotationSpan(n *xhtml.Node) (string, bool) {
	if n.DataAtom != atom.Span || len(n.Attr) != 2 {
		return "", false
	}
	class, _ := attrOf(n, "class")
	data, ok := attrOf(n, "data-annotation")
	if !ok || class != "highlight" && class != "underline" {
		return "", false
	}
	return AnnotationTag(class, data), true
}

func atomOf(n *xhtml.Node) *Atom {
	switch {
	case n.DataAtom == atom.Img:
		a := &Atom{Kind: AtomImage, Label: "图片"}
		a.Key, _ = attrOf(n, "data-attachment-key")
		a.Annotation, _ = attrOf(n, "data-annotation")
		if alt, ok := attrOf(n, "alt"); ok && alt != "" {
			a.Label = alt
		}
		w, _ := attrOf(n, "width")
		h, _ := attrOf(n, "height")
		a.Width, a.Height = side(w), side(h)
		a.HTML = renderRaw(n)
		return a
	case n.DataAtom == atom.Span && hasClass(n, "citation"):
		if _, ok := attrOf(n, "data-citation"); !ok {
			return nil
		}
		a := &Atom{Kind: AtomCitation, Label: strings.Join(strings.Fields(textOf(n)), " "), HTML: renderRaw(n)}
		a.Width, a.Height = citationTextSize(a.Label)
		return a
	}
	return nil
}

func citationTextSize(label string) (w, h float32) {
	if strings.TrimSpace(label) == "" {
		return 1, 1
	}
	return ui.ShapeText(label, ui.Font{Size: CitationFontSize}, 0).Size()
}

func side(s string) float32 {
	v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(s), "px"), 32)
	if err != nil || v <= 0 || v > 1e5 {
		return 0
	}
	return float32(v)
}

func textOf(n *xhtml.Node) string {
	if n.Type == xhtml.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(textOf(c))
	}
	return b.String()
}

func renderRaw(n *xhtml.Node) string {
	var b strings.Builder
	writeRaw(&b, n)
	return b.String()
}

func writeRaw(b *strings.Builder, n *xhtml.Node) {
	switch n.Type {
	case xhtml.TextNode:
		escText(b, n.Data)
	case xhtml.ElementNode:
		b.WriteString("<" + n.Data)
		for _, a := range n.Attr {
			fmt.Fprintf(b, ` %s="%s"`, a.Key, escAttr(a.Val))
		}
		b.WriteString(">")
		switch n.DataAtom {
		case atom.Img, atom.Br, atom.Hr, atom.Wbr, atom.Input:
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			writeRaw(b, c)
		}
		b.WriteString("</" + n.Data + ">")
	}
}

func (n *Note) takeAtom(x *xhtml.Node) bool {
	a := atomOf(x)
	if a == nil {
		return false
	}
	x.Type, x.Data, x.DataAtom, x.Attr = xhtml.TextNode, string(rune(markAtom+len(n.atoms))), 0, nil
	x.FirstChild, x.LastChild = nil, nil
	n.atoms = append(n.atoms, a)
	return true
}

func (n *Note) atomRuns(text string, a richtext.Attributes) []richtext.Run {
	var out []richtext.Run
	start := 0
	for i, r := range text {
		k := int(r) - markAtom
		if k < 0 || k >= len(n.atoms) {
			continue
		}
		if i > start {
			out = append(out, richtext.Run{Text: text[start:i], Attributes: a})
		}
		at := n.atoms[k]
		x := a
		x.Attachment = &richtext.Attachment{Name: at.Label, Width: at.Width, Height: at.Height, Data: at}
		out = append(out, richtext.Run{Text: string(richtext.ObjectReplacement), Attributes: x})
		start = i + len(string(r))
	}
	if start < len(text) {
		out = append(out, richtext.Run{Text: text[start:], Attributes: a})
	}
	return out
}
