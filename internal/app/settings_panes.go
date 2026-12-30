package app

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/attachname"
	"gotero/internal/connector"
	"gotero/internal/icons"
	"gotero/internal/importer"
	"gotero/internal/store"
)

const settingsTextSize = 12.5

func onPick[T comparable](v *ui.Signal[T], fn func(T)) {
	last := v.Peek()
	ui.Watch(v.Get, func(now, _ T) {
		if now == last {
			return
		}
		last = now
		fn(now)
	})
}

func (a *App) settingsSection(title string) {
	ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Bold))
}

func (a *App) settingsHint(text string) {
	ui.Text(text).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
}

func (a *App) settingsLabel(text string) ui.Element {
	return ui.Text(text).Style(s.FontSize(settingsTextSize))
}

func (a *App) settingsPrefSwitch(label, desc string, on bool, set func(bool)) ui.Element {
	return a.settingsSwitchRow(label, desc, ui.NewSignal(on), set)
}

func (a *App) settingsLiveRow(label string, desc func() string, descColor func() s.Color, control func()) {
	ui.Row().Style(settingsRowStyle).Children(func() {
		ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Text(label).Style(s.FontSize(settingsRowLabel), s.LineHeight(1.23))
			text := ui.Text(desc).Style(settingsDescStyle)
			if descColor != nil {
				text.Style(s.TextColor(descColor))
			}
		})
		if control != nil {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(control)
		}
	})
}

func settingsRowError(msg func() string) {
	ui.Show(func() bool { return msg() != "" }, func() {
		ui.Text(msg).Style(s.Padding(0, spaceInset, spaceGroup, spaceInset), s.FontSize(11), s.TextColor(s.Palette.Danger))
	})
}

func (a *App) settingsDisclosureRow(label, desc string, open *ui.Signal[bool]) ui.Element {
	b := ui.ButtonBase().Label(label).OnClick(func() { open.Set(!open.Peek()) })
	b.Style(s.Width(s.Fill), s.Padding(spaceGroup, spaceInset), s.MinHeight(40), s.Cursor(s.CursorPointer), hoverFade(s.Background(s.Palette.SurfaceHover)))
	return b.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spacePair)).Children(func() {
			a.settingsRowText(label, desc)
			ui.DynamicOn(open.Get, func(on bool) {
				ic := "chevron-right"
				if on {
					ic = "chevron-down"
				}
				ui.Icon(icons.Get(ic)).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
		})
	})
}

func (a *App) setBoolPref(key string, v bool) {
	if err := a.st.SetPref(key, boolPrefValue(v)); err != nil {
		a.setStatus(err.Error())
	}
}

func (a *App) settingsSync() {
	a.webdavSettingsPane()
}

func (a *App) settingsGeneral() {
	a.settingsHead(tr("常规"), tr("语言、文件抓取与附件自动重命名规则。"))

	a.settingsCap(tr("语言"), nil)
	a.settingsCard(a.settingsGeneralLanguage)

	a.settingsCap(tr("存储位置"), nil)
	a.settingsCard(func() {
		a.settingsDataDirRow("general", true)
	})

	a.settingsCap(tr("文件处理"), nil)
	a.settingsCard(func() {
		a.settingsPrefSwitch(tr("保存条目时自动附加相关的 PDF 文档及其他文件"), "", a.downloadAssociatedFiles(),
			func(on bool) { a.setBoolPref(prefAssociated, on) })
		a.settingsRowSep()
		a.settingsPrefSwitch(tr("自动检索 PDF 和电子书的元数据"), "", a.autoRecognize(),
			func(on bool) { a.setBoolPref("autoRecognizeFiles", on) })
		a.settingsRowSep()
		a.settingsPrefSwitch(tr("从网页创建条目时自动抓取网页快照"), "", a.autoSnapshots(),
			func(on bool) { a.setBoolPref(prefSnapshots, on) })
	})

	a.settingsCap(tr("文件重命名"), nil)
	a.settingsCard(func() {
		rename := ui.NewSignal(a.autoRename())
		renameDesc := tr("Gotero 可以根据上级条目的元数据（如标题、作者等）自动重命名文件，并在你进行更改时保持文件名同步。下载的文件始终会根据上级条目进行初始命名。")
		a.settingsSwitchRow(tr("根据上级条目元数据自动重命名附件文件"), renameDesc, rename,
			func(on bool) { a.setBoolPref("autoRenameFiles", on) })
		a.settingsRowSep()
		linked := ui.NewSignal(a.autoRenameLinked())
		a.settingsRow(tr("重命名链接附件"), tr("开启上方自动重命名后可用；也会同步重命名指向外部文件夹的链接附件"), func() {
			ui.Switch(linked, "").Label(tr("重命名链接附件")).
				Disabled(func() bool { return !rename.Get() }).
				OnChange(func() { a.setBoolPref(prefRenameLinked, linked.Peek()) })
		})
		a.settingsRowSep()
		a.settingsRenameTemplate()
	})

	a.settingsCap(tr("附件标题"), nil)
	a.settingsCard(func() {
		showDesc := tr("附件标题与文件名不同。为了支持某些工作流，Gotero 可以在条目列表中显示文件名而不是附件标题。")
		a.settingsPrefSwitch(tr("在条目列表中显示附件文件名"), showDesc, a.showAttachmentFilenames(), a.setShowAttachmentFilenames)
	})

	a.settingsCap(tr("杂项"), nil)
	a.settingsCard(func() {
		a.settingsPrefSwitch(tr("基于关键词和主题词自动为条目添加标签"), "", a.automaticTags(),
			func(on bool) { a.setBoolPref(prefAutomaticTags, on) })
		a.settingsRowSep()
		trayDesc := ""
		if runtime.GOOS == "darwin" {
			trayDesc = tr("也可以按住 Command 键拖出菜单栏移除")
		}
		a.settingsPrefSwitch(tr("显示状态栏图标"), trayDesc, a.showMenuBarIcon(), a.setShowMenuBarIcon)
		a.settingsRowSep()
		a.settingsTrashAutoEmpty()
	})

	a.settingsTabsWindows()
}

func (a *App) restoreSessionPref() bool {
	return prefBool(a.winPref(prefWindowsRestoreSession, "true"), true)
}

func (a *App) newTabPositionPref() string {
	switch strings.TrimSpace(a.winPref(prefTabsNewPosition, "end")) {
	case "after", "afterCurrent", "next":
		return "after"
	default:
		return "end"
	}
}

func (a *App) dragSwitchTabsPref() bool {
	return prefBool(a.winPref(prefTabsDragSwitch, "true"), true)
}

func (a *App) closePinnedTabsPref() bool {
	return prefBool(a.winPref(prefTabsClosePinned, "false"), false)
}

func (a *App) setTabWindowPref(key, val string) {
	if a == nil {
		return
	}
	if a.st != nil {
		if err := a.st.SetPref(key, val); err != nil {
			a.setStatus(err.Error())
			return
		}
	}
	a.eachWindow(func(w *App) {
		w.mu.Lock()
		if w.conf != nil {
			delete(w.conf, key)
		}
		w.mu.Unlock()
	})
	a.prefsChanged()
}

func (a *App) settingsTabsWindows() {
	c := ui.Current()
	a.settingsCap(tr("标签页与窗口"), nil)
	a.settingsCard(func() {
		a.settingsPrefSwitch(tr("启动时恢复上次的窗口和标签页"), "", a.restoreSessionPref(),
			func(on bool) { a.setTabWindowPref(prefWindowsRestoreSession, boolPrefValue(on)) })
		a.settingsRowSep()

		posIdx := ui.NewSignal(0)
		if a.newTabPositionPref() == "after" {
			posIdx = ui.NewSignal(1)
		}
		a.settingsRow(tr("新标签页位置"), "", func() {
			ui.Segmented(posIdx, tr("末尾"), tr("当前标签之后")).Label(tr("新标签页位置")).
				Style(s.FontSize(settingsRowLabel), s.Background(func() s.Color { return marginColor(c.Theme()) }))
		})
		onPick(posIdx, func(i int) {
			v := "end"
			if i == 1 {
				v = "after"
			}
			a.setTabWindowPref(prefTabsNewPosition, v)
		})
		a.settingsRowSep()

		a.settingsPrefSwitch(tr("拖动时悬停切换标签页"), "", a.dragSwitchTabsPref(),
			func(on bool) { a.setTabWindowPref(prefTabsDragSwitch, boolPrefValue(on)) })
		a.settingsRowSep()

		a.settingsPrefSwitch(tr("允许快捷键关闭固定标签页"), "", a.closePinnedTabsPref(),
			func(on bool) { a.setTabWindowPref(prefTabsClosePinned, boolPrefValue(on)) })
	})
}

func (a *App) settingsGeneralLanguage() {
	opts := uiLanguageOptions()
	cur := a.uiLanguagePref()
	labels := make([]string, 0, len(opts))
	shown := ""
	for _, opt := range opts {
		labels = append(labels, opt.label)
		if opt.code == cur {
			shown = opt.label
		}
	}
	if shown == "" && len(labels) > 0 {
		shown = labels[0]
	}
	picked := ui.NewSignal(shown)
	a.settingsRow(tr("界面语言"), tr("配色和字号在「外观」里"), func() {
		marginSelect(picked, labels).Label(tr("界面语言")).Style(s.FontSize(settingsRowLabel), s.Width(180))
	})
	onPick(picked, func(label string) {
		for _, opt := range opts {
			if opt.label == label {
				if err := a.setUILanguage(opt.code); err != nil {
					a.setStatus(err.Error())
				}
				break
			}
		}
	})
}

func (a *App) settingsTrashAutoEmpty() {
	days := ui.NewSignal(strconv.Itoa(a.trashAutoEmptyDays()))
	a.settingsRow(tr("自动删除回收站内时间超过"), tr("填 0 表示永不自动清空回收站"), func() {
		ui.TextInput(days).OnChange(func() {
			n, err := strconv.Atoi(strings.TrimSpace(days.Peek()))
			if err != nil || n < 0 {
				return
			}
			if err := a.st.SetPref(store.TrashAutoEmptyDaysPref, strconv.Itoa(n)); err != nil {
				a.setStatus(err.Error())
			}
		}).Label(tr("回收站自动清空天数")).Style(s.Width(56), s.FontSize(settingsRowLabel), s.FontFeatures("tnum"))
		ui.Text(tr("天前的条目")).Style(s.FontSize(settingsRowLabel), s.SingleLine(true))
	})
}

func (a *App) settingsFileHandler(label, pref string) {
	a.settingsFileHandlerRow(strings.TrimRight(label, "：:"), pref)
}

func (a *App) settingsRenameTemplate() {
	tmpl := ui.NewSignal(a.st.Pref(prefRenameTemplate, attachname.DefaultTemplate))
	data := a.renamePreviewData()
	type preview struct {
		text string
		bad  bool
	}
	shown := ui.NewMemo(func() preview {
		v := tmpl.Get()
		if _, err := attachname.Parse(v); err != nil {
			return preview{err.Error(), true}
		}
		text, err := attachname.Format(v, data)
		if err != nil {
			return preview{err.Error(), true}
		}
		return preview{text, false}
	})
	a.settingsStackRow(tr("文件名格式"), tr("可用变量：{{ firstCreator }} 作者、{{ year }} 年份、{{ title }} 标题"), func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.TextInput(tmpl).OnChange(func() {
				if _, err := attachname.Parse(tmpl.Peek()); err == nil {
					if err := a.st.SetPref(prefRenameTemplate, tmpl.Peek()); err != nil {
						a.setStatus(err.Error())
					}
				}
			}).Label(tr("文件名格式")).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(settingsTextSize), s.FontFeatures("tnum"))
			ui.Button(tr("恢复默认")).
				Disabled(func() bool { return tmpl.Get() == attachname.DefaultTemplate }).
				OnClick(func() {
					tmpl.Set(attachname.DefaultTemplate)
					if err := a.st.SetPref(prefRenameTemplate, attachname.DefaultTemplate); err != nil {
						a.setStatus(err.Error())
					}
				})
		})
		ui.Text(func() string { return shown.Get().text }).Style(s.FontSize(12), s.LineHeight(1.42), s.TextColor(func() s.Color {
			if shown.Get().bad {
				return s.Palette.Danger
			}
			return s.Palette.TextMuted
		}))
	})
}

func (a *App) renamePreviewData() connector.ItemData {
	if d := a.sig().detail.Peek(); d != nil && d.ID != 0 {
		if lib, key, err := a.st.ItemLibrary(d.ID); err == nil {
			if item, err := a.st.Item(context.Background(), lib, key); err == nil {
				return item.Data
			}
		}
	}
	return connector.ItemData{
		ItemType: "book",
		Title:    "Voces del invierno",
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Tomás", LastName: "Elguera"}},
		Extra:    map[string]any{"date": "1967"},
	}
}

func (a *App) settingsExport() {
	a.settingsHead(tr("导出"), tr("文库一有变化就重写这些 .bib 文件，LaTeX 里直接引用。"))
}

func (a *App) settingsCite() {
	a.settingsHead(tr("引用"), tr("复制引文、拖进 Word 时用哪种引用样式。"))
	ui.DynamicOn(a.setSig().styles.Get, func(int) { a.settingsCiteBody() })
	msg := a.setSig().styleMsg
	ui.Show(func() bool { return msg.Get() != "" }, func() {
		ui.Text(msg).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
	a.settingsStyleDialogs()
}

type citeExportChoice struct {
	label      string
	style      string
	translator string
}

func (a *App) settingsCiteBody() {
	ctx := context.Background()
	if len(a.styles) == 0 {
		a.readStyles()
	}
	f := a.quickCopyFormat(ctx)
	var choices []citeExportChoice
	for _, name := range a.styles {
		choices = append(choices, citeExportChoice{label: name, style: a.styleIDs[name]})
	}
	for _, ef := range a.exportFormats() {
		choices = append(choices, citeExportChoice{label: ef.label, translator: ef.id})
	}
	labels := make([]string, 0, len(choices))
	cur := ""
	for _, ch := range choices {
		labels = append(labels, ch.label)
		if ch.translator != "" && ch.translator == f.translator {
			cur = ch.label
		}
		if ch.style != "" && f.translator == "" && ch.style == f.style {
			cur = ch.label
		}
	}
	if cur == "" && len(labels) > 0 {
		cur = labels[0]
	}

	locLabels := make([]string, 0, len(createBibLocales))
	loc := ""
	for _, l := range createBibLocales {
		locLabels = append(locLabels, l.label)
		if l.id == f.locale {
			loc = l.label
		}
	}
	if loc == "" && len(locLabels) > 0 {
		loc = locLabels[0]
	}

	format := ui.NewSignal(f)
	save := func(next quickCopyFormat) {
		if err := a.setQuickCopyFormat(next); err != nil {
			a.setStatus(err.Error())
			return
		}
		format.Set(next)
	}
	defaultID := ui.NewSignal(a.st.Pref("cite.style", ""))
	defaultName := ui.NewSignal(a.setStyle)
	quickName := ui.NewSignal(cur)
	locName := ui.NewSignal(loc)
	html := ui.NewSignal(f.html && f.translator == "")
	plain := ui.NewMemo(func() bool { return format.Get().translator == "" })

	onPick(defaultName, func(name string) {
		a.setStyle = name
		if id, ok := a.styleIDs[name]; ok {
			_ = a.st.SetPref("cite.style", id)
			defaultID.Set(id)
			a.setStatus(tr("已切换默认样式：") + name)
		}
	})
	onPick(quickName, func(name string) {
		f := format.Peek()
		next := quickCopyFormat{locale: f.locale}
		for _, ch := range choices {
			if ch.label != name {
				continue
			}
			if ch.translator != "" {
				next.translator = ch.translator
			} else {
				next.style, next.html = ch.style, f.html
			}
		}
		if next.style == "" && next.translator == "" {
			next = f
		}
		save(next)
		html.Set(next.html && next.translator == "")
	})
	onPick(locName, func(name string) {
		next := format.Peek()
		for _, l := range createBibLocales {
			if l.label == name {
				next.locale = l.id
			}
		}
		save(next)
	})

	ui.Box().Style(s.Height(spaceGroup))

	a.settingsCard(func() {
		if len(a.styles) == 0 {
			a.settingsRow(tr("右键「复制引文」"), tr("没有装样式"), nil)
		} else {
			a.settingsRow(tr("右键「复制引文」"), "", func() {
				marginSelect(defaultName, a.styles).Label(tr("右键「复制引文」")).Style(s.FontSize(settingsRowLabel), s.Width(240))
			})
		}

		a.settingsRowSep()

		quickLabel := trf("拖进 Word、按 %s", cmdShiftHint("C"))
		a.settingsRow(quickLabel, "", func() {
			marginSelect(quickName, labels).Label(quickLabel).Style(s.FontSize(settingsRowLabel), s.Width(240))
		})

		a.settingsRowSep()

		a.settingsRow(tr("语言"), "", func() {
			marginSelect(locName, locLabels).Label(tr("语言")).Style(s.FontSize(settingsRowLabel), s.Width(200))
		})

		a.settingsRowSep()

		a.settingsLiveRow(tr("带格式复制"), func() string {
			if !plain.Get() {
				return tr("当前拖放格式为导出器（如 BibTeX），仅引用样式支持带格式复制")
			}
			return tr("粘进 Word 时保留斜体和上标")
		}, nil, func() {
			ui.Switch(html, "").Label(tr("带格式复制")).
				Disabled(func() bool { return !plain.Get() }).
				OnChange(func() {
					next := format.Peek()
					next.html = html.Peek()
					save(next)
				})
		})
	})

	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		a.settingsCap(tr("文字处理软件"), nil)
		a.settingsCard(func() {
			a.settingsWordPluginRow("cite.wordInstall")
		})
	}

	list, err := a.st.List(ctx)
	if err != nil {
		msg := err.Error()
		a.settingsHint(msg)
		return
	}
	a.settingsCap(tr("已装的样式"), func() {
		if n := len(list); n > 0 {
			ui.Text(trf("%d 个", n)).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		}
	})
	a.settingsCard(func() {
		if len(list) == 0 {
			a.settingsRow(tr("没有装样式"), "", nil)
		} else {
			for i, st := range list {
				if i > 0 {
					a.settingsRowSep()
				}
				styleID := st.ID
				row := ui.Row().Label(st.Title)
				row.Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(spaceGroup, spaceInset), s.MinHeight(36), s.Gap(spaceGroup), hoverFade(s.Background(s.Palette.SurfaceHover)))
				if i == 0 {
					row.Style(s.Radius(9, 9, 0, 0))
				}
				row.ContextMenu(func(m *ui.Menu) {
					m.Item(tr("自定义样式…")).OnClick(func() { a.openStyleCustomizer(styleID) })
					m.Item(tr("删除样式…")).OnClick(func() {
						a.set.delStyle = styleID
						a.setSig().delAsk.Set(true)
					})
				})
				row.Children(func() {
					ui.Text(st.Title).Style(s.FontSize(settingsRowLabel), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
					ui.Show(func() bool { return defaultID.Get() == styleID }, func() { settingsStyleBadge(tr("复制引文")) })
					ui.Show(func() bool {
						f := format.Get()
						return f.translator == "" && styleID == f.style
					}, func() { settingsStyleBadge(tr("拖放")) })
				})
			}
		}
		a.settingsRowSep()
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup)).Children(func() {
			online := ui.Button("").Label(tr("在线找样式…")).OnClick(a.openStylesPage)
			online.Children(func() {
				ui.Icon(icons.Get("plus")).Style(s.FontSize(14))
				ui.Text(tr("在线找样式…")).Style(s.FontSize(settingsRowLabel), s.SingleLine(true))
			})
			ui.Button(tr("从文件添加…")).Tooltip(tr("从文件添加一个样式")).OnClick(a.installStyleDialog)
			ui.Spacer()
			ui.Text(tr("右键样式可自定义或删除")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
	})
}

func settingsStyleBadge(label string) {
	c := ui.Current()
	ui.Row().Style(s.Height(18), s.Padding(0, spaceGroup), s.Radius(999), s.Align(s.Center), s.NoShrink(true),
		s.Background(func() s.Color { return c.Theme().Resolve(c.Theme().Text).Alpha(0.10) })).Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.Text), s.SingleLine(true))
	})
}

func (a *App) installStyleDialog() {
	paths, err := a.openDialog(mygo.OpenDialogOptions{
		Title:   tr("添加样式"),
		Filters: []mygo.FileFilter{{Name: tr("CSL 样式"), Extensions: []string{"csl"}}},
	})
	msg := a.setSig().styleMsg
	if err != nil {
		msg.Set(err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	msg.Set("")
	if err := a.installStyleFile(paths[0]); err != nil {
		msg.Set(err.Error())
	}
}

func (a *App) deleteStyle(id string) error {
	if id == "" {
		return nil
	}
	ctx := context.Background()
	if err := a.st.Delete(ctx, id); err != nil {
		return err
	}
	if a.citeSvc != nil {
		a.citeSvc.Invalidate(id)
	}
	if a.st.Pref("cite.style", "") == id {
		next := ""
		if _, err := a.st.Get(ctx, defaultQuickStyle); err == nil {
			next = defaultQuickStyle
		}
		if next == "" {
			if list, err := a.st.List(ctx); err == nil && len(list) > 0 {
				next = list[0].ID
			}
		}
		if err := a.st.SetPref("cite.style", next); err != nil {
			return err
		}
	}
	a.loadStyles()
	a.setSig().styleMsg.Set("")
	return nil
}

func (a *App) settingsReader() {
	handlers := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.NoShrink(true)).Children(func() {
		a.settingsHead(tr("阅读器"), tr("打开 PDF 的方式、批注颜色。"))

		a.settingsCap(tr("打开"), nil)
		a.settingsCard(func() {
			c := ui.Current()
			a.settingsFileHandlerRow(tr("PDF 打开方式"), prefPDFHandler)
			a.settingsRowSep()

			zoom := a.readerDefaultZoom()
			zoomLabels := []string{tr("适应宽度"), tr("适应整页"), "100%"}
			zoomValues := []string{scalePageWidth, scalePageFit, zoom100}
			zoomIdx := ui.NewSignal(0)
			for i, v := range zoomValues {
				if v == zoom {
					zoomIdx = ui.NewSignal(i)
				}
			}
			a.settingsRow(tr("打开 PDF 时默认缩放"), "", func() {
				ui.Segmented(zoomIdx, zoomLabels...).Label(tr("打开 PDF 时默认缩放")).
					Style(s.FontSize(settingsRowLabel), s.Background(func() s.Color { return marginColor(c.Theme()) }))
			})
			onPick(zoomIdx, func(i int) {
				if err := a.st.SetPref(prefDefaultZoom, zoomValues[i]); err != nil {
					a.setStatus(err.Error())
				}
			})

			a.settingsRowSep()
			a.settingsPrefSwitch(tr("点一下分栏就放大"), tr("双栏论文里点哪一栏就放大哪一栏，按 Esc 还原"),
				a.prefFeatureOn(prefClickZoomColumn, false),
				func(on bool) { a.setBoolPref(prefClickZoomColumn, on) })

			a.settingsRowSep()

			a.settingsPrefSwitch(tr("在新标签页中打开 PDF"), tr("关掉就替换当前标签页里的文件"),
				a.st.Pref(prefOpenInTab, "true") != "false",
				func(on bool) { a.setBoolPref(prefOpenInTab, on) })

			a.settingsRowSep()
			a.settingsPrefSwitch(tr("工具栏显示「重排阅读」"), tr("关掉就只看原版 PDF。双语对照在「插件 → 双语对照」里关"),
				a.reflowOn(), a.setReflowOn)

			a.settingsRowSep()
			a.settingsReaderTabRows()
			a.settingsRowSep()

			a.settingsDisclosureRow(tr("别的文件用什么打开"),
				tr("EPUB、网页快照、Word 与 Markdown 的打开方式"), handlers)
			ui.Show(handlers.Get, func() {
				a.settingsRowSep()
				a.settingsOtherFileHandlerRows()
			})
		})

		a.settingsAnnotColors()
		a.settingsPluginLinks(tr("阅读记录和热度颜色搬到这个插件里了"), "heat")
	})
}

func (a *App) settingsAdvanced() {
	home, _ := os.UserHomeDir()
	a.settingsHead(tr("高级"), tr("数据目录、AI 工具、联网查询与维护。"))

	a.settingsCap(tr("文件放在哪"), nil)
	a.settingsCard(func() {
		a.settingsDataDirRow("adv", false)
		a.settingsRowSep()
		a.settingsBaseDirRow(home)
	})
	a.settingsBasePathDialogs()

	a.settingsPluginLinks("", "mcp")

	a.settingsCap(tr("联网查询"), nil)
	a.settingsCard(func() {
		key := ui.NewSignal(a.st.Pref(prefGoogleBooksKey, ""))
		a.settingsRow(tr("Google Books 密钥"), tr("选填。留空就用免费的方式按 ISBN 查书"), func() {
			ui.TextInput(key).Password(true).Placeholder(tr("填写…")).OnChange(func() {
				if err := a.st.SetPref(prefGoogleBooksKey, strings.TrimSpace(key.Peek())); err != nil {
					a.setStatus(err.Error())
				}
			}).Label(tr("Google Books API 密钥")).Style(s.Width(180), s.FontSize(settingsRowLabel))
		})
		a.settingsRowSep()
		a.settingsLocate()
		a.settingsRowSep()
		conn := a.sig().connMsg
		a.settingsLiveRow(tr("浏览器扩展连接"), func() string {
			if msg := conn.Get(); msg != "" {
				return msg
			}
			return tr("启动中…")
		}, func() s.Color {
			if strings.HasPrefix(conn.Get(), "未启动") {
				return s.Palette.Danger
			}
			return s.Palette.TextMuted
		}, nil)
	})

	a.settingsMaintenance()
	a.settingsConfigEditorCard()
}

func (a *App) settingsBaseDirRow(home string) {
	rev := a.setSig().base
	base := func() string {
		rev.Get()
		return a.st.Pref(prefBaseDir, "")
	}
	a.settingsLiveRow(tr("链接附件的根目录"), func() string {
		dir := base()
		if a.set.baseCount < 0 {
			a.set.baseCount = 0
			if n, err := a.st.CountRelativeAttachments(); err == nil {
				a.set.baseCount = n
			}
		}
		desc := tr("附件放在网盘或移动硬盘上时才需要设")
		if dir != "" {
			desc = autobibShortPath(dir, home)
		}
		return desc + " · " + trf("找到 %d 个相对路径附件", a.set.baseCount)
	}, nil, func() {
		ui.Show(func() bool { return base() != "" }, func() {
			ui.Button(tr("还原")).OnClick(a.askClearBasePath)
		})
		ui.Button(tr("选择…")).OnClick(func() {
			if dir, err := a.chooseBaseDir(); err != nil {
				a.setStatus(err.Error())
			} else if dir != "" && dir != a.st.Pref(prefBaseDir, "") {
				a.askBasePathChange(dir)
			}
		})
	})
}

func (a *App) settingsMaintenance() {
	sg := a.setSig()
	a.settingsCap(tr("维护"), nil)
	a.settingsCard(func() {
		if !a.set.ftLoaded {
			a.set.ftLoaded = true
			if n, err := a.st.FulltextIndexedCount(); err == nil {
				a.set.ftCount = n
			}
		}
		a.settingsLiveRow(tr("全文索引"), func() string {
			sg.ft.Get()
			if !a.set.ftBusy {
				return trf("已索引 %d 个附件", a.set.ftCount)
			}
			if a.set.ftTotal > 0 {
				return trf("正在抽取全文 %d/%d…", a.set.ftDone, a.set.ftTotal)
			}
			return tr("正在统计要抽取的附件…")
		}, nil, func() {
			ui.Button(func() string {
				sg.ft.Get()
				if a.set.ftBusy {
					return tr("取消")
				}
				return tr("重建索引")
			}).OnClick(a.rebuildFulltext)
		})
		settingsRowError(func() string {
			sg.ft.Get()
			return a.set.ftErr
		})

		if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
			a.settingsRowSep()
			a.settingsWordPluginRow("adv.wordInstall")
		}

		a.settingsRowSep()

		a.settingsLiveRow(tr("数据库检查与识别规则"), func() string {
			desc := tr("文库打不开或数据对不上时才用")
			busy, resetting := sg.integrityBusy.Get(), sg.trBusy.Get()
			result, reset := sg.integrity.Get(), sg.trMsg.Get()
			switch {
			case busy:
				return tr("正在检查…")
			case resetting:
				return tr("正在重置…")
			case result != "":
				return result
			case reset != "":
				return reset
			}
			if repo := a.translatorRepo(); repo != nil {
				if repo.Len() == 0 {
					return tr("未找到识别规则：从文件导入、通过标识符添加条目暂不可用")
				}
				return trf("%d 条识别规则 · ", repo.Len()) + desc
			}
			return desc
		}, nil, func() {
			ui.Button(tr("数据库完整性检查")).Disabled(sg.integrityBusy).OnClick(a.checkIntegrity)
			ui.Button(tr("重置识别规则…")).Disabled(sg.trBusy).OnClick(func() { sg.trAsk.Set(true) })
		})
	})
	marginAlert(sg.trAsk, tr("警告"), tr("所有新增或修改过的识别规则都将丢失。"),
		ui.AlertButton{Label: tr("取消")},
		ui.AlertButton{Label: tr("重置识别规则"), OnClick: a.resetTranslators},
	)
}

func (a *App) revealPathInFinder(path string) {
	if a.set.revealPath != nil {
		a.set.revealPath(path)
		return
	}
	mygo.Shell.ShowItemInFolder(path)
}

func (a *App) chooseBaseDir() (string, error) {
	if a.set.pickDir != nil {
		return a.set.pickDir()
	}
	paths, err := a.openDialog(mygo.OpenDialogOptions{Title: tr("选择链接附件基础目录"), Directory: true})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

func (a *App) rebuildFulltext() {
	if a.set.ftBusy {
		if a.set.ftCancel != nil {
			a.set.ftCancel()
		}
		return
	}
	rev := a.setSig().ft
	ctx, cancel := context.WithCancel(context.Background())
	a.set.ftBusy = true
	a.set.ftErr = ""
	a.set.ftDone = 0
	a.set.ftTotal = 0
	a.set.ftCancel = cancel
	bumpRev(rev)
	if a.set.rebuildRan != nil {
		a.set.rebuildRan()
	}
	a.bg(func() {
		_, err := importer.BackfillText(ctx, a.st, a.fulltextSource(), importer.BackfillOptions{
			Apply: true,
			Progress: func(done, total int) {
				a.onUI(func() {
					a.set.ftDone = done
					a.set.ftTotal = total
					bumpRev(rev)
				})
			},
		})
		canceled := ctx.Err() != nil
		cancel()
		var count int
		if err == nil && !canceled {
			count, err = a.st.RebuildFulltextIndex()
		}
		a.onUI(func() {
			a.set.ftBusy = false
			a.set.ftCancel = nil
			switch {
			case canceled:
				a.set.ftErr = ""
				a.setStatus(tr("已取消重建全文索引"))
			case err != nil:
				a.set.ftErr = err.Error()
			default:
				a.set.ftCount = count
				a.setStatus(tr("全文索引已重建"))
			}
			bumpRev(rev)
			if a.set.rebuildDone != nil {
				a.set.rebuildDone()
			}
		})
	})
}

func (a *App) checkIntegrity() {
	sg := a.setSig()
	sg.integrityBusy.Set(true)
	a.bg(func() {
		res, err := a.st.IntegrityCheck()
		if a.set.integrityRan != nil {
			a.set.integrityRan()
		}
		a.onUI(func() {
			sg.integrityBusy.Set(false)
			if err != nil {
				sg.integrity.Set(err.Error())
			} else if strings.TrimSpace(res) == "ok" {
				sg.integrity.Set(tr("数据库完整性检查通过"))
			} else {
				sg.integrity.Set(firstLines(res, 3))
			}
			if a.set.integrityDone != nil {
				a.set.integrityDone()
			}
		})
	})
}

func firstLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}
