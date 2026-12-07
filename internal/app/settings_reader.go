//go:build mygo_v0_pending

package app

import (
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

func (a *App) settingsReaderPrefs(c *ui.Context) {
	a.settingsReaderTabRows(c)
	a.settingsRowSep(c)
	a.settingsReaderAnnotRows(c)
	a.settingsRowSep(c)
	a.settingsReaderHandlerRows(c)
}

func (a *App) settingsReaderTabRows(c *ui.Context) {
	t := c.Theme()

	tabValues := []string{"titleCreatorYear", "creatorYearTitle", "filename"}
	tabLabels := []string{tr("标题 - 作者 - 年份"), tr("作者 - 年份 - 标题"), tr("文件名")}
	tabShown := tabLabels[0]
	curTab := a.st.Pref(prefReaderTabTitle, tabValues[0])
	for i, v := range tabValues {
		if v == curTab {
			tabShown = tabLabels[i]
		}
	}
	a.settingsRow(c, tr("标签页上显示"), "", func() {
		if marginSelect(c.Key("reader.tabTitle"), &tabShown, tabLabels).FontSize(settingsRowLabel).Width(200).Label(tr("标签页上显示")).Changed() {
			for i, l := range tabLabels {
				if l == tabShown {
					if err := a.st.SetPref(prefReaderTabTitle, tabValues[i]); err != nil {
						a.setStatus(err.Error())
						return
					}
					a.refreshReaderTabTitles()
				}
			}
		}
	})

	a.settingsRowSep(c)

	placeIdx := 0
	if a.st.Pref(prefTabsPlacement, "top") == "left" {
		placeIdx = 1
	}
	a.settingsRow(c, tr("标签页放在"), "", func() {
		if ui.Segmented(c.Key("reader.tabsPlacement"), &placeIdx, tr("窗口顶部"), tr("左侧竖排")).
			FontSize(settingsRowLabel).Background(marginColor(t)).Label(tr("标签页放在")).Changed() {
			v := "top"
			if placeIdx == 1 {
				v = "left"
			}
			if err := a.st.SetPref(prefTabsPlacement, v); err != nil {
				a.setStatus(err.Error())
			}
		}
	})

	if a.tabsVertical() {
		a.settingsRowSep(c)
		collapsed := a.tabsCollapsed()
		if a.settingsSwitchRow(c, "reader.tabsCollapsed", tr("左侧竖排时收成一列图标"), "", &collapsed) {
			a.setBoolPref(prefTabsCollapsed, collapsed)
			a.invalidate()
		}
	}
}

func (a *App) settingsReaderAnnotRows(c *ui.Context) {
	t := c.Theme()
	annotIdx := 0
	if a.readerTextAnnotMode() == "underline" {
		annotIdx = 1
	}
	a.settingsRow(c, tr("选中文字时"), "", func() {
		if ui.Segmented(c.Key("reader.textAnnotMode"), &annotIdx, tr("高亮"), tr("下划线")).
			FontSize(settingsRowLabel).Background(marginColor(t)).Label(tr("选中文字时")).Changed() {
			v := "highlight"
			if annotIdx == 1 {
				v = "underline"
			}
			if err := a.st.SetPref(prefReaderTextAnnotMode, v); err != nil {
				a.setStatus(err.Error())
			}
		}
	})

	a.settingsRowSep(c)

	on := a.autoDisableNoteTool() && a.autoDisableTextTool() && a.autoDisableImageTool()
	if a.settingsSwitchRow(c, "reader.autoDisableTools",
		tr("便签、文本、图片工具用一次就松开"),
		tr("关掉就一直保持选中，可以连着加"),
		&on) {
		a.setAutoDisableTools(on)
	}
}

func (a *App) settingsReaderHandlerRows(c *ui.Context) {
	handlers := []struct {
		key   string
		label string
		pref  string
	}{
		{"pdf", tr("PDF 打开方式"), prefPDFHandler},
		{"epub", tr("EPUB 打开方式"), prefEPUBHandler},
		{"snapshot", tr("网页快照打开方式"), prefSnapshotHandler},
		{"docx", tr("Word 文档打开方式"), prefDocxHandler},
		{"md", tr("Markdown 打开方式"), prefMarkdownHandler},
	}
	for i, h := range handlers {
		if i > 0 {
			a.settingsRowSep(c)
		}
		a.settingsFileHandlerRow(c, "reader.handler."+h.key, h.label, h.pref)
	}
}

func (a *App) settingsFileHandlerRow(c *ui.Context, key, label, pref string) {
	labels := []string{tr("gotero 阅读器"), tr("系统默认")}
	handler := 0
	if a.fileHandlerIsSystem(pref) {
		handler = 1
	}
	shown := labels[handler]
	a.settingsRow(c, label, "", func() {
		if !marginSelect(c.Key(key), &shown, labels).FontSize(settingsRowLabel).Width(160).Label(label).Changed() {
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
