package app

import "github.com/egoist/mygo/ui"

func (a *App) isNoteMenuTarget(ids []int64) (isNote bool, isChild bool) {
	if len(ids) == 0 {
		return false, false
	}
	hasChild := false
	hasStandalone := false
	for _, id := range ids {
		if k, ok := a.kid[id]; ok {
			if !k.Note {
				return false, false
			}
			hasChild = true
			continue
		}
		if a.typeOf(id) != "note" {
			return false, false
		}
		hasStandalone = true
	}
	if hasChild && !hasStandalone {
		return true, true
	}
	if hasStandalone && !hasChild {
		return true, false
	}
	return true, false
}

func (a *App) noteRowMenu(m *ui.Menu, id int64) {
	ids := a.targetIDs(id)
	top := a.topIDs(ids)
	cfg := a.menuCfg()
	if a.inTrash() {
		if !cfg.hidden["还原到文库中"] {
			m.Item(tr("还原到文库中")).ID("还原到文库中").OnClick(func() {
				a.afterBuild(func() { a.restore(ids) })
			})
		}
		if !cfg.hidden["永久删除…"] {
			m.Item(tr("永久删除…")).ID("永久删除…").Danger().Shortcut(0, ui.KeyBackspace).OnClick(func() {
				a.afterBuild(func() { a.ask("erase", ids, 0) })
			})
		}
		return
	}

	single := len(ids) == 1
	_, isChild := a.isNoteMenuTarget(ids)

	type noteMenuEntry struct {
		label   string
		section int
		build   func()
	}
	var entries []noteMenuEntry

	entries = append(entries,
		noteMenuEntry{
			label: "打开笔记",
			build: func() {
				m.Item(tr("打开笔记")).ID("打开笔记").Shortcut(0, ui.KeyEnter).Disabled(!single).OnClick(func() {
					a.afterBuild(func() {
						if isChild {
							a.openChildNote(id)
						} else {
							a.choose(id)
							a.selDirty = true
							a.openNote(id)
							if a.ned != nil {
								a.ned.focus = true
							}
						}
					})
				})
			},
		},
		noteMenuEntry{
			label: "在新标签页中打开",
			build: func() {
				m.Item(tr("在新标签页中打开")).ID("在新标签页中打开").Disabled(!single).OnClick(func() {
					a.openNoteTab(id)
				})
			},
		},
		noteMenuEntry{
			label: "在新窗口中打开",
			build: func() {
				m.Item(tr("在新窗口中打开")).ID("在新窗口中打开").Disabled(!single).OnClick(func() {
					a.openNoteWindow(id)
				})
			},
		},
	)

	if isChild {
		entries = append(entries,
			noteMenuEntry{
				label: "改变上级条目…",
				build: func() {
					m.Item(tr("改变上级条目…")).ID("改变上级条目…").Disabled(!a.canChangeParent(ids)).OnClick(func() {
						a.openChangeParent(ids)
					})
				},
			},
			noteMenuEntry{
				label: "生成条目报告…",
				build: func() {
					reportIDs := a.regularIDs(top)
					m.Item(tr("生成条目报告…")).ID("生成条目报告…").Disabled(len(reportIDs) == 0).OnClick(func() {
						a.afterBuild(func() { a.generateItemReport(reportIDs) })
					})
				},
			},
		)
	} else {
		entries = append(entries,
			noteMenuEntry{
				label: "添加到分类",
				build: func() {
					m.Submenu(tr("添加到分类"), func(sub *ui.Menu) {
						a.addToCollMenu(sub, top)
					}).ID("添加到分类")
				},
			},
			noteMenuEntry{
				label: "创建上级条目…",
				build: func() {
					m.Item(tr("创建上级条目…")).ID("创建上级条目…").Disabled(!a.canCreateParent(ids)).OnClick(func() {
						a.afterBuild(func() { a.createParentItems(ids) })
					})
				},
			},
			noteMenuEntry{
				label: "生成条目报告…",
				build: func() {
					reportIDs := a.regularIDs(top)
					m.Item(tr("生成条目报告…")).ID("生成条目报告…").Disabled(len(reportIDs) == 0).OnClick(func() {
						a.afterBuild(func() { a.generateItemReport(reportIDs) })
					})
				},
			},
		)
	}

	entries = append(entries, noteMenuEntry{
		label:   "移到回收站…",
		section: 1,
		build: func() {
			it := m.Item(tr("移到回收站…")).ID("移到回收站…").Danger()
			if a.sig().cur.Peek().kind == "coll" {
				it.Shortcut(ui.Cmd, ui.KeyBackspace)
			} else {
				it.Shortcut(0, ui.KeyBackspace)
			}
			it.OnClick(func() {
				a.afterBuild(func() { a.ask("trash", ids, 0) })
			})
		},
	})

	labels := make([]string, 0, len(entries))
	wrote := false
	lastSec := -1
	for _, e := range entries {
		labels = append(labels, e.label)
		if cfg.hidden[e.label] {
			continue
		}
		if wrote && e.section != lastSec {
			m.Separator()
		}
		lastSec = e.section
		wrote = true
		e.build()
	}
	a.menuNoteSeen(labels)
}
