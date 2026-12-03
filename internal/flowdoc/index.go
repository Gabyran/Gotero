package flowdoc

import (
	"sort"
	"unicode/utf8"

	"golang.org/x/net/html"
)

type piece struct {
	node       *html.Node
	rawStart   int
	rawEnd     int
	rawU16From int
	rawU16To   int
	docStart   int
	docEnd     int
}

type textNode struct {
	node   *html.Node
	u16Len int
	pieces []piece
}

func (p piece) collapsed() bool {
	return p.docEnd-p.docStart != p.rawU16To-p.rawU16From
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16LenRune(r)
	}
	return n
}

func utf16LenRune(r rune) int {
	if r > 0xFFFF {
		return 2
	}
	return 1
}

func byteIndexForUTF16(s string, off int) int {
	if off <= 0 {
		return 0
	}
	units := 0
	for i, r := range s {
		w := utf16LenRune(r)
		if units+w > off {
			return i
		}
		units += w
		if units == off {
			return i + utf8.RuneLen(r)
		}
	}
	return len(s)
}

func runeLenUTF16Prefix(s string, off int) int {
	b := byteIndexForUTF16(s, off)
	return utf8.RuneCountInString(s[:b])
}

func (d *Doc) OffsetOf(node *html.Node, nodeOffset int) (int, bool) {
	if d == nil || node == nil {
		return 0, false
	}
	if node.Type != html.TextNode {
		return d.offsetOfElementBoundary(node, nodeOffset)
	}
	info := d.nodes[node]
	if info == nil {
		return 0, false
	}
	if nodeOffset < 0 {
		nodeOffset = 0
	}
	if nodeOffset > info.u16Len {
		nodeOffset = info.u16Len
	}
	if len(info.pieces) == 0 {
		return 0, false
	}
	prevEnd := -1
	for _, p := range info.pieces {
		if nodeOffset < p.rawU16From {
			if prevEnd >= 0 {
				return prevEnd, true
			}
			return p.docStart, true
		}
		if nodeOffset > p.rawU16To {
			prevEnd = p.docEnd
			continue
		}
		if p.collapsed() {
			if nodeOffset >= p.rawU16To {
				return p.docEnd, true
			}
			return p.docStart, true
		}
		return p.docStart + (nodeOffset - p.rawU16From), true
	}
	return prevEnd, prevEnd >= 0
}

func (d *Doc) NodeAt(offset int) (*html.Node, int, bool) {
	if d == nil || len(d.pieces) == 0 {
		return nil, 0, false
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= utf16Len(d.text) {
		last := d.pieces[len(d.pieces)-1]
		return last.node, last.rawU16To, true
	}
	i := sort.Search(len(d.pieces), func(i int) bool {
		return d.pieces[i].docEnd > offset
	})
	if i >= len(d.pieces) {
		last := d.pieces[len(d.pieces)-1]
		return last.node, last.rawU16To, true
	}
	p := d.pieces[i]
	if offset < p.docStart {
		if i+1 < len(d.pieces) {
			next := d.pieces[i+1]
			return next.node, next.rawU16From, true
		}
		return p.node, p.rawU16From, true
	}
	if p.collapsed() {
		if offset >= p.docEnd {
			return p.node, p.rawU16To, true
		}
		return p.node, p.rawU16From, true
	}
	delta := offset - p.docStart
	return p.node, p.rawU16From + delta, true
}

func (d *Doc) OffsetOfRune(node *html.Node, nodeOffset int) (int, bool) {
	if d == nil || node == nil {
		return 0, false
	}
	if node.Type != html.TextNode {
		t := firstTextNode(node)
		if t == nil {
			return 0, false
		}
		node = t
		nodeOffset = 0
	}
	rs := []rune(node.Data)
	if nodeOffset < 0 {
		nodeOffset = 0
	}
	if nodeOffset > len(rs) {
		nodeOffset = len(rs)
	}
	return d.OffsetOf(node, utf16Len(string(rs[:nodeOffset])))
}

func (d *Doc) NodeAtRune(offset int) (*html.Node, int, bool) {
	if d == nil {
		return nil, 0, false
	}
	u16 := d.UTF16Offset(offset)
	node, nodeOff, ok := d.NodeAt(u16)
	if !ok || node == nil {
		return nil, 0, false
	}
	raw := node.Data[:byteIndexForUTF16(node.Data, nodeOff)]
	return node, utf8.RuneCountInString(raw), true
}

func (d *Doc) UTF16Offset(runeOffset int) int {
	if d == nil {
		return 0
	}
	if runeOffset <= 0 {
		return 0
	}
	rs := []rune(d.text)
	if runeOffset > len(rs) {
		runeOffset = len(rs)
	}
	return utf16Len(string(rs[:runeOffset]))
}

func (d *Doc) RuneOffset(utf16Offset int) int {
	if d == nil {
		return 0
	}
	rs := []rune(d.text)
	return runeLenUTF16Prefix(string(rs), utf16Offset)
}

func (d *Doc) slice(start, end int) string {
	rs := []rune(d.text)
	s := d.RuneOffset(start)
	e := d.RuneOffset(end)
	if s < 0 {
		s = 0
	}
	if e > len(rs) {
		e = len(rs)
	}
	if s > e {
		return ""
	}
	return string(rs[s:e])
}

func (d *Doc) offsetInElement(el *html.Node, rawOff int, atEnd bool) (int, bool) {
	type entry struct {
		node *html.Node
		u16  int
	}
	var entries []entry
	total := 0
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			l := utf16Len(n.Data)
			if l > 0 {
				entries = append(entries, entry{n, l})
				total += l
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(el)
	if len(entries) == 0 {
		return 0, false
	}
	if rawOff <= 0 {
		return d.OffsetOf(entries[0].node, 0)
	}
	if rawOff >= total {
		last := entries[len(entries)-1]
		return d.OffsetOf(last.node, last.u16)
	}
	acc := 0
	for _, e := range entries {
		limit := acc + e.u16
		if rawOff < limit || atEnd && rawOff == limit {
			local := rawOff - acc
			if off, ok := d.OffsetOf(e.node, local); ok {
				return off, true
			}
			return d.OffsetOf(e.node, 0)
		}
		acc = limit
	}
	return d.OffsetOf(entries[len(entries)-1].node, entries[len(entries)-1].u16)
}

func (d *Doc) offsetOfElementBoundary(el *html.Node, k int) (int, bool) {
	var children []*html.Node
	for c := el.FirstChild; c != nil; c = c.NextSibling {
		children = append(children, c)
	}
	if k < 0 {
		k = 0
	}
	if k > len(children) {
		k = len(children)
	}
	before := 0
	hasBefore := false
	for i, c := range children {
		if i < k {
			if t := lastMappedText(d, c); t != nil {
				if off, ok := d.OffsetOf(t, utf16Len(t.Data)); ok {
					before = off
					hasBefore = true
				}
			}
			continue
		}
		if t := firstMappedText(d, c); t != nil {
			if off, ok := d.OffsetOf(t, 0); ok {
				return off, true
			}
		}
	}
	if hasBefore {
		return before, true
	}
	if t := firstMappedText(d, el); t != nil {
		return d.OffsetOf(t, 0)
	}
	return 0, false
}

func firstMappedText(d *Doc, n *html.Node) *html.Node {
	if n.Type == html.TextNode {
		if info := d.nodes[n]; info != nil && len(info.pieces) > 0 {
			return n
		}
		return nil
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if t := firstMappedText(d, c); t != nil {
			return t
		}
	}
	return nil
}

func lastMappedText(d *Doc, n *html.Node) *html.Node {
	if n.Type == html.TextNode {
		if info := d.nodes[n]; info != nil && len(info.pieces) > 0 {
			return n
		}
		return nil
	}
	for c := n.LastChild; c != nil; c = c.PrevSibling {
		if t := lastMappedText(d, c); t != nil {
			return t
		}
	}
	return nil
}

func firstTextNode(n *html.Node) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.TextNode {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if t := firstTextNode(c); t != nil {
			return t
		}
	}
	return nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
