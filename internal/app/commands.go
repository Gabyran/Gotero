package app

import (
	"runtime"

	"github.com/egoist/mygo"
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
		{ID: "search", Title: tr("快速搜索"), Hint: cmdAltHint("F"), Run: a.togglePanel},
		{ID: "cite", Title: tr("复制引文"), Hint: cmdShiftHint("A"), Run: func() { a.copyCitation(false) }},
		{ID: "bib", Title: tr("复制参考文献"), Hint: cmdShiftHint("C"), Run: func() { a.copyCitation(true) }},
		{ID: "import", Title: tr("从文件导入…"), Run: a.importFile},
		{ID: "add", Title: tr("通过标识符添加…"), Run: a.openAdd},
		{ID: "tabs", Title: tr("标签页管理器"), Hint: cmdShiftHint("M"), Run: a.openTabManager},
		{ID: "settings", Title: tr("设置…"), Run: a.openSettings},
		{ID: "plugins", Title: tr("插件…"), Run: a.openPlugins},
		{ID: "reload", Title: tr("重新加载插件"), Run: func() { a.plugins.Reload() }},
		{ID: "preview", Title: tr("切换右侧预览面板"), Run: a.previewToggle},
	}
	if a.graphOn() {
		cmds = append(cmds, command{ID: "graph", Title: tr("查看关系图谱"), Run: func() { a.openGraph(a.detailID()) }})
	}
	if a.notesHubOn() {
		cmds = append(cmds, command{ID: "notes-hub", Title: tr("笔记与批注"), Run: a.openNotesHub})
	}
	if a.matrixOn() {
		cmds = append(cmds, command{ID: "matrix", Title: tr("文献矩阵…"), Run: func() { a.openMatrix(a.targetIDs(a.selID)) }})
	}
	cmds = append(cmds, a.importCommands()...)
	for _, pc := range a.plugins.Commands() {
		pc := pc
		cmds = append(cmds, command{ID: "plugin:" + pc.ID, Title: pc.Title, Hint: pc.Plugin, Run: func() {
			if a.detail == nil {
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
	if a.detail == nil {
		return nil
	}
	d := a.detail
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
	a.cmdQuery = ""
	a.cmdSel = 0
	a.inputFocused = false
	a.cmdList.Selected = nil
	a.panel = mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:      a.tray,
		Placement: mygo.PlacementBottom,
		Gap:       4,
		Width:     560,
		Height:    380,
		Focusable: true,
		Shadow:    true,
		Popover:   true,
		Content:   ui.View(a.cmdView),
	})
	a.panel.OnClosed(func() { a.panel = nil })
}

func (a *App) filteredCommands() []command {
	all := a.commands()
	if a.cmdQuery == "" {
		return all
	}
	var out []command
	for _, c := range all {
		if containsFold(c.Title, a.cmdQuery) || containsFold(c.ID, a.cmdQuery) {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) cmdView(c *ui.Context) {
	t := c.Theme()
	if c.Vibrancy() {
		c.Root().Background(ui.Transparent)
	}
	box := ui.Column(c).Fill()
	switch {
	case c.Vibrancy():
	case runtime.GOOS == "windows":
		box.Background(t.Surface)
	default:
		box.Background(t.Surface).Radius(10).Border(1, t.Border)
	}
	box.Children(func() {
		ui.Row(c).Padding(12, 14).Children(func() {
			field := ui.SearchField(c, &a.cmdQuery).Grow(1).FontSize(15).Placeholder(tr("输入命令")).Label(tr("命令面板"))
			field.Bind(&a.input)
			if !a.inputFocused {
				a.inputFocused = true
				a.input.Focus(c)
			}
			if field.Changed() {
				a.cmdList.Selected = nil
				a.cmdSel = 0
			}
		})
		ui.Divider(c)
		cmds := a.filteredCommands()
		if a.cmdSel >= len(cmds) {
			a.cmdSel = len(cmds) - 1
		}
		if a.cmdSel < 0 {
			a.cmdSel = 0
		}
		a.cmdList.Selected = &a.cmdSel
		a.cmdList.Key = func(i int) any { return cmds[i].ID }
		list := ui.List(c, &a.cmdList, len(cmds), func(i int) {
			cm := cmds[i]
			sel := i == a.cmdSel
			bg := ui.Transparent
			text := t.Text
			if sel {
				bg = t.Selection
			}
			ui.Row(c).Padding(8, 12).Radius(6).Background(bg).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, cm.Title).FontSize(13).TextColor(text).Grow(1)
				if cm.Hint != "" {
					ui.Text(c, cm.Hint).FontSize(11).TextColor(t.TextMuted)
				}
			})
		}).Grow(1).Padding(6)
		if list.Changed() && a.cmdSel >= 0 && a.cmdSel < len(cmds) {
			cmds[a.cmdSel].Run()
			a.closePanel()
			return
		}
		if c.Shortcut(0, ui.KeyEscape) {
			a.closePanel()
		}
		if c.Shortcut(0, ui.KeyDown) {
			a.cmdSel++
			a.cmdList.Selected = &a.cmdSel
		}
		if c.Shortcut(0, ui.KeyUp) {
			a.cmdSel--
			a.cmdList.Selected = &a.cmdSel
		}
		if c.Shortcut(0, ui.KeyEnter) {
			if a.cmdSel >= 0 && a.cmdSel < len(cmds) {
				cmd := cmds[a.cmdSel]
				a.closePanel()
				cmd.Run()
			}
		}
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
