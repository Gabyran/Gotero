//go:build mygo_v0_pending

package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type menuDrag struct {
	from int
}

type menuGroupDef struct {
	title string
	items []string
}

var itemMenuGroups = []menuGroupDef{
	{
		title: "打开和查看",
		items: []string{
			"在文库中显示",
			"查看附件",
			"查看快照",
			"在文件管理器中显示",
			"在访达中显示",
			"在资源管理器中显示",
			"在线查看",
		},
	},
	{
		title: "笔记和附件",
		items: []string{
			"添加笔记",
			"从批注添加笔记",
			"添加附件",
			"查找全文",
		},
	},
	{
		title: "复制和导出",
		items: []string{
			"复制引文",
			"复制参考文献",
			"复制引用键",
			"导出条目…",
			"导出批注为 Markdown…",
			"用所选条目创建参考文献表…",
			"生成条目报告…",
			"文献矩阵…",
		},
	},
	{
		title: "整理",
		items: []string{
			"改变上级条目…",
			"添加到分类",
			"从分类中移除条目…",
			"从分类中移除多个条目…",
			"创建图书章节",
			"从章节创建图书",
			"创建条目副本",
			"查看关系图谱",
			"移到回收站…",
			"合并条目…",
			"关联条目",
		},
	},
	{
		title: "期刊与被引",
		items: []string{
			"更新期刊分区",
			"更新被引次数",
		},
	},
	{
		title: "阅读状态",
		items: []string{
			"阅读进度",
			"状态与评级",
			"清除阅读时长",
		},
	},
	{
		title: "维护",
		items: []string{
			"检索元数据",
			"识别文字（OCR）…",
			"创建上级条目…",
			"创建上级条目",
			"转换为 PDF",
			"按上级元数据重命名文件",
			"重建条目索引",
		},
	},
}

var itemMenuContainers = []menuGroupDef{
	{title: "阅读进度", items: []string{"阅读进度", "清除阅读时长"}},
	{title: "导出", items: []string{"导出条目…", "导出批注为 Markdown…", "用所选条目创建参考文献表…", "生成条目报告…", "文献矩阵…"}},
	{title: "更新数据", items: []string{"更新期刊分区", "更新被引次数", "检索元数据", "查找全文"}},
	{title: "文字与翻译", items: []string{"识别文字（OCR）…"}},
}

var itemMenuContainerOf = func() map[string]string {
	m := map[string]string{}
	for _, ct := range itemMenuContainers {
		for _, label := range ct.items {
			m[label] = ct.title
		}
	}
	return m
}()

var itemMenuGroupIndex = func() map[string]int {
	m := make(map[string]int, len(itemMenuDefaults))
	for gi, g := range itemMenuGroups {
		for _, label := range g.items {
			m[label] = gi
		}
	}
	return m
}()

func (a *App) settingsMenus(c *ui.Context) {
	t := c.Theme()
	st := a.menuCfg()

	a.settingsHead(c, tr("菜单管理"), tr("决定在条目上点右键时出现哪些项。拖左边的把手调顺序。"))

	grouped := make([][]int, len(itemMenuGroups))
	var otherIdx []int
	reveal := revealKey()
	for i, label := range st.order {
		if isMenuRevealVariant(label) && label != reveal {
			continue
		}
		if gi, ok := itemMenuGroupIndex[label]; ok {
			grouped[gi] = append(grouped[gi], i)
		} else {
			otherIdx = append(otherIdx, i)
		}
	}

	var extraSeen []string
	for _, label := range a.menuRankedLabels() {
		if menuIndexOf(st.order, label) < 0 {
			extraSeen = append(extraSeen, label)
		}
	}

	ui.Row(c).Gap(16).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			for gi, g := range itemMenuGroups {
				indices := grouped[gi]
				if len(indices) == 0 {
					continue
				}
				enabled := 0
				for _, idx := range indices {
					if !st.hidden[st.order[idx]] {
						enabled++
					}
				}
				a.settingsCap(c, tr(g.title), func() {
					ui.Text(c, fmt.Sprintf("%d / %d", enabled, len(indices))).FontSize(12).TextColor(t.TextMuted)
				})
				a.settingsCard(c, func() {
					for pos, idx := range indices {
						if pos > 0 {
							a.settingsRowSep(c)
						}
						a.menuConfigRow(c, t, st.order[idx], idx)
					}
				})
			}

			if len(otherIdx) > 0 {
				enabled := 0
				for _, idx := range otherIdx {
					if !st.hidden[st.order[idx]] {
						enabled++
					}
				}
				a.settingsCap(c, tr("其他项"), func() {
					ui.Text(c, fmt.Sprintf("%d / %d", enabled, len(otherIdx))).FontSize(12).TextColor(t.TextMuted)
				})
				a.settingsCard(c, func() {
					for pos, idx := range otherIdx {
						if pos > 0 {
							a.settingsRowSep(c)
						}
						a.menuConfigRow(c, t, st.order[idx], idx)
					}
				})
			}

			if len(extraSeen) > 0 {
				a.settingsCap(c, tr("按当前内容出现的项"), nil)
				a.settingsCard(c, func() {
					for pos, label := range extraSeen {
						if pos > 0 {
							a.settingsRowSep(c)
						}
						on := !st.hidden[label]
						if a.settingsSwitchRow(c, "menuseen:"+label, tr(label), "", &on) {
							a.setMenuItemHidden(label, !on)
						}
					}
				})
			}
		})

		a.menuPreviewColumn(c, t, st, grouped)
	})
}

func menuIndexOf(list []string, label string) int {
	for i, l := range list {
		if l == label {
			return i
		}
	}
	return -1
}

func (a *App) menuConfigRow(c *ui.Context, t *ui.Theme, label string, i int) {
	st := a.menuCfg()
	row := ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(7, 14, 7, 10).MinHeight(38)
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Drag(menuDrag{from: i})
	if d, over := ui.DragOver[menuDrag](row); over && d.from != i {
		row.Background(t.Accent.Alpha(0.15))
	}
	if d, ok := ui.Drop[menuDrag](row); ok && d.from != i {
		a.menuMoveEntry(d.from, i)
	}
	row.Children(func() {
		at := ui.ButtonBase(c.Key(fmt.Sprintf("menudrag%d", i))).Size(18, 24).Shrink(0).Radius(4).
			Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorGrab).
			Label(trf("拖动第 %d 项", i+1)).Tooltip(tr("拖动排序"))
		at.Drag(menuDrag{from: i})
		at.Children(func() {
			ui.Icon(c, icons.Get("grip-vertical")).FontSize(13).TextColor(t.TextMuted)
		})

		on := !st.hidden[label]
		changed := false
		lbl := ui.Text(c, tr(label)).FontSize(settingsRowLabel).Grow(1)
		if !on {
			lbl.TextColor(t.TextMuted)
		}
		if lbl.Cursor(ui.CursorPointer).Clicked() {
			on = !on
			changed = true
		}
		if ui.Switch(c.Key("menutoggle:"+label), &on).Label(tr(label)).Changed() {
			changed = true
		}
		if changed {
			a.setMenuItemHidden(label, !on)
		}
	})
}

func isMenuRevealVariant(label string) bool {
	switch label {
	case "在文件夹中显示", "在文件管理器中显示", "在访达中显示", "在资源管理器中显示":
		return true
	}
	return false
}

func (a *App) menuPreviewColumn(c *ui.Context, t *ui.Theme, st *itemMenuConfigState, grouped [][]int) {
	reveal := revealKey()
	ui.Column(c).Width(188).Shrink(0).Gap(6).Children(func() {
		a.settingsCap(c, tr("右键菜单预览"), nil)
		ui.Column(c).Background(t.Surface).BorderWidth(1).BorderColor(t.Border).Radius(8).Padding(5).Gap(1).Children(func() {
			wrote := false
			limits := []int{5, 4, 3}
			for gi := 0; gi < len(limits) && gi < len(grouped); gi++ {
				var visible []string
				for _, idx := range grouped[gi] {
					label := st.order[idx]
					if st.hidden[label] {
						continue
					}
					if isMenuRevealVariant(label) && label != reveal {
						continue
					}
					if _, inSub := itemMenuContainerOf[label]; inSub {
						continue
					}
					visible = append(visible, label)
					if len(visible) >= limits[gi] {
						break
					}
				}
				if len(visible) == 0 {
					continue
				}
				if wrote {
					ui.Box(c).Padding(2, 2).Children(func() {
						ui.Box(c).Height(1).Background(t.Border)
					})
				}
				wrote = true
				for _, label := range visible {
					hi := label == reveal
					item := ui.Row(c).Padding(2, 8).Radius(4).AlignItems(ui.Center)
					if hi {
						item.Background(t.Accent)
					}
					item.Children(func() {
						txt := ui.Text(c, tr(label)).FontSize(12).MaxLines(1).Ellipsis("…")
						if hi {
							txt.TextColor(t.AccentText)
						}
					})
				}
			}

			var subGroups []string
			for _, ct := range itemMenuContainers {
				for _, label := range ct.items {
					if !st.hidden[label] {
						subGroups = append(subGroups, ct.title)
						break
					}
				}
			}
			if len(subGroups) > 0 {
				if wrote {
					ui.Box(c).Padding(2, 2).Children(func() {
						ui.Box(c).Height(1).Background(t.Border)
					})
				}
				for _, name := range subGroups {
					ui.Row(c).Padding(2, 8).Radius(4).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tr(name)).FontSize(12).MaxLines(1).Ellipsis("…").Grow(1).Label(tr(name) + " ›")
						ui.Text(c, "›").FontSize(12).TextColor(t.TextMuted).Shrink(0)
					})
				}
			}
		})

		ui.Row(c).Padding(4, 0, 0, 0).Children(func() {
			if ui.Button(c, tr("恢复默认")).FontSize(settingsRowLabel).Clicked() {
				a.resetItemMenu()
			}
		})
	})
}
