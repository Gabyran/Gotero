package app

import (
	"os"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	prefReaderTabTitle       = "tabs.title.reader"
	prefReaderTextAnnotMode  = "reader.textSelectionAnnotationMode"
	prefClickZoomColumn      = "reader.clickZoomColumn"
	prefAutoDisableNoteTool  = "reader.autoDisableTool.note"
	prefAutoDisableTextTool  = "reader.autoDisableTool.text"
	prefAutoDisableImageTool = "reader.autoDisableTool.image"
)

func (a *App) readerTabTitleMode() string {
	switch v := a.st.Pref(prefReaderTabTitle, "titleCreatorYear"); v {
	case "creatorYearTitle", "filename":
		return v
	}
	return "titleCreatorYear"
}

func (a *App) readerTextAnnotMode() string {
	if a.st.Pref(prefReaderTextAnnotMode, "highlight") == "underline" {
		return "underline"
	}
	return "highlight"
}

func (a *App) autoDisableNoteTool() bool { return a.st.PrefBool(prefAutoDisableNoteTool, true) }

func (a *App) autoDisableTextTool() bool { return a.st.PrefBool(prefAutoDisableTextTool, true) }

func (a *App) autoDisableImageTool() bool { return a.st.PrefBool(prefAutoDisableImageTool, true) }

func (a *App) setAutoDisableTools(on bool) {
	for _, key := range []string{prefAutoDisableNoteTool, prefAutoDisableTextTool, prefAutoDisableImageTool} {
		a.setBoolPref(key, on)
	}
}

func (a *App) settingsReaderPrefs() {
	a.settingsReaderTabRows()
	a.settingsRowSep()
	a.settingsReaderAnnotRows()
	a.settingsRowSep()
	a.settingsReaderHandlerRows()
}

func (a *App) settingsReaderTabRows() {
	c := ui.Current()

	tabValues := []string{"titleCreatorYear", "creatorYearTitle", "filename"}
	tabLabels := []string{tr("标题 - 作者 - 年份"), tr("作者 - 年份 - 标题"), tr("文件名")}
	tabShown := tabLabels[0]
	curTab := a.st.Pref(prefReaderTabTitle, tabValues[0])
	for i, v := range tabValues {
		if v == curTab {
			tabShown = tabLabels[i]
		}
	}
	title := ui.NewSignal(tabShown)
	a.settingsRow(tr("标签页上显示"), "", func() {
		marginSelect(title, tabLabels).Label(tr("标签页上显示")).Style(s.FontSize(settingsRowLabel), s.Width(200))
	})
	onPick(title, func(shown string) {
		for i, l := range tabLabels {
			if l == shown {
				if err := a.st.SetPref(prefReaderTabTitle, tabValues[i]); err != nil {
					a.setStatus(err.Error())
					return
				}
				a.refreshReaderTabTitles()
			}
		}
	})

	a.settingsRowSep()

	place := 0
	if a.st.Pref(prefTabsPlacement, "top") == "left" {
		place = 1
	}
	placeIdx := ui.NewSignal(place)
	a.settingsRow(tr("标签页放在"), "", func() {
		ui.Segmented(placeIdx, tr("窗口顶部"), tr("左侧竖排")).Label(tr("标签页放在")).
			Style(s.FontSize(settingsRowLabel), s.Background(func() s.Color { return marginColor(c.Theme()) }))
	})
	vertical := ui.NewSignal(a.tabsVertical())
	onPick(placeIdx, func(i int) {
		v := "top"
		if i == 1 {
			v = "left"
		}
		if err := a.st.SetPref(prefTabsPlacement, v); err != nil {
			a.setStatus(err.Error())
		}
		vertical.Set(a.tabsVertical())
	})

	ui.Show(vertical.Get, func() {
		a.settingsRowSep()
		a.settingsPrefSwitch(tr("左侧竖排时收成一列图标"), "", a.tabsCollapsed(), func(on bool) {
			a.setBoolPref(prefTabsCollapsed, on)
			a.invalidate()
		})
	})
}

func (a *App) settingsReaderAnnotRows() {
	c := ui.Current()
	annot := 0
	if a.readerTextAnnotMode() == "underline" {
		annot = 1
	}
	annotIdx := ui.NewSignal(annot)
	a.settingsRow(tr("选中文字时"), "", func() {
		ui.Segmented(annotIdx, tr("高亮"), tr("下划线")).Label(tr("选中文字时")).
			Style(s.FontSize(settingsRowLabel), s.Background(func() s.Color { return marginColor(c.Theme()) }))
	})
	onPick(annotIdx, func(i int) {
		v := "highlight"
		if i == 1 {
			v = "underline"
		}
		if err := a.st.SetPref(prefReaderTextAnnotMode, v); err != nil {
			a.setStatus(err.Error())
		}
	})

	a.settingsRowSep()

	a.settingsPrefSwitch(
		tr("便签、文本、图片工具用一次就松开"),
		tr("关掉就一直保持选中，可以连着加"),
		a.autoDisableNoteTool() && a.autoDisableTextTool() && a.autoDisableImageTool(),
		a.setAutoDisableTools)

	if a.translateOn() {
		a.settingsRowSep()
		a.settingsPrefSwitch(
			tr("选中文字后自动翻译"),
			tr("划选文字松开后自动弹出译文卡片"),
			a.trAuto(),
			func(on bool) { a.setBoolPref(prefTrAuto, on) })
	}
}

func (a *App) settingsReaderHandlerRows() {
	a.settingsFileHandlerRow(tr("PDF 打开方式"), prefPDFHandler)
	a.settingsRowSep()
	a.settingsOtherFileHandlerRows()
}

func (a *App) settingsOtherFileHandlerRows() {
	handlers := []struct {
		label string
		pref  string
	}{
		{tr("EPUB 打开方式"), prefEPUBHandler},
		{tr("网页快照打开方式"), prefSnapshotHandler},
		{tr("Word 文档打开方式"), prefDocxHandler},
		{tr("Markdown 打开方式"), prefMarkdownHandler},
	}
	for i, h := range handlers {
		if i > 0 {
			a.settingsRowSep()
		}
		a.settingsFileHandlerRow(h.label, h.pref)
	}
}

func (a *App) settingsFileHandlerRow(label, pref string) {
	home, _ := os.UserHomeDir()
	builtinLabel := tr("Gotero 阅读器")
	systemLabel := tr("系统默认")
	chooseLabel := tr("选择应用…")
	customLabel := func(appPath string) string {
		name := fileHandlerAppName(appPath)
		if name == "" || name == builtinLabel || name == systemLabel || name == chooseLabel {
			return appPath
		}
		return name
	}
	displayLabel := func(v string) string {
		switch v {
		case "":
			return builtinLabel
		case "system":
			return systemLabel
		default:
			return customLabel(v)
		}
	}

	curPref := ui.NewSignal(a.fileHandler(pref))
	shown := ui.NewSignal(displayLabel(curPref.Peek()))
	options := func() []string {
		opts := []string{builtinLabel, systemLabel}
		if cur := curPref.Peek(); cur != "" && cur != "system" {
			opts = append(opts, customLabel(cur))
		}
		opts = append(opts, chooseLabel)
		return opts
	}

	ui.Row().Style(settingsRowStyle).Children(func() {
		ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Text(label).Style(s.FontSize(settingsRowLabel), s.LineHeight(1.23))
			ui.Show(func() bool {
				v := curPref.Get()
				return v != "" && v != "system"
			}, func() {
				ui.Text(func() string {
					return autobibShortPath(curPref.Get(), home)
				}).Style(settingsDescStyle)
			})
		})
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			marginSelect(shown, options).Label(label).Style(s.FontSize(settingsRowLabel), s.Width(180))
		})
	})

	ui.Watch(shown.Get, func(picked, _ string) {
		if picked == displayLabel(curPref.Peek()) {
			return
		}
		var next string
		switch picked {
		case builtinLabel:
			next = ""
		case systemLabel:
			next = "system"
		case chooseLabel:
			appPath, err := a.chooseHandlerApp()
			if err != nil {
				a.setStatus(err.Error())
				shown.Set(displayLabel(curPref.Peek()))
				return
			}
			appPath = strings.TrimSpace(appPath)
			if appPath == "" {
				shown.Set(displayLabel(curPref.Peek()))
				return
			}
			next = appPath
		default:
			return
		}
		if err := a.st.SetPref(pref, next); err != nil {
			a.setStatus(err.Error())
			shown.Set(displayLabel(curPref.Peek()))
			return
		}
		curPref.Set(next)
		shown.Set(displayLabel(next))
	})
}

func (a *App) refreshReaderTabTitles() {
	list := a.allTabs()
	if len(list) == 0 {
		return
	}
	keys := make([]string, 0, len(list))
	for _, t := range list {
		if t != nil && t.kind == tabReader && t.key != "" {
			keys = append(keys, t.key)
		}
	}
	metas := a.tabMetaByKeys(keys)
	for _, t := range list {
		if t == nil || t.kind != tabReader {
			continue
		}
		if m, ok := metas[t.key]; ok {
			t.title = a.formatTabMetaTitle(m)
		} else {
			t.title = a.tabTitle(t.att, t.key)
		}
	}
	a.eachWindow(func(w *App) {
		w.invalidate()
	})
}

func (a *App) tabReaderTitle(name, key string) string {
	if a.st == nil || key == "" {
		return name
	}
	metas := a.tabMetaByKeys([]string{key})
	m, ok := metas[key]
	if !ok {
		return name
	}
	if m.path == "" && name != "" {
		m.path = name
	}
	return a.formatTabMetaTitle(m)
}
