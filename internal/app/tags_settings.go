package app

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func tagSeparatorName(sep string) string {
	switch sep {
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

func (a *App) settingsTags() {
	a.ensureTagPanelLoaded()
	p := &a.srch.tp
	tps := p.sig()
	sg := a.sig()

	seps := make([]string, 0, len(tagSeparators))
	for _, sep := range tagSeparators {
		seps = append(seps, tagSeparatorName(sep))
	}
	sortLabels := []string{tr("按名称"), tr("按条目数"), tr("按最近使用")}

	nestSig := ui.NewSignal(p.nest)
	sepLabelSig := ui.NewSignal(tagSeparatorName(p.sep))
	sortLabelSig := ui.NewSignal(sortLabels[0])
	onlyListSig := ui.NewSignal(!a.srch.allTags)
	autoSig := ui.NewSignal(a.srch.showAuto)

	syncFromState := func() {
		nestSig.Set(p.nest)
		sepLabelSig.Set(tagSeparatorName(p.sep))
		curSort := map[string]string{
			tagSortName:   sortLabels[0],
			tagSortCount:  sortLabels[1],
			tagSortRecent: sortLabels[2],
		}[p.order]
		if curSort == "" {
			curSort = sortLabels[0]
		}
		sortLabelSig.Set(curSort)
		onlyListSig.Set(!a.srch.allTags)
		autoSig.Set(a.srch.showAuto)
	}
	ui.Watch(func() int { return sg.prefsRev.Get() + tps.rev.Get() }, func(int, int) {
		syncFromState()
	})
	ui.Watch(sepLabelSig.Get, func(lbl, _ string) {
		for _, sep := range tagSeparators {
			if tagSeparatorName(sep) == lbl {
				if p.sep != sep {
					a.setTagSeparator(sep)
				}
				return
			}
		}
	})
	ui.Watch(sortLabelSig.Get, func(lbl, _ string) {
		want := tagSortName
		switch lbl {
		case sortLabels[1]:
			want = tagSortCount
		case sortLabels[2]:
			want = tagSortRecent
		}
		if p.order != want {
			a.setTagOrder(want)
		}
	})

	a.settingsHead(tr("标签"), tr("只改标签栏怎么显示，不动标签本身，也不影响和 Zotero 同步。"))

	a.settingsCard(func() {
		a.settingsSwitchRow(tr("把带分隔符的标签显示成可折叠的树"), tr("比如「模型/Transformer」会收在「模型」下面"), nestSig, func(on bool) {
			a.setTagNested(on)
		})
		a.settingsRowSep()

		a.settingsRow(tr("分隔符"), "", func() {
			marginSelect(sepLabelSig, seps).Key("tags-sep").
				Style(s.FontSize(settingsRowLabel), s.MinWidth(140)).
				Label(tr("嵌套分隔符")).
				Disabled(func() bool { return !nestSig.Get() })
		})
		a.settingsRowSep()

		a.settingsRow(tr("排序"), "", func() {
			marginSelect(sortLabelSig, sortLabels).Key("tags-sort").
				Style(s.FontSize(settingsRowLabel), s.MinWidth(140)).
				Label(tr("标签栏排序"))
		})
		a.settingsRowSep()

		a.settingsSwitchRow(tr("只显示当前列表里有的标签"), "", onlyListSig, func(on bool) {
			a.wp2bSetTagPref("tagSelector.displayAllTags", &a.srch.allTags, !on)
		})
		a.settingsRowSep()

		a.settingsSwitchRow(tr("显示自动标签"), tr("抓取和导入时自动加上的标签"), autoSig, func(on bool) {
			a.wp2bSetTagPref("tagSelector.showAutomatic", &a.srch.showAuto, on)
		})
	})

	a.settingsCap(tr("置顶的标签"), func() {
		ui.Show(func() bool { tps.rev.Get(); return len(p.pinned) > 1 }, func() {
			ui.ButtonBase().Key("tags-unpin-all").
				Style(
					s.Padding(spaceTight, spaceGroup), s.Radius(6), s.Cursor(s.CursorPointer),
					s.TextColor(s.Palette.TextMuted),
					hoverFade(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
				).
				Label(tr("全部取消置顶")).
				OnClick(func() {
					p.pinned = []string{}
					_ = a.savePinned()
					a.tagPanelRefresh()
					a.prefsChanged()
					a.setStatus(tr("已取消全部置顶"))
				}).
				Children(func() {
					ui.Text(tr("全部取消置顶")).Style(s.FontSize(12))
				})
		})
		ui.Text(tr("在标签栏里右键 →「置顶」")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})

	a.settingsCard(func() {
		ui.Dynamic(func() {
			tps.rev.Get()
			if len(p.pinned) == 0 {
				ui.Row().Style(s.Align(s.Center), s.Padding(spaceGroup, spaceInset), s.MinHeight(40)).Children(func() {
					ui.Text(tr("在标签栏里右键标签，选“置顶”，常用的标签就会排到最前面。")).
						Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted))
				})
				return
			}
			ui.Row().Style(s.Wrap(true), s.Gap(spaceGroup), s.Padding(spaceGroup, spaceInset), s.MinHeight(40), s.Align(s.Center)).Children(func() {
				for _, name := range p.pinned {
					name := name
					ui.Row().Key("pinned-chip-"+name).
						Style(
							s.Padding(spaceTight, spaceGroup, spaceTight, spacePair), s.Radius(6),
							s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							s.Gap(spaceTight), s.Align(s.Center),
						).
						Children(func() {
							ui.Text(name).Style(s.FontSize(12.5), s.SingleLine(true))
							ui.ButtonBase().Key("unpin-"+name).
								Style(s.Padding(0, spaceTight), s.Radius(4), s.Cursor(s.CursorPointer), hoverFade(s.Background(s.Palette.SurfaceHover))).
								Label(trf("取消置顶 %s", name)).Tooltip(tr("取消置顶")).
								OnClick(func() { a.toggleTagPin(name) }).
								Children(func() {
									ui.Text("×").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
								})
						})
				}
			})
		})
	})

	a.settingsCap(tr("快捷打标签"), nil)
	a.settingsCard(func() {
		key := a.keyLetter("addTag")
		if key == "" && len(sectionIcons) == 0 {
			key = "B"
		}
		a.settingsRow(tr("选中条目后按这组键"), tr("输入时可以用拼音首字母找中文标签，回车加上"), func() {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				if key != "" {
					ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
						for _, capText := range tagShortcutCaps(key) {
							ui.Box().Style(
								s.MinWidth(22), s.Height(22), s.Padding(0, spaceGroup), s.Radius(5),
								s.Background(s.Palette.Surface), s.BorderWidth(1, 1, 2, 1), s.BorderColor(s.Palette.Border),
								s.Align(s.Center), s.Justify(s.Center),
							).Children(func() {
								ui.Text(capText).Style(s.FontSize(12), s.FontWeight(500), s.SingleLine(true))
							})
						}
					})
				} else {
					ui.Text(tr("未设置")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
				ui.ButtonBase().Key("tags-edit-shortcut").
					Style(s.Padding(spaceTight, spaceGroup), s.Radius(6), s.Cursor(s.CursorPointer), hoverFade(s.Background(s.Palette.SurfaceHover))).
					Label(tr("改…")).
					OnClick(func() { a.set.pane = paneShortcuts }).
					Children(func() {
						ui.Text(tr("改…")).Style(s.FontSize(settingsRowLabel), s.TextColor(s.Palette.Text))
					})
			})
		})
	})
}
