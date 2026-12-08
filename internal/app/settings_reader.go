package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	prefReaderTabTitle       = "tabs.title.reader"
	prefReaderTextAnnotMode  = "reader.textSelectionAnnotationMode"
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
}

func (a *App) settingsReaderHandlerRows() {
	handlers := []struct {
		label string
		pref  string
	}{
		{tr("PDF 打开方式"), prefPDFHandler},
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
	labels := []string{tr("Gotero 阅读器"), tr("系统默认")}
	handler := 0
	if a.fileHandlerIsSystem(pref) {
		handler = 1
	}
	shown := ui.NewSignal(labels[handler])
	a.settingsRow(label, "", func() {
		marginSelect(shown, labels).Label(label).Style(s.FontSize(settingsRowLabel), s.Width(160))
	})
	onPick(shown, func(picked string) {
		v := ""
		if picked == labels[1] {
			v = "system"
		}
		if err := a.st.SetPref(pref, v); err != nil {
			a.setStatus(err.Error())
		}
	})
}

func (a *App) refreshReaderTabTitles() {
	list := a.tabs().list
	if len(list) == 0 {
		return
	}
	keys := make([]string, 0, len(list))
	for _, t := range list {
		if t.key != "" {
			keys = append(keys, t.key)
		}
	}
	metas := a.tabMetaByKeys(keys)
	for _, t := range list {
		if m, ok := metas[t.key]; ok {
			t.title = a.formatTabMetaTitle(m)
		} else {
			t.title = a.tabTitle(t.att, t.key)
		}
	}
	a.invalidate()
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
