//go:build mygo_v0_pending

package app

import (
	"strings"

	"gotero/internal/xpi"
)

func xrenderCaptionText(n *xpi.ViewNode) string {
	if n == nil {
		return ""
	}
	return xrenderLabelTake(n.Attrs["label"], n.Text)
}

func xrenderLabelText(n *xpi.ViewNode) string {
	if n == nil {
		return ""
	}
	return xrenderLabelTake(n.Attrs["value"], n.Text, n.Attrs["label"])
}

func xrenderControlLabel(n *xpi.ViewNode) string {
	if n == nil {
		return ""
	}
	return xrenderLabelTake(n.Attrs["label"], n.Text)
}

func xrenderButtonText(n *xpi.ViewNode) string {
	if n == nil {
		return ""
	}
	return xrenderLabelTake(n.Attrs["label"], n.Text, n.Attrs["tooltiptext"])
}

type xrenderOptions struct {
	labels []string
	values []string
	sel    int
}

func xrenderSelectOptions(n *xpi.ViewNode) xrenderOptions {
	out := xrenderOptions{sel: -1}
	if n == nil {
		return out
	}
	var items []*xpi.ViewNode
	xrenderWalkChildren(n, func(c *xpi.ViewNode) {
		if c.Tag == "menuitem" || c.Tag == "option" {
			items = append(items, c)
		}
	})
	if len(items) == 0 {
		return out
	}
	used := map[string]int{}
	for _, it := range items {
		base := xrenderOptionText(it)
		label := xrenderDuplicateSuffix(base, used[base])
		used[base]++
		out.labels = append(out.labels, label)
		out.values = append(out.values, it.Value)
	}
	for i, it := range items {
		if xrenderIsTrue(it.Attrs["selected"]) {
			out.sel = i
			break
		}
	}
	if out.sel < 0 {
		for i, it := range items {
			if it.Value != "" && it.Value == n.Value {
				out.sel = i
				break
			}
		}
	}
	if out.sel < 0 {
		out.sel = 0
	}
	return out
}

func xrenderIndexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}

func xrenderRadios(n *xpi.ViewNode) []*xpi.ViewNode {
	var out []*xpi.ViewNode
	xrenderWalkChildren(n, func(c *xpi.ViewNode) {
		if c.Tag == "radio" && !c.Hidden {
			out = append(out, c)
		}
	})
	return out
}

func xrenderRadioSelected(n *xpi.ViewNode, radios []*xpi.ViewNode) string {
	for _, rd := range radios {
		if rd.Checked {
			return rd.Value
		}
	}
	if n != nil {
		return n.Value
	}
	return ""
}

func xrenderIsRadioInput(n *xpi.ViewNode) bool {
	return n != nil && strings.EqualFold(n.Tag, "input") && n.Attrs["type"] == "radio"
}

func xrenderRadioGroups(kids []*xpi.ViewNode) [][]*xpi.ViewNode {
	var groups [][]*xpi.ViewNode
	byName := map[string]int{}
	for _, k := range kids {
		if k == nil || k.Hidden || !xrenderIsRadioInput(k) {
			continue
		}
		name := strings.TrimSpace(k.Attrs["name"])
		if name == "" {
			groups = append(groups, []*xpi.ViewNode{k})
			continue
		}
		if i, ok := byName[name]; ok {
			groups[i] = append(groups[i], k)
			continue
		}
		byName[name] = len(groups)
		groups = append(groups, []*xpi.ViewNode{k})
	}
	return groups
}

func xrenderTableColumns(n *xpi.ViewNode) int {
	best := 0
	xrenderWalk(n, func(c *xpi.ViewNode) {
		if c.Tag != "tr" {
			return
		}
		cols := 0
		for i := range c.Children {
			cell := &c.Children[i]
			if cell.Hidden {
				continue
			}
			if cell.Tag == "td" || cell.Tag == "th" {
				cols++
			}
		}
		if cols > best {
			best = cols
		}
	})
	if best < 1 {
		best = 1
	}
	return best
}
