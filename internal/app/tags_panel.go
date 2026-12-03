package app

import (
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

func tagPathPrefixes(path, sep string) []string {
	if sep == "" || !strings.Contains(path, sep) {
		return []string{path}
	}
	parts := strings.Split(path, sep)
	out := make([]string, 0, len(parts))
	cur := ""
	for i, p := range parts {
		if i == 0 {
			cur = p
		} else {
			cur = cur + sep + p
		}
		out = append(out, cur)
	}
	return out
}

func (a *App) tagPanelRefresh() {
	p := &a.srch.tp
	opts := tagTreeOpts{order: p.order, pinned: p.pinned, folded: p.folded}
	if p.nest {
		opts.sep = p.sep
	}
	colorOf := map[string]string{}
	colorPos := map[string]int{}
	for i, tc := range a.srch.colors {
		colorOf[tc.Name] = tc.Color
		colorPos[tc.Name] = i
	}
	counts := map[string]int{}
	lastSeen := map[string]int64{}
	in := map[string]bool{}
	manual := map[string]bool{}
	add := func(id int64) {
		for _, t := range a.srch.itemTags[id] {
			in[t.Name] = true
			if t.Type == 0 {
				manual[t.Name] = true
			}
			for _, path := range a.tagPrefixes(t.Name, opts.sep) {
				if lastSeen[path] == id {
					continue
				}
				lastSeen[path] = id
				counts[path]++
			}
		}
	}
	for _, row := range a.items {
		add(row.ID)
		for _, k := range a.kids[row.ID] {
			add(k)
		}
	}
	all := map[string]bool{}
	if a.srch.allTags {
		for _, list := range a.srch.itemTags {
			for _, t := range list {
				all[t.Name] = true
				if t.Type == 0 {
					manual[t.Name] = true
				}
			}
		}
	}
	names := make([]string, 0, len(in)+len(all))
	seen := map[string]bool{}
	take := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	for _, tc := range a.srch.colors {
		take(tc.Name)
	}
	for _, m := range []map[string]bool{in, all, a.srch.tags} {
		for name := range m {
			if seen[name] {
				continue
			}
			if !manual[name] && !a.srch.showAuto && !a.srch.tags[name] {
				continue
			}
			take(name)
		}
	}
	foldOf := make(map[string]string, len(counts)+len(names))
	for path := range counts {
		foldOf[path] = store.Fold(path)
	}
	opts.fold = foldOf
	for _, name := range names {
		if path := a.tagPathCached(name, opts.sep); foldOf[path] == "" {
			foldOf[path] = store.Fold(path)
		}
	}
	p.info = a.tagPanelInfo(names, counts, manual, colorOf)
	for path, n := range counts {
		inf := p.info[path]
		inf.count = n
		if r := p.recent[path]; r > inf.recent {
			inf.recent = r
		}
		p.info[path] = inf
	}
	for root := range a.srch.tags {
		for _, anc := range tagAncestors(root, opts.sep) {
			delete(p.folded, anc)
		}
	}
	p.tree = buildTagTree(names, p.info, opts)

	shown := make([]scopeTag, 0, len(names))
	for _, name := range names {
		path := a.tagPathCached(name, opts.sep)
		shown = append(shown, scopeTag{
			name:  name,
			auto:  !manual[name],
			color: colorOf[name],
			in:    in[name],
			count: counts[path],
			pin:   a.tagPinned(name),
			path:  path,
		})
	}
	pinIdx := map[string]int{}
	for i, n := range p.pinned {
		if _, ok := pinIdx[n]; !ok {
			pinIdx[n] = i
		}
	}
	order := tagSorter(p.order, p.info, foldOf)
	sort.SliceStable(shown, func(i, j int) bool {
		x, y := shown[i], shown[j]
		if x.pin != y.pin {
			return x.pin
		}
		if x.pin {
			return pinIdx[x.name] < pinIdx[y.name]
		}
		cx, cy := x.color != "", y.color != ""
		if cx != cy {
			return cx
		}
		if cx {
			return colorPos[x.name] < colorPos[y.name]
		}
		return order(x.path, y.path)
	})
	a.srch.shown = shown
}

func (a *App) tagSelector(c *ui.Context) {
	t := c.Theme()
	q := store.Fold(strings.TrimSpace(a.tagQuery))
	ui.Column(c).Height(tagPanelHeight).Shrink(0).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c).Padding(4, 6, 0, 10).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Icon(c, icons.Get("tag")).FontSize(12).TextColor(t.TextMuted)
			ui.Text(c, tr("标签")).FontSize(11.5).Bold().TextColor(t.TextMuted)
			if n := len(a.srch.tags); n > 0 {
				ui.Text(c, trf("已选 %d", n)).FontSize(11).TextColor(t.TextMuted)
			}
			ui.Spacer(c)
			a.tagPanelAdd(c, t)
			more := ui.ButtonBase(c).Padding(2, 4).Radius(4).Label(tr("标签选择器操作"))
			if more.Hovered() {
				more.Background(t.SurfaceHover)
			}
			more.Children(func() { ui.Icon(c, icons.Get("ellipsis")).FontSize(13).TextColor(t.TextMuted) })
			more.PopoverMenuButton(func(m *ui.Menu) { a.tagPanelMenu(m) })
		})
		ui.Scroll(c).Grow(1).Padding(2, 8, 6, 8).Children(func() {
			if a.srch.tp.nest {
				a.tagTreeBody(c, t, q)
			} else {
				a.tagFlatChips(c, t, q)
			}
		})
		ui.Row(c).Padding(4, 8, 6, 8).Children(func() {
			ui.SearchField(c, &a.tagQuery).Grow(1).Placeholder(tr("筛选标签")).Label(tr("筛选标签"))
		})
	})
}

const tagPanelHeight float32 = 176

func (a *App) tagPanelMenu(m *ui.Menu) {
	if m.Item(tr("取消全选")).Disabled(len(a.srch.tags) == 0).Chosen() {
		a.srch.tags = nil
		a.runFilter()
	}
	m.Separator()
	order := []struct{ id, label string }{
		{tagSortName, "按名称排序"},
		{tagSortCount, "按条目数排序"},
		{tagSortRecent, "按最近使用排序"},
	}
	for _, o := range order {
		o := o
		if m.Item(tr(o.label)).Checked(a.srch.tp.order == o.id).Chosen() {
			a.afterBuild(func() { a.setTagOrder(o.id) })
		}
	}
	m.Separator()
	if m.Item(tr("使用嵌套标签")).Checked(a.srch.tp.nest).Chosen() {
		a.afterBuild(func() { a.setTagNested(!a.srch.tp.nest) })
	}
	if a.srch.tp.nest {
		m.Submenu(tr("嵌套分隔符"), func(sub *ui.Menu) {
			for _, s := range tagSeparators {
				s := s
				if sub.Item(s).Checked(a.srch.tp.sep == s).Chosen() {
					a.afterBuild(func() { a.setTagSeparator(s) })
				}
			}
		})
	}
	m.Separator()
	if m.Item(tr("显示自动标签")).Checked(a.srch.showAuto).Chosen() {
		a.setTagPref("tagSelector.showAutomatic", &a.srch.showAuto, !a.srch.showAuto)
	}
	if m.Item(tr("显示文库中的所有标签")).Checked(a.srch.allTags).Chosen() {
		a.setTagPref("tagSelector.displayAllTags", &a.srch.allTags, !a.srch.allTags)
	}
	if m.Item(tr("取消全部置顶")).Disabled(len(a.srch.tp.pinned) == 0).Chosen() {
		a.afterBuild(func() {
			a.srch.tp.pinned = nil
			a.savePinned()
			a.setStatus(tr("已取消全部置顶"))
			a.tagPanelRefresh()
		})
	}
	a.tagselMenuExtra(m)
}

func (a *App) tagPanelAdd(c *ui.Context, t *ui.Theme) {
	b := ui.ButtonBase(c).Padding(2, 4).Radius(4).Label(tr("给选中的条目打标签")).Tooltip(tr("给选中的条目打标签"))
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() { ui.Icon(c, icons.Get("plus")).FontSize(12).TextColor(t.TextMuted) })
	if b.Clicked() {
		a.afterBuild(a.quickTagOpen)
	}
}

func (a *App) tagTreeBody(c *ui.Context, t *ui.Theme, q string) {
	shown := 0
	ui.Column(c).Gap(0).Children(func() {
		for _, row := range a.srch.tp.tree {
			if q != "" && !strings.Contains(store.Fold(row.path), q) {
				continue
			}
			shown++
			a.tagTreeRow(c, t, row)
		}
	})
	if shown == 0 {
		ui.Text(c, tr("无标签可显示")).FontSize(11.5).TextColor(t.TextMuted).Margin(4, 2)
	}
}

func (a *App) tagTreeRow(c *ui.Context, t *ui.Theme, row tagRow) {
	ui.Row(c).Height(19).AlignItems(ui.Center).Children(func() {
		if row.depth > 0 {
			ui.Box(c).Width(float32(row.depth) * 11).Shrink(0)
		}
		if row.kids {
			label := "展开 " + row.path
			if row.open {
				label = "折叠 " + row.path
			}
			b := ui.ButtonBase(c.Key("tagfold:"+row.path)).Size(13, 13).Radius(3).Label(label)
			if b.Hovered() {
				b.Background(t.SurfaceHover)
			}
			b.Children(func() {
				icon := "chevron-right"
				if row.open {
					icon = "chevron-down"
				}
				ui.Icon(c, icons.Get(icon)).FontSize(10).TextColor(t.TextMuted)
			})
			if b.Clicked() {
				a.tagFoldToggle(row.path)
			}
		} else {
			ui.Box(c).Width(13).Shrink(0)
		}
		a.tagTreeLabel(c, t, row)
	})
}

func (a *App) tagTreeLabel(c *ui.Context, t *ui.Theme, row tagRow) {
	on := a.srch.tags[row.path]
	b := ui.ButtonBase(c.Key("tagrow:"+row.path)).Grow(1).Shrink(1).MinWidth(0).
		Padding(1, 5).Radius(4).Gap(4).AlignItems(ui.Center).Label(row.path)
	switch {
	case on:
		b.Background(t.Accent)
	case b.Hovered() && (row.isTag || row.count > 0):
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		col := t.Text
		switch {
		case on:
			col = t.AccentText
		case !row.isTag || row.auto:
			col = t.TextMuted
		}
		if row.color != "" {
			ui.Box(c).Size(8, 8).Radius(4).Background(ui.Hex(row.color)).Shrink(0)
		}
		txt := ui.Text(c, row.label).FontSize(11.5).TextColor(col).SingleLine().Grow(1).Shrink(1)
		if row.color != "" || on {
			txt.Bold()
		}
		if row.count > 0 {
			ui.Text(c, strconv.Itoa(row.count)).FontSize(10.5).TextColor(t.TextMuted).Shrink(0)
		}
		if row.pinned {
			ui.Text(c, "置顶").FontSize(9.5).TextColor(t.TextMuted).Shrink(0)
		}
	})
	if b.Clicked() {
		a.tagRowToggle(row)
	}
	b.PopoverMenu(func(m *ui.Menu) { a.tagselMenu(m, row.path) })
}

func (a *App) tagRowToggle(row tagRow) {
	on := a.srch.tags[row.path]
	if on {
		delete(a.srch.tags, row.path)
	} else {
		if a.srch.tags == nil {
			a.srch.tags = map[string]bool{}
		}
		a.srch.tags[row.path] = true
		a.noteTagUse(row.path)
	}
	a.tagPanelReveal(row.path)
	a.runFilter()
}

func (a *App) tagFlatChips(c *ui.Context, t *ui.Theme, q string) {
	shown := 0
	ui.Row(c).Wrap().Gap(2).Children(func() {
		for _, tag := range a.srch.shown {
			if q != "" && !strings.Contains(store.Fold(tag.name), q) {
				continue
			}
			shown++
			a.tagChip(c, t, tag)
		}
	})
	if shown == 0 {
		ui.Text(c, tr("无标签可显示")).FontSize(11.5).TextColor(t.TextMuted).Margin(4, 2)
	}
}

func (a *App) tagChip(c *ui.Context, t *ui.Theme, tag scopeTag) {
	on := a.srch.tags[tagNameKey(a, tag.name)]
	b := ui.ButtonBase(c.Key("tag:"+tag.name)).Padding(1, 5).Radius(4).Gap(4).AlignItems(ui.Center).Label(tag.name)
	switch {
	case on:
		b.Background(t.Accent)
	case b.Hovered() && tag.in:
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		col := t.Text
		switch {
		case on:
			col = t.AccentText
		case !tag.in || tag.auto:
			col = t.TextMuted
		}
		if tag.color != "" {
			ui.Box(c).Size(8, 8).Radius(4).Background(ui.Hex(tag.color))
		}
		txt := ui.Text(c, tag.name).FontSize(11.5).TextColor(col).SingleLine()
		if tag.color != "" || on {
			txt.Bold()
		}
		if tag.count > 0 {
			ui.Text(c, strconv.Itoa(tag.count)).FontSize(10).TextColor(t.TextMuted)
		}
		if tag.pin {
			ui.Text(c, "置顶").FontSize(9).TextColor(t.TextMuted)
		}
	})
	if b.Clicked() && (tag.in || on) {
		a.tagRowToggleName(tag.name)
	}
	b.PopoverMenu(func(m *ui.Menu) { a.tagselMenu(m, tag.name) })
}

func tagNameKey(a *App, name string) string {
	if !a.srch.tp.nest {
		return name
	}
	return tagPathOf(name, tagTreeOpts{sep: a.srch.tp.sep})
}

func (a *App) tagRowToggleName(name string) {
	row := tagRow{path: name}
	for _, r := range a.srch.tp.tree {
		if r.path == name {
			row = r
			break
		}
	}
	a.tagRowToggle(row)
}
