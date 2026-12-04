package app

import (
	"strings"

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
	a.settingsFileHandler(c, tr("PDF 打开方式："), prefPDFHandler)
	a.settingsFileHandler(c, tr("EPUB 打开方式："), prefEPUBHandler)
	a.settingsFileHandler(c, tr("网页快照打开方式："), prefSnapshotHandler)
	a.settingsFileHandler(c, tr("Word 文档打开方式："), prefDocxHandler)
	a.settingsFileHandler(c, tr("Markdown 打开方式："), prefMarkdownHandler)
	a.settingsChoice(c, tr("标签页位置："), prefTabsPlacement,
		[]string{"top", "left"},
		[]string{tr("窗口顶部"), tr("窗口左侧竖排")})
	collapsed := a.tabsCollapsed()
	if ui.Checkbox(c, &collapsed, tr("左侧竖排时收成一列图标")).FontSize(settingsTextSize).Disabled(!a.tabsVertical()).Changed() {
		a.setBoolPref(prefTabsCollapsed, collapsed)
		a.invalidate()
	}
	a.settingsChoice(c, tr("显示标签页为："), prefReaderTabTitle,
		[]string{"titleCreatorYear", "creatorYearTitle", "filename"},
		[]string{tr("标题 - 作者 - 年份"), tr("作者 - 年份 - 标题"), tr("文件名")})
	a.settingsChoice(c, tr("文字选择批注模式："), prefReaderTextAnnotMode,
		[]string{"highlight", "underline"},
		[]string{tr("高亮文本"), tr("下划线文本")})
	on := a.autoDisableNoteTool() && a.autoDisableTextTool() && a.autoDisableImageTool()
	if ui.Checkbox(c, &on, tr("每次使用后关闭便签、文本和图片批注工具")).FontSize(settingsTextSize).Changed() {
		a.setAutoDisableTools(on)
	}
}

func (a *App) settingsChoice(c *ui.Context, label, pref string, values, labels []string) {
	shown := labels[0]
	for i, v := range values {
		if v == a.st.Pref(pref, values[0]) {
			shown = labels[i]
		}
	}
	name := strings.TrimRight(label, "：:")
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, label)
		if !ui.Select(c, &shown, labels).FontSize(settingsTextSize).Width(200).Label(name).Changed() {
			return
		}
		for i, l := range labels {
			if l != shown {
				continue
			}
			if err := a.st.SetPref(pref, values[i]); err != nil {
				a.setStatus(err.Error())
				return
			}
			if pref == prefReaderTabTitle {
				a.refreshReaderTabTitles()
			}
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
