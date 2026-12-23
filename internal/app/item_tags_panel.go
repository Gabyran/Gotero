package app

import (
	"slices"
	"sort"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

func (a *App) itemTagColor(name string) string {
	for _, c := range a.srch.colors {
		if c.Name == name {
			return c.Color
		}
	}
	return ""
}

func (a *App) itemTagOrder(tags []string) []string {
	pos := make(map[string]int, len(a.srch.colors))
	for i, c := range a.srch.colors {
		pos[c.Name] = i
	}
	out := slices.Clone(tags)
	sort.SliceStable(out, func(i, j int) bool {
		pi, ci := pos[out[i]]
		pj, cj := pos[out[j]]
		switch {
		case ci && cj:
			return pi < pj
		case ci != cj:
			return ci
		}
		x, y := store.Fold(out[i]), store.Fold(out[j])
		if x != y {
			return x < y
		}
		return out[i] < out[j]
	})
	return out
}

func (a *App) itemTagType(id int64, name string) int {
	for _, t := range a.srch.itemTags[id] {
		if t.Name == name {
			return t.Type
		}
	}
	return 0
}

func itemTagTypeTip(typ int) string {
	if typ == 1 {
		return "自动添加的标签"
	}
	return "用户添加的标签"
}

func (a *App) itemTagRow(t *ui.Theme, tag string) {
	hovered := ui.NewSignal(false)
	colorFn := func() string {
		a.srch.tp.sig().rev.Get()
		return a.itemTagColor(tag)
	}
	tipFn := func() string {
		a.srch.tp.sig().rev.Get()
		d := a.editTargetReactive()
		if d == nil {
			return itemTagTypeTip(0)
		}
		return itemTagTypeTip(a.itemTagType(d.ID, tag))
	}

	ui.Row().Key("tg:"+tag).
		Style(s.Gap(spaceTight), s.Align(s.Center)).
		OnHover(hovered.Set).
		Children(func() {
			ui.DynamicOn(colorFn, func(col string) {
				if col != "" {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(s.Hex(col)), s.Margin(0, 0, 0, spaceTight), s.NoShrink(true)).
						Tooltip(tipFn)
				} else {
					ui.Icon(icons.Get("tag")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, 0, spaceTight), s.NoShrink(true)).
						Tooltip(tipFn)
				}
			})
			col0 := ui.Untrack(colorFn)
			a.editableValue(t, "t:"+tag, tag, valueOpts{
				label: "标签 " + tag,
				bold:  col0 != "",
				suggestFn: func() []string {
					var have []string
					if d := a.editTarget(); d != nil {
						have = d.Tags
					}
					return a.tagSuggestions(have, tag)
				},
				valFn: func() string { return tag },
			})
			ui.Show(a.canEditTargetReactive, func() {
				a.tinyButtonWhen("tgx:"+tag, "minus", "移除标签 "+tag, "移除", hovered.Get).
					OnClick(func() { a.removeTag(tag) })
			})
		})
}

func (a *App) itemTagMenu(m *ui.Menu, d *store.Detail, edit bool) {
	m.Item("移除所有标签…").Disabled(!edit || len(d.Tags) == 0).OnClick(func() {
		a.ed.tagsAsk, a.ed.tagsClear = true, d.ID
		a.ed.sig().tagsAsk.Set(true)
	})
}

func (a *App) tagClearDialog() {
	es := a.ed.sig()
	ui.Watch(es.tagsAsk.Get, func(on, _ bool) {
		a.ed.tagsAsk = on
	})
	marginAlert(es.tagsAsk, "移除所有标签", "从此条目移除所有标签吗？",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "确定", OnClick: func() {
			a.clearItemTags(a.ed.tagsClear)
		}},
	)
}

func (a *App) clearItemTags(id int64) {
	a.saveTags(id, nil)
	a.wp2bLoadItemTags()
	a.refreshTags()
	a.tagPanelRefresh()
}

func (a *App) tagChips(t *ui.Theme, tags []string) {
	_ = t
	ui.Row().Style(s.Wrap(true), s.Gap(spaceTight)).Children(func() {
		for _, tag := range a.itemTagOrder(tags) {
			color := a.itemTagColor(tag)
			ui.Row().Style(
				s.Padding(spaceHair, spaceGroup), s.Radius(9),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Gap(spaceTight), s.Align(s.Center),
			).Children(func() {
				if color != "" {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(s.Hex(color)), s.NoShrink(true))
				}
				tx := ui.Text(tag).Style(s.FontSize(11.5), s.SingleLine(true))
				if color != "" {
					tx.Style(s.FontWeight(s.Bold))
				}
			})
		}
	})
}
