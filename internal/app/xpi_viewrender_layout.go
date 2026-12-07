//go:build mygo_v0_pending

package app

import (
	"github.com/egoist/mygo/ui"
	"gotero/internal/xpi"
)

type xrenderer struct {
	c  *ui.Context
	t  *ui.Theme
	h  *pluginViewHost
	ed *xrenderEdits
}

func (r *xrenderer) node(n *xpi.ViewNode) {
	if n == nil || n.Hidden {
		return
	}
	switch xrenderKindOf(n) {
	case xrenderContainer:
		r.container(n)
	case xrenderRow:
		r.row(n)
	case xrenderGroupbox:
		r.groupbox(n)
	case xrenderCaption:
		r.caption(n)
	case xrenderLabel:
		r.labelText(n)
	case xrenderLink:
		r.link(n)
	case xrenderCheckbox:
		r.checkbox(n)
	case xrenderRadio:
		r.radioSet(n, []*xpi.ViewNode{n})
	case xrenderRadioGroup:
		r.radioSet(n, xrenderRadios(n))
	case xrenderSelect:
		r.selectNode(n)
	case xrenderText:
		r.textInput(n)
	case xrenderTextArea:
		r.area(n)
	case xrenderButton:
		r.button(n)
	case xrenderTable:
		r.table(n)
	case xrenderList:
		r.list(n)
	case xrenderSeparator:
		ui.Divider(r.c).Key(xrenderNodeKey(n.ID))
	case xrenderSpacer:
		ui.Spacer(r.c).Key(xrenderNodeKey(n.ID))
	}
}

func (r *xrenderer) container(n *xpi.ViewNode) {
	kids := xrenderVisibleKids(n)
	if len(kids) == 0 {
		if !xrenderKnownContainerTag(n.Tag) && n.Text != "" {
			r.textLine(n, n.Text, false, "-t")
		}
		return
	}
	ui.Column(r.c).Gap(8).Key(xrenderNodeKey(n.ID)).Children(func() {
		if n.Text != "" {
			r.textLine(n, n.Text, false, "-t")
		}
		r.childList(kids)
	})
}

func (r *xrenderer) row(n *xpi.ViewNode) {
	kids := xrenderVisibleKids(n)
	if len(kids) == 0 {
		if n.Text != "" {
			r.textLine(n, n.Text, false, "-t")
		}
		return
	}
	ui.Row(r.c).Gap(8).AlignItems(ui.Center).Key(xrenderNodeKey(n.ID)).Children(func() {
		if n.Text != "" {
			r.textLine(n, n.Text, false, "-t")
		}
		r.childList(kids)
	})
}

func (r *xrenderer) groupbox(n *xpi.ViewNode) {
	kids := xrenderVisibleKids(n)
	ui.Column(r.c).Gap(10).Key(xrenderNodeKey(n.ID)).Children(func() {
		if len(kids) > 0 && xrenderIsTitleTag(kids[0].Tag) {
			r.caption(kids[0])
			kids = kids[1:]
		}
		r.childList(kids)
	})
}

func (r *xrenderer) childList(kids []*xpi.ViewNode) {
	groups := xrenderRadioGroups(kids)
	owner := map[int]int{}
	for i, g := range groups {
		for _, k := range g {
			owner[k.ID] = i
		}
	}
	drawn := map[int]bool{}
	prevGroup := false
	for _, k := range kids {
		if k == nil || k.Hidden {
			continue
		}
		if i, ok := owner[k.ID]; ok {
			if drawn[i] {
				continue
			}
			drawn[i] = true
			r.radioSet(nil, groups[i])
			prevGroup = false
			continue
		}
		isGroup := xrenderKindOf(k) == xrenderGroupbox
		if prevGroup && isGroup {
			ui.Divider(r.c).MarginY(6)
		}
		prevGroup = isGroup
		r.node(k)
	}
}

func (r *xrenderer) caption(n *xpi.ViewNode) {
	text := xrenderCaptionText(n)
	if text == "" {
		return
	}
	ui.Text(r.c, text).FontSize(13).Bold().Key(xrenderNodeKey(n.ID))
}

func (r *xrenderer) textLine(n *xpi.ViewNode, text string, muted bool, part string) {
	el := ui.Text(r.c, text).FontSize(12).Key(xrenderNodeKeyPart(n, part))
	if muted {
		el = el.TextColor(r.t.TextMuted)
	}
	if n != nil && xrenderHasClass(n, "text-link") {
		el = el.TextColor(r.t.Accent)
		id := n.ID
		el.OnClick(func() { r.h.command(id) })
	}
}

func (r *xrenderer) labelText(n *xpi.ViewNode) {
	text := xrenderLabelText(n)
	if text == "" {
		return
	}
	muted := n.Tag == "description" || n.Tag == "small"
	if xrenderHasClass(n, "text-link") {
		r.textLine(n, text, muted, "")
		return
	}
	r.textLine(n, text, muted, "")
}

func (r *xrenderer) link(n *xpi.ViewNode) {
	text := xrenderLabelText(n)
	if text == "" {
		text = xrenderCaptionText(n)
	}
	if text == "" {
		return
	}
	id := n.ID
	ui.Text(r.c, text).FontSize(12).TextColor(r.t.Accent).Key(xrenderNodeKey(n.ID)).OnClick(func() {
		r.h.command(id)
	})
}
