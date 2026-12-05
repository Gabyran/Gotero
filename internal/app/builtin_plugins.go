package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

const (
	prefJRankOn     = "jrank.on"
	prefTranslateOn = "translate.on"
	prefTermsOn     = "termbase.on"
	prefVocabOn     = "vocab.on"
	prefAIOn        = "ai.on"
	prefOCROn       = "ocr.on"
	prefGraphOn     = "graph.on"
	prefMatrixOn    = "matrix.on"
	prefNotesHubOn  = "notesHub.on"
)

type builtinPlugin struct {
	ID       string
	Name     string
	Icon     string
	Summary  string
	Replaces string
	Hides    [][2]string
	Pane     int // -1 means no dedicated settings pane
	Enabled  func(*App) bool
	Set      func(*App, bool)
}

func builtinPluginKey(id string) string { return "builtin:" + id }

func findBuiltinPlugin(id string) (builtinPlugin, bool) {
	for _, p := range builtinPlugins() {
		if p.ID == id {
			return p, true
		}
	}
	return builtinPlugin{}, false
}

func (a *App) prefFeatureOn(key string, def bool) bool {
	if a == nil || a.st == nil {
		return def
	}
	return a.st.PrefBool(key, def)
}

func prefFuncFeatureOn(pref func(string, string) string, key string, def bool) bool {
	if pref == nil {
		return def
	}
	return prefBool(pref(key, ""), def)
}

func (a *App) jrankOn() bool     { return a.prefFeatureOn(prefJRankOn, true) }
func (a *App) translateOn() bool { return a.prefFeatureOn(prefTranslateOn, true) }
func (a *App) termsOn() bool     { return a.prefFeatureOn(prefTermsOn, true) }
func (a *App) vocabOn() bool     { return a.prefFeatureOn(prefVocabOn, true) }
func (a *App) aiOn() bool        { return a.prefFeatureOn(prefAIOn, true) }
func (a *App) ocrOn() bool       { return a.prefFeatureOn(prefOCROn, true) }
func (a *App) graphOn() bool     { return a.prefFeatureOn(prefGraphOn, true) }
func (a *App) matrixOn() bool    { return a.prefFeatureOn(prefMatrixOn, true) }
func (a *App) notesHubOn() bool  { return a.prefFeatureOn(prefNotesHubOn, true) }

func (a *App) notifyFeatureChange() {
	if a.win != nil {
		a.win.Update(func() {})
	}
	if a.settingsWin != nil {
		a.settingsWin.Invalidate()
	}
	if a.plugWin != nil {
		a.plugWin.Update(func() {})
	}
	if ts := a.tabs(); ts != nil {
		for _, t := range ts.list {
			if t.r != nil && t.r.opts.Wake != nil {
				t.r.opts.Wake()
			}
			if t.flow != nil && t.flow.opts.Wake != nil {
				t.flow.opts.Wake()
			}
		}
	}
}

func (a *App) setJRankOn(on bool) {
	a.setBoolPref(prefJRankOn, on)
	a.jrankSetColumns(on)
	if on {
		a.jrankAutoLookup(a.all)
	}
	a.refreshCells()
	a.notifyFeatureChange()
}

func (a *App) jrankSetColumns(on bool) {
	if a.st == nil {
		return
	}
	changed := false
	if !on {
		for _, id := range []string{"journalRank", "impactFactor", "casRank", "jcrRank"} {
			if a.colOn[id] {
				delete(a.colOn, id)
				changed = true
			}
		}
	} else if !a.colOn["journalRank"] {
		a.colOn["journalRank"] = true
		changed = true
	}
	if !changed {
		return
	}
	a.saveColumns()
	a.tblCols = a.visibleColumns()
	a.loadRowExtras(a.items)
	a.dropHiddenSubSort()
}

func (a *App) setCitedOn(on bool) {
	a.setBoolPref(prefCitedOn, on)
	a.citedSetColumn(on)
	if on {
		a.citedAutoLookup(a.all)
	}
	a.refreshCells()
	a.notifyFeatureChange()
}

func (a *App) setTranslateOn(on bool) {
	a.setBoolPref(prefTranslateOn, on)
	a.notifyFeatureChange()
}

func (a *App) setTermsOn(on bool) {
	a.setBoolPref(prefTermsOn, on)
	a.notifyFeatureChange()
}

func (a *App) setVocabOn(on bool) {
	a.setBoolPref(prefVocabOn, on)
	a.notifyFeatureChange()
}

func (a *App) setAIOn(on bool) {
	a.setBoolPref(prefAIOn, on)
	a.notifyFeatureChange()
}

func (a *App) setOCROn(on bool) {
	a.setBoolPref(prefOCROn, on)
	a.notifyFeatureChange()
}

func (a *App) setGraphOn(on bool) {
	a.setBoolPref(prefGraphOn, on)
	if !on && a.graph.open {
		a.graph.open = false
	}
	a.notifyFeatureChange()
}

func (a *App) setMatrixOn(on bool) {
	a.setBoolPref(prefMatrixOn, on)
	a.notifyFeatureChange()
}

func (a *App) setNotesHubOn(on bool) {
	a.setBoolPref(prefNotesHubOn, on)
	a.notifyFeatureChange()
}

func (a *App) setMCPOn(on bool) {
	a.setBoolPref(prefMCPEnabled, on)
	a.notifyFeatureChange()
}

func (a *App) openSettingsPane(pane int) {
	if pane < 0 || pane >= len(paneKeys) {
		return
	}
	a.set.pane = pane
	a.openSettingsFn()
	a.invalidate()
}

func builtinPlugins() []builtinPlugin {
	return []builtinPlugin{
		{
			ID:       "jrank",
			Name:     "期刊分区",
			Icon:     "graduation-cap",
			Summary:  "在条目列表和右栏显示中科院分区、JCR、CCF、CSSCI 及 OpenAlex 指标。",
			Replaces: "内置功能 · 对应 EasyScholar / GreenFrog",
			Hides: [][2]string{
				{"列表列", "期刊分区、影响因子、中科院 / JCR 分区列"},
				{"右栏与菜单", "期刊分区徽标、右键更新与自动查询"},
			},
			Pane:    paneRank,
			Enabled: (*App).jrankOn,
			Set:     (*App).setJRankOn,
		},
		{
			ID:       "cited",
			Name:     "被引次数",
			Icon:     "newspaper",
			Summary:  "用免费的 OpenAlex 与 Crossref 数据自动查询每篇文献的被引次数。",
			Replaces: "内置功能 · 对应 Citation Count",
			Hides: [][2]string{
				{"列表列", "被引次数列与排序"},
				{"右栏与菜单", "被引次数显示、右键更新与自动查询"},
			},
			Pane:    paneCited,
			Enabled: (*App).citedOn,
			Set:     (*App).setCitedOn,
		},
		{
			ID:       "translate",
			Name:     "划词与条目翻译",
			Icon:     "languages",
			Summary:  "阅读器划词翻译，以及条目右栏和右键菜单的标题、摘要翻译。",
			Replaces: "内置功能 · 对应 Zotero PDF Translate",
			Hides: [][2]string{
				{"阅读器", "选区翻译按钮、自动划词翻译卡片"},
				{"文库详情", "标题与摘要翻译按钮、右键批量翻译"},
			},
			Pane:    paneTranslate,
			Enabled: (*App).translateOn,
			Set:     (*App).setTranslateOn,
		},
		{
			ID:       "terms",
			Name:     "术语库",
			Icon:     "book",
			Summary:  "固定专业词条的译法，翻译命中时在译文卡片里标出。",
			Replaces: "内置功能 · 配合划词翻译使用",
			Hides: [][2]string{
				{"翻译卡片", "术语匹配与固定译法提示"},
			},
			Pane:    paneTerms,
			Enabled: (*App).termsOn,
			Set:     (*App).setTermsOn,
		},
		{
			ID:       "vocab",
			Name:     "生词本",
			Icon:     "book-open",
			Summary:  "把阅读时遇到的生词连同上下文收进生词本并按记忆曲线复习。",
			Replaces: "内置功能 · 进阶阅读工具",
			Hides: [][2]string{
				{"主工具栏", "生词本入口按钮"},
				{"阅读器", "划词弹窗与翻译卡片里的「加入生词本」"},
			},
			Pane:    paneTranslate,
			Enabled: (*App).vocabOn,
			Set:     (*App).setVocabOn,
		},
		{
			ID:       "ai",
			Name:     "AI 问答",
			Icon:     "message-square-text",
			Summary:  "在阅读器右侧栏直接向当前这篇文献提问，支持 magpie 与自有模型服务。",
			Replaces: "内置功能 · 对应 Awesome GPT / ARIA",
			Hides: [][2]string{
				{"阅读器顶栏", "「问答」按钮"},
				{"阅读器右栏", "问答标签页与选区弹窗「问问」"},
			},
			Pane:    paneAI,
			Enabled: (*App).aiOn,
			Set:     (*App).setAIOn,
		},
		{
			ID:       "ocr",
			Name:     "文字识别（OCR）",
			Icon:     "text-select",
			Summary:  "离线识别扫描版 PDF 并回写隐藏可搜索文字层，保留原版面与批注。",
			Replaces: "内置功能 · 对应 Zotero OCR",
			Hides: [][2]string{
				{"阅读器", "扫描版 PDF 顶部识别提示条"},
				{"右键菜单", "「识别文字（OCR）…」入口"},
			},
			Pane:    paneOCR,
			Enabled: (*App).ocrOn,
			Set:     (*App).setOCROn,
		},
		{
			ID:       "heat",
			Name:     "阅读热度与进度",
			Icon:     "flame",
			Summary:  "本地记录每页阅读时长，在条目列表中画出页级阅读热力图。",
			Replaces: "内置功能 · 对应 Ethereal Style 核心",
			Hides: [][2]string{
				{"列表与阅读器", "页级阅读计时与标题下热度条"},
			},
			Pane:    paneReader,
			Enabled: (*App).heatEnabled,
			Set: func(a *App, on bool) {
				a.setHeatEnabled(on)
				a.notifyFeatureChange()
			},
		},
		{
			ID:       "graph",
			Name:     "关系图谱",
			Icon:     "map",
			Summary:  "以交互式图谱查看文献之间的共同标签、共同作者与关联关系。",
			Replaces: "内置功能 · 进阶可视化视图",
			Hides: [][2]string{
				{"右栏与菜单", "快捷按钮、右键菜单与命令面板入口"},
			},
			Pane:    -1,
			Enabled: (*App).graphOn,
			Set:     (*App).setGraphOn,
		},
		{
			ID:       "matrix",
			Name:     "文献矩阵",
			Icon:     "file-spreadsheet",
			Summary:  "将多篇文献按自定义维度并排对比，并支持导出 CSV 或 Markdown。",
			Replaces: "内置功能 · 进阶对比视图",
			Hides: [][2]string{
				{"菜单与命令", "右键导出菜单与命令面板入口"},
			},
			Pane:    -1,
			Enabled: (*App).matrixOn,
			Set:     (*App).setMatrixOn,
		},
		{
			ID:       "notesHub",
			Name:     "笔记与批注汇总",
			Icon:     "notebook-pen",
			Summary:  "在独立汇总中心里跨条目集中浏览、筛选和导出全部笔记与批注。",
			Replaces: "内置功能 · 进阶整理中心",
			Hides: [][2]string{
				{"主工具栏", "「笔记与批注」按钮与命令面板入口"},
			},
			Pane:    -1,
			Enabled: (*App).notesHubOn,
			Set:     (*App).setNotesHubOn,
		},
		{
			ID:       "mcp",
			Name:     "AI 工具连接（MCP）",
			Icon:     "plug",
			Summary:  "允许本机的 Claude Code、Cursor 等 AI 工具通过 MCP 安全访问文库。",
			Replaces: "内置功能 · 默认关闭，按需开启",
			Hides: [][2]string{
				{"本机服务", "127.0.0.1 MCP 接口接入"},
			},
			Pane: paneAdvanced,
			Enabled: func(a *App) bool {
				return a.prefFeatureOn(prefMCPEnabled, false)
			},
			Set: (*App).setMCPOn,
		},
	}
}

func (a *App) builtinPluginDetail(c *ui.Context, p builtinPlugin) {
	t := c.Theme()
	on := p.Enabled(a)

	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
			if ic := icons.Get(p.Icon); ic != nil {
				ui.Icon(c, ic).FontSize(18).TextColor(t.Accent).Shrink(0)
			}
			ui.Text(c, tr(p.Name)).Font(settingsTitleFont).FontSize(19).FontWeight(600).SingleLine().Grow(1).MinWidth(0)
		})
		label := ui.ButtonBase(c.Key("builtin-enabled-label-" + p.ID)).Padding(0).Radius(0).Children(func() {
			ui.Text(c, tr("启用")).FontSize(12).TextColor(t.TextMuted)
		})
		if label.Clicked() {
			p.Set(a, !on)
		}
		if ui.Switch(c.Key("builtin-enabled-"+p.ID), &on).Label(tr("启用")).Changed() {
			p.Set(a, on)
		}
	})

	ui.Text(c, tr(p.Replaces)).FontSize(11.5).TextColor(t.TextMuted)
	ui.Text(c, tr(p.Summary)).FontSize(13).LineHeight(1.5).TextColor(t.Text)

	if len(p.Hides) > 0 {
		a.settingsCap(c, tr("关闭后会隐藏"), nil)
		a.settingsCard(c, func() {
			for i, row := range p.Hides {
				if i > 0 {
					a.settingsRowSep(c)
				}
				a.settingsRow(c, tr(row[0]), tr(row[1]), nil)
			}
		})
	}

	ui.Spacer(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tr("关闭只会隐藏界面入口，不会删除你的任何数据，随时可以重新打开。")).
			FontSize(11.5).TextColor(t.TextMuted).Grow(1).MinWidth(0)
		if p.Pane >= 0 {
			if ui.Button(c.Key("builtin-settings-"+p.ID), tr("打开设置…")).Clicked() {
				a.openSettingsPane(p.Pane)
			}
		}
	})
}

func isBuiltinSel(sel string) bool {
	return strings.HasPrefix(sel, "builtin:")
}
