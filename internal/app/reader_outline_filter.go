//go:build mygo_v0_pending

package app

import (
	"strings"

	"gotero/internal/pdfapi"
)

type outlineNode struct {
	item pdfapi.OutlineItem
	kids []*outlineNode
}

func outlineTree(items []pdfapi.OutlineItem) []*outlineNode {
	var root []*outlineNode
	var stack []*outlineNode
	for _, item := range items {
		for len(stack) > 0 && stack[len(stack)-1].item.Depth >= item.Depth {
			stack = stack[:len(stack)-1]
		}
		n := &outlineNode{item: item}
		if len(stack) == 0 {
			root = append(root, n)
		} else {
			parent := stack[len(stack)-1]
			parent.kids = append(parent.kids, n)
		}
		stack = append(stack, n)
	}
	return root
}

func outlineTitleMatches(title, query string) bool {
	return strings.Contains(strings.ToLower(title), query)
}

func outlineQueryText(query string) string {
	return strings.ToLower(query)
}

func (r *nativeReader) visibleOutline() []pdfapi.OutlineItem {
	if len(r.outline) == 0 {
		return nil
	}
	q := outlineQueryText(r.outlineQ)
	if q == "" {
		return r.outline
	}
	out := make([]pdfapi.OutlineItem, 0, len(r.outline))
	for _, n := range outlineTree(r.outline) {
		outlineKeepNode(n, q, &out)
	}
	return out
}

func outlineKeepNode(n *outlineNode, query string, out *[]pdfapi.OutlineItem) bool {
	mark := len(*out)
	*out = append(*out, n.item)
	childMatched := false
	for _, kid := range n.kids {
		if outlineKeepNode(kid, query, out) {
			childMatched = true
		}
	}
	if childMatched || outlineTitleMatches(n.item.Title, query) {
		return true
	}
	*out = (*out)[:mark]
	return false
}
