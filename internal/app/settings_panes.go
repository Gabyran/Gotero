package app

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/attachname"
	"gotero/internal/connector"
	"gotero/internal/icons"
	"gotero/internal/importer"
	"gotero/internal/store"
)

const settingsTextSize = 12.5

func (a *App) settingsSection(c *ui.Context, title string) {
	ui.Text(c, title).FontSize(13).Bold()
}

func (a *App) settingsHint(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(11).TextColor(c.Theme().TextMuted)
}

func (a *App) settingsLabel(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(settingsTextSize)
}

func (a *App) settingsQuietButton(c *ui.Context, key, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Padding(5, 9).Radius(6).Cursor(ui.CursorPointer).Label(label)
	fg := t.TextMuted
	if b.Pressed() {
		b.Background(t.SurfacePressed)
		fg = t.Text
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
		fg = t.Text
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(settingsRowLabel).TextColor(fg).SingleLine()
	})
	return b
}

func (a *App) settingsDisclosureRow(c *ui.Context, key, label, desc string, open *bool) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).FillWidth().Padding(9, 14).MinHeight(40).Cursor(ui.CursorPointer).Label(label)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
			a.settingsRowText(c, label, desc)
			ic := "chevron-right"
			if *open {
				ic = "chevron-down"
			}
			ui.Icon(c, icons.Get(ic)).FontSize(16).TextColor(t.TextMuted).Shrink(0)
		})
	})
	if b.Clicked() {
		*open = !*open
		return true
	}
	return false
}

func (a *App) setBoolPref(key string, v bool) {
	if err := a.st.SetPref(key, boolPref(v)); err != nil {
		a.setStatus(err.Error())
	}
}

func (a *App) settingsSync(c *ui.Context) {
	a.webdavSettingsPane(c)
}

func (a *App) settingsGeneral(c *ui.Context) {
	a.settingsHead(c, tr("常规"), tr("语言、文件抓取与附件自动重命名规则。"))

	a.settingsCap(c, tr("语言"), nil)
	a.settingsCard(c, func() {
		a.settingsGeneralLanguage(c)
	})

	a.settingsCap(c, tr("文件处理"), nil)
	a.settingsCard(c, func() {
		associated := a.downloadAssociatedFiles()
		if a.settingsSwitchRow(c, "general.associated", tr("保存条目时自动附加相关的 PDF 文档及其他文件"), "", &associated) {
			a.setBoolPref(prefAssociated, associated)
		}
		a.settingsRowSep(c)
		recognize := a.autoRecognize()
		if a.settingsSwitchRow(c, "general.recognize", tr("自动检索 PDF 和电子书的元数据"), "", &recognize) {
			a.setBoolPref("autoRecognizeFiles", recognize)
		}
		a.settingsRowSep(c)
		snapshots := a.autoSnapshots()
		if a.settingsSwitchRow(c, "general.snapshots", tr("从网页创建条目时自动抓取网页快照"), "", &snapshots) {
			a.setBoolPref(prefSnapshots, snapshots)
		}
	})

	a.settingsCap(c, tr("文件重命名"), nil)
	a.settingsCard(c, func() {
		rename := a.autoRename()
		renameDesc := tr("gotero 可以根据上级条目的元数据（如标题、作者等）自动重命名文件，并在你进行更改时保持文件名同步。下载的文件始终会根据上级条目进行初始命名。")
		if a.settingsSwitchRow(c, "general.autoRename", tr("根据上级条目元数据自动重命名附件文件"), renameDesc, &rename) {
			a.setBoolPref("autoRenameFiles", rename)
		}
		a.settingsRowSep(c)
		linked := a.autoRenameLinked()
		a.settingsRow(c, tr("重命名链接附件"), "", func() {
			if ui.Switch(c.Key("general.renameLinked"), &linked).Label(tr("重命名链接附件")).Disabled(!a.autoRename()).Changed() {
				a.setBoolPref(prefRenameLinked, linked)
			}
		})
		a.settingsRowSep(c)
		a.settingsRenameTemplate(c)
	})

	a.settingsCap(c, tr("附件标题"), nil)
	a.settingsCard(c, func() {
		showFiles := a.showAttachmentFilenames()
		showDesc := tr("附件标题与文件名不同。为了支持某些工作流，gotero 可以在条目列表中显示文件名而不是附件标题。")
		if a.settingsSwitchRow(c, "general.showFilenames", tr("在条目列表中显示附件文件名"), showDesc, &showFiles) {
			a.setShowAttachmentFilenames(showFiles)
		}
	})

	a.settingsCap(c, tr("杂项"), nil)
	a.settingsCard(c, func() {
		autoTags := a.automaticTags()
		if a.settingsSwitchRow(c, "general.automaticTags", tr("基于关键词和主题词自动为条目添加标签"), "", &autoTags) {
			a.setBoolPref(prefAutomaticTags, autoTags)
		}
		a.settingsRowSep(c)
		a.settingsTrashAutoEmpty(c)
	})
}

func (a *App) settingsGeneralLanguage(c *ui.Context) {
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
	a.settingsRow(c, tr("界面语言"), tr("配色和字号在「外观」里"), func() {
		if ui.Select(c.Key("settings.language"), &shown, labels).FontSize(settingsRowLabel).Width(180).Label(tr("界面语言")).Changed() {
			for _, opt := range opts {
				if opt.label == shown {
					if err := a.setUILanguage(opt.code); err != nil {
						a.setStatus(err.Error())
					}
					break
				}
			}
		}
	})
}

func (a *App) settingsTrashAutoEmpty(c *ui.Context) {
	if !a.set.trashOwn {
		a.set.trashDays = strconv.Itoa(a.trashAutoEmptyDays())
		a.set.trashOwn = true
	}
	a.settingsRow(c, tr("自动删除回收站内时间超过"), "", func() {
		if ui.TextInput(c.Key("general.trashDays"), &a.set.trashDays).Width(56).FontSize(settingsRowLabel).FontFeatures("tnum").Label(tr("回收站自动清空天数")).Changed() {
			days, err := strconv.Atoi(strings.TrimSpace(a.set.trashDays))
			if err != nil || days < 0 {
				return
			}
			if err := a.st.SetPref(store.TrashAutoEmptyDaysPref, strconv.Itoa(days)); err != nil {
				a.setStatus(err.Error())
			}
		}
		ui.Text(c, tr("天前的条目")).FontSize(settingsRowLabel).SingleLine()
	})
}

func (a *App) settingsFileHandler(c *ui.Context, label, pref string) {
	a.settingsFileHandlerRow(c, "handler."+pref, strings.TrimRight(label, "：:"), pref)
}

func (a *App) settingsRenameTemplate(c *ui.Context) {
	if !a.set.renameOwn {
		a.set.rename = a.st.Pref(prefRenameTemplate, attachname.DefaultTemplate)
		a.set.renameOwn = true
	}
	a.settingsStackRow(c, tr("文件名格式"), "", func() {
		t := c.Theme()
		if ui.TextInput(c.Key("general.renameTemplate"), &a.set.rename).FillWidth().FontSize(settingsTextSize).FontFeatures("tnum").Label(tr("文件名格式")).Changed() {
			if _, err := attachname.Parse(a.set.rename); err == nil {
				if err := a.st.SetPref(prefRenameTemplate, a.set.rename); err != nil {
					a.setStatus(err.Error())
				}
			}
		}
		if _, err := attachname.Parse(a.set.rename); err != nil {
			ui.Text(c, err.Error()).FontSize(12).LineHeight(1.42).TextColor(t.Danger)
			return
		}
		preview, err := attachname.Format(a.set.rename, a.renamePreviewData())
		if err != nil {
			ui.Text(c, err.Error()).FontSize(12).LineHeight(1.42).TextColor(t.Danger)
			return
		}
		ui.Text(c, preview).FontSize(12).LineHeight(1.42).TextColor(t.TextMuted)
	})
}

func (a *App) renamePreviewData() connector.ItemData {
	if a.detail != nil && a.detail.ID != 0 {
		if lib, key, err := a.st.ItemLibrary(a.detail.ID); err == nil {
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

func (a *App) settingsExport(c *ui.Context) {
	a.settingsHead(c, tr("导出"), tr("文库一有变化就重写这些 .bib 文件，LaTeX 里直接引用。"))
}

func (a *App) settingsCite(c *ui.Context) {
	t := c.Theme()
	ctx := context.Background()
	if len(a.styles) == 0 {
		a.loadStyles()
	}
	f := a.quickCopyFormat(ctx)
	type exportChoice struct {
		label      string
		style      string
		translator string
	}
	var choices []exportChoice
	for _, name := range a.styles {
		choices = append(choices, exportChoice{label: name, style: a.styleIDs[name]})
	}
	for _, ef := range a.exportFormats() {
		choices = append(choices, exportChoice{label: ef.label, translator: ef.id})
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

	a.settingsHead(c, tr("引用"), tr("复制引文、拖进 Word 时用哪种引用样式。"))
	ui.Box(c).Height(6)

	a.settingsCard(c, func() {
		if len(a.styles) == 0 {
			a.settingsRow(c, tr("右键「复制引文」"), tr("没有装样式"), nil)
		} else {
			a.settingsRow(c, tr("右键「复制引文」"), "", func() {
				before := a.setStyle
				ui.Select(c.Key("cite.defaultStyle"), &a.setStyle, a.styles).FontSize(settingsRowLabel).Width(240).Label(tr("右键「复制引文」"))
				if a.setStyle != before {
					if id, ok := a.styleIDs[a.setStyle]; ok {
						_ = a.st.SetPref("cite.style", id)
						a.setStatus(tr("已切换默认样式：") + a.setStyle)
					}
				}
			})
		}

		a.settingsRowSep(c)

		quickLabel := trf("拖进 Word、按 %s", cmdShiftHint("C"))
		a.settingsRow(c, quickLabel, "", func() {
			if !ui.Select(c.Key("cite.quickCopyFormat"), &cur, labels).FontSize(settingsRowLabel).Width(240).Label(quickLabel).Changed() {
				return
			}
			next := quickCopyFormat{locale: f.locale}
			for _, ch := range choices {
				if ch.label != cur {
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
			if err := a.setQuickCopyFormat(next); err != nil {
				a.setStatus(err.Error())
			}
		})

		a.settingsRowSep(c)

		a.settingsRow(c, tr("语言"), "", func() {
			if !ui.Select(c.Key("cite.quickCopyLocale"), &loc, locLabels).FontSize(settingsRowLabel).Width(200).Label(tr("语言")).Changed() {
				return
			}
			next := f
			for _, l := range createBibLocales {
				if l.label == loc {
					next.locale = l.id
				}
			}
			if err := a.setQuickCopyFormat(next); err != nil {
				a.setStatus(err.Error())
			}
		})

		a.settingsRowSep(c)

		html := f.html && f.translator == ""
		if f.translator == "" {
			if a.settingsSwitchRow(c, "cite.quickCopyHTML", tr("带格式复制"), tr("粘进 Word 时保留斜体和上标"), &html) {
				next := f
				next.html = html
				if err := a.setQuickCopyFormat(next); err != nil {
					a.setStatus(err.Error())
				}
			}
		} else {
			a.settingsRow(c, tr("带格式复制"), tr("粘进 Word 时保留斜体和上标"), func() {
				ui.Switch(c.Key("cite.quickCopyHTML"), &html).Label(tr("带格式复制")).Disabled(true)
			})
		}
	})

	list, err := a.st.List(ctx)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.settingsCap(c, tr("已装的样式"), func() {
		if n := len(list); n > 0 {
			ui.Text(c, trf("%d 个", n)).FontSize(12).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
		}
	})
	curStyleID := a.st.Pref("cite.style", "")
	a.settingsCard(c, func() {
		if len(list) == 0 {
			a.settingsRow(c, tr("没有装样式"), "", nil)
		} else {
			for i, s := range list {
				if i > 0 {
					a.settingsRowSep(c)
				}
				styleID := s.ID
				row := ui.Row(c.Key("style:"+s.ID)).FillWidth().AlignItems(ui.Center).Padding(7, 14).MinHeight(36).Gap(10).Label(s.Title)
				if i == 0 {
					row.Radius(9, 9, 0, 0)
				}
				if row.Hovered() {
					row.Background(t.SurfaceHover)
				}
				row.ContextMenu(func(m *ui.Menu) {
					if m.Item(tr("删除样式…")).Chosen() {
						a.set.delStyle = styleID
						a.set.delAsk = true
					}
				})
				row.Children(func() {
					ui.Text(c, s.Title).FontSize(settingsRowLabel).Grow(1).Shrink(1).MinWidth(0).SingleLine()
					if s.ID == curStyleID {
						ui.Row(c).Height(18).Padding(0, 7).Radius(999).Background(t.Text.Alpha(0.10)).AlignItems(ui.Center).Shrink(0).Children(func() {
							ui.Text(c, tr("复制引文")).FontSize(11).TextColor(t.Text).SingleLine()
						})
					}
					if f.translator == "" && s.ID == f.style {
						ui.Row(c).Height(18).Padding(0, 7).Radius(999).Background(t.Text.Alpha(0.10)).AlignItems(ui.Center).Shrink(0).Children(func() {
							ui.Text(c, tr("拖放")).FontSize(11).TextColor(t.Text).SingleLine()
						})
					}
				})
			}
		}
		a.settingsRowSep(c)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(9, 14).Gap(8).Children(func() {
			online := ui.Button(c.Key("cite.online"), "").Label(tr("在线找样式…"))
			online.Children(func() {
				ui.Icon(c, icons.Get("plus")).FontSize(14)
				ui.Text(c, tr("在线找样式…")).FontSize(settingsRowLabel).SingleLine()
			})
			if online.Clicked() {
				a.openStylesPage()
			}
			if ui.Button(c.Key("cite.addFile"), tr("从文件添加…")).Tooltip(tr("从文件添加一个样式")).Clicked() {
				a.installStyleDialog()
			}
			ui.Spacer(c)
			ui.Text(c, tr("右键一个样式可以删掉")).FontSize(12).TextColor(t.TextMuted).SingleLine()
		})
	})
	if a.set.styleMsg != "" {
		a.settingsHint(c, a.set.styleMsg)
	}
	a.settingsStyleDialogs(c)
}

func (a *App) installStyleDialog() {
	paths, err := a.openDialog(mygo.OpenDialogOptions{
		Title:   tr("添加样式"),
		Filters: []mygo.FileFilter{{Name: tr("CSL 样式"), Extensions: []string{"csl"}}},
	})
	if err != nil {
		a.set.styleMsg = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	a.set.styleMsg = ""
	if err := a.installStyleFile(paths[0]); err != nil {
		a.set.styleMsg = err.Error()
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
	a.set.styleRow = 0
	a.set.styleMsg = ""
	return nil
}

type readerPaneUIState struct {
	handlersOpen bool
}

func (a *App) settingsReader(c *ui.Context) {
	t := c.Theme()
	root := ui.Column(c.Key("reader-pane-root")).FillWidth().Gap(6)
	uiState := ui.Local(root, "reader-pane-ui", func() readerPaneUIState {
		return readerPaneUIState{}
	})
	root.Children(func() {
		a.settingsHead(c, tr("阅读器"), tr("打开 PDF 的方式、批注颜色和阅读记录。"))

		a.settingsCap(c, tr("打开"), nil)
		a.settingsCard(c, func() {
			zoom := a.readerDefaultZoom()
			zoomLabels := []string{tr("适合页宽"), tr("适合页面"), "100%"}
			zoomValues := []string{scalePageWidth, scalePageFit, zoom100}
			zoomIdx := 0
			for i, v := range zoomValues {
				if v == zoom {
					zoomIdx = i
				}
			}
			a.settingsRow(c, tr("打开 PDF 时默认缩放"), "", func() {
				if ui.Segmented(c.Key("reader.defaultZoom"), &zoomIdx, zoomLabels...).
					FontSize(settingsRowLabel).Background(marginColor(t)).Label(tr("打开 PDF 时默认缩放")).Changed() {
					if err := a.st.SetPref(prefDefaultZoom, zoomValues[zoomIdx]); err != nil {
						a.setStatus(err.Error())
					}
				}
			})

			a.settingsRowSep(c)

			openInTab := a.st.Pref(prefOpenInTab, "true") != "false"
			if a.settingsSwitchRow(c, "reader.openInTab",
				tr("在新标签页中打开 PDF"),
				tr("关掉就替换当前标签页里的文件"),
				&openInTab) {
				a.setBoolPref(prefOpenInTab, openInTab)
			}

			a.settingsRowSep(c)
			a.settingsReaderTabRows(c)
			a.settingsRowSep(c)

			a.settingsDisclosureRow(c, "reader.handlers.toggle",
				tr("别的文件用什么打开"),
				tr("PDF、EPUB、网页快照用 Gotero 阅读器；Word、Markdown 用系统默认"),
				&uiState.handlersOpen)
			if uiState.handlersOpen {
				a.settingsRowSep(c)
				a.settingsReaderHandlerRows(c)
			}
		})

		a.settingsAnnotColors(c)
		a.settingsHeatCard(c)
	})
}

func (a *App) settingsAdvanced(c *ui.Context) {
	t := c.Theme()
	home, _ := os.UserHomeDir()
	a.settingsHead(c, tr("高级"), tr("数据目录、AI 工具、联网查询与维护。"))

	a.settingsCap(c, tr("文件放在哪"), nil)
	a.settingsCard(c, func() {
		dataDesc := autobibShortPath(a.dir, home)
		if a.dirFixed {
			dataDesc += " · " + tr("已由 GOTERO_DATA 环境变量指定")
		}
		if a.set.dataDirPending != "" {
			dataDesc += "\n" + trf("重启 gotero 后会把数据目录复制到 %s", a.set.dataDirPending)
		}
		a.settingsRow(c, tr("数据目录"), dataDesc, func() {
			if a.settingsQuietButton(c, "adv.revealDataDir", revealLabel()).Clicked() {
				a.revealPathInFinder(a.dir)
			}
			if ui.Button(c.Key("adv.changeDataDir"), tr("更改…")).Disabled(a.dirFixed).Clicked() {
				a.changeDataDir()
			}
		})
		if a.set.dataDirMsg != "" {
			ui.Text(c, a.set.dataDirMsg).Padding(0, 14, 8, 14).FontSize(11).TextColor(t.Danger)
		}
		a.settingsDataDirDialogs(c)

		a.settingsRowSep(c)

		base := a.st.Pref(prefBaseDir, "")
		if a.set.baseCount < 0 {
			a.set.baseCount = 0
			if n, err := a.st.CountRelativeAttachments(); err == nil {
				a.set.baseCount = n
			}
		}
		baseDesc := tr("附件放在网盘或移动硬盘上时才需要设")
		if base != "" {
			baseDesc = autobibShortPath(base, home)
		}
		baseDesc += " · " + trf("找到 %d 个相对路径附件", a.set.baseCount)
		a.settingsRow(c, tr("链接附件的根目录"), baseDesc, func() {
			if base != "" {
				if a.settingsQuietButton(c, "adv.clearBaseDir", tr("还原")).Clicked() {
					a.askClearBasePath()
				}
			}
			if ui.Button(c.Key("adv.chooseBaseDir"), tr("选择…")).Clicked() {
				if dir, err := a.chooseBaseDir(); err != nil {
					a.setStatus(err.Error())
				} else if dir != "" && dir != base {
					a.askBasePathChange(dir)
				}
			}
		})
		a.settingsBasePathDialogs(c)
	})

	a.settingsCap(c, tr("AI 工具"), nil)
	a.settingsCard(c, func() {
		enabled := a.st.PrefBool(prefMCPEnabled, false)
		if a.settingsSwitchRow(c, "adv.mcpEnabled", tr(mcpSwitchText),
			tr("Claude Code、Cursor 这类工具可以搜条目、读全文和批注。只能读，不能改"), &enabled) {
			a.setBoolPref(prefMCPEnabled, enabled)
		}
		if enabled {
			writeEnabled := a.st.PrefBool(prefMCPWriteEnabled, false)
			a.settingsRowSep(c)
			if a.settingsSwitchRow(c, "adv.mcpWriteEnabled",
				mcpLocalText(mcpWriteSwitchText, "Allow AI tools to modify library"),
				mcpLocalText(
					"创建/编辑条目、分类、标签、笔记、批注、导出与 PDF 处理，破坏性删除仍需显式确认",
					"Create/edit items, collections, tags, notes, annotations, exports, and PDF processing; destructive deletes still require explicit confirmation",
				), &writeEnabled) {
				a.setBoolPref(prefMCPWriteEnabled, writeEnabled)
			}

			endpoint := mcpEndpoint()
			command := mcpCommand(endpoint)
			config := mcpCursorConfig(endpoint)
			stdioCmd := mcpStdioCommand()

			a.settingsRowSep(c)
			a.settingsRow(c, tr("地址"), endpoint, func() {
				if a.settingsQuietButton(c, "adv.mcpCopyEndpoint", tr("复制")).Clicked() {
					c.WriteClipboard(endpoint)
					c.Toast(tr("已复制"))
				}
			})

			a.settingsRowSep(c)
			a.settingsStackRow(c, "Claude Code", "", func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Box(c).Grow(1).Shrink(1).MinWidth(0).Padding(6, 10).Radius(6).Background(marginColor(t)).Children(func() {
						ui.Text(c, command).FontSize(11).Font("monospace").Selectable()
					})
					if a.settingsQuietButton(c, "adv.mcpCopyCmd", tr("复制命令")).Clicked() {
						c.WriteClipboard(command)
						c.Toast(tr("已复制"))
					}
				})
			})

			a.settingsRowSep(c)
			a.settingsStackRow(c, tr("Cursor（放进 mcp.json）"), "", func() {
				ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(8).Children(func() {
					ui.Box(c).Grow(1).Shrink(1).MinWidth(0).Padding(6, 10).Radius(6).Background(marginColor(t)).Children(func() {
						ui.Text(c, config).FontSize(11).Font("monospace").Selectable()
					})
					if a.settingsQuietButton(c, "adv.mcpCopyCfg", tr("复制配置")).Clicked() {
						c.WriteClipboard(config)
						c.Toast(tr("已复制"))
					}
				})
			})

			a.settingsRowSep(c)
			a.settingsStackRow(c, mcpLocalText(
				"stdio 模式（无需打开界面也可连接，开着界面时自动热重载）",
				"stdio Mode (connects without GUI open; hot-reloads automatically when GUI is running)",
			), "", func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Box(c).Grow(1).Shrink(1).MinWidth(0).Padding(6, 10).Radius(6).Background(marginColor(t)).Children(func() {
						ui.Text(c, stdioCmd).FontSize(11).Font("monospace").Selectable()
					})
					if a.settingsQuietButton(c, "adv.mcpCopyStdio", mcpLocalText("复制 stdio", "Copy stdio")).Clicked() {
						c.WriteClipboard(stdioCmd)
						c.Toast(tr("已复制"))
					}
				})
			})
		}
	})

	a.settingsCap(c, tr("联网查询"), nil)
	a.settingsCard(c, func() {
		if !a.set.gbLoaded {
			a.set.gbLoaded = true
			a.set.gbKey = a.st.Pref(prefGoogleBooksKey, "")
		}
		a.settingsRow(c, tr("Google Books 密钥"), tr("选填。留空就用免费的方式按 ISBN 查书"), func() {
			if ui.TextInput(c.Key("adv.gbKey"), &a.set.gbKey).Width(180).FontSize(settingsRowLabel).Password().
				Placeholder(tr("填写…")).Label(tr("Google Books API 密钥")).Changed() {
				if err := a.st.SetPref(prefGoogleBooksKey, strings.TrimSpace(a.set.gbKey)); err != nil {
					a.setStatus(err.Error())
				}
			}
		})
		a.settingsRowSep(c)
		a.settingsLocate(c)
		a.settingsRowSep(c)
		connDesc := a.connMsg
		if connDesc == "" {
			connDesc = tr("启动中…")
		}
		if strings.HasPrefix(a.connMsg, "未启动") {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(40).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, tr("浏览器扩展连接")).FontSize(settingsRowLabel).LineHeight(1.23)
					ui.Text(c, connDesc).FontSize(settingsRowDesc).LineHeight(1.42).TextColor(t.Danger)
				})
			})
		} else {
			a.settingsRow(c, tr("浏览器扩展连接"), connDesc, nil)
		}
	})

	a.settingsCap(c, tr("维护"), nil)
	a.settingsCard(c, func() {
		if !a.set.ftLoaded {
			a.set.ftLoaded = true
			if n, err := a.st.FulltextIndexedCount(); err == nil {
				a.set.ftCount = n
			}
		}
		ftDesc := trf("已索引 %d 个附件", a.set.ftCount)
		if a.set.ftBusy {
			if a.set.ftTotal > 0 {
				ftDesc = trf("正在抽取全文 %d/%d…", a.set.ftDone, a.set.ftTotal)
			} else {
				ftDesc = tr("正在统计要抽取的附件…")
			}
		}
		ftBtnLabel := tr("重建索引")
		if a.set.ftBusy {
			ftBtnLabel = tr("取消")
		}
		a.settingsRow(c, tr("全文索引"), ftDesc, func() {
			if ui.Button(c.Key("adv.rebuildFulltext"), ftBtnLabel).Clicked() {
				a.rebuildFulltext()
			}
		})
		if a.set.ftErr != "" {
			ui.Text(c, a.set.ftErr).Padding(0, 14, 8, 14).FontSize(11).TextColor(t.Danger)
		}

		if runtime.GOOS == "darwin" {
			a.settingsRowSep(c)
			if msg := wordInstall.takeToast(); msg != "" {
				c.Toast(msg)
			}
			v := wordInstall.snapshot()
			if !v.known && !v.busy {
				wordInstall.startCheck(a)
			}
			wordText, wordDanger, wordBtn := wordInstallRowText(v)
			if wordDanger {
				a.settingsRow(c, tr("Microsoft Word 插件"), "", func() {
					if wordBtn != "" {
						if a.settingsQuietButton(c, "adv.wordInstall", wordBtn).Disabled(v.busy).Clicked() {
							wordInstall.startInstall(a)
						}
					}
				})
				ui.Text(c, wordText).Padding(0, 14, 8, 14).FontSize(11).TextColor(t.Danger)
			} else {
				a.settingsRow(c, tr("Microsoft Word 插件"), wordText, func() {
					if wordBtn != "" {
						if a.settingsQuietButton(c, "adv.wordInstall", wordBtn).Disabled(v.busy).Clicked() {
							wordInstall.startInstall(a)
						}
					}
				})
			}
		}

		a.settingsRowSep(c)

		maintDesc := tr("文库打不开或数据对不上时才用")
		if a.set.integrityBusy {
			maintDesc = tr("正在检查…")
		} else if a.set.trBusy {
			maintDesc = tr("正在重置…")
		} else if a.set.integrity != "" {
			maintDesc = a.set.integrity
		} else if a.set.trMsg != "" {
			maintDesc = a.set.trMsg
		} else if repo := a.translatorRepo(); repo != nil {
			if repo.Len() == 0 {
				maintDesc = tr("未找到识别规则：从文件导入、通过标识符添加条目暂不可用")
			} else {
				maintDesc = trf("%d 条识别规则 · ", repo.Len()) + maintDesc
			}
		}
		a.settingsRow(c, tr("数据库检查与识别规则"), maintDesc, func() {
			if a.settingsQuietButton(c, "adv.integrityCheck", tr("数据库完整性检查")).Disabled(a.set.integrityBusy).Clicked() {
				a.checkIntegrity()
			}
			if a.settingsQuietButton(c, "adv.resetTranslators", tr("重置识别规则…")).Disabled(a.set.trBusy).Clicked() {
				a.set.trAsk = true
			}
		})
	})
	if ui.AlertDialog(c.Key("adv.resetTranslatorsDlg"), &a.set.trAsk, tr("警告"), tr("所有新增或修改过的识别规则都将丢失。"), tr("取消"), tr("重置识别规则")) == 1 {
		a.resetTranslators()
	}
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
	ctx, cancel := context.WithCancel(context.Background())
	a.set.ftBusy = true
	a.set.ftErr = ""
	a.set.ftDone = 0
	a.set.ftTotal = 0
	a.set.ftCancel = cancel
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
					if a.settingsWin != nil {
						a.settingsWin.Invalidate()
					}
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
			if a.set.rebuildDone != nil {
				a.set.rebuildDone()
			}
			if a.settingsWin != nil {
				a.settingsWin.Invalidate()
			}
		})
	})
}

func (a *App) checkIntegrity() {
	a.set.integrityBusy = true
	a.bg(func() {
		res, err := a.st.IntegrityCheck()
		if a.set.integrityRan != nil {
			a.set.integrityRan()
		}
		a.onUI(func() {
			a.set.integrityBusy = false
			if err != nil {
				a.set.integrity = err.Error()
			} else if strings.TrimSpace(res) == "ok" {
				a.set.integrity = tr("数据库完整性检查通过")
			} else {
				a.set.integrity = firstLines(res, 3)
			}
			if a.set.integrityDone != nil {
				a.set.integrityDone()
			}
			if a.settingsWin != nil {
				a.settingsWin.Invalidate()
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
