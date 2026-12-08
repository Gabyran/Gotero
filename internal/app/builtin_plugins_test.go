package app

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/termbase"
)

func st2cWriteXPI(t *testing.T, id, name, bootstrap string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"name":    name,
		"version": "1.0",
		"applications": map[string]any{
			"zotero": map[string]any{"id": id, "version": "1.0"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "plugin.xpi")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, entry := range []struct{ name, body string }{
		{"manifest.json", string(raw)},
		{"bootstrap.js", bootstrap},
	} {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entry.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func st2cXPIApp(t *testing.T) *App {
	t.Helper()
	a := st2cApp(t)
	a.startXPI()
	t.Cleanup(a.stopXPI)
	if a.xpi == nil {
		t.Fatal("a.xpi is nil")
	}
	return a
}

func TestPluginsPageListsAndTogglesBuiltinFeatures(t *testing.T) {
	a := st2cApp(t)
	a.xpi = nil
	openedSettings := false
	a.openSettingsFn = func() { openedSettings = true }

	a.openPlugins()
	if !openedSettings || a.set.pane != panePlugins {
		t.Fatalf("openPlugins() should open settings on panePlugins: opened=%v pane=%d", openedSettings, a.set.pane)
	}

	tt := newV1Tester(t, a.settingsView, 820, 960)
	st2cSettle(tt, 2)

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

	st2cClick(t, tt, "启用 AI 问答")
	if a.aiOn() {
		t.Fatalf("aiOn() = true after toggling off")
	}
	if got := a.st.Pref(prefAIOn, ""); got != "false" {
		t.Fatalf("prefAIOn = %q, want false", got)
	}
	st2cClick(t, tt, "启用 AI 问答")
	if !a.aiOn() {
		t.Fatalf("aiOn() = false after toggling back on")
	}

	// 旧的分区编号要落到对应的插件页。
	st2cGoto(tt, a, paneAI, "")
	if a.set.pane != panePlugins || a.set.plug != builtinPluginKey("ai") {
		t.Fatalf("paneAI should route to AI plugin page, got pane=%d plug=%q", a.set.pane, a.set.plug)
	}
	for _, want := range []string{"全部插件", "出现在：阅读器顶栏「AI 问答」· 选中文字后「AI 问答」"} {
		if !tt.HasText(want) {
			t.Fatalf("AI plugin page missing %q: %v", want, tt.Texts())
		}
	}

	// 插件页的「全部插件」回到总览。
	a.openPluginPage(builtinPluginKey("heat"))
	st2cSettle(tt, 2)
	if !tt.HasText("全部插件") {
		t.Fatalf("heat plugin page missing back link: %v", tt.Texts())
	}
	st2cClick(t, tt, "全部插件")
	if a.set.plug != "" || !tt.HasText("读文献时") {
		t.Fatalf("back link should return to overview, plug=%q", a.set.plug)
	}
}

func TestPluginPageOffStateShowsWhatComesBack(t *testing.T) {
	a := st2cApp(t)
	a.setMCPOn(false)
	a.openPluginPage(builtinPluginKey("mcp"))
	tt := newV1Tester(t, a.settingsView, 820, 620)
	st2cSettle(tt, 2)
	if !tt.HasText("开启") || tt.HasText("怎么连") {
		t.Fatalf("off plugin page should show the off card only: %v", tt.Texts())
	}
	st2cClick(t, tt, "开启")
	if !a.st.PrefBool(prefMCPEnabled, false) || !tt.HasText("怎么连") {
		t.Fatalf("开启 should turn MCP on and show its settings: %v", tt.Texts())
	}
}

func TestBuiltinFeatureTogglesHideEntriesAndPreserveData(t *testing.T) {
	a := st2cApp(t)

	a.graph.open = true
	a.setGraphOn(false)
	if a.graph.open {
		t.Fatalf("disabling graph should close open graph view")
	}
	if _, err := a.st.AddTerm(termbase.Term{Src: "Transformer", Dst: "变换器", Pair: "en->zh"}); err != nil {
		t.Fatalf("AddTerm: %v", err)
	}
	for _, tc := range []struct {
		key string
		set func(bool)
		on  func() bool
	}{
		{prefGraphOn, a.setGraphOn, a.graphOn},
		{prefMatrixOn, a.setMatrixOn, a.matrixOn},
		{prefNotesHubOn, a.setNotesHubOn, a.notesHubOn},
		{prefVocabOn, a.setVocabOn, a.vocabOn},
		{prefTermsOn, a.setTermsOn, a.termsOn},
		{prefJRankOn, a.setJRankOn, a.jrankOn},
		{prefTranslateOn, a.setTranslateOn, a.translateOn},
		{prefOCROn, a.setOCROn, a.ocrOn},
	} {
		tc.set(false)
		if tc.on() || a.st.PrefBool(tc.key, true) {
			t.Fatalf("%s should be off", tc.key)
		}
		tc.set(true)
		if !tc.on() || !a.st.PrefBool(tc.key, false) {
			t.Fatalf("%s should be on", tc.key)
		}
	}

	t.Run("entries", func(t *testing.T) {
		a.setVocabOn(false)
		ttMain := newV1Tester(t, a.mainTestView, 1240, 800)
		st2cSettle(ttMain, 2)
		if _, ok := ttMain.Find("生词本"); ok {
			t.Fatalf("vocab toolbar button should be hidden when disabled")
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
		a.setTranslateOn(false)
		if a.trMenuVisible([]int64{1}) {
			t.Fatalf("trMenuVisible should be false when translate is disabled")
		}
		a.setOCROn(false)
		if a.canOCR([]int64{1}) {
			t.Fatalf("canOCR should be false when OCR is disabled")
		}
	})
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
		prefKey    string
	}{
		{"jrank", paneRank, "启用 期刊分区", prefJRankOn},
		{"translate", paneTranslate, "启用 翻译", prefTranslateOn},
		{"terms", paneTerms, "启用 术语库", prefTermsOn},
		{"ai", paneAI, "启用 AI 问答", prefAIOn},
		{"ocr", paneOCR, "启用 文字识别", prefOCROn},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := st2cApp(t)
			a.set.pane = tc.pane
			tt := newV1Tester(t, a.settingsView, 820, 620)
			st2cSettle(tt, 2)

			if !tt.HasText(tc.switchText) {
				t.Fatalf("pane %s missing master switch %q: %v", tc.name, tc.switchText, tt.Texts())
			}
			if tt.HasExactText("开启") {
				t.Fatalf("pane %s shows the off card while enabled: %v", tc.name, tt.Texts())
			}

			st2cClick(t, tt, tc.switchText)
			if got := a.st.Pref(tc.prefKey, ""); got != "false" {
				t.Fatalf("pref %s = %q, want false", tc.prefKey, got)
			}
			st2cClick(t, tt, "开启")
			if got := a.st.Pref(tc.prefKey, ""); got != "true" || tt.HasExactText("开启") {
				t.Fatalf("pane %s should come back after 开启: pref=%q", tc.name, got)
			}
		})
	}
}

func TestXPIPluginDetailsShowNamesAndToggleColumns(t *testing.T) {
	a := st2cXPIApp(t)
	src := st2cWriteXPI(t, "reading-list@example.com", "Reading List", `function startup() {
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

	tt := newV1Tester(t, a.settingsView, 880, 740)
	st2cSettle(tt, 2)

	for _, want := range []string{"全部插件", "运行中", "reading-list@example.com", "它加了什么", "阅读清单", "加入阅读清单", "复制诊断信息", "卸载…"} {
		if !tt.HasText(want) {
			t.Fatalf("XPI expanded details missing %q: %v", want, tt.Texts())
		}
	}

	colID := xcolsColumnID("reading-list@example.com", "rl")
	before := a.columnVisible(colID)
	st2cClick(t, tt, "阅读清单")
	if a.columnVisible(colID) == before {
		t.Fatalf("clicking XPI column chip did not toggle visibility (remained %v)", before)
	}
}
