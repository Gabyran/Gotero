//go:build mygo_v0_pending

package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/termbase"
)

func TestPluginsPageListsAndTogglesBuiltinFeatures(t *testing.T) {
	a, _ := freshApp(t)
	a.xpi = nil
	openedSettings := false
	a.openSettingsFn = func() { openedSettings = true }

	a.openPlugins()
	if !openedSettings || a.set.pane != panePlugins {
		t.Fatalf("openPlugins() should open settings on panePlugins: opened=%v pane=%d", openedSettings, a.set.pane)
	}

	tt := ui.NewTester(a.settingsView, 820, 960)
	settle(tt, 2)

	for _, want := range []string{"读文献时", "管文献时", "连到别的工具", "从 Zotero 带来的插件"} {
		if !tt.HasText(want) {
			t.Fatalf("plugins overview missing group %q: %v", want, tt.Texts())
		}
	}
	if !tt.HasText("期刊分区") || !tt.HasText("双语对照") || !tt.HasText("AI 问答") || !tt.HasText("关系图谱") {
		t.Fatalf("missing expected built-in plugins: %v", tt.Texts())
	}
	if !tt.HasText("读文献时直接问它，回答带页码，点一下跳回原文。") {
		t.Fatalf("overview rows should say what each plugin does: %v", tt.Texts())
	}

	if err := tt.Click("启用 AI 问答"); err != nil {
		t.Fatalf("click enable toggle: %v", err)
	}
	settle(tt, 2)
	if a.aiOn() {
		t.Fatalf("aiOn() = true after toggling off")
	}
	if got := a.st.Pref(prefAIOn, ""); got != "false" {
		t.Fatalf("prefAIOn = %q, want false", got)
	}
	if err := tt.Click("启用 AI 问答"); err != nil {
		t.Fatalf("click enable toggle back on: %v", err)
	}
	settle(tt, 2)
	if !a.aiOn() {
		t.Fatalf("aiOn() = false after toggling back on")
	}

	// 旧的分区编号要落到对应的插件页。
	a.set.pane = paneAI
	settle(tt, 2)
	if a.set.pane != panePlugins || a.set.plug != builtinPluginKey("ai") {
		t.Fatalf("paneAI should route to AI plugin page, got pane=%d plug=%q", a.set.pane, a.set.plug)
	}
	for _, want := range []string{"全部插件", "出现在：阅读器顶栏「问答」· 选中文字后「问问」", "模型服务"} {
		if !tt.HasText(want) {
			t.Fatalf("AI plugin page missing %q: %v", want, tt.Texts())
		}
	}

	// 插件页的「全部插件」回到总览。
	a.openPluginPage(builtinPluginKey("heat"))
	settle(tt, 2)
	if !tt.HasText("怎么显示") {
		t.Fatalf("heat plugin page should host heat settings: %v", tt.Texts())
	}
	if err := tt.Click("全部插件"); err != nil {
		t.Fatalf("click back link: %v", err)
	}
	settle(tt, 2)
	if a.set.plug != "" || !tt.HasText("读文献时") {
		t.Fatalf("back link should return to overview, plug=%q", a.set.plug)
	}
}

func TestPluginPageOffStateShowsWhatComesBack(t *testing.T) {
	a, _ := freshApp(t)
	a.setMCPOn(false)
	a.openPluginPage(builtinPluginKey("mcp"))
	tt := ui.NewTester(a.settingsView, 820, 620)
	settle(tt, 2)
	if !tt.HasText("开启") || tt.HasText("怎么连") {
		t.Fatalf("off plugin page should show the off card only: %v", tt.Texts())
	}
	if err := tt.Click("开启"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !a.st.PrefBool(prefMCPEnabled, false) || !tt.HasText("怎么连") {
		t.Fatalf("开启 should turn MCP on and show its settings: %v", tt.Texts())
	}
}

func TestBuiltinFeatureTogglesHideEntriesAndPreserveData(t *testing.T) {
	a, _ := freshApp(t)

	// 1. Graph, Matrix, NotesHub hidden in commands and toolbar when disabled.
	hasCmd := func(id string) bool {
		for _, c := range a.commands() {
			if c.ID == id {
				return true
			}
		}
		return false
	}
	if !hasCmd("graph") || !hasCmd("matrix") || !hasCmd("notes-hub") {
		t.Fatalf("expected graph/matrix/notes-hub commands enabled by default")
	}

	a.graph.open = true
	a.setGraphOn(false)
	if a.graph.open {
		t.Fatalf("disabling graph should close open graph view")
	}
	if hasCmd("graph") {
		t.Fatalf("graph command should be hidden when disabled")
	}

	a.setMatrixOn(false)
	a.setNotesHubOn(false)
	if hasCmd("matrix") || hasCmd("notes-hub") {
		t.Fatalf("matrix/notes-hub commands should be hidden when disabled")
	}

	ttMain := ui.NewTester(a.view, 1100, 700)
	settle(ttMain, 2)
	if ttMain.HasText("笔记与批注") {
		t.Fatalf("notes hub toolbar button should be hidden when disabled")
	}

	// 2. Vocab toolbar button hidden when disabled.
	a.setVocabOn(false)
	settle(ttMain, 2)
	if _, ok := ttMain.Find("生词本"); ok {
		t.Fatalf("vocab toolbar button should be hidden when disabled")
	}

	// 3. Glossary disabled skips matches but keeps saved terms intact.
	if _, err := a.st.AddTerm(termbase.Term{Src: "Transformer", Dst: "变换器", Pair: "en->zh"}); err != nil {
		t.Fatalf("AddTerm: %v", err)
	}
	a.reloadTerms()
	if hits := a.termHits("The Transformer model", "en", "zh"); len(hits) == 0 {
		t.Fatalf("expected glossary hit when enabled")
	}
	a.setTermsOn(false)
	if hits := a.termHits("The Transformer model", "en", "zh"); len(hits) != 0 {
		t.Fatalf("expected no glossary hits when disabled, got %d", len(hits))
	}
	a.setTermsOn(true)
	if hits := a.termHits("The Transformer model", "en", "zh"); len(hits) == 0 {
		t.Fatalf("expected glossary data preserved after re-enabling")
	}

	// 4. Journal rank toggle hides column & disables jrankReady.
	a.setJRankOn(false)
	if a.jrankReady() {
		t.Fatalf("jrankReady() should be false when disabled")
	}
	if a.columnVisible("journalRank") {
		t.Fatalf("journalRank column should be hidden when disabled")
	}
	a.setJRankOn(true)
	if !a.columnVisible("journalRank") {
		t.Fatalf("journalRank column should reappear when re-enabled")
	}

	// 5. Translate & OCR feature gates.
	a.setTranslateOn(false)
	if a.trMenuVisible([]int64{1}) {
		t.Fatalf("trMenuVisible should be false when translate is disabled")
	}
	a.setOCROn(false)
	if a.canOCR([]int64{1}) {
		t.Fatalf("canOCR should be false when OCR is disabled")
	}
}

func TestReaderFeatureTogglesAIAndTranslate(t *testing.T) {
	a, _ := freshApp(t)
	r := &nativeReader{
		opts: nativeOptions{
			App: a,
			Pref: func(key, def string) string {
				return a.st.Pref(key, def)
			},
			Translate: func(ctx context.Context, text string, next bool) (trResult, error) {
				return trResult{Text: "译文"}, nil
			},
		},
		ctxTab: paneAIChat,
	}

	if !r.trEnabled() || !r.aiEnabled() || r.contextTab() != paneAIChat {
		t.Fatalf("expected reader translate and AI enabled by default")
	}

	a.setTranslateOn(false)
	if r.trEnabled() {
		t.Fatalf("reader trEnabled() should immediately reflect translate.on=false")
	}

	a.setAIOn(false)
	if r.aiEnabled() {
		t.Fatalf("reader aiEnabled() should immediately reflect ai.on=false")
	}
	if got := r.contextTab(); got != paneInfo {
		t.Fatalf("contextTab() = %q when AI disabled, want %q", got, paneInfo)
	}
}

func TestSettingsPanesHaveMasterFeatureToggles(t *testing.T) {
	cases := []struct {
		name       string
		pane       int
		switchText string
		hiddenText string
		prefKey    string
	}{
		{"jrank", paneRank, "启用 期刊分区", "数据从哪来", prefJRankOn},
		{"translate", paneTranslate, "启用 翻译", "翻译服务", prefTranslateOn},
		{"terms", paneTerms, "启用 术语库", "匹配选项", prefTermsOn},
		{"ai", paneAI, "启用 AI 问答", "添加服务", prefAIOn},
		{"ocr", paneOCR, "启用 文字识别", "识别模型", prefOCROn},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := freshApp(t)
			a.set.pane = tc.pane
			tt := ui.NewTester(a.settingsView, 820, 620)
			settle(tt, 2)

			if !tt.HasText(tc.switchText) {
				t.Fatalf("pane %s missing master switch %q: %v", tc.name, tc.switchText, tt.Texts())
			}
			if !tt.HasText(tc.hiddenText) {
				t.Fatalf("pane %s missing detail section %q when enabled", tc.name, tc.hiddenText)
			}

			if err := tt.Click(tc.switchText); err != nil {
				t.Fatalf("click master switch %q: %v", tc.switchText, err)
			}
			settle(tt, 2)

			if got := a.st.Pref(tc.prefKey, ""); got != "false" {
				t.Fatalf("pref %s = %q, want false", tc.prefKey, got)
			}
			if tt.HasText(tc.hiddenText) {
				t.Fatalf("pane %s should hide detail section %q when disabled", tc.name, tc.hiddenText)
			}
			if err := tt.Click("开启"); err != nil {
				t.Fatalf("click off-card enable: %v", err)
			}
			settle(tt, 2)
			if got := a.st.Pref(tc.prefKey, ""); got != "true" || !tt.HasText(tc.hiddenText) {
				t.Fatalf("pane %s should come back after 开启: pref=%q", tc.name, got)
			}
		})
	}
}

func TestXPIPluginDetailsShowNamesAndToggleColumns(t *testing.T) {
	a := xpiTestApp(t)
	src := writeAppXPI(t, "reading-list@example.com", "Reading List", `function startup() {
		Zotero.ItemTreeManager.registerColumn({ dataKey: "rl", label: "阅读清单" });
		Zotero.MenuManager.registerMenu({ menuID: "rl-menu", label: "加入阅读清单" });
		Zotero.PreferencePanes.register({ pluginID: "reading-list@example.com", label: "阅读清单设置" });
	}`)
	if _, err := a.xpi.Install(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	a.refreshPluginColumns()
	a.set.pane = panePlugins
	a.set.plug = xpiPluginKey("reading-list@example.com")

	tt := ui.NewTester(a.settingsView, 880, 740)
	settle(tt, 2)

	for _, want := range []string{"全部插件", "运行中", "reading-list@example.com", "它加了什么", "阅读清单", "加入阅读清单", "复制诊断信息", "卸载…"} {
		if !tt.HasText(want) {
			t.Fatalf("XPI expanded details missing %q: %v", want, tt.Texts())
		}
	}

	colID := xcolsColumnID("reading-list@example.com", "rl")
	before := a.columnVisible(colID)
	if err := tt.Click("阅读清单"); err != nil {
		t.Fatalf("click XPI column toggle chip: %v", err)
	}
	settle(tt, 2)
	if a.columnVisible(colID) == before {
		t.Fatalf("clicking XPI column chip did not toggle visibility (remained %v)", before)
	}
}
