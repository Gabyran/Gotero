package app

import (
	"fmt"
	"slices"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
	"gotero/internal/reader"
)

type annotColorPick struct {
	once    sync.Once
	openSig *ui.Signal[bool]
	rev     *ui.Signal[int]
	open    bool
	keys    []string
	title   string
}

func (st *annotColorPick) init() {
	st.once.Do(func() {
		st.openSig = ui.NewSignal(st.open)
		st.rev = ui.NewSignal(0)
	})
}

func (st *annotColorPick) show(keys []string, title string) {
	st.init()
	st.keys = keys
	st.title = title
	st.open = true
	st.openSig.Set(true)
	bumpRev(st.rev)
}

func (st *annotColorPick) hide() {
	st.init()
	st.open = false
	st.keys = nil
	st.openSig.Set(false)
}

var (
	nativeColorPickMu sync.Mutex
	nativeColorPicks  = map[*nativeReader]*annotColorPick{}
)

func nativeColorPickFor(r *nativeReader) *annotColorPick {
	nativeColorPickMu.Lock()
	defer nativeColorPickMu.Unlock()
	p := nativeColorPicks[r]
	if p == nil {
		p = &annotColorPick{}
		p.init()
		nativeColorPicks[r] = p
	}
	return p
}

func nativeColorPickForget(r *nativeReader) {
	nativeColorPickMu.Lock()
	delete(nativeColorPicks, r)
	nativeColorPickMu.Unlock()
}

func annotColorDots(list []reader.AnnotColor, current string, size float32, label string, fold bool, edit func(), pick func(hex string)) {
	head, rest := list, []reader.AnnotColor(nil)
	if fold {
		head, rest = annotColorsFold(list)
		if edit != nil && len(rest) == 0 && len(list) > annotToolbarShow {
			head, rest = list[:annotToolbarShow], list[annotToolbarShow:]
		}
	}
	cur := annotColorHexOf(list, current)
	for _, col := range head {
		col := col
		bdW := float32(1)
		bdCol := s.Palette.Border
		if cur == col.Value {
			bdW = 2
			bdCol = s.Palette.Text
		}
		ui.Box().Style(
			s.Width(size), s.Height(size), s.Radius(size/2),
			s.Background(s.Hex(col.Value)), s.BorderWidth(bdW), s.BorderColor(bdCol),
		).Focusable().Label(label+" "+col.Value).Tooltip(annotColorShown(col.Name)).OnClick(func() {
			pick(col.Value)
		})
	}
	if len(rest) == 0 && (!fold || edit == nil) {
		return
	}
	moreLabel, moreIcon := "更多颜色", "chevron-down"
	if len(rest) == 0 {
		moreLabel, moreIcon = "颜色设置", "palette"
	}
	ui.ButtonBase().Style(
		s.Width(size), s.Height(size), s.Radius(size/2),
		s.Background(s.Palette.SurfaceHover.Alpha(0.6)),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	).Label(moreLabel).Tooltip(moreLabel).Children(func() {
		ui.Icon(icons.Get(moreIcon)).Style(s.FontSize(max(size*0.85, 9)), s.TextColor(s.Palette.TextMuted))
	}).PopoverMenuButton(func(m *ui.Menu) {
		if len(rest) > 0 {
			for _, col := range list {
				col := col
				annotColorMenuItem(m, list, col.Value, col.Name).Radio(cur == col.Value).OnClick(func() {
					pick(col.Value)
				})
			}
		}
		annotColorEditItem(m, len(rest) > 0, edit)
	})
}

func annotCurrentColorButton(list []reader.AnnotColor, current, label string, edit func(), pick func(hex string)) {
	cur := annotColorHexOf(list, current)
	name := annotColorLabel(list, cur)
	ui.ButtonBase().Style(
		s.Padding(spaceTight, spaceGroup), s.Radius(6), s.Gap(spaceTight), s.Align(s.Center),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	).Label(label).Tooltip(label + "：" + name).Children(func() {
		ui.Box().Style(s.Width(14), s.Height(14), s.Radius(7),
			s.Background(s.Hex(cur)), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
	}).PopoverMenuButton(func(m *ui.Menu) {
		for _, col := range list {
			col := col
			annotColorMenuItem(m, list, col.Value, col.Name).Radio(cur == col.Value).OnClick(func() {
				pick(col.Value)
			})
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
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.Get("palette")).Style(s.FontSize(11))
			ui.Text(tr("编辑颜色…"))
		})
	})
	it.OnClick(edit)
}

func annotColorDialog(st *annotColorPick, list []reader.AnnotColor, current string, apply func(keys []string, hex string)) {
	st.init()
	cur := annotColorHexOf(list, current)
	marginDialog(st.openSig, 0.28, func(_, panel ui.Element) {
		panel.Style(
			s.Width(280), s.Padding(spaceInset), s.Radius(10),
			s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.18)}),
		)
		panel.Children(func() {
			ui.Column().Style(s.Gap(spaceGroup)).Children(func() {
				ui.Text(func() string {
					st.rev.Get()
					return st.title
				}).Style(s.FontSize(13), s.FontWeight(s.Bold))
				ui.Column().Style(s.Gap(0)).Children(func() {
					for _, col := range list {
						col := col
						ui.ButtonBase().Style(
							s.Padding(spaceTight, spaceGroup), s.Radius(6),
							hoverFade(s.Background(s.Palette.SurfaceHover)),
						).Label(tr("改成 ") + annotColorShown(col.Name)).OnClick(func() {
							keys := st.keys
							st.hide()
							apply(keys, col.Value)
						}).Children(func() {
							ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6),
								s.Background(s.Hex(col.Value)), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
							ui.Text(annotColorShown(col.Name)).Style(s.FontSize(12))
							ui.Spacer()
							if col.Value == cur {
								ui.Icon(icons.Get("check")).Style(s.FontSize(11), s.TextColor(s.Palette.Accent))
							}
							ui.Text(col.Value).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
						})
					}
				})
				ui.Row().Style(s.Align(s.Center)).Children(func() {
					ui.Spacer()
					ui.Button(tr("取消")).OnClick(func() {
						st.hide()
					})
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
	nativeColorPickFor(r).show(keys, title)
}

func (r *nativeReader) annotColorPicker() {
	list := r.annotColors()
	annotColorDialog(nativeColorPickFor(r), list, "", func(keys []string, hex string) {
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
			col := col
			annotColorMenuItem(sm, list, col.Value, col.Name).Radio(single && cur == col.Value).OnClick(func() {
				r.recolorAnnots(keys, col.Value)
			})
		}
		annotColorEditItem(sm, true, r.opts.EditColors)
	})
}

func (r *nativeReader) cardColors(a nreader.Annotation, palette []reader.AnnotColor) {
	if !r.editable(a) && a.External {
		return
	}
	if r.opts.ReadOnly || r.opts.Store == nil {
		return
	}
	ui.Row().Style(s.Wrap(true), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
		annotColorDots(palette, a.Color, 14, "批注颜色", false, nil, func(hex string) {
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
	r.colorPick.show(keys, title)
}

func (r *flowReader) annotColorPicker() {
	annotColorDialog(&r.colorPick, r.annotColors(), "", func(keys []string, hex string) {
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
			col := col
			annotColorMenuItem(sm2, list, col.Value, col.Name).Radio(len(targets) == 1 && cur == col.Value).OnClick(func() {
				keys := make([]string, 0, len(targets))
				for _, a := range targets {
					keys = append(keys, a.Key)
				}
				r.recolorAnnots(keys, col.Value)
			})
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

func annotColorFilterChip(list []reader.AnnotColor, col string, on bool) ui.Element {
	bdW := float32(1)
	bdCol := s.Palette.Border
	if on {
		bdW = 2
		bdCol = s.Palette.Text
	}
	if col == annotColorOther {
		return ui.ButtonBase().Style(
			s.Width(16), s.Height(16), s.Radius(8),
			s.Background(s.Palette.SurfaceHover), s.BorderWidth(bdW), s.BorderColor(bdCol),
		).Label("其他颜色").Tooltip("调色板以外的颜色").Children(func() {
			ui.Icon(icons.Get("palette")).Style(s.FontSize(9), s.TextColor(s.Palette.TextMuted))
		})
	}
	return ui.ButtonBase().Style(
		s.Width(16), s.Height(16), s.Radius(8),
		s.Background(s.Hex(col)), s.BorderWidth(bdW), s.BorderColor(bdCol),
	).Label("筛选颜色 " + col).Tooltip(annotColorLabel(list, col))
}

func (r *flowReader) flowFilterColors() []string {
	colors := make([]string, 0, len(r.annots))
	for _, a := range r.annots {
		colors = append(colors, a.Color)
	}
	return annotColorsInAnnots(r.annotColors(), colors)
}

var (
	flowAnnotSelMu  sync.Mutex
	flowAnnotSelRev = map[*flowReader]*ui.Signal[int]{}
)

func flowAnnotRevFor(r *flowReader) *ui.Signal[int] {
	flowAnnotSelMu.Lock()
	defer flowAnnotSelMu.Unlock()
	rev := flowAnnotSelRev[r]
	if rev == nil {
		rev = ui.NewSignal(0)
		flowAnnotSelRev[r] = rev
	}
	return rev
}

func (r *flowReader) flowAnnotFilterBar() {
	rev := flowAnnotRevFor(r)
	ui.Dynamic(func() {
		rev.Get()
		colors := r.flowFilterColors()
		if len(colors) <= 1 {
			return
		}
		list := r.annotColors()
		ui.Divider()
		ui.Column().Style(s.Padding(spaceGroup, spaceGroup), s.Gap(spaceTight)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
				for _, col := range colors {
					col := col
					on := slices.Contains(r.annotSelColors, col)
					annotColorFilterChip(list, col, on).OnClick(func() {
						r.toggleFlowAnnotColor(col)
						bumpRev(rev)
					})
				}
				if len(r.annotSelColors) > 0 {
					ui.Spacer()
					ui.Button("清除").OnClick(func() {
						r.annotSelColors = nil
						bumpRev(rev)
					})
				}
			})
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
