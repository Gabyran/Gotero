//go:build mygo_v0_pending

package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

type tagselState struct {
	tag        string
	coloring   bool
	color      string
	pos        string
	hadColor   bool
	renaming   bool
	newName    string
	splitting  bool
	splitName  string
	splitDelim string
	splitUsed  string
	splitItems []tagSplitItem
	deleting   bool
	autoAsk    bool
	autoCount  int
	maxWarning bool
}

func (a *App) tagselMenu(m *ui.Menu, name string) {
	real := slices.Contains(a.tags, name)
	if m.Item("分配颜色…").Disabled(!real).Chosen() {
		a.afterBuild(func() { a.tagselOpenColor(name) })
	}
	pin := "置顶"
	if a.tagPinned(name) {
		pin = "取消置顶"
	}
	if m.Item(pin).Chosen() {
		a.afterBuild(func() { a.toggleTagPin(name) })
	}
	m.Separator()
	if m.Item("重命名标签…").Disabled(!real).Chosen() {
		a.afterBuild(func() {
			op := &a.srch.tagOp
			op.tag, op.newName, op.renaming = name, name, true
		})
	}
	if m.Item("合并到另一个标签…").Disabled(!real).Chosen() {
		a.afterBuild(func() { a.tagMergeOpen(name) })
	}
	if m.Item("分割").Disabled(!real).Chosen() {
		a.afterBuild(func() { a.tagselOpenSplit(name) })
	}
	if m.Item("删除标签…").Disabled(!real).Chosen() {
		a.afterBuild(func() {
			op := &a.srch.tagOp
			op.tag, op.deleting = name, true
		})
	}
}

func (a *App) tagselMenuExtra(m *ui.Menu) {
	m.Separator()
	if m.Item("删除此文库中的自动标签…").Chosen() {
		a.afterBuild(a.tagselAskAutomatic)
	}
}

func (a *App) tagselAskAutomatic() {
	names, err := a.st.AutomaticTags()
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if len(names) == 0 {
		a.setStatus("无标签可显示")
		return
	}
	op := &a.srch.tagOp
	op.autoCount, op.autoAsk = len(names), true
}

func (a *App) tagselColorOf(name string) (string, int) {
	for i, c := range a.srch.colors {
		if c.Name == name {
			return c.Color, i
		}
	}
	return "", -1
}

func (a *App) tagselOpenColor(name string) {
	op := &a.srch.tagOp
	op.tag = name
	color, idx := a.tagselColorOf(name)
	op.hadColor = idx >= 0
	if !op.hadColor && len(a.srch.colors) >= store.MaxColoredTags {
		op.maxWarning = true
		return
	}
	if color == "" {
		used := map[string]bool{}
		for _, c := range a.srch.colors {
			used[strings.ToUpper(c.Color)] = true
		}
		color = store.TagColorPalette[0]
		for _, p := range store.TagColorPalette {
			if !used[p] {
				color = p
				break
			}
		}
		idx = len(a.srch.colors)
	}
	op.color = color
	op.pos = strconv.Itoa(idx + 1)
	op.coloring = true
}

func (a *App) tagselPositions() []string {
	n := len(a.srch.colors)
	if !a.srch.tagOp.hadColor {
		n++
	}
	n = min(n, store.MaxColoredTags)
	out := make([]string, n)
	for i := range out {
		out[i] = strconv.Itoa(i + 1)
	}
	return out
}

func (a *App) tagselAfterWrite() {
	a.srch.colors, _ = a.st.TagColors()
	a.tags, _ = a.st.ListTags()
	a.tagsSorted = nil
	a.loadItemTags()
	if a.detail != nil {
		if d, err := a.st.Detail(a.detail.ID); err == nil {
			a.detail = d
		}
	}
	if a.cur.kind == "tag" {
		a.reload()
		return
	}
	a.runFilter()
	a.refreshTags()
}

func (a *App) tagselDropFilter(name string) {
	if a.srch.tags[name] {
		delete(a.srch.tags, name)
	}
}

func (a *App) tagselDialogs(c *ui.Context) {
	op := &a.srch.tagOp
	t := c.Theme()
	marginModal(c, &op.coloring, func() {
		ui.Column(c).Width(340).Gap(12).Children(func() {
			ui.Text(c, "选择标签颜色及位置").Bold()
			ui.Text(c, op.tag).TextColor(t.TextMuted).SingleLine()
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "颜色:").Width(44)
				ui.Row(c).Gap(4).Wrap().Children(func() {
					for _, p := range store.TagColorPalette {
						on := strings.EqualFold(op.color, p)
						b := ui.ButtonBase(c.Key("swatch:"+p)).Size(22, 22).Radius(5).Background(ui.Hex(p)).Label(p)
						if on {
							b.Border(2, t.Text)
						}
						if b.Clicked() {
							op.color = p
						}
					}
				})
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "位置:").Width(44)
				marginSelect(c, &op.pos, a.tagselPositions()).Width(70).Label("位置")
			})
			ui.Text(c, strings.ReplaceAll("你可以通过按下$NUMBER 为选定的条目添加标签", "$NUMBER", op.pos)).FontSize(11.5).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				if op.hadColor && ui.Button(c, "移除颜色").Clicked() {
					op.coloring = false
					a.tagselRemoveColor(op.tag)
				}
				ui.Spacer(c)
				if ui.Button(c, "取消").Clicked() {
					op.coloring = false
				}
				if ui.PrimaryButton(c, "设置颜色").Clicked() {
					op.coloring = false
					pos, _ := strconv.Atoi(op.pos)
					a.tagselSetColor(op.tag, op.color, pos-1)
				}
			})
		})
	})
	marginModal(c, &op.renaming, func() {
		ui.Column(c).Width(320).Gap(10).Children(func() {
			ui.Text(c, "重命名标签").Bold()
			ui.Text(c, "请为此标签输入一个新的名字。\n所有相关条目里的该标签都将改变。")
			ok := ui.TextInput(c, &op.newName).AutoFocus().Label("标签名称").Submitted()
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					op.renaming = false
				}
				if ui.PrimaryButton(c, "确定").Clicked() {
					ok = true
				}
			})
			if ok && strings.TrimSpace(op.newName) != "" {
				op.renaming = false
				a.tagselRename(op.tag, strings.TrimSpace(op.newName))
			}
		})
	})
	if marginAlert(c, &op.deleting, "删除标签", "您确定删除此标签吗？\n\n此标签将从所有条目中移除。", "取消", "确定") == 1 {
		a.tagselDelete(op.tag)
	}
	if marginAlert(c, &op.autoAsk, "删除自动标签", fmt.Sprintf("您确定要删除此文库中的 %d 个自动标签吗？", op.autoCount), "取消", "确定") == 1 {
		a.tagselDeleteAutomatic()
	}
	marginAlert(c, &op.maxWarning, "选择标签颜色及位置", fmt.Sprintf("每个库只允许为%d个标签标记颜色", store.MaxColoredTags), "确定")
	a.tagselSplitDialog(c)
	a.quickTagDialog(c)
	a.tagMergeDialog(c)
}

func (a *App) tagselSetColor(name, color string, pos int) {
	if err := a.st.SetTagColor(name, color, pos); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.tagselAfterWrite()
}

func (a *App) tagselRemoveColor(name string) {
	if err := a.st.RemoveTagColor(name); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.tagselAfterWrite()
}

func (a *App) tagselRename(old, name string) {
	if err := a.st.RenameTag(old, name); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.tagPinRename(old, name)
	if a.srch.tags[old] {
		a.tagselDropFilter(old)
		a.srch.tags[name] = true
	}
	if a.cur.kind == "tag" && a.cur.name == old {
		a.cur.name = name
	}
	a.tagselAfterWrite()
}

func (a *App) tagselDelete(name string) {
	if err := a.st.DeleteTags([]string{name}); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.tagPinDrop(name)
	a.tagselDropFilter(name)
	a.tagselAfterWrite()
}

func (a *App) tagselDeleteAutomatic() {
	names, _ := a.st.AutomaticTags()
	n, err := a.st.DeleteAutomaticTags()
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if left, err := a.st.ListTags(); err == nil {
		for _, name := range names {
			if !slices.Contains(left, name) {
				a.tagselDropFilter(name)
			}
		}
	}
	a.tagselAfterWrite()
	a.setStatus(fmt.Sprintf("已删除 %d 个自动标签", n))
}
