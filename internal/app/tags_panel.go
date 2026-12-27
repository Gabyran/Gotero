package app

import (
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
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
	if !p.loaded && a.st != nil {
		a.loadTagPanel()
	}
	if a.srch.itemTags == nil && a.st != nil {
		a.wp2bLoadItemTags()
	}
	opts := tagTreeOpts{order: p.order, pinned: p.pinned, folded: p.folded}
	if p.nest {
		opts.sep = p.sep
	}
	colorMap := map[string]string{}
	colorPos := map[string]int{}
	for i, tc := range a.srch.colors {
		colorMap[tc.Name] = tc.Color
		colorPos[tc.Name] = i
	}
	counts := map[string]int{}
	lastSeen := map[string]int64{}
	in := map[string]bool{}
	manual := map[string]bool{}
	manualPath := map[string]bool{}
	markManual := func(name string) {
		manual[name] = true
		if opts.sep != "" {
			manualPath[a.tagPathCached(name, opts.sep)] = true
		}
	}
	collect := func(id int64) {
		for _, t := range a.srch.itemTags[id] {
			in[t.Name] = true
			if t.Type == 0 {
				markManual(t.Name)
			}
		}
	}
	scopeRows := a.sig().items.Peek()
	for _, row := range scopeRows {
		collect(row.ID)
		for _, k := range a.kids[row.ID] {
			collect(k)
		}
	}
	all := map[string]bool{}
	if a.srch.allTags {
		for _, list := range a.srch.itemTags {
			for _, t := range list {
				all[t.Name] = true
				if t.Type == 0 {
					markManual(t.Name)
				}
			}
		}
	}
	tagVisible := func(name string) bool {
		if a.srch.showAuto || manual[name] || a.srch.tags[name] || colorMap[name] != "" {
			return true
		}
		if opts.sep != "" && manualPath[a.tagPathCached(name, opts.sep)] {
			return true
		}
		return false
	}
	add := func(id int64) {
		for _, t := range a.srch.itemTags[id] {
			if !tagVisible(t.Name) {
				continue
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
	for _, row := range scopeRows {
		add(row.ID)
		for _, k := range a.kids[row.ID] {
			add(k)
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
			if !tagVisible(name) {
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
	p.info = a.tagPanelInfo(names, counts, manual, colorMap, opts.sep)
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
			color: colorMap[name],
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
	if p.sigs != nil {
		bumpRev(p.sigs.rev)
	}
}

const tagPanelHeight float32 = 220

func (a *App) tagSelector() {
	a.rememberClipContext()
	a.ensureTagPanelLoaded()
	p := &a.srch.tp
	tps := p.sig()
	itemsSeq := 0
	ui.Watch(func() int {
		a.sig().items.Get()
		itemsSeq++
		return itemsSeq
	}, func(int, int) {
		if tps.query.Peek() != a.tagQuery && a.tagQuery != "" {
			tps.query.Set(a.tagQuery)
		}
		a.tagPanelRefresh()
	})

	selectedCount := func() int {
		tps.rev.Get()
		return len(a.srch.tags)
	}

	ui.Column().Style(
		s.Height(tagPanelHeight), s.NoShrink(true),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(marginStyle.Separator),
	).Children(func() {
		ui.Row().Style(s.Padding(spacePair, spaceInset, spaceGroup, spaceInset), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
			ui.Text(tr("标签")).Style(s.FontSize(11), s.FontWeight(600), s.LineHeight(1.3), s.TextColor(s.Palette.TextMuted))
			ui.Show(func() bool { return selectedCount() > 0 }, func() {
				ui.Text(func() string { return trf("已选 %d", selectedCount()) }).
					Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.ButtonBase().Key("tagpanel-clear").
					Style(
						s.Height(20), s.Padding(0, spaceGroup), s.Radius(4), s.Gap(spaceTight), s.Align(s.Center),
						s.Background(marginStyle.Card), s.BorderWidth(1), s.BorderColor(marginStyle.Separator),
						s.TextColor(s.Palette.TextMuted),
						hoverFade(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text)),
					).
					Label(tr("清除标签筛选")).Tooltip(tr("清除已选标签筛选")).
					OnClick(func() {
						a.srch.tags = nil
						a.wp2bRunFilter()
						bumpRev(a.srch.tp.sig().rev)
					}).
					Children(func() {
						ui.Icon(icons.Get("x")).Style(s.FontSize(10))
						ui.Text(tr("清除")).Style(s.FontSize(11), s.SingleLine(true))
					})
			})
			ui.Spacer()
			a.tagPanelAdd()
			more := ui.ButtonBase().Key("tagpanel-more").
				Style(
					s.Padding(spaceHair), s.Radius(4),
					s.TextColor(s.Palette.TextMuted),
					hoverFade(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text)),
				).
				Label(tr("标签选择器操作")).
				Tooltip(tr("标签排序与显示选项"))
			more.Children(func() { ui.Icon(icons.Get("ellipsis")).Style(s.FontSize(13)) })
			more.PopoverMenuButton(func(menu *ui.Menu) { a.tagPanelMenu(menu) })
		})

		ui.ScrollView().Style(s.Grow(1), s.Padding(0)).Children(func() {
			ui.Dynamic(func() {
				tps.rev.Get()
				q := store.Fold(strings.TrimSpace(tps.query.Get()))
				if p.nest {
					a.tagTreeBody(q)
				} else {
					a.tagFlatChips(q)
				}
			})
		})

		ui.Row().Style(s.Padding(spaceGroup)).Children(func() {
			ui.SearchField(tps.query).
				Placeholder(tr("筛选标签")).
				OnChange(func() { a.tagQuery = tps.query.Peek() }).
				Key("tag-filter").
				Style(
					s.Grow(1), s.Height(28), s.Padding(0, spaceGroup),
					s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(marginStyle.Separator), s.Radius(6),
				).
				Label(tr("筛选标签"))
		})
	})
	if len(sectionIcons) > 0 && len(condDefs()) == 0 {
		a.tagselDialogs()
	}
}

func (a *App) tagPanelMenu(m *ui.Menu) {
	m.Item(tr("取消全选")).Disabled(len(a.srch.tags) == 0).OnClick(func() {
		a.srch.tags = nil
		a.wp2bRunFilter()
		bumpRev(a.srch.tp.sig().rev)
	})
	m.Separator()
	order := []struct{ id, label string }{
		{tagSortName, "按名称排序"},
		{tagSortCount, "按条目数排序"},
		{tagSortRecent, "按最近使用排序"},
	}
	for _, o := range order {
		o := o
		m.Item(tr(o.label)).Checked(a.srch.tp.order == o.id).OnClick(func() {
			a.setTagOrder(o.id)
		})
	}
	m.Separator()
	m.Item(tr("使用嵌套标签")).Checked(a.srch.tp.nest).OnClick(func() {
		a.setTagNested(!a.srch.tp.nest)
	})
	if a.srch.tp.nest {
		m.Submenu(tr("嵌套分隔符"), func(sub *ui.Menu) {
			for _, sep := range tagSeparators {
				sep := sep
				sub.Item(sep).Checked(a.srch.tp.sep == sep).OnClick(func() {
					a.setTagSeparator(sep)
				})
			}
		})
	}
	m.Separator()
	m.Item(tr("显示自动标签")).Checked(a.srch.showAuto).OnClick(func() {
		a.wp2bSetTagPref("tagSelector.showAutomatic", &a.srch.showAuto, !a.srch.showAuto)
	})
	m.Item(tr("显示文库中的所有标签")).Checked(a.srch.allTags).OnClick(func() {
		a.wp2bSetTagPref("tagSelector.displayAllTags", &a.srch.allTags, !a.srch.allTags)
	})
	m.Item(tr("取消全部置顶")).Disabled(len(a.srch.tp.pinned) == 0).OnClick(func() {
		a.srch.tp.pinned = nil
		_ = a.savePinned()
		a.setStatus(tr("已取消全部置顶"))
		a.tagPanelRefresh()
		a.prefsChanged()
	})
	a.tagselMenuExtra(m)
}

func (a *App) tagPanelAdd() {
	ui.ButtonBase().Key("tagpanel-add").
		Style(
			s.Padding(spaceHair), s.Radius(4),
			s.TextColor(s.Palette.TextMuted),
			hoverFade(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text)),
		).
		Label(tr("给选中的条目打标签")).Tooltip(tr("给选中的条目打标签")).
		OnClick(a.quickTagOpen).
		Children(func() {
			ui.Icon(icons.Get("plus")).Style(s.FontSize(13))
		})
}

func (a *App) tagTreeBody(q string) {
	shown := 0
	ui.Column().Style(s.Gap(0)).Children(func() {
		for _, row := range a.srch.tp.tree {
			if q != "" && !strings.Contains(store.Fold(row.path), q) {
				continue
			}
			shown++
			a.tagTreeRow(row)
		}
	})
	if shown == 0 {
		ui.Text(tr("无标签可显示")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Margin(spaceTight, spaceInset))
	}
}

func (a *App) tagTreeRow(row tagRow) {
	padL := float32(spacePair)
	if row.depth > 0 {
		padL = spacePair + spaceInset + float32(row.depth)*spaceGroup + spaceTight
	}
	ui.Row().Style(s.Height(24), s.Padding(0, spacePair, 0, padL), s.Align(s.Center)).Children(func() {
		if row.kids {
			label := "展开 " + row.path
			if row.open {
				label = "折叠 " + row.path
			}
			icon := "chevron-right"
			if row.open {
				icon = "chevron-down"
			}
			path := row.path
			ui.ButtonBase().Key("tagfold:"+path).
				Style(s.Width(spaceInset), s.Height(20), s.Radius(4), hoverFade(s.Background(marginStyle.Fill))).
				Label(label).
				OnClick(func() { a.tagFoldToggle(path) }).
				Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Icon(icons.Get(icon)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					})
				})
		}
		a.tagTreeLabel(row)
	})
}

func (a *App) tagTreeLabel(row tagRow) {
	on := a.srch.tags[row.path]
	canHover := !on && (row.isTag || row.count > 0)
	b := ui.ButtonBase().Key("tagrow:"+row.path).
		Style(
			s.Height(24), s.Grow(1), s.Shrink(1), s.MinWidth(0),
			s.Padding(0, spaceTight), s.Radius(6), s.Gap(spaceGroup), s.Align(s.Center),
			s.When(on, s.Background(s.Palette.Accent.Alpha(0.13))),
			s.When(canHover, s.Hover(s.Background(marginStyle.Fill))),
		).
		Label(row.path).
		OnClick(func() { a.tagRowToggle(row) })
	b.Children(func() {
		col := s.Palette.TextMuted
		weight := s.Weight(400)
		switch {
		case on:
			col = s.Palette.Accent
			weight = 600
		case row.color != "":
			col = s.Palette.Text
			weight = 600
		}
		if row.color != "" {
			ui.Box().Style(s.Width(7), s.Height(7), s.Radius(3.5), s.Background(s.Hex(row.color)), s.NoShrink(true))
		}
		ui.Text(row.label).Style(s.FontSize(12), s.FontWeight(weight), s.TextColor(col), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		if row.count > 0 {
			cntCol := marginStyle.InkQuaternary
			if on {
				cntCol = s.Palette.Accent
			}
			ui.Text(strconv.Itoa(row.count)).Style(s.FontSize(12), s.TextColor(cntCol), s.NoShrink(true))
		}
		if row.pinned {
			ui.Text("置顶").Style(s.FontSize(9.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
	})
	path := row.path
	b.PopoverMenu(func(menu *ui.Menu) { a.tagselMenu(menu, path) })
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
	a.wp2bRunFilter()
	bumpRev(a.srch.tp.sig().rev)
}

func (a *App) tagFlatChips(q string) {
	shown := 0
	ui.Row().Style(s.Wrap(true), s.Padding(0, spacePair), s.Gap(spaceTight)).Children(func() {
		for _, tag := range a.srch.shown {
			if q != "" && !strings.Contains(store.Fold(tag.name), q) {
				continue
			}
			shown++
			a.tagChip(tag)
		}
	})
	if shown == 0 {
		ui.Text(tr("无标签可显示")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Margin(spaceTight, spaceInset))
	}
}

func (a *App) tagChip(tag scopeTag) {
	on := a.srch.tags[tagNameKey(a, tag.name)]
	b := ui.ButtonBase().Key("tag:"+tag.name).
		Style(
			s.Height(24), s.Padding(0, spaceGroup), s.Radius(6), s.Gap(spaceGroup), s.Align(s.Center),
			s.When(on, s.Background(s.Palette.Accent.Alpha(0.13))),
			s.When(!on && tag.in, s.Hover(s.Background(marginStyle.Fill))),
		).
		Label(tag.name)
	if tag.in || on {
		name := tag.name
		b.OnClick(func() { a.tagRowToggleName(name) })
	}
	b.Children(func() {
		col := s.Palette.TextMuted
		weight := s.Weight(400)
		switch {
		case on:
			col = s.Palette.Accent
			weight = 600
		case tag.color != "":
			col = s.Palette.Text
			weight = 600
		}
		if tag.color != "" {
			ui.Box().Style(s.Width(7), s.Height(7), s.Radius(3.5), s.Background(s.Hex(tag.color)))
		}
		ui.Text(tag.name).Style(s.FontSize(12), s.FontWeight(weight), s.TextColor(col), s.SingleLine(true))
		if tag.count > 0 {
			cntCol := marginStyle.InkQuaternary
			if on {
				cntCol = s.Palette.Accent
			}
			ui.Text(strconv.Itoa(tag.count)).Style(s.FontSize(12), s.TextColor(cntCol))
		}
		if tag.pin {
			ui.Text("置顶").Style(s.FontSize(9), s.TextColor(s.Palette.TextMuted))
		}
	})
	name := tag.name
	b.PopoverMenu(func(menu *ui.Menu) { a.tagselMenu(menu, name) })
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
