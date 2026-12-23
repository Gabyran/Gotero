package note

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	AtomCitation = "citation"
	AtomImage    = "image"
	AtomHR       = "hr"
	AtomMath     = "math"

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
	Latex      string
	Block      bool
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
	case n.DataAtom == atom.Hr:
		if len(n.Attr) > 0 {
			return nil
		}
		return &Atom{Kind: AtomHR, Label: "分隔线", HTML: "<hr>", Width: 360, Height: 12}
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
	case n.DataAtom == atom.Span && hasClass(n, "math"):
		latex, _ := stripMathDelims(textOf(n), false)
		return newMathAtom(latex, false, formatMathHTML(latex, false))
	case n.DataAtom == atom.Pre && hasClass(n, "math"):
		latex, _ := stripMathDelims(textOf(n), true)
		return newMathAtom(latex, true, formatMathHTML(latex, true))
	}
	return nil
}

func NewMathAtom(latex string, block bool) *Atom {
	return newMathAtom(latex, block, formatMathHTML(latex, block))
}

func NewMathAttachment(latex string, block bool) *richtext.Attachment {
	a := NewMathAtom(latex, block)
	return &richtext.Attachment{Name: a.Label, Width: a.Width, Height: a.Height, Data: a}
}

func BlockMathStyle(base richtext.ParagraphStyle) richtext.ParagraphStyle {
	return richtext.ParagraphStyle{ID: mathBlockID, Quote: base.Quote, QuoteDepth: base.QuoteDepth}
}

func IsBlockMathStyle(st richtext.ParagraphStyle) bool {
	return st.ID == mathBlockID
}

func newMathAtom(latex string, block bool, rawHTML string) *Atom {
	if rawHTML == "" {
		rawHTML = formatMathHTML(latex, block)
	}
	label := RenderMathUnicode(latex)
	if strings.TrimSpace(label) == "" {
		label = latex
	}
	w, h := mathTextSize(label, block)
	return &Atom{
		Kind:   AtomMath,
		HTML:   rawHTML,
		Label:  label,
		Latex:  latex,
		Block:  block,
		Width:  w,
		Height: h,
	}
}

func mathTextSize(label string, block bool) (w, h float32) {
	if strings.TrimSpace(label) == "" {
		if block {
			return 360, 32
		}
		return 20, 18
	}
	l := ui.ShapeText(label, s.FontSize(CitationFontSize), 0)
	if block {
		return max(l.Width+24, 360), max(l.Height+16, 32)
	}
	return max(l.Width+12, 20), max(l.Height+4, 18)
}

func citationTextSize(label string) (w, h float32) {
	if strings.TrimSpace(label) == "" {
		return 1, 1
	}
	l := ui.ShapeText(label, s.FontSize(CitationFontSize), 0)
	return l.Width, l.Height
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
