//go:build mygo_v0_pending

package app

import (
	"slices"
	"sort"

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

func (a *App) itemTagRow(c *ui.Context, t *ui.Theme, d *store.Detail, tag string, edit bool) {
	row := ui.Row(c.Key("tg:" + tag)).Gap(4).AlignItems(ui.Center)
	show := row.Hovered()
	color := a.itemTagColor(tag)
	tip := itemTagTypeTip(a.itemTagType(d.ID, tag))
	row.Children(func() {
		if color != "" {
			ui.Box(c).Size(8, 8).Radius(4).Background(ui.Hex(color)).Margin(0, 0, 0, 4).Shrink(0).Tooltip(tip)
		} else {
			ui.Icon(c, icons.Get("tag")).FontSize(12).TextColor(t.TextMuted).Margin(0, 0, 0, 4).Shrink(0).Tooltip(tip)
		}
		a.editableValue(c, t, "t:"+tag, tag, valueOpts{label: "标签 " + tag, bold: color != "", suggest: a.tagSuggestions(d.Tags, tag)})
		if edit && a.tinyButton(c, t, "tgx:"+tag, "minus", "移除标签 "+tag, "移除", show).Clicked() {
			a.removeTag(tag)
		}
	})
}

func (a *App) itemTagMenu(m *ui.Menu, d *store.Detail, edit bool) {
	if m.Item("移除所有标签…").Disabled(!edit || len(d.Tags) == 0).Chosen() {
		a.ed.tagsAsk, a.ed.tagsClear = true, d.ID
	}
}

func (a *App) tagClearDialog(c *ui.Context) {
	if marginAlert(c, &a.ed.tagsAsk, "移除所有标签", "从此条目移除所有标签吗？", "取消", "确定") == 1 {
		a.clearItemTags(a.ed.tagsClear)
	}
}

func (a *App) clearItemTags(id int64) {
	a.saveTags(id, nil)
	a.loadItemTags()
	a.refreshTags()
}

func (a *App) tagChips(c *ui.Context, t *ui.Theme, tags []string) {
	ui.Row(c).Wrap().Gap(4).Children(func() {
		for _, tag := range a.itemTagOrder(tags) {
			color := a.itemTagColor(tag)
			ui.Row(c).Padding(1, 7).Radius(9).Background(t.Surface).Border(1, t.Border).Gap(4).AlignItems(ui.Center).Children(func() {
				if color != "" {
					ui.Box(c).Size(8, 8).Radius(4).Background(ui.Hex(color)).Shrink(0)
				}
				text := ui.Text(c, tag).FontSize(11.5).SingleLine()
				if color != "" {
					text.Bold()
				}
			})
		}
	})
}
