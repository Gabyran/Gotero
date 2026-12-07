//go:build mygo_v0_pending

package app

import (
	"runtime"

	"github.com/egoist/mygo/ui"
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

func tagShortcutCaps(key string) []string {
	var caps []string
	if runtime.GOOS == "darwin" {
		caps = []string{"⌘", "⇧"}
	} else {
		caps = []string{"Ctrl", "Shift"}
	}
	if key != "" {
		caps = append(caps, key)
	}
	return caps
}

func (a *App) settingsTags(c *ui.Context) {
	t := c.Theme()
	p := &a.srch.tp
	a.settingsHead(c, tr("标签"), tr("只改标签栏怎么显示，不动标签本身，也不影响和 Zotero 同步。"))

	a.settingsCard(c, func() {
		nest := p.nest
		if a.settingsSwitchRow(c, "tags-nested", tr("把带分隔符的标签显示成可折叠的树"), tr("比如「模型/Transformer」会收在「模型」下面"), &nest) {
			a.setTagNested(nest)
		}
		a.settingsRowSep(c)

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
		a.settingsRow(c, tr("分隔符"), "", func() {
			sel := marginSelect(c.Key("tags-sep"), &sepLabel, seps).FontSize(settingsRowLabel).MinWidth(140).Label(tr("嵌套分隔符")).Disabled(!p.nest)
			if sel.Changed() {
				for _, s := range tagSeparators {
					if tagSeparatorName(s) == sepLabel {
						a.setTagSeparator(s)
					}
				}
			}
		})
		a.settingsRowSep(c)

		a.settingsRow(c, tr("排序"), "", func() {
			labels := []string{tr("按名称"), tr("按条目数"), tr("按最近使用")}
			cur := map[string]string{tagSortName: labels[0], tagSortCount: labels[1], tagSortRecent: labels[2]}[p.order]
			if cur == "" {
				cur = labels[0]
			}
			if marginSelect(c.Key("tags-sort"), &cur, labels).FontSize(settingsRowLabel).MinWidth(140).Label(tr("标签栏排序")).Changed() {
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
		a.settingsRowSep(c)

		onlyList := !a.srch.allTags
		if a.settingsSwitchRow(c, "tags-only-list", tr("只显示当前列表里有的标签"), "", &onlyList) {
			a.setTagPref("tagSelector.displayAllTags", &a.srch.allTags, !onlyList)
		}
		a.settingsRowSep(c)

		auto := a.srch.showAuto
		if a.settingsSwitchRow(c, "tags-show-auto", tr("显示自动标签"), tr("抓取和导入时自动加上的标签"), &auto) {
			a.setTagPref("tagSelector.showAutomatic", &a.srch.showAuto, auto)
		}
	})

	a.settingsCap(c, tr("置顶的标签"), func() {
		if len(p.pinned) > 1 {
			unpinAll := ui.ButtonBase(c.Key("tags-unpin-all")).Padding(3, 8).Radius(6).Cursor(ui.CursorPointer).Label(tr("全部取消置顶"))
			unpinCol := t.TextMuted
			hovered := unpinAll.Hovered()
			hoverFade(unpinAll, hovered)
			if hovered {
				unpinAll.Background(t.SurfaceHover)
				unpinCol = t.Text
			}
			unpinAll.Children(func() {
				ui.Text(c, tr("全部取消置顶")).FontSize(12).TextColor(unpinCol)
			})
			if unpinAll.Clicked() {
				p.pinned = []string{}
				a.savePinned()
				a.tagPanelRefresh()
				a.setStatus(tr("已取消全部置顶"))
			}
		}
		ui.Text(c, tr("在标签栏里右键 →「置顶」")).FontSize(12).TextColor(t.TextMuted)
	})
	a.settingsCard(c, func() {
		if len(p.pinned) == 0 {
			ui.Row(c).AlignItems(ui.Center).Padding(9, 14).MinHeight(40).Children(func() {
				ui.Text(c, tr("在标签栏里右键标签，选“置顶”，常用的标签就会排到最前面。")).FontSize(settingsRowDesc).TextColor(t.TextMuted)
			})
			return
		}
		ui.Row(c).Wrap().Gap(6).Padding(9, 14).MinHeight(40).AlignItems(ui.Center).Children(func() {
			for _, name := range p.pinned {
				name := name
				ui.Row(c.Key("pinned-chip-"+name)).Padding(3, 8, 3, 10).Radius(6).Background(t.Surface).Border(1, t.Border).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Text(c, name).FontSize(12.5).SingleLine()
					xBtn := ui.ButtonBase(c.Key("unpin-"+name)).Padding(0, 2).Radius(4).Cursor(ui.CursorPointer).Label(trf("取消置顶 %s", name)).Tooltip(tr("取消置顶"))
					hovered := xBtn.Hovered()
					hoverFade(xBtn, hovered)
					if hovered {
						xBtn.Background(t.SurfaceHover)
					}
					xBtn.Children(func() {
						ui.Text(c, "×").FontSize(12.5).TextColor(t.TextMuted)
					})
					if xBtn.Clicked() {
						a.toggleTagPin(name)
					}
				})
			}
		})
	})

	a.settingsCap(c, tr("快捷打标签"), nil)
	a.settingsCard(c, func() {
		key := a.keyLetter("addTag")
		a.settingsRow(c, tr("选中条目后按这组键"), tr("输入时可以用拼音首字母找中文标签，回车加上"), func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if key != "" {
					ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
						for _, capText := range tagShortcutCaps(key) {
							ui.Box(c).MinWidth(22).Height(22).Padding(0, 6).Radius(5).Background(t.Surface).BorderWidth(1, 1, 2, 1).BorderColor(t.Border).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
								ui.Text(c, capText).FontSize(12).FontWeight(500).SingleLine()
							})
						}
					})
				} else {
					ui.Text(c, tr("未设置")).FontSize(12).TextColor(t.TextMuted)
				}
				editBtn := ui.ButtonBase(c.Key("tags-edit-shortcut")).Padding(5, 9).Radius(6).Cursor(ui.CursorPointer).Label(tr("改…"))
				hovered := editBtn.Hovered()
				hoverFade(editBtn, hovered)
				if hovered {
					editBtn.Background(t.SurfaceHover)
				}
				editBtn.Children(func() {
					ui.Text(c, tr("改…")).FontSize(settingsRowLabel).TextColor(t.Text)
				})
				if editBtn.Clicked() {
					a.set.pane = paneShortcuts
				}
			})
		})
	})
}
