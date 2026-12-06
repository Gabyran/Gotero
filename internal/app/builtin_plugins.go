package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	prefJRankOn     = "jrank.on"
	prefTranslateOn = "translate.on"
	prefTermsOn     = "termbase.on"
	prefVocabOn     = "vocab.on"
	prefAIOn        = "ai.on"
	prefOCROn       = "ocr.on"
	prefPDF2ZHOn    = "pdf2zh.on"
	prefGraphOn     = "graph.on"
	prefMatrixOn    = "matrix.on"
	prefNotesHubOn  = "notesHub.on"
)

const (
	plugGroupRead = "read"
	plugGroupLib  = "lib"
	plugGroupExt  = "ext"
)

type builtinPlugin struct {
	ID      string
	Name    string
	Icon    string
	Summary string
	Where   string
	Group   string
	Pane    int
	OffNote string
	OffFn   func(*App) string
	Enabled func(*App) bool
	Set     func(*App, bool)
	Body    func(*App, *ui.Context)
	Try     func(*App, *ui.Context)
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
func (a *App) pdf2zhOn() bool    { return a.prefFeatureOn(prefPDF2ZHOn, true) }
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

func (a *App) setBiEnabled(on bool) {
	a.setBoolPref(prefBiOn, on)
	if !on {
		if ts := a.tabs(); ts != nil {
			for _, tab := range ts.list {
				if tab.bi != nil && tab.bi.mode == biModeDual {
					tab.bi.setMode(biModeRead)
				}
			}
		}
	}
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

func (a *App) setPDF2ZHOn(on bool) {
	a.setBoolPref(prefPDF2ZHOn, on)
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
	if pane == panePlugins {
		a.set.plug = ""
	}
	a.routeSettingsPane()
	a.openSettingsFn()
	a.invalidate()
}

func (a *App) openPluginPage(key string) {
	a.set.pane = panePlugins
	a.set.plug = key
	if a.openSettingsFn != nil {
		a.openSettingsFn()
	}
	a.invalidate()
}

func builtinPlugins() []builtinPlugin {
	return []builtinPlugin{
		{
			ID:      "translate",
			Name:    "翻译",
			Icon:    "languages",
			Summary: "选中一段文字就出译文，条目的标题和摘要也能一键翻。",
			Where:   "阅读器里选中文字后 · 条目右栏标题和摘要旁",
			Group:   plugGroupRead,
			Pane:    paneTranslate,
			OffNote: "开启后，阅读器里选中文字就能翻译，条目右栏的标题和摘要旁也会出现「翻译」。",
			Enabled: (*App).translateOn,
			Set:     (*App).setTranslateOn,
			Body:    (*App).settingsTranslate,
			Try:     (*App).tryTranslate,
		},
		{
			ID:      "bilingual",
			Name:    "双语对照",
			Icon:    "align-left",
			Summary: "阅读模式里，每段原文下面排上译文，对着读。",
			Where:   "阅读器工具栏「原版 / 阅读 / 双语」",
			Group:   plugGroupRead,
			Pane:    paneBilingual,
			OffNote: "开启后，阅读器工具栏会多出「双语」，每段原文下面排上译文。已存的译文都还在。",
			OffFn:   (*App).biOffNote,
			Enabled: (*App).biEnabled,
			Set:     (*App).setBiEnabled,
			Body:    (*App).settingsBilingual,
		},
		{
			ID:      "pdf2zh",
			Name:    "保版式翻译 PDF",
			Icon:    "scroll",
			Summary: "保留原版双栏排版、图表与数学公式，导出双语对照或纯译文 PDF。",
			Where:   "条目右键「文字与翻译」· 命令行 `gotero pdf2zh`",
			Group:   plugGroupRead,
			Pane:    -1,
			OffNote: "开启后，右键菜单里会出现「保版式翻译 PDF（pdf2zh）」，不改动原版 PDF。",
			Enabled: (*App).pdf2zhOn,
			Set:     (*App).setPDF2ZHOn,
			Body:    (*App).settingsPDF2ZH,
		},
		{
			ID:      "vocab",
			Name:    "生词本",
			Icon:    "book-open",
			Summary: "读到生词随手收下，连同原句一起，隔几天提醒你复习。",
			Where:   "主工具栏 · 划词弹窗里「加入生词本」",
			Group:   plugGroupRead,
			Pane:    -1,
			OffNote: "开启后，主工具栏和划词弹窗里会出现生词本入口。已收的词都还在。",
			Enabled: (*App).vocabOn,
			Set:     (*App).setVocabOn,
			Try:     (*App).tryVocab,
		},
		{
			ID:      "terms",
			Name:    "术语库",
			Icon:    "book",
			Summary: "专业词固定用你定的译法，翻译时不会乱翻。",
			Where:   "翻译卡片里命中的词会标出来",
			Group:   plugGroupRead,
			Pane:    paneTerms,
			OffNote: "开启后，翻译时会按你定的译法处理专业词。已存的词条都还在。",
			Enabled: (*App).termsOn,
			Set:     (*App).setTermsOn,
			Body:    (*App).settingsTerms,
			Try:     (*App).tryTerms,
		},
		{
			ID:      "ai",
			Name:    "AI 问答",
			Icon:    "message-square-text",
			Summary: "读文献时直接问它，回答带页码，点一下跳回原文。",
			Where:   "阅读器顶栏「问答」· 选中文字后「问问」",
			Group:   plugGroupRead,
			Pane:    paneAI,
			OffNote: "开启后，阅读器顶栏会出现「问答」，选中文字也能直接问。旧对话都还在。",
			Enabled: (*App).aiOn,
			Set:     (*App).setAIOn,
			Body:    (*App).settingsAI,
		},
		{
			ID:      "ocr",
			Name:    "文字识别",
			Icon:    "text-select",
			Summary: "扫描版 PDF 也能选字、搜索、划词翻译，版面不变。",
			Where:   "打开扫描版 PDF 时顶部提示 · 右键「识别文字」",
			Group:   plugGroupRead,
			Pane:    paneOCR,
			OffNote: "开启后，打开扫描版 PDF 时会提示识别文字，右键菜单里也能手动识别。",
			Enabled: (*App).ocrOn,
			Set:     (*App).setOCROn,
			Body:    (*App).settingsOCR,
		},
		{
			ID:      "heat",
			Name:    "阅读热度",
			Icon:    "flame",
			Summary: "记下每页读了多久，列表里一条色带看出读到哪、哪里读得久。",
			Where:   "条目列表标题下方 · 阅读器",
			Group:   plugGroupRead,
			Pane:    -1,
			OffNote: "开启后开始记每页读了多久，只记在这台电脑。之前的记录都还在。",
			Enabled: (*App).heatEnabled,
			Set: func(a *App, on bool) {
				a.setHeatEnabled(on)
				a.notifyFeatureChange()
			},
			Body: (*App).settingsHeatBody,
			Try:  (*App).tryHeat,
		},
		{
			ID:      "jrank",
			Name:    "期刊分区",
			Icon:    "graduation-cap",
			Summary: "列表里多一列，一眼看出期刊几区、影响因子多少。",
			Where:   "条目列表「分区」列 · 右栏期刊旁",
			Group:   plugGroupLib,
			Pane:    paneRank,
			OffNote: "开启后，条目列表会多一列「分区」，新条目进库时自动查。已查到的数据都还在。",
			Enabled: (*App).jrankOn,
			Set:     (*App).setJRankOn,
			Body:    (*App).settingsJournalRank,
			Try:     (*App).tryJRank,
		},
		{
			ID:      "cited",
			Name:    "被引次数",
			Icon:    "newspaper",
			Summary: "每篇被引用了多少次，自动查好放进列表。",
			Where:   "条目列表「被引」列 · 右栏",
			Group:   plugGroupLib,
			Pane:    paneCited,
			OffNote: "开启后，条目列表会多一列「被引」，用免费的 OpenAlex 查，不用密钥。",
			Enabled: (*App).citedOn,
			Set:     (*App).setCitedOn,
			Body:    (*App).settingsCited,
			Try:     (*App).tryCited,
		},
		{
			ID:      "graph",
			Name:    "关系图谱",
			Icon:    "map",
			Summary: "按共同作者、共同标签把文献连成一张图，看出谁和谁有关。",
			Where:   "右栏快捷按钮 · 右键菜单 · 命令面板",
			Group:   plugGroupLib,
			Pane:    -1,
			OffNote: "开启后，右栏、右键菜单和命令面板里会出现「关系图谱」。",
			Enabled: (*App).graphOn,
			Set:     (*App).setGraphOn,
			Try:     (*App).tryGraph,
		},
		{
			ID:      "matrix",
			Name:    "文献矩阵",
			Icon:    "file-spreadsheet",
			Summary: "几篇文献按你定的几项并排比，能导出成表格。",
			Where:   "选中多篇后右键 · 命令面板",
			Group:   plugGroupLib,
			Pane:    -1,
			OffNote: "开启后，选中几篇文献右键就能打开文献矩阵。",
			Enabled: (*App).matrixOn,
			Set:     (*App).setMatrixOn,
			Try:     (*App).tryMatrix,
		},
		{
			ID:      "notesHub",
			Name:    "笔记与批注汇总",
			Icon:    "notebook-pen",
			Summary: "所有笔记和高亮集中在一处，按文献、颜色、标签筛。",
			Where:   "主工具栏「笔记与批注」",
			Group:   plugGroupLib,
			Pane:    -1,
			OffNote: "开启后，主工具栏会出现「笔记与批注」。",
			Enabled: (*App).notesHubOn,
			Set:     (*App).setNotesHubOn,
			Try:     (*App).tryNotesHub,
		},
		{
			ID:      "mcp",
			Name:    "AI 工具连接",
			Icon:    "plug",
			Summary: "让 Claude Code、Cursor 这些工具读你的文库，帮你找文献、引文献。",
			Where:   "本机的 AI 工具里",
			Group:   plugGroupExt,
			Pane:    -1,
			OffNote: "开启后，本机的 Claude Code、Cursor 这类工具可以搜你的条目、读全文和批注。默认只能读，不能改，只有这台电脑上的程序能连。",
			Enabled: func(a *App) bool {
				return a.prefFeatureOn(prefMCPEnabled, false)
			},
			Set:  (*App).setMCPOn,
			Body: (*App).settingsMCP,
		},
	}
}

func isBuiltinSel(sel string) bool {
	return strings.HasPrefix(sel, "builtin:")
}
