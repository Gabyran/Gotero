package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/platform"
)

func tagSeparatorName(s string) string {
	switch s {
	case "::":
		return "双冒号 ::"
	case ">":
		return "大于号 >"
	case "|":
		return "竖线 |"
	}
	return "斜杠 /"
}

func (a *App) settingsTags(c *ui.Context) {
	p := &a.srch.tp
	a.settingsSection(c, "标签栏")
	a.settingsHint(c, "标签栏在左侧分类下面。这里的选择只影响显示，不会改动标签本身，也不会影响和 Zotero 的同步。")

	nest := p.nest
	if ui.Checkbox(c, &nest, "把带分隔符的标签显示成可折叠的树").FontSize(settingsTextSize).Changed() {
		a.setTagNested(nest)
	}
	sepLabel := p.sep
	var seps []string
	for _, s := range tagSeparators {
		if s == p.sep {
			sepLabel = tagSeparatorName(s)
		}
		seps = append(seps, tagSeparatorName(s))
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, "分隔符：")
		sel := ui.Select(c, &sepLabel, seps).FontSize(settingsTextSize).Width(160).Label("嵌套分隔符").Disabled(!p.nest)
		if sel.Changed() {
			for _, s := range tagSeparators {
				if tagSeparatorName(s) == sepLabel {
					a.setTagSeparator(s)
				}
			}
		}
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, "排序：")
		labels := []string{"按名称", "按条目数", "按最近使用"}
		cur := map[string]string{tagSortName: labels[0], tagSortCount: labels[1], tagSortRecent: labels[2]}[p.order]
		if ui.Select(c, &cur, labels).FontSize(settingsTextSize).Width(160).Label("标签栏排序").Changed() {
			switch cur {
			case labels[1]:
				a.setTagOrder(tagSortCount)
			case labels[2]:
				a.setTagOrder(tagSortRecent)
			default:
				a.setTagOrder(tagSortName)
			}
		}
	})
	onlyList := !a.srch.allTags
	if ui.Checkbox(c, &onlyList, "只显示当前列表里有的标签").FontSize(settingsTextSize).Changed() {
		a.setTagPref("tagSelector.displayAllTags", &a.srch.allTags, !onlyList)
	}
	auto := a.srch.showAuto
	if ui.Checkbox(c, &auto, "显示自动标签").FontSize(settingsTextSize).Changed() {
		a.setTagPref("tagSelector.showAutomatic", &a.srch.showAuto, auto)
	}

	a.settingsSection(c, "置顶的标签")
	if len(p.pinned) == 0 {
		a.settingsHint(c, "在标签栏里右键标签，选“置顶”，常用的标签就会排到最前面。")
	}
	for _, name := range p.pinned {
		name := name
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, name).FontSize(settingsTextSize).Grow(1).SingleLine()
			if ui.Button(c, "取消置顶").FontSize(settingsTextSize).Clicked() {
				a.toggleTagPin(name)
			}
		})
	}
	if len(p.pinned) > 1 {
		ui.Row(c).Children(func() {
			if ui.Button(c, "全部取消置顶").FontSize(settingsTextSize).Clicked() {
				p.pinned = nil
				a.savePinned()
				a.tagPanelRefresh()
				a.setStatus("已取消全部置顶")
			}
		})
	}

	a.settingsSection(c, "快捷打标签")
	hint := "在条目列表里选中条目，按快捷键或在工具栏点标签按钮，就能弹出输入框；输入时会模糊匹配已有标签，拼音首字母也能匹配中文标签。回车加上，已有该标签时再回车就取消。"
	if key := a.keyLetter("addTag"); key != "" {
		hint += "当前快捷键：" + modPrefix(platform.ModCmd|platform.ModShift) + key + "，可以在“快捷键”里改。"
	}
	for _, line := range strings.Split(hint, "。") {
		if line = strings.TrimSpace(line); line != "" {
			a.settingsHint(c, line+"。")
		}
	}
}
