package app

import (
	"github.com/egoist/mygo/ui"
	"gotero/internal/platform"
)

func tagSeparatorName(s string) string {
	switch s {
	case "::":
		return tr("双冒号 ::")
	case ">":
		return tr("大于号 >")
	case "|":
		return tr("竖线 |")
	}
	return tr("斜杠 /")
}

func (a *App) settingsTags(c *ui.Context) {
	p := &a.srch.tp
	a.settingsSection(c, tr("标签栏"))
	a.settingsHint(c, tr("标签栏在左侧分类下面。这里的选择只影响显示，不会改动标签本身，也不会影响和 Zotero 的同步。"))

	nest := p.nest
	if ui.Checkbox(c, &nest, tr("把带分隔符的标签显示成可折叠的树")).FontSize(settingsTextSize).Changed() {
		a.setTagNested(nest)
	}
	sepLabel := ""
	var seps []string
	for _, s := range tagSeparators {
		if s == p.sep {
			sepLabel = tagSeparatorName(s)
		}
		seps = append(seps, tagSeparatorName(s))
	}
	if sepLabel == "" && len(seps) > 0 {
		sepLabel = seps[0]
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("分隔符："))
		sel := ui.Select(c, &sepLabel, seps).FontSize(settingsTextSize).Width(180).Label(tr("嵌套分隔符")).Disabled(!p.nest)
		if sel.Changed() {
			for _, s := range tagSeparators {
				if tagSeparatorName(s) == sepLabel {
					a.setTagSeparator(s)
				}
			}
		}
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("排序："))
		labels := []string{tr("按名称"), tr("按条目数"), tr("按最近使用")}
		cur := map[string]string{tagSortName: labels[0], tagSortCount: labels[1], tagSortRecent: labels[2]}[p.order]
		if cur == "" {
			cur = labels[0]
		}
		if ui.Select(c, &cur, labels).FontSize(settingsTextSize).Width(180).Label(tr("标签栏排序")).Changed() {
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
	if ui.Checkbox(c, &onlyList, tr("只显示当前列表里有的标签")).FontSize(settingsTextSize).Changed() {
		a.setTagPref("tagSelector.displayAllTags", &a.srch.allTags, !onlyList)
	}
	auto := a.srch.showAuto
	if ui.Checkbox(c, &auto, tr("显示自动标签")).FontSize(settingsTextSize).Changed() {
		a.setTagPref("tagSelector.showAutomatic", &a.srch.showAuto, auto)
	}

	a.settingsSection(c, tr("置顶的标签"))
	if len(p.pinned) == 0 {
		a.settingsHint(c, tr("在标签栏里右键标签，选“置顶”，常用的标签就会排到最前面。"))
	}
	for _, name := range p.pinned {
		name := name
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, name).FontSize(settingsTextSize).Grow(1).SingleLine()
			if ui.Button(c, tr("取消置顶")).FontSize(settingsTextSize).Clicked() {
				a.toggleTagPin(name)
			}
		})
	}
	if len(p.pinned) > 1 {
		ui.Row(c).Children(func() {
			if ui.Button(c, tr("全部取消置顶")).FontSize(settingsTextSize).Clicked() {
				p.pinned = nil
				a.savePinned()
				a.tagPanelRefresh()
				a.setStatus(tr("已取消全部置顶"))
			}
		})
	}

	a.settingsSection(c, tr("快捷打标签"))
	a.settingsHint(c, tr("在条目列表里选中条目，按快捷键或在工具栏点标签按钮，就能弹出输入框；输入时会模糊匹配已有标签，拼音首字母也能匹配中文标签。"))
	a.settingsHint(c, tr("回车加上，已有该标签时再回车就取消。"))
	if key := a.keyLetter("addTag"); key != "" {
		a.settingsHint(c, trf("当前快捷键：%s，可以在“快捷键”里改。", modPrefix(platform.ModCmd|platform.ModShift)+key))
	}
}
