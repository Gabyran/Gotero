package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/attachname"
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
	a.settingsFileHandler(c, "PDF 打开方式：", prefPDFHandler)
	a.settingsFileHandler(c, "EPUB 打开方式：", prefEPUBHandler)
	a.settingsFileHandler(c, "网页快照打开方式：", prefSnapshotHandler)
	a.settingsFileHandler(c, "Word 文档打开方式：", prefDocxHandler)
	a.settingsFileHandler(c, "Markdown 打开方式：", prefMarkdownHandler)
	a.settingsChoice(c, "标签页位置：", prefTabsPlacement,
		[]string{"top", "left"},
		[]string{"窗口顶部", "窗口左侧竖排"})
	collapsed := a.tabsCollapsed()
	if ui.Checkbox(c, &collapsed, "左侧竖排时收成一列图标").FontSize(settingsTextSize).Disabled(!a.tabsVertical()).Changed() {
		a.setBoolPref(prefTabsCollapsed, collapsed)
		a.invalidate()
	}
	a.settingsChoice(c, "显示标签页为：", prefReaderTabTitle,
		[]string{"titleCreatorYear", "creatorYearTitle", "filename"},
		[]string{"标题 - 作者 - 年份", "作者 - 年份 - 标题", "文件名"})
	a.settingsChoice(c, "文字选择批注模式：", prefReaderTextAnnotMode,
		[]string{"highlight", "underline"},
		[]string{"高亮文本", "下划线文本"})
	on := a.autoDisableNoteTool() && a.autoDisableTextTool() && a.autoDisableImageTool()
	if ui.Checkbox(c, &on, "每次使用后关闭便签、文本和图片批注工具").FontSize(settingsTextSize).Changed() {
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
	name := strings.TrimSuffix(label, "：")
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
	for _, t := range a.tabs().list {
		t.title = a.tabTitle(t.att, t.key)
	}
	a.invalidate()
}

func (a *App) tabReaderTitle(name, key string) string {
	ctx := context.Background()
	libs, err := a.st.Libraries(ctx)
	if err != nil || len(libs) == 0 {
		return name
	}
	item, err := a.st.Item(ctx, libs[0].ID, key)
	if err != nil {
		return name
	}
	own := strings.TrimSpace(item.Data.Title)
	if a.readerTabTitleMode() == "filename" {
		if name != "" {
			return name
		}
		return own
	}
	data := item.Data
	if data.ParentItem != "" {
		if parent, err := a.st.Item(ctx, libs[0].ID, data.ParentItem); err == nil {
			data = parent.Data
		}
	}
	title := strings.TrimSpace(data.Title)
	if title == "" {
		title = own
	}
	if title == "" {
		title = name
	}
	creator := attachname.FirstCreator(data.ItemType, data.Creators)
	year := attachname.Year(data.Field("date"))
	var parts []string
	if a.readerTabTitleMode() == "creatorYearTitle" {
		parts = []string{creator, year, title}
	} else {
		parts = []string{title, creator, year}
	}
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return name
	}
	return strings.Join(out, " - ")
}
