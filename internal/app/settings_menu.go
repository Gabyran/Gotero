package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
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

func (a *App) settingsMenus() {
	a.settingsHead(tr("菜单管理"), tr("决定在条目上点右键时出现哪些项。拖左边的把手调顺序。"))
	rev := ui.NewSignal(0)
	ui.DynamicOn(rev.Get, func(int) { a.settingsMenuLists(rev) })
}

func (a *App) settingsMenuLists(rev *ui.Signal[int]) {
	st := a.menuCfg()
	if st == nil {
		st = &itemMenuConfigState{}
	}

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

	section := func(title string, indices []int) {
		enabled := 0
		for _, idx := range indices {
			if !st.hidden[st.order[idx]] {
				enabled++
			}
		}
		a.settingsCap(title, func() {
			ui.Text(fmt.Sprintf("%d / %d", enabled, len(indices))).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		a.settingsCard(func() {
			for pos, idx := range indices {
				if pos > 0 {
					a.settingsRowSep()
				}
				a.menuConfigRow(st.order[idx], idx, st.hidden[st.order[idx]], rev)
			}
		})
	}

	ui.Row().Style(s.Gap(spaceInset), s.Align(s.Start)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
			for gi, g := range itemMenuGroups {
				if len(grouped[gi]) > 0 {
					section(tr(g.title), grouped[gi])
				}
			}
			if len(otherIdx) > 0 {
				section(tr("其他项"), otherIdx)
			}

			if len(extraSeen) > 0 {
				a.settingsCap(tr("按当前内容出现的项"), nil)
				a.settingsCard(func() {
					for pos, label := range extraSeen {
						if pos > 0 {
							a.settingsRowSep()
						}
						on := ui.NewSignal(!st.hidden[label])
						a.settingsSwitchRow(tr(label), "", on, func(v bool) {
							a.setMenuItemHidden(label, !v)
							bumpRev(rev)
						})
					}
				})
			}
		})

		a.menuPreviewColumn(st, grouped, rev)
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

func (a *App) menuConfigRow(label string, i int, hidden bool, rev *ui.Signal[int]) {
	set := func(hide bool) {
		a.setMenuItemHidden(label, hide)
		bumpRev(rev)
	}
	over := ui.NewSignal(false)
	tint := accentTint(0.15)
	row := ui.Row().Drag(menuDrag{from: i}).
		OnDragOver(func(d menuDrag, in bool) { over.Set(in && d.from != i) }).
		OnDrop(func(d menuDrag, _ ui.Point) {
			over.Set(false)
			if d.from != i {
				a.menuMoveEntry(d.from, i)
				bumpRev(rev)
			}
		})
	row.Style(s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceGroup, spaceInset, spaceGroup, spacePair), s.MinHeight(38),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
		s.Dynamic(func() s.Attr {
			if over.Get() {
				return s.Background(tint)
			}
			return s.Of()
		}))
	row.Children(func() {
		grip := ui.ButtonBase().Label(trf("拖动第 %d 项", i+1)).Tooltip(tr("拖动排序")).Drag(menuDrag{from: i})
		grip.Style(s.Width(18), s.Height(24), s.NoShrink(true), s.Radius(4), s.Justify(s.Center), s.Align(s.Center), s.Cursor(s.CursorGrab))
		grip.Children(func() {
			ui.Icon(icons.Get("grip-vertical")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		})

		lbl := ui.Text(tr(label)).OnClick(func() { set(!hidden) })
		lbl.Style(s.FontSize(settingsRowLabel), s.Grow(1), s.Cursor(s.CursorPointer))
		if hidden {
			lbl.Style(s.TextColor(s.Palette.TextMuted))
		}
		on := ui.NewSignal(!hidden)
		ui.Switch(on, "").Label(tr(label)).OnChange(func() { set(!on.Peek()) })
	})
}

func isMenuRevealVariant(label string) bool {
	switch label {
	case "在文件夹中显示", "在文件管理器中显示", "在访达中显示", "在资源管理器中显示":
		return true
	}
	return false
}

func (a *App) menuPreviewColumn(st *itemMenuConfigState, grouped [][]int, rev *ui.Signal[int]) {
	c := ui.Current()
	reveal := revealKey()
	divider := func() {
		ui.Box().Style(s.Padding(spaceHair, spaceTight)).Children(func() {
			ui.Box().Style(s.Height(1), s.Background(s.Palette.Border))
		})
	}
	ui.Column().Style(s.Width(188), s.NoShrink(true), s.Gap(spaceGroup)).Children(func() {
		a.settingsCap(tr("右键菜单预览"), nil)
		ui.Column().Style(s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(8), s.Padding(spaceTight), s.Gap(0)).Children(func() {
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
					divider()
				}
				wrote = true
				for _, label := range visible {
					hi := label == reveal
					item := ui.Row().Style(s.Padding(spaceHair, spaceGroup), s.Radius(4), s.Align(s.Center))
					if hi {
						item.Style(s.Background(s.Palette.Accent))
					}
					item.Children(func() {
						txt := ui.Text(tr(label)).Style(s.FontSize(12), s.MaxLines(1), s.Ellipsis("…"))
						if hi {
							txt.Style(s.TextColor(func() s.Color { return c.Theme().AccentText }))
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
					divider()
				}
				for _, name := range subGroups {
					ui.Row().Style(s.Padding(spaceHair, spaceGroup), s.Radius(4), s.Align(s.Center)).Children(func() {
						ui.Text(tr(name)).Label(tr(name)+" ›").Style(s.FontSize(12), s.MaxLines(1), s.Ellipsis("…"), s.Grow(1))
						ui.Text("›").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					})
				}
			}
		})

		ui.Row().Style(s.Padding(spaceTight, 0, 0, 0)).Children(func() {
			ui.Button(tr("恢复默认")).OnClick(func() {
				a.resetItemMenu()
				bumpRev(rev)
			}).Style(s.FontSize(settingsRowLabel))
		})
	})
}
