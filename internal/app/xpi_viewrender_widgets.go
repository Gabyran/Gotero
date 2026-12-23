package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/xpi"
)

func (r *xrenderer) checkbox(n *xpi.ViewNode) {
	on := ui.NewSignal(n.Checked)
	id := n.ID
	ui.Checkbox(on, xrenderControlLabel(n)).Key(xrenderNodeKey(id)).
		Disabled(n.Disabled).Style(s.FontSize(12)).
		OnChange(func() { r.h.setValue(id, "", on.Peek()) })
}

func (r *xrenderer) radioSet(group *xpi.ViewNode, radios []*xpi.ViewNode) {
	if len(radios) == 0 {
		return
	}
	sel := ui.NewSignal(xrenderRadioSelected(group, radios))
	key := xrenderNodeKeyPart(group, "")
	if group == nil {
		key = xrenderNodeKeyPart(radios[0], "-g")
	}
	ui.RadioGroup(func() {
		for _, rd := range radios {
			if rd == nil || rd.Hidden {
				continue
			}
			id := rd.ID
			value := rd.Value
			ui.Radio(sel, value, xrenderControlLabel(rd)).Key(xrenderNodeKey(id)).
				Disabled(rd.Disabled).Style(s.FontSize(12)).
				OnChange(func() { r.h.setValue(id, value, true) })
		}
	}).Key(key)
}

func (r *xrenderer) selectNode(n *xpi.ViewNode) {
	opts := xrenderSelectOptions(n)
	if len(opts.labels) == 0 {
		return
	}
	sel := ui.NewSignal(opts.labels[opts.sel])
	id := n.ID
	marginSelect(sel, opts.labels).Key(xrenderNodeKey(id)).
		Disabled(n.Disabled).Style(s.Height(28), s.Radius(6), s.FontSize(12)).
		OnChange(func() {
			i := xrenderIndexOf(opts.labels, sel.Peek())
			if i >= 0 && i < len(opts.values) {
				r.h.setValue(id, opts.values[i], false)
			}
		})
}

func (r *xrenderer) textInput(n *xpi.ViewNode) {
	v := ui.NewSignal(xrenderFieldValue(r.ed, n))
	id := n.ID
	isPass := n.Attrs["type"] == "password" || xrenderIsTrue(n.Attrs["password"])
	ui.TextInputBase(v).Password(isPass).Key(xrenderNodeKey(id)).
		Disabled(n.Disabled).
		Style(
			s.Height(28), s.Padding(0, spaceGroup), s.Radius(6),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Background(s.Palette.Surface), s.FontSize(12),
		).
		OnChange(func() {
			if r.ed != nil {
				r.ed.set(id, v.Peek())
			}
		})
}

func (r *xrenderer) area(n *xpi.ViewNode) {
	v := ui.NewSignal(xrenderFieldValue(r.ed, n))
	id := n.ID
	ui.TextArea(v).Key(xrenderNodeKey(id)).
		Disabled(n.Disabled).
		Style(
			s.MinHeight(72), s.Radius(6),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Background(s.Palette.Surface), s.FontSize(12),
		).
		OnChange(func() {
			if r.ed != nil {
				r.ed.set(id, v.Peek())
			}
		})
}

func (r *xrenderer) button(n *xpi.ViewNode) {
	text := xrenderButtonText(n)
	if text == "" {
		return
	}
	id := n.ID
	ui.Button(text).Key(xrenderNodeKey(id)).
		Disabled(n.Disabled).Style(s.Height(28), s.FontSize(12)).
		OnClick(func() { r.h.command(id) })
}

func (r *xrenderer) table(n *xpi.ViewNode) {
	ui.Box().Key(xrenderNodeKey(n.ID)).
		Style(s.Columns(s.Repeat(xrenderTableColumns(n), s.Fr(1))), s.Gap(spaceGroup)).
		Children(func() { r.cells(n) })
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
			ui.Text(txt).Key(xrenderNodeKey(cell.ID)).Style(s.FontSize(12), s.FontWeight(s.Bold))
			return
		}
	}
	r.node(cell)
}

func (r *xrenderer) list(n *xpi.ViewNode) {
	ui.Column().Key(xrenderNodeKey(n.ID)).Style(s.Gap(spaceTight)).Children(func() {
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
	ui.Row().Key(xrenderNodeKey(id)).
		Style(s.Gap(spaceGroup), s.Align(s.Center), s.FontSize(12), s.Padding(spaceTight, spaceTight), s.Radius(6)).
		OnClick(func() { r.h.command(id) }).
		Children(func() {
			if txt := xrenderLabelText(k); txt != "" {
				ui.Text(txt)
			}
			r.childList(xrenderVisibleKids(k))
		})
}
