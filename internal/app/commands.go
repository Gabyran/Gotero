package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type command struct {
	ID    string
	Title string
	Hint  string
	Run   func()
}

func (a *App) commands() []command {
	cmds := []command{
		{ID: "open", Title: tr("打开附件"), Hint: cmdHint("O"), Run: a.openSelected},
		{ID: "open-external", Title: tr("用系统应用打开"), Run: a.openSelectedExternal},
		{ID: "new-note", Title: tr("新建独立笔记"), Run: func() { a.addNote(false) }},
		{ID: "child-note", Title: tr("添加条目笔记"), Run: func() { a.addNote(true) }},
		{ID: "note-templates", Title: tr("管理笔记模板…"), Run: a.openNoteTemplates},
		{ID: "import-md-note", Title: tr("从 Markdown 文件导入笔记…"), Run: func() { a.importMarkdownNote(false) }},
		{ID: "search", Title: tr("全局速搜面板"), Hint: cmdAltHint("F"), Run: a.togglePanel},
		{ID: "cite", Title: tr("复制引文"), Hint: cmdShiftHint("A"), Run: func() { a.copyCitation(false) }},
		{ID: "bib", Title: tr("复制参考文献"), Hint: cmdShiftHint("C"), Run: func() { a.copyCitation(true) }},
		{ID: "import", Title: tr("从文件导入…"), Run: a.importFile},
		{ID: "add", Title: tr("通过标识符添加…"), Run: a.openAdd},
		{ID: "tabs", Title: tr("标签页管理器"), Hint: cmdShiftHint("M"), Run: a.openTabManager},
		{ID: "settings", Title: tr("设置…"), Run: a.openSettings},
		{ID: "plugins", Title: tr("插件…"), Run: a.openPlugins},
		{ID: "reload", Title: tr("重新加载插件"), Run: func() { a.plugins.Reload() }},
		{ID: "preview", Title: tr("切换右侧预览面板"), Run: a.previewToggle},
		{ID: "batch-edit", Title: batchEditText("批量编辑字段…", "Batch Edit Fields…"), Run: func() { a.openBatchEdit(a.wp2bRegularIDs(a.wp2bTopIDs(a.wp2bChosenIDs()))) }},
	}
	if a.graphOn() {
		cmds = append(cmds, command{ID: "graph", Title: tr("查看关系图谱"), Run: func() { a.openGraph(a.regularIDs(a.topIDs(a.chosenIDs()))...) }})
	}
	if a.notesHubOn() {
		cmds = append(cmds, command{ID: "notes-hub", Title: tr("笔记与批注"), Run: a.openNotesHub})
	}
	if a.matrixOn() {
		cmds = append(cmds, command{ID: "matrix", Title: tr("文献矩阵…"), Run: func() { a.openMatrix(a.targetIDs(a.sig().selID.Peek())) }})
	}
	cmds = append(cmds, a.importCommands()...)
	for _, pc := range a.plugins.Commands() {
		pc := pc
		cmds = append(cmds, command{ID: "plugin:" + pc.ID, Title: pc.Title, Hint: pc.Plugin, Run: func() {
			if a.sig().detail.Peek() == nil {
				a.setStatus(tr("先选一条条目"))
				return
			}
			out, err := a.plugins.RunCommand(pc.Plugin, pc.ID, a.currentItem())
			if err != nil {
				a.setStatus(tr("插件出错：") + err.Error())
				return
			}
			if out != "" {
				mygo.Clipboard.WriteText(out)
				a.setStatus(tr("已复制：") + truncate(out, 80))
			}
		}})
	}
	return cmds
}

func truncate(s string, n int) string {
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n]) + "…"
}

func (a *App) currentItem() map[string]any {
	if a.sig().detail.Peek() == nil {
		return nil
	}
	d := a.sig().detail.Peek()
	fields := map[string]string{}
	for _, f := range d.Fields {
		fields[f.Name] = f.Value
	}
	creators := make([]map[string]any, 0, len(d.Creators))
	for _, c := range d.Creators {
		creators = append(creators, map[string]any{"first": c.First, "last": c.Last, "mode": c.Mode, "role": c.Role})
	}
	return map[string]any{
		"id": d.ID, "key": d.Key, "type": d.Type, "title": d.Title, "date": d.Date,
		"creators": creators, "fields": fields, "tags": d.Tags,
	}
}

func (a *App) openCommands() {
	if a.noteLinkKey() {
		return
	}
	if a.panel != nil {
		a.panel.Close()
		a.panel = nil
	}
	opts, ok := a.panelFlyoutOptions(560, 380, ui.View(a.cmdView))
	if !ok {
		return
	}
	a.sig().cmdQuery.Set("")
	a.cmdSel = 0
	a.sv().cmdKey.Set("")
	a.panel = mygo.NewFlyout(opts)
	a.panel.OnClosed(func() { a.panel = nil })
}

func (a *App) filteredCommands() []command {
	all := a.commands()
	q := a.sig().cmdQuery.Peek()
	if q == "" {
		return all
	}
	var out []command
	for _, c := range all {
		if containsFold(c.Title, q) || containsFold(c.ID, q) {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) cmdView() {
	c := ui.Current()
	a.useTheme()
	sv := a.sv()
	query := a.sig().cmdQuery
	a.langScope(func() {
		cmds := ui.NewMemoFunc(func() []command {
			query.Get()
			return a.filteredCommands()
		}, nil)
		pick := func(i int) {
			list := cmds.Peek()
			if i >= len(list) {
				i = len(list) - 1
			}
			if i < 0 {
				i = 0
			}
			a.cmdSel = i
			if i < len(list) {
				sv.cmdKey.Set(list[i].ID)
			} else {
				sv.cmdKey.Set("")
			}
		}
		run := func(i int) {
			list := cmds.Peek()
			if i < 0 || i >= len(list) {
				return
			}
			cmd := list[i]
			a.closePanel()
			cmd.Run()
		}
		flyoutBox(c).Children(func() {
			ui.Row().Style(style.Padding(spacePair, spaceInset)).Children(func() {
				ui.SearchField(query).Placeholder(tr("输入命令")).AutoFocus().Style(style.Grow(1), style.FontSize(15)).Label(tr("命令面板"))
			})
			ui.Divider()
			list := ui.List(cmds, func(cm command) string { return cm.ID }, func(cm command, _ ui.ListRow) {
				row := ui.Row().Style(style.Padding(spaceGroup, spacePair), style.Gap(spaceGroup), style.Align(style.Center))
				row.Children(func() {
					ui.Text(cm.Title).Style(style.FontSize(13), style.TextColor(style.Palette.Text), style.Grow(1))
					if cm.Hint != "" {
						ui.Text(cm.Hint).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
					}
				})
				row.OnClick(func() {
					for i, c := range cmds.Peek() {
						if c.ID == cm.ID {
							run(i)
							return
						}
					}
				})
			}).Select(sv.cmdKey).SelectionColor(style.Palette.Selection).RowStyle(flyoutRowLook).Style(style.Grow(1), style.Padding(spaceGroup))
			ui.WatchFunc(cmds.Get, func(_, _ []command) { pick(0) }, nil)
			kept := false
			ui.Watch(sv.cmdKey.Get, func(id, _ string) {
				if !kept {
					kept = true
					list.KeepFocus()
				}
				for i, c := range cmds.Peek() {
					if c.ID == id {
						a.cmdSel = i
						list.ScrollTo(i, 0)
						return
					}
				}
			})
			ui.Shortcut(0, ui.KeyEscape, a.closePanel)
			ui.Shortcut(0, ui.KeyDown, func() { pick(a.cmdSel + 1) })
			ui.Shortcut(0, ui.KeyUp, func() { pick(a.cmdSel - 1) })
			ui.Shortcut(0, ui.KeyEnter, func() { run(a.cmdSel) })
		})
	})
}

func containsFold(s, sub string) bool {
	return len(sub) == 0 || indexFold(s, sub) >= 0
}

func indexFold(s, sub string) int {
	ls, lsub := lower(s), lower(sub)
	for i := 0; i+len(lsub) <= len(ls); i++ {
		if ls[i:i+len(lsub)] == lsub {
			return i
		}
	}
	return -1
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
