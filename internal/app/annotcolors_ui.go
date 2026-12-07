//go:build mygo_v0_pending

package app

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
	"gotero/internal/reader"
)

type annotColorPick struct {
	open  bool
	keys  []string
	title string
}

func annotColorDots(c *ui.Context, list []reader.AnnotColor, current string, size float32, label string, fold bool, edit func(), pick func(hex string)) {
	t := c.Theme()
	head, rest := list, []reader.AnnotColor(nil)
	if fold {
		head, rest = annotColorsFold(list)
		if edit != nil && len(rest) == 0 && len(list) > annotToolbarShow {
			head, rest = list[:annotToolbarShow], list[annotToolbarShow:]
		}
	}
	cur := annotColorHexOf(list, current)
	for _, col := range head {
		dot := ui.Box(c).Size(size, size).Radius(size / 2).Background(ui.Hex(col.Value)).Focusable().
			Label(label + " " + col.Value).Tooltip(annotColorShown(col.Name))
		if cur == col.Value {
			dot.Border(2, t.Text)
		} else {
			dot.Border(1, t.Border)
		}
		if dot.Clicked() {
			pick(col.Value)
		}
	}
	if len(rest) == 0 && (!fold || edit == nil) {
		return
	}
	moreLabel, moreIcon := "更多颜色", "chevron-down"
	if len(rest) == 0 {
		moreLabel, moreIcon = "颜色设置", "palette"
	}
	more := ui.ButtonBase(c).Size(size, size).Radius(size / 2).Label(moreLabel).Tooltip(moreLabel)
	hovered := more.Hovered()
	if hovered {
		more.Background(t.SurfaceHover)
	} else {
		more.Background(t.SurfaceHover.Alpha(0.6))
	}
	hoverFade(more, hovered)
	more.Children(func() {
		ui.Icon(c, icons.Get(moreIcon)).FontSize(max(size*0.85, 9)).TextColor(t.TextMuted)
	})
	more.PopoverMenuButton(func(m *ui.Menu) {
		if len(rest) > 0 {
			for _, col := range list {
				if annotColorMenuItem(m, list, col.Value, col.Name).Radio(cur == col.Value).Chosen() {
					pick(col.Value)
				}
			}
		}
		annotColorEditItem(m, len(rest) > 0, edit)
	})
}

func annotCurrentColorButton(c *ui.Context, list []reader.AnnotColor, current, label string, edit func(), pick func(hex string)) {
	t := c.Theme()
	cur := annotColorHexOf(list, current)
	name := annotColorLabel(list, cur)
	b := ui.ButtonBase(c.Key("reader-current-color")).Padding(4, 6).Radius(6).Gap(4).AlignItems(ui.Center).
		Label(label).Tooltip(label + "：" + name)
	hovered := b.Hovered()
	if hovered {
		b.Background(t.SurfaceHover)
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Box(c).Size(14, 14).Radius(7).Background(ui.Hex(cur)).Border(1, t.Border)
		ui.Icon(c, icons.Get("chevron-down")).FontSize(10).TextColor(t.TextMuted)
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, col := range list {
			if annotColorMenuItem(m, list, col.Value, col.Name).Radio(cur == col.Value).Chosen() {
				pick(col.Value)
			}
		}
		annotColorEditItem(m, len(list) > 0, edit)
	})
}

func annotColorEditItem(m *ui.Menu, sep bool, edit func()) {
	if edit == nil {
		return
	}
	if sep {
		m.Separator()
	}
	it := m.Item(tr("编辑颜色…"))
	it.Content(func(content ui.MenuItemContent) {
		c := content.Context
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("palette")).FontSize(11).TextColor(content.Text)
			ui.Text(c, tr("编辑颜色…")).TextColor(content.Text)
		})
	})
	if it.Chosen() {
		edit()
	}
}

func annotColorDialog(c *ui.Context, st *annotColorPick, list []reader.AnnotColor, current string, apply func(keys []string, hex string)) {
	if !st.open {
		return
	}
	t := c.Theme()
	cur := annotColorHexOf(list, current)
	marginDialog(c, &st.open, 0.28, func(_, panel ui.Element) {
		panel.Width(280).Padding(14).Radius(10).Background(t.Background).Border(1, t.Border).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.18))
		panel.Children(func() {
			ui.Column(c).Gap(8).Children(func() {
				ui.Text(c, st.title).FontSize(13).Bold()
				ui.Column(c).Gap(1).Children(func() {
					for _, col := range list {
						row := ui.ButtonBase(c).Key("annot-color:"+col.Value).Padding(4, 6).Radius(6).
							Label(tr("改成 ") + annotColorShown(col.Name))
						hovered := row.Hovered()
						if hovered {
							row.Background(t.SurfaceHover)
						}
						hoverFade(row, hovered)
						row.Children(func() {
							ui.Box(c).Size(12, 12).Radius(6).Background(ui.Hex(col.Value)).Border(1, t.Border)
							ui.Text(c, annotColorShown(col.Name)).FontSize(12)
							ui.Spacer(c)
							if col.Value == cur {
								ui.Icon(c, icons.Get("check")).FontSize(11).TextColor(t.Accent)
							}
							ui.Text(c, col.Value).FontSize(10).TextColor(t.TextMuted)
						})
						if row.Clicked() {
							keys := st.keys
							st.keys = nil
							st.open = false
							apply(keys, col.Value)
						}
					}
				})
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Spacer(c)
					if ui.Button(c, "取消").Clicked() {
						st.open = false
						st.keys = nil
					}
				})
			})
		})
	})
}

func (r *nativeReader) openAnnotColorDialog(keys []string) {
	if len(keys) == 0 {
		return
	}
	title := "把这条批注改成"
	if len(keys) > 1 {
		title = fmt.Sprintf("把选中的 %d 条批注改成", len(keys))
	}
	r.colorPick = annotColorPick{open: true, keys: keys, title: title}
}

func (r *nativeReader) annotColorPicker(c *ui.Context) {
	list := r.annotColors()
	annotColorDialog(c, &r.colorPick, list, "", func(keys []string, hex string) {
		r.recolorAnnots(keys, hex)
	})
}

func (r *nativeReader) recolorAnnots(keys []string, color string) {
	list := make([]nreader.Annotation, 0, len(keys))
	for _, key := range keys {
		if a, ok := r.annotationByKey(key); ok {
			list = append(list, a)
		}
	}
	writable := r.annotWritable(list)
	r.setAnnotColorMany(annotKeys(writable), color)
	name := annotColorLabel(r.annotColors(), color)
	msg := fmt.Sprintf("已把 %d 条批注改成「%s」", len(writable), name)
	if skipped := len(list) - len(writable); skipped > 0 {
		msg += fmt.Sprintf("，跳过 %d 条只读批注", skipped)
	}
	r.status = msg
}

func (r *nativeReader) annotColorMenu(m *ui.Menu, a nreader.Annotation, targets []nreader.Annotation) {
	writable := r.annotWritable(targets)
	if len(writable) == 0 {
		return
	}
	keys := annotKeys(writable)
	single := len(targets) == 1
	m.Submenu("颜色", func(sm *ui.Menu) {
		list := r.annotColors()
		cur := annotColorHexOf(list, a.Color)
		for _, col := range list {
			if annotColorMenuItem(sm, list, col.Value, col.Name).Radio(single && cur == col.Value).Chosen() {
				r.recolorAnnots(keys, col.Value)
			}
		}
		annotColorEditItem(sm, true, r.opts.EditColors)
	})
}

func (r *nativeReader) cardColors(c *ui.Context, a nreader.Annotation, palette []reader.AnnotColor) {
	if !r.editable(a) && a.External {
		return
	}
	if r.opts.ReadOnly || r.opts.Store == nil {
		return
	}
	ui.Row(c).Wrap().Gap(4).AlignItems(ui.Center).Children(func() {
		annotColorDots(c, palette, a.Color, 14, "批注颜色", false, nil, func(hex string) {
			keys := []string{a.Key}
			if r.annotSel.has(a.Key) && len(r.annotSel.keys) > 1 {
				keys = append([]string(nil), r.annotSel.keys...)
			}
			r.recolorAnnots(keys, hex)
		})
	})
}

func (r *flowReader) openAnnotColorDialog(keys []string) {
	if len(keys) == 0 {
		return
	}
	title := "把这条批注改成"
	if len(keys) > 1 {
		title = fmt.Sprintf("把选中的 %d 条批注改成", len(keys))
	}
	r.colorPick = annotColorPick{open: true, keys: keys, title: title}
}

func (r *flowReader) annotColorPicker(c *ui.Context) {
	annotColorDialog(c, &r.colorPick, r.annotColors(), "", func(keys []string, hex string) {
		r.recolorAnnots(keys, hex)
	})
}

func (r *flowReader) flowAnnotSelected(key string) bool {
	return slices.Contains(r.annotSelKeys, key)
}

func (r *flowReader) toggleFlowAnnotSel(key string) {
	if i := slices.Index(r.annotSelKeys, key); i >= 0 {
		r.annotSelKeys = slices.Delete(r.annotSelKeys, i, i+1)
		return
	}
	r.annotSelKeys = append(r.annotSelKeys, key)
}

func (r *flowReader) pruneFlowAnnotSel() {
	if len(r.annotSelKeys) == 0 {
		return
	}
	keep := make([]string, 0, len(r.annotSelKeys))
	for _, key := range r.annotSelKeys {
		if _, ok := r.annotByKey(key); ok {
			keep = append(keep, key)
		}
	}
	r.annotSelKeys = keep
}

func (r *flowReader) annotTargets(key string) []*flowAnnot {
	if len(r.annotSelKeys) > 1 && r.flowAnnotSelected(key) {
		out := make([]*flowAnnot, 0, len(r.annotSelKeys))
		for _, k := range r.annotSelKeys {
			if a, ok := r.annotByKey(k); ok {
				out = append(out, a)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if a, ok := r.annotByKey(key); ok {
		return []*flowAnnot{a}
	}
	return nil
}

func (r *flowReader) recolorAnnots(keys []string, color string) {
	changed, skipped := 0, 0
	for _, key := range keys {
		a, ok := r.annotByKey(key)
		if !ok {
			continue
		}
		if !r.canWrite() || a.External {
			skipped++
			continue
		}
		r.setAnnotColor(key, color)
		changed++
	}
	name := annotColorLabel(r.annotColors(), color)
	msg := fmt.Sprintf("已把 %d 条批注改成「%s」", changed, name)
	if skipped > 0 {
		msg += fmt.Sprintf("，跳过 %d 条只读批注", skipped)
	}
	r.status = msg
}

func (r *flowReader) annotColorMenu(sm *ui.Menu, targets []*flowAnnot) {
	if len(targets) == 0 || !r.canWrite() {
		return
	}
	writable := make([]*flowAnnot, 0, len(targets))
	for _, a := range targets {
		if !a.External {
			writable = append(writable, a)
		}
	}
	if len(writable) == 0 {
		return
	}
	targets = writable
	list := r.annotColors()
	cur := annotColorHexOf(list, targets[0].Color)
	sm.Submenu("颜色", func(sm2 *ui.Menu) {
		for _, col := range list {
			if annotColorMenuItem(sm2, list, col.Value, col.Name).Radio(len(targets) == 1 && cur == col.Value).Chosen() {
				keys := make([]string, 0, len(targets))
				for _, a := range targets {
					keys = append(keys, a.Key)
				}
				r.recolorAnnots(keys, col.Value)
			}
		}
		annotColorEditItem(sm2, true, r.opts.EditColors)
	})
}

func annotColorMatches(selected []string, palette []reader.AnnotColor, color string) bool {
	if len(selected) == 0 {
		return true
	}
	hex := annotColorHexOf(palette, color)
	if slices.Contains(selected, hex) {
		return true
	}
	return slices.Contains(selected, annotColorOther) && !annotColorInPalette(palette, color)
}

func annotColorsInAnnots(list []reader.AnnotColor, colors []string) []string {
	out := make([]string, 0, len(list)+1)
	for _, col := range list {
		for _, c := range colors {
			if annotColorHexOf(list, c) == col.Value {
				out = append(out, col.Value)
				break
			}
		}
	}
	other := false
	for _, c := range colors {
		if !annotColorInPalette(list, c) {
			other = true
			break
		}
	}
	if other {
		out = append(out, annotColorOther)
	}
	return out
}

func annotColorFilterChip(c *ui.Context, list []reader.AnnotColor, col string, on bool) ui.Element {
	t := c.Theme()
	if col == annotColorOther {
		chip := ui.ButtonBase(c).Size(16, 16).Radius(8).Background(t.SurfaceHover).
			Label("其他颜色").Tooltip("调色板以外的颜色")
		chip.Children(func() {
			ui.Icon(c, icons.Get("palette")).FontSize(9).TextColor(t.TextMuted)
		})
		if on {
			chip.Border(2, t.Text)
		} else {
			chip.Border(1, t.Border)
		}
		return chip
	}
	dot := ui.ButtonBase(c).Size(16, 16).Radius(8).Background(ui.Hex(col)).
		Label("筛选颜色 " + col).Tooltip(annotColorLabel(list, col))
	if on {
		dot.Border(2, t.Text)
	} else {
		dot.Border(1, t.Border)
	}
	return dot
}

func (r *flowReader) flowFilterColors() []string {
	colors := make([]string, 0, len(r.annots))
	for _, a := range r.annots {
		colors = append(colors, a.Color)
	}
	return annotColorsInAnnots(r.annotColors(), colors)
}

func (r *flowReader) flowAnnotFilterBar(c *ui.Context) {
	colors := r.flowFilterColors()
	if len(colors) <= 1 {
		return
	}
	list := r.annotColors()
	ui.Divider(c)
	ui.Column(c).Padding(6, 10).Gap(4).Children(func() {
		ui.Row(c).Wrap().Gap(5).AlignItems(ui.Center).Children(func() {
			for _, col := range colors {
				on := slices.Contains(r.annotSelColors, col)
				chip := annotColorFilterChip(c, list, col, on)
				if chip.Clicked() {
					r.toggleFlowAnnotColor(col)
				}
			}
			if len(r.annotSelColors) > 0 {
				ui.Spacer(c)
				if ui.Button(c.Key("flow-annot-color-clear"), "清除").Clicked() {
					r.annotSelColors = nil
				}
			}
		})
	})
}

func (r *flowReader) toggleFlowAnnotColor(col string) {
	if i := slices.Index(r.annotSelColors, col); i >= 0 {
		r.annotSelColors = slices.Delete(r.annotSelColors, i, i+1)
		return
	}
	r.annotSelColors = append(r.annotSelColors, col)
}
