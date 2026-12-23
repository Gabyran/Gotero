package app

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

type tagselSignals struct {
	coloring   *ui.Signal[bool]
	color      *ui.Signal[string]
	pos        *ui.Signal[string]
	renaming   *ui.Signal[bool]
	newName    *ui.Signal[string]
	splitting  *ui.Signal[bool]
	splitDelim *ui.Signal[string]
	deleting   *ui.Signal[bool]
	autoAsk    *ui.Signal[bool]
	maxWarning *ui.Signal[bool]
	rev        *ui.Signal[int]
}

type tagselState struct {
	tag        string
	coloring   bool
	color      string
	pos        string
	lastPos    string
	hadColor   bool
	renaming   bool
	newName    string
	lastName   string
	splitting  bool
	splitName  string
	splitDelim string
	splitUsed  string
	splitItems []tagSplitItem
	deleting   bool
	autoAsk    bool
	autoCount  int
	maxWarning bool
	sigs       *tagselSignals
}

func (op *tagselState) sig() *tagselSignals {
	if op.sigs == nil {
		op.sigs = &tagselSignals{
			coloring:   ui.NewSignal(op.coloring),
			color:      ui.NewSignal(op.color),
			pos:        ui.NewSignal(op.pos),
			renaming:   ui.NewSignal(op.renaming),
			newName:    ui.NewSignal(op.newName),
			splitting:  ui.NewSignal(op.splitting),
			splitDelim: ui.NewSignal(op.splitDelim),
			deleting:   ui.NewSignal(op.deleting),
			autoAsk:    ui.NewSignal(op.autoAsk),
			maxWarning: ui.NewSignal(op.maxWarning),
			rev:        ui.NewSignal(0),
		}
	}
	return op.sigs
}

func (a *App) tagselMenu(m *ui.Menu, name string) {
	real := slices.Contains(a.sig().tags.Peek(), name)
	m.Item(tr("分配颜色…")).Disabled(!real).OnClick(func() { a.tagselOpenColor(name) })
	pin := tr("置顶")
	if a.tagPinned(name) {
		pin = tr("取消置顶")
	}
	m.Item(pin).OnClick(func() { a.toggleTagPin(name) })
	m.Separator()
	m.Item(tr("重命名标签…")).Disabled(!real).OnClick(func() {
		op := &a.srch.tagOp
		ops := op.sig()
		op.tag, op.newName, op.lastName, op.renaming = name, name, name, true
		ops.newName.Set(name)
		bumpRev(ops.rev)
		ops.renaming.Set(true)
	})
	m.Item(tr("合并到另一个标签…")).Disabled(!real).OnClick(func() { a.tagMergeOpen(name) })
	m.Item(tr("分割")).Disabled(!real).OnClick(func() { a.tagselOpenSplit(name) })
	m.Item(tr("删除标签…")).Disabled(!real).OnClick(func() {
		op := &a.srch.tagOp
		ops := op.sig()
		op.tag, op.deleting = name, true
		bumpRev(ops.rev)
		ops.deleting.Set(true)
	})
}

func (a *App) tagselMenuExtra(m *ui.Menu) {
	m.Separator()
	m.Item(tr("删除此文库中的自动标签…")).OnClick(a.tagselAskAutomatic)
}

func (a *App) tagselAskAutomatic() {
	names, err := a.st.AutomaticTags()
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if len(names) == 0 {
		a.setStatus(tr("无标签可显示"))
		return
	}
	op := &a.srch.tagOp
	ops := op.sig()
	op.autoCount, op.autoAsk = len(names), true
	bumpRev(ops.rev)
	ops.autoAsk.Set(true)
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
	ops := op.sig()
	op.tag = name
	color, idx := a.tagselColorOf(name)
	op.hadColor = idx >= 0
	if !op.hadColor && len(a.srch.colors) >= store.MaxColoredTags {
		op.maxWarning = true
		ops.maxWarning.Set(true)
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
	op.lastPos = op.pos
	op.coloring = true
	ops.color.Set(op.color)
	ops.pos.Set(op.pos)
	bumpRev(ops.rev)
	ops.coloring.Set(true)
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
	tags, _ := a.st.ListTags()
	a.sig().tags.Set(tags)
	a.tagsSorted = nil
	a.wp2bLoadItemTags()
	if curD := a.sig().detail.Peek(); curD != nil {
		if d, err := a.st.Detail(curD.ID); err == nil {
			a.sig().detail.Set(d)
		}
	}
	if a.sig().cur.Peek().kind == "tag" {
		a.reload()
		a.tagPanelRefresh()
		return
	}
	a.wp2bRunFilter()
	a.refreshTags()
	a.tagPanelRefresh()
}

func (a *App) tagselDropFilter(name string) {
	if a.srch.tags[name] {
		delete(a.srch.tags, name)
	}
}

func (a *App) tagselDialogs() {
	op := &a.srch.tagOp
	ops := op.sig()

	ui.Watch(ops.coloring.Get, func(on, _ bool) { op.coloring = on })
	ui.Watch(ops.pos.Get, func(p, _ string) {
		op.pos = p
		op.lastPos = p
	})
	ui.Watch(ops.renaming.Get, func(on, _ bool) { op.renaming = on })
	ui.Watch(ops.deleting.Get, func(on, _ bool) { op.deleting = on })
	ui.Watch(ops.autoAsk.Get, func(on, _ bool) { op.autoAsk = on })
	ui.Watch(ops.maxWarning.Get, func(on, _ bool) { op.maxWarning = on })

	marginModal(ops.coloring, func() {
		ui.Column().Style(s.Width(340), s.Gap(spacePair)).Children(func() {
			ui.Text(tr("选择标签颜色及位置")).Style(s.FontWeight(s.Bold))
			ui.Text(func() string { ops.rev.Get(); return op.tag }).
				Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(tr("颜色:")).Style(s.Width(44))
				ui.Row().Style(s.Gap(spaceTight), s.Wrap(true)).Children(func() {
					for _, p := range store.TagColorPalette {
						p := p
						on := func() bool { return strings.EqualFold(ops.color.Get(), p) }
						ui.ButtonBase().Key("swatch:"+p).
							Style(
								s.Width(22), s.Height(22), s.Radius(5), s.Background(s.Hex(p)),
								s.When(on, s.BorderWidth(2), s.BorderColor(s.Palette.Text)),
							).
							Label(p).
							OnClick(func() {
								op.color = p
								ops.color.Set(p)
							})
					}
				})
			})
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(tr("位置:")).Style(s.Width(44))
				marginSelect(ops.pos, a.tagselPositions).Style(s.Width(70), s.MinWidth(70)).Label(tr("位置"))
			})
			ui.Text(func() string {
				return strings.ReplaceAll(tr("你可以通过按下$NUMBER 为选定的条目添加标签"), "$NUMBER", ops.pos.Get())
			}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Gap(spaceGroup)).Children(func() {
				ui.Show(func() bool { ops.rev.Get(); return op.hadColor }, func() {
					ui.Button(tr("移除颜色")).OnClick(func() {
						op.coloring = false
						ops.coloring.Set(false)
						a.tagselRemoveColor(op.tag)
					})
				})
				ui.Spacer()
				ui.Button(tr("取消")).OnClick(func() {
					op.coloring = false
					ops.coloring.Set(false)
				})
				ui.PrimaryButton(tr("设置颜色")).OnClick(func() {
					posStr := ops.pos.Peek()
					if op.pos != op.lastPos && op.pos != "" {
						posStr = op.pos
					}
					op.coloring = false
					ops.coloring.Set(false)
					pos, _ := strconv.Atoi(posStr)
					a.tagselSetColor(op.tag, ops.color.Peek(), pos-1)
				})
			})
		})
	})

	submitRename := func() {
		name := ops.newName.Peek()
		if op.newName != op.lastName {
			name = op.newName
		}
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		op.renaming = false
		ops.renaming.Set(false)
		a.tagselRename(op.tag, name)
	}

	marginModal(ops.renaming, func() {
		ui.Column().Style(s.Width(320), s.Gap(spacePair)).Children(func() {
			ui.Text(tr("重命名标签")).Style(s.FontWeight(s.Bold))
			ui.Text(tr("请为此标签输入一个新的名字。\n所有相关条目里的该标签都将改变。"))
			ui.TextInput(ops.newName).
				OnChange(func() {
					op.newName = ops.newName.Peek()
					op.lastName = op.newName
				}).
				OnSubmit(submitRename).
				AutoFocus().Label(tr("标签名称"))
			ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
				ui.Button(tr("取消")).OnClick(func() {
					op.renaming = false
					ops.renaming.Set(false)
				})
				ui.PrimaryButton(tr("确定")).OnClick(submitRename)
			})
		})
	})

	marginAlert(ops.deleting, tr("删除标签"), tr("您确定删除此标签吗？\n\n此标签将从所有条目中移除。"),
		ui.AlertButton{Label: tr("取消")},
		ui.AlertButton{Label: tr("确定"), OnClick: func() {
			a.tagselDelete(op.tag)
		}},
	)

	marginAlertWith(ops.autoAsk,
		func() string { return tr("删除自动标签") },
		func() string {
			return trf("您确定要删除此文库中的 %d 个自动标签吗？", op.autoCount)
		},
		ui.AlertButton{Label: tr("取消")},
		ui.AlertButton{Label: tr("确定"), OnClick: a.tagselDeleteAutomatic},
	)

	marginAlert(ops.maxWarning, tr("选择标签颜色及位置"), trf("每个库只允许为%d个标签标记颜色", store.MaxColoredTags),
		ui.AlertButton{Label: tr("确定")},
	)

	a.tagselSplitDialog()
	a.quickTagDialog()
	a.tagMergeDialog()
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
	cur := a.sig().cur.Peek()
	if cur.kind == "tag" && cur.name == old {
		cur.name = name
		a.setCurScope(cur)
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
	a.setStatus(trf("已删除 %d 个自动标签", n))
}
