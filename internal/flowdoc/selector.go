package flowdoc

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

type textPosition struct {
	Type  string `json:"type"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

type cssPosition struct {
	Type      string        `json:"type"`
	Value     string        `json:"value"`
	RefinedBy *textPosition `json:"refinedBy,omitempty"`
}

func SelectorFor(root, node *html.Node) string {
	if root == nil || node == nil {
		return ""
	}
	rootEl := root
	if rootEl.Type != html.ElementNode {
		rootEl = findBody(root)
	}
	if rootEl == nil {
		return ""
	}
	cur := node
	if cur.Type != html.ElementNode {
		cur = parentElement(cur)
	}
	if cur == rootEl {
		return ""
	}
	target := cur
	acc := ""
	for cur != nil && cur != rootEl {
		joiner := ""
		if acc != "" {
			joiner = " > "
		}
		if id, ok := attrOf(cur, "id"); ok && id != "" {
			return "#" + cssEscape(id) + joiner + acc
		}
		if prev := previousElement(cur); prev != nil {
			if id, ok := attrOf(prev, "id"); ok && id != "" {
				cand := "#" + cssEscape(id) + " + " + strings.ToLower(cur.Data) + joiner + acc
				if uniqueMatch(rootEl, cand, target) {
					return cand
				}
			}
		}
		acc = strings.ToLower(cur.Data) + childPseudo(cur) + joiner + acc
		if uniqueMatch(rootEl, acc, target) {
			return acc
		}
		cur = parentElement(cur)
	}
	return ""
}

func childPseudo(n *html.Node) string {
	parent := parentElement(n)
	if parent == nil {
		return ""
	}
	onlyChild := previousElement(n) == nil && nextElement(n) == nil
	onlyOfType := !hasSiblingOfType(n, -1) && !hasSiblingOfType(n, 1)
	if onlyOfType || onlyChild {
		return ""
	}
	if previousElement(n) == nil {
		return ":first-child"
	}
	if !hasSiblingOfType(n, -1) {
		return ":first-of-type"
	}
	if nextElement(n) == nil {
		return ":last-child"
	}
	if !hasSiblingOfType(n, 1) {
		return ":last-of-type"
	}
	idx := 0
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		idx++
		if c == n {
			break
		}
	}
	return ":nth-child(" + strconv.Itoa(idx) + ")"
}

func uniqueMatch(root *html.Node, selector string, want *html.Node) bool {
	all := QuerySelectorAll(root, selector)
	return len(all) == 1 && all[0] == want
}

func QuerySelector(root *html.Node, selector string) *html.Node {
	all := QuerySelectorAll(root, selector)
	if len(all) == 0 {
		return nil
	}
	return all[0]
}

func QuerySelectorAll(root *html.Node, selector string) []*html.Node {
	if root == nil {
		return nil
	}
	var sels []cssSelector
	for _, part := range splitTop(selector, ',') {
		if sel, ok := parseSelector(strings.TrimSpace(part)); ok {
			sels = append(sels, sel)
		}
	}
	if len(sels) == 0 {
		return nil
	}
	seen := map[*html.Node]bool{}
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				for _, sel := range sels {
					if matchesSelector(c, sel) {
						if !seen[c] {
							seen[c] = true
							out = append(out, c)
						}
						break
					}
				}
				walk(c)
			}
		}
	}
	if root.Type == html.ElementNode {
		walk(root)
	} else {
		for c := root.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				for _, sel := range sels {
					if matchesSelector(c, sel) {
						if !seen[c] {
							seen[c] = true
							out = append(out, c)
						}
						break
					}
				}
				walk(c)
			}
		}
	}
	return out
}

func (d *Doc) RangeFromSelector(root *html.Node, selectorJSON []byte) (Range, error) {
	r, err := d.rangeFromSelector(root, selectorJSON)
	if err != nil {
		return Range{}, err
	}
	if d.readable && !d.rangeVisible(r.Start) {
		return Range{}, ErrOutsideContent
	}
	return r, nil
}

func (d *Doc) rangeVisible(off int) bool {
	if len(d.Blocks) == 0 {
		return false
	}
	i := d.BlockAt(off)
	if i < 0 || i >= len(d.Blocks) {
		return false
	}
	blk := d.Blocks[i]
	return off >= blk.Start && off <= blk.End
}

func (d *Doc) rangeFromSelector(root *html.Node, selectorJSON []byte) (Range, error) {
	if d == nil {
		return Range{}, errors.New("flowdoc: nil doc")
	}
	var head struct {
		Type      string        `json:"type"`
		Value     string        `json:"value"`
		Start     int           `json:"start"`
		End       int           `json:"end"`
		RefinedBy *textPosition `json:"refinedBy"`
	}
	if err := json.Unmarshal(selectorJSON, &head); err != nil {
		return Range{}, err
	}
	switch head.Type {
	case "TextPositionSelector":
		return d.rangeFromRawOffsets(root, head.Start, head.End)
	case "CssSelector":
		el := QuerySelector(root, head.Value)
		if el == nil {
			return Range{}, fmt.Errorf("flowdoc: selector %q did not match", head.Value)
		}
		if head.RefinedBy != nil {
			if head.RefinedBy.Type != "" && head.RefinedBy.Type != "TextPositionSelector" {
				return Range{}, errors.New("flowdoc: unsupported refinement")
			}
			return d.rangeFromRawOffsets(el, head.RefinedBy.Start, head.RefinedBy.End)
		}
		return d.rangeOfElement(el)
	}
	return Range{}, fmt.Errorf("flowdoc: unsupported selector type %q", head.Type)
}

func (d *Doc) rangeFromRawOffsets(el *html.Node, startRaw, endRaw int) (Range, error) {
	s, ok := d.offsetInElement(el, startRaw, false)
	if !ok {
		return Range{}, errors.New("flowdoc: cannot map start offset")
	}
	e, ok := d.offsetInElement(el, endRaw, true)
	if !ok {
		return Range{}, errors.New("flowdoc: cannot map end offset")
	}
	if e < s {
		s, e = e, s
	}
	return Range{Start: s, End: e}, nil
}

func (d *Doc) rangeOfElement(el *html.Node) (Range, error) {
	var first, last *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			if utf16Len(n.Data) > 0 {
				if first == nil {
					first = n
				}
				last = n
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(el)
	if first == nil {
		if off, ok := d.imageOffset(el); ok {
			return Range{Start: off, End: off}, nil
		}
		return Range{}, errors.New("flowdoc: element has no text")
	}
	s, ok := d.OffsetOf(first, 0)
	if !ok {
		return Range{}, errors.New("flowdoc: cannot map element start")
	}
	e, ok := d.OffsetOf(last, utf16Len(last.Data))
	if !ok {
		return Range{}, errors.New("flowdoc: cannot map element end")
	}
	return Range{Start: s, End: e}, nil
}

func (d *Doc) imageOffset(el *html.Node) (int, bool) {
	if off, ok := d.imageAt[el]; ok {
		return off, true
	}
	var found int
	var node *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if node != nil {
			return
		}
		if off, ok := d.imageAt[n]; ok {
			found = off
			node = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(el)
	if node == nil {
		return 0, false
	}
	return found, true
}

func (d *Doc) SelectorFromRange(root *html.Node, r Range) ([]byte, error) {
	if d == nil {
		return nil, errors.New("flowdoc: nil doc")
	}
	if r.End < r.Start {
		r.Start, r.End = r.End, r.Start
	}
	if r.Start == r.End {
		if node := d.imageNode[r.Start]; node != nil {
			if sel := SelectorFor(root, node); sel != "" {
				return json.Marshal(cssPosition{Type: "CssSelector", Value: sel})
			}
		}
	}
	startNode, startRaw, ok := d.NodeAt(r.Start)
	if !ok {
		return nil, errors.New("flowdoc: range start outside document")
	}
	endNode, endRaw, ok := d.nodeAtEnd(r.End)
	if !ok {
		return nil, errors.New("flowdoc: range end outside document")
	}
	if root == nil {
		root = startNode
	}
	ca := commonAncestor(startNode, endNode)
	target := ca
	if target != nil && target.Type != html.ElementNode {
		target = parentElement(target)
	}
	if target != nil {
		if sel := SelectorFor(root, target); sel != "" {
			relStart, ok1 := rawOffsetInNode(target, startNode, startRaw)
			relEnd, ok2 := rawOffsetInNode(target, endNode, endRaw)
			if ok1 && ok2 {
				if relEnd < relStart {
					relStart, relEnd = relEnd, relStart
				}
				if !sameElementText(d, target, r) {
					pos := cssPosition{
						Type:  "CssSelector",
						Value: sel,
						RefinedBy: &textPosition{
							Type:  "TextPositionSelector",
							Start: relStart,
							End:   relEnd,
						},
					}
					return json.Marshal(pos)
				}
				return json.Marshal(cssPosition{Type: "CssSelector", Value: sel})
			}
		}
	}
	rawStart, ok1 := rawOffsetInNode(root, startNode, startRaw)
	rawEnd, ok2 := rawOffsetInNode(root, endNode, endRaw)
	if !ok1 || !ok2 {
		return nil, errors.New("flowdoc: cannot map range to document root")
	}
	if rawEnd < rawStart {
		rawStart, rawEnd = rawEnd, rawStart
	}
	pos := textPosition{Type: "TextPositionSelector", Start: rawStart, End: rawEnd}
	return json.Marshal(pos)
}

func (d *Doc) nodeAtEnd(offset int) (*html.Node, int, bool) {
	if d == nil || len(d.pieces) == 0 {
		return nil, 0, false
	}
	if offset <= 0 {
		p := d.pieces[0]
		return p.node, p.rawU16From, true
	}
	if offset > utf16Len(d.text) {
		offset = utf16Len(d.text)
	}
	for i := range d.pieces {
		p := d.pieces[i]
		if p.docEnd < offset {
			continue
		}
		if p.docEnd == offset {
			if p.collapsed() {
				return p.node, p.rawU16To, true
			}
			return p.node, p.rawU16From + (offset - p.docStart), true
		}
		if p.docStart < offset {
			if p.collapsed() {
				return p.node, p.rawU16To, true
			}
			return p.node, p.rawU16From + (offset - p.docStart), true
		}
		return p.node, p.rawU16From, true
	}
	last := d.pieces[len(d.pieces)-1]
	return last.node, last.rawU16To, true
}

func commonAncestor(a, b *html.Node) *html.Node {
	if a == nil || b == nil {
		return nil
	}
	seen := map[*html.Node]bool{}
	for n := a; n != nil; n = n.Parent {
		seen[n] = true
	}
	for n := b; n != nil; n = n.Parent {
		if seen[n] {
			return n
		}
	}
	return nil
}

func rawOffsetInNode(el, node *html.Node, nodeOff int) (int, bool) {
	raw := 0
	found := false
	var walk func(*html.Node) bool
	walk = func(n *html.Node) bool {
		if n.Type == html.TextNode {
			if n == node {
				found = true
				return true
			}
			raw += utf16Len(n.Data)
			return false
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if walk(c) {
				return true
			}
		}
		return false
	}
	if !walk(el) || !found {
		return 0, false
	}
	return raw + nodeOff, true
}

func sameElementText(d *Doc, el *html.Node, r Range) bool {
	var sb strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			sb.WriteString(n.Data)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(el)
	return strings.TrimSpace(d.slice(r.Start, r.End)) == strings.TrimSpace(sb.String())
}

func SnapshotSortIndex(root *html.Node, d *Doc, offset int) string {
	if root == nil || d == nil {
		return ""
	}
	node, nodeOff, ok := d.NodeAt(offset)
	if !ok || node == nil {
		return ""
	}
	count := 0
	found := false
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found {
			return
		}
		if n.Type == html.TextNode {
			if n == node {
				count += nodeOff
				found = true
				return
			}
			count += utf16Len(strings.TrimSpace(n.Data))
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	if !found {
		return ""
	}
	s := strconv.Itoa(count)
	if len(s) > 7 {
		return s[:7]
	}
	return strings.Repeat("0", 7-len(s)) + s
}
