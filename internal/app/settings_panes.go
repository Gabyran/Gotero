package app

import (
	"context"
	"path/filepath"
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

func (a *App) setBoolPref(key string, v bool) {
	if err := a.st.SetPref(key, boolPref(v)); err != nil {
		a.setStatus(err.Error())
	}
}

func (a *App) settingsSync(c *ui.Context) {
	a.webdavSettingsPane(c)
}

func (a *App) settingsGeneral(c *ui.Context) {
	a.settingsHead(c, tr("常规"), "")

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

	ui.Column(c).FillWidth().Margin(20, 0, 0, 0).Gap(12).Children(func() {
		a.settingsSection(c, tr("阅读器"))
		a.settingsReaderPrefs(c)

		a.settingsLocate(c)

		a.settingsSection(c, tr("杂项"))
		autoTags := a.automaticTags()
		if ui.Checkbox(c.Key("general.automaticTags"), &autoTags, tr("基于关键词和主题词自动为条目添加标签")).FontSize(settingsTextSize).Changed() {
			a.setBoolPref(prefAutomaticTags, autoTags)
		}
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
		if ui.Select(c.Key("settings.language"), &shown, labels).FontSize(settingsTextSize).Width(180).Label(tr("界面语言")).Changed() {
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
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("自动删除回收站内时间超过"))
		if ui.TextInput(c, &a.set.trashDays).Width(48).FontSize(settingsTextSize).Label(tr("回收站自动清空天数")).Changed() {
			days, err := strconv.Atoi(strings.TrimSpace(a.set.trashDays))
			if err != nil || days < 0 {
				return
			}
			if err := a.st.SetPref(store.TrashAutoEmptyDaysPref, strconv.Itoa(days)); err != nil {
				a.setStatus(err.Error())
			}
		}
		a.settingsLabel(c, tr("天前的条目"))
	})
}

func (a *App) settingsFileHandler(c *ui.Context, label, pref string) {
	labels := []string{tr("gotero 阅读器"), tr("系统默认")}
	handler := 0
	if a.fileHandlerIsSystem(pref) {
		handler = 1
	}
	shown := labels[handler]
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, label)
		if !ui.Select(c, &shown, labels).FontSize(settingsTextSize).Width(160).Label(strings.TrimRight(label, "：:")).Changed() {
			return
		}
		v := ""
		if shown == labels[1] {
			v = "system"
		}
		if err := a.st.SetPref(pref, v); err != nil {
			a.setStatus(err.Error())
		}
	})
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

	a.settingsSection(c, tr("条目格式"))
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("默认格式："))
		if !ui.Select(c, &cur, labels).FontSize(settingsTextSize).Grow(1).Label(tr("默认格式")).Changed() {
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
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("语言："))
		if !ui.Select(c, &loc, locLabels).FontSize(settingsTextSize).Width(200).Label(tr("语言")).Changed() {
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

	html := f.html && f.translator == ""
	if ui.Checkbox(c, &html, tr("以 HTML 格式复制")).FontSize(settingsTextSize).Disabled(f.translator != "").Changed() {
		next := f
		next.html = html
		if err := a.setQuickCopyFormat(next); err != nil {
			a.setStatus(err.Error())
		}
	}

	a.settingsHint(c, trf("拖放条目或按 %s 复制时使用此格式。", cmdShiftHint("C")))
}

func (a *App) settingsCite(c *ui.Context) {
	t := c.Theme()
	ctx := context.Background()
	if len(a.styles) == 0 {
		a.loadStyles()
	}
	a.settingsHint(c, tr("复制引文 / 复制参考文献表用的默认样式。"))
	if len(a.styles) == 0 {
		a.settingsHint(c, tr("没有装样式"))
	} else {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.settingsLabel(c, tr("默认样式："))
			before := a.setStyle
			ui.Select(c, &a.setStyle, a.styles).FontSize(settingsTextSize).Grow(1).Shrink(1).Label(tr("默认样式"))
			if a.setStyle != before {
				if id, ok := a.styleIDs[a.setStyle]; ok {
					_ = a.st.SetPref("cite.style", id)
					a.setStatus(tr("已切换默认样式：") + a.setStyle)
				}
			}
		})
	}

	a.settingsSection(c, tr("样式"))
	list, err := a.st.List(ctx)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if len(list) == 0 {
		a.settingsHint(c, tr("没有装样式"))
		return
	}
	if a.set.styleRow < 0 || a.set.styleRow >= len(list) {
		a.set.styleRow = 0
	}
	ui.Scroll(c).Height(240).Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			for i, s := range list {
				b := ui.ButtonBase(c.Key("style:"+s.ID)).Padding(4, 8).Gap(10).Radius(5).Label(s.Title)
				on := i == a.set.styleRow
				if on {
					b.Background(t.Accent.Alpha(0.18))
				} else if b.Hovered() {
					b.Background(t.SurfaceHover)
				}
				b.Children(func() {
					ui.Text(c, s.Title).FontSize(settingsTextSize).Grow(1).Shrink(1).MinWidth(0).SingleLine()
					ui.Text(c, styleDate(s.Updated)).FontSize(11).TextColor(t.TextMuted).Shrink(0)
				})
				if b.Clicked() {
					a.set.styleRow = i
				}
			}
		})
	})

	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Button(c, "").Label(tr("从文件添加…")).Tooltip(tr("从文件添加一个样式")).Children(func() {
			ui.Icon(c, icons.Get("plus")).FontSize(14)
		}).Clicked() {
			a.installStyleDialog()
		}
		if ui.Button(c, "").Label(tr("获取更多样式…")).Children(func() {
			ui.Icon(c, icons.Get("plus")).FontSize(14)
		}).Clicked() {
			a.openStylesPage()
		}
		if ui.Button(c, "").Label(tr("删除选中的样式")).Children(func() {
			ui.Icon(c, icons.Get("minus")).FontSize(14)
		}).Clicked() {
			a.set.delStyle = list[a.set.styleRow].ID
			a.set.delAsk = true
		}
		if n := len(list); n > 0 {
			a.settingsHint(c, trf("%d 个样式已装", n))
		}
	})
	if a.set.styleMsg != "" {
		a.settingsHint(c, a.set.styleMsg)
	}
	a.settingsStyleDialogs(c)
}

func styleDate(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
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

func (a *App) settingsReader(c *ui.Context) {
	a.settingsSection(c, tr("打开"))
	zoom := a.readerDefaultZoom()
	zoomLabels := []string{tr("适合页宽"), tr("适合页面"), "100%"}
	zoomValues := []string{scalePageWidth, scalePageFit, zoom100}
	zoomLabel := zoomLabels[0]
	for i, v := range zoomValues {
		if v == zoom {
			zoomLabel = zoomLabels[i]
		}
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("打开 PDF 时默认缩放："))
		if !ui.Select(c, &zoomLabel, zoomLabels).FontSize(settingsTextSize).Width(160).Label(tr("打开 PDF 时默认缩放")).Changed() {
			return
		}
		for i, label := range zoomLabels {
			if label == zoomLabel {
				if err := a.st.SetPref(prefDefaultZoom, zoomValues[i]); err != nil {
					a.setStatus(err.Error())
				}
			}
		}
	})
	openInTab := a.st.Pref(prefOpenInTab, "true") != "false"
	if ui.Checkbox(c, &openInTab, tr("在新标签页中打开 PDF")).FontSize(settingsTextSize).Changed() {
		a.setBoolPref(prefOpenInTab, openInTab)
	}
	titleBar := a.progressTitleEnabled()
	if ui.Checkbox(c, &titleBar, tr("在标题下方显示阅读进度")).FontSize(settingsTextSize).Changed() {
		a.setProgressTitleEnabled(titleBar)
	}

	a.settingsAnnotColors(c)

	a.settingsSection(c, tr("阅读热度"))
	a.heatSettings(c)
}

func (a *App) settingsAdvanced(c *ui.Context) {
	t := c.Theme()
	a.settingsSection(c, tr("联网查询"))
	if !a.set.gbLoaded {
		a.set.gbLoaded = true
		a.set.gbKey = a.st.Pref(prefGoogleBooksKey, "")
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("Google Books API 密钥："))
		if ui.TextInput(c, &a.set.gbKey).Width(260).Password().Label(tr("Google Books API 密钥")).Changed() {
			if err := a.st.SetPref(prefGoogleBooksKey, strings.TrimSpace(a.set.gbKey)); err != nil {
				a.setStatus(err.Error())
			}
		}
	})
	a.settingsHint(c, tr("可选。留空就用免密钥的方式查 ISBN。"))

	a.settingsSection(c, tr("文件和文件夹"))
	ui.Column(c).Gap(4).Children(func() {
		a.settingsLabel(c, tr("数据目录位置："))
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.dir).FontSize(settingsTextSize).Grow(1).Shrink(1).MinWidth(0).SingleLine().Selectable()
			if ui.Button(c, revealLabel()).Clicked() {
				a.revealPathInFinder(a.dir)
			}
			if ui.Button(c, tr("更改…")).Disabled(a.dirFixed).Clicked() {
				a.changeDataDir()
			}
		})
	})
	if a.dirFixed {
		a.settingsHint(c, tr("（已由 GOTERO_DATA 环境变量指定）"))
	}
	if a.set.dataDirPending != "" {
		a.settingsHint(c, trf("重启 gotero 后会把数据目录复制到 %s", a.set.dataDirPending))
	}
	if a.set.dataDirMsg != "" {
		ui.Text(c, a.set.dataDirMsg).FontSize(11).TextColor(t.Danger)
	}
	a.settingsDataDirDialogs(c)

	base := a.st.Pref(prefBaseDir, "")
	ui.Column(c).Gap(4).Children(func() {
		a.settingsLabel(c, tr("链接附件基础目录："))
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			shown := base
			if shown == "" {
				shown = tr("未设置")
			}
			ui.Text(c, shown).FontSize(settingsTextSize).TextColor(t.TextMuted).Grow(1).Shrink(1).MinWidth(0).SingleLine().Selectable()
			if ui.Button(c, tr("选择…")).Clicked() {
				if dir, err := a.chooseBaseDir(); err != nil {
					a.setStatus(err.Error())
				} else if dir != "" && dir != base {
					a.askBasePathChange(dir)
				}
			}
			if ui.Button(c, tr("还原")).Disabled(base == "").Clicked() {
				a.askClearBasePath()
			}
		})
	})
	if a.set.baseCount < 0 {
		a.set.baseCount = 0
		if n, err := a.st.CountRelativeAttachments(); err == nil {
			a.set.baseCount = n
		}
	}
	a.settingsHint(c, trf("找到 %d 个相对路径附件", a.set.baseCount))
	a.settingsBasePathDialogs(c)

	a.settingsMCP(c)

	a.settingsSection(c, tr("全文索引"))
	if !a.set.ftLoaded {
		a.set.ftLoaded = true
		if n, err := a.st.FulltextIndexedCount(); err == nil {
			a.set.ftCount = n
		}
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsHint(c, trf("已索引 %d 个附件", a.set.ftCount))
		if a.set.ftBusy {
			if a.set.ftTotal > 0 {
				a.settingsHint(c, trf("正在抽取全文 %d/%d…", a.set.ftDone, a.set.ftTotal))
			} else {
				a.settingsHint(c, tr("正在统计要抽取的附件…"))
			}
		}
		label := tr("重建索引")
		if a.set.ftBusy {
			label = tr("取消")
		}
		if ui.Button(c, label).Clicked() {
			a.rebuildFulltext()
		}
	})
	if a.set.ftErr != "" {
		ui.Text(c, a.set.ftErr).FontSize(11).TextColor(t.Danger)
	}

	a.settingsSection(c, tr("数据库维护"))
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Button(c, tr("数据库完整性检查")).Disabled(a.set.integrityBusy).Clicked() {
			a.checkIntegrity()
		}
		if a.set.integrityBusy {
			a.settingsHint(c, tr("正在检查…"))
		}
		if ui.Button(c, tr("重置识别规则…")).Disabled(a.set.trBusy).Clicked() {
			a.set.trAsk = true
		}
		if a.set.trBusy {
			a.settingsHint(c, tr("正在重置…"))
		}
	})
	if a.set.integrity != "" {
		a.settingsHint(c, a.set.integrity)
	}
	if a.set.trMsg != "" {
		a.settingsHint(c, a.set.trMsg)
	}
	if ui.AlertDialog(c, &a.set.trAsk, tr("警告"), tr("所有新增或修改过的识别规则都将丢失。"), tr("取消"), tr("重置识别规则")) == 1 {
		a.resetTranslators()
	}

	a.wordSettingsRow(c)
	a.settingsSection(c, tr("浏览器插件"))
	msg := a.connMsg
	if msg == "" {
		msg = tr("启动中…")
	}
	a.settingsHint(c, msg)
	a.settingsHint(c, filepath.Join(a.dir, "translators"))
	if repo := a.translatorRepo(); repo != nil {
		if repo.Len() == 0 {
			a.settingsHint(c, tr("未找到识别规则：从文件导入、通过标识符添加条目暂不可用"))
		} else {
			a.settingsHint(c, trf("%d 条识别规则", repo.Len()))
		}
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
