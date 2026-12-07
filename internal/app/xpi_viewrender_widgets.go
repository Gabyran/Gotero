//go:build mygo_v0_pending

package app

import (
	"github.com/egoist/mygo/ui"
	"gotero/internal/xpi"
)

func (r *xrenderer) checkbox(n *xpi.ViewNode) {
	on := n.Checked
	id := n.ID
	el := ui.Checkbox(r.c.Key(xrenderNodeKey(id)), &on, xrenderControlLabel(n)).FontSize(12)
	if n.Disabled {
		el = el.Disabled(true)
	}
	el.OnChange(func() { r.h.setValue(id, "", on) })
}

func (r *xrenderer) radioSet(group *xpi.ViewNode, radios []*xpi.ViewNode) {
	if len(radios) == 0 {
		return
	}
	sel := xrenderRadioSelected(group, radios)
	key := xrenderNodeKeyPart(group, "")
	if group == nil {
		key = xrenderNodeKeyPart(radios[0], "-g")
	}
	ui.RadioGroup(r.c.Key(key), func() {
		for _, rd := range radios {
			if rd == nil || rd.Hidden {
				continue
			}
			id := rd.ID
			value := rd.Value
			el := ui.Radio(r.c.Key(xrenderNodeKey(id)), &sel, value, xrenderControlLabel(rd)).FontSize(12)
			if rd.Disabled {
				el = el.Disabled(true)
			}
			el.OnChange(func() { r.h.setValue(id, value, true) })
		}
	})
}

func (r *xrenderer) selectNode(n *xpi.ViewNode) {
	opts := xrenderSelectOptions(n)
	if len(opts.labels) == 0 {
		return
	}
	sel := opts.labels[opts.sel]
	id := n.ID
	el := marginSelect(r.c.Key(xrenderNodeKey(id)), &sel, opts.labels).Height(28).Radius(6).FontSize(12)
	if n.Disabled {
		el = el.Disabled(true)
	}
	el.OnChange(func() {
		i := xrenderIndexOf(opts.labels, sel)
		if i >= 0 && i < len(opts.values) {
			r.h.setValue(id, opts.values[i], false)
		}
	})
}

func (r *xrenderer) textInput(n *xpi.ViewNode) {
	v := xrenderFieldValue(r.ed, n)
	id := n.ID
	el := ui.TextInputBase(r.c.Key(xrenderNodeKey(id)), &v).Height(28).PaddingX(8).
		Radius(6).Border(1, r.t.Border).Background(r.t.Surface).FontSize(12)
	if n.Attrs["type"] == "password" || xrenderIsTrue(n.Attrs["password"]) {
		el = el.Password()
	}
	if n.Disabled {
		el = el.Disabled(true)
	}
	el.OnChange(func() {
		if r.ed != nil {
			r.ed.set(id, v)
		}
	})
}

func (r *xrenderer) area(n *xpi.ViewNode) {
	v := xrenderFieldValue(r.ed, n)
	id := n.ID
	el := ui.TextArea(r.c.Key(xrenderNodeKey(id)), &v).MinHeight(72).Radius(6).
		Border(1, r.t.Border).Background(r.t.Surface).FontSize(12)
	if n.Disabled {
		el = el.Disabled(true)
	}
	el.OnChange(func() {
		if r.ed != nil {
			r.ed.set(id, v)
		}
	})
}

func (r *xrenderer) button(n *xpi.ViewNode) {
	text := xrenderButtonText(n)
	if text == "" {
		return
	}
	id := n.ID
	el := ui.Button(r.c.Key(xrenderNodeKey(id)), text).Height(28).FontSize(12)
	if n.Disabled {
		el = el.Disabled(true)
	}
	el.OnClick(func() { r.h.command(id) })
}

func (r *xrenderer) table(n *xpi.ViewNode) {
	ui.Grid(r.c).Columns(xrenderTableColumns(n)).Gap(6).Key(xrenderNodeKey(n.ID)).Children(func() {
		r.cells(n)
	})
}

func (r *xrenderer) cells(n *xpi.ViewNode) {
	for i := range n.Children {
		c := &n.Children[i]
		if c.Hidden {
			continue
		}
		if c.Tag == "tr" {
			for j := range c.Children {
				cell := &c.Children[j]
				if cell.Hidden || (cell.Tag != "td" && cell.Tag != "th") {
					continue
				}
				r.cell(cell)
			}
			continue
		}
		r.cells(c)
	}
}

func (r *xrenderer) cell(cell *xpi.ViewNode) {
	if cell.Tag == "th" {
		if txt := xrenderLabelText(cell); txt != "" {
			ui.Text(r.c, txt).FontSize(12).Bold().Key(xrenderNodeKey(cell.ID))
			return
		}
	}
	r.node(cell)
}

func (r *xrenderer) list(n *xpi.ViewNode) {
	ui.Column(r.c).Gap(2).Key(xrenderNodeKey(n.ID)).Children(func() {
		for i := range n.Children {
			k := &n.Children[i]
			if k.Hidden {
				continue
			}
			r.listRow(k)
		}
	})
}

func (r *xrenderer) listRow(k *xpi.ViewNode) {
	id := k.ID
	ui.Row(r.c).Gap(8).AlignItems(ui.Center).FontSize(12).PaddingY(3).PaddingX(4).
		Radius(6).Key(xrenderNodeKey(id)).OnClick(func() { r.h.command(id) }).Children(func() {
		if txt := xrenderLabelText(k); txt != "" {
			ui.Text(r.c, txt)
		}
		r.childList(xrenderVisibleKids(k))
	})
}
