//go:build mygo_v0_pending

package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/importer"
)

func aiSettingsApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := prefsTestApp(t)
	a.set.pane = paneAI
	tt := ui.NewTester(a.settingsView, 860, 900)
	tt.Frame()
	return a, tt
}

func aiFlush(a *App, tt *ui.Tester) {
	for i := 0; i < 50; i++ {
		trFlushUI(a)
		tt.Frame()
		if !a.aiSet.imp.loading {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func aiFakeSources() []importer.ExternalAISource {
	return []importer.ExternalAISource{
		{ID: "magpie", Name: "magpie", Offline: true, Providers: []aichat.Provider{{ID: "magpie", Name: "magpie 网关", BaseURL: "http://127.0.0.1:3425/v1", Key: "magpie", Models: []string{"gpt-5.4", "claude-opus-4"}}}},
		{ID: "cc-switch", Name: "CC Switch", Providers: []aichat.Provider{
			{ID: "ccswitch-claude-a", Name: "鱼鱼连线 · Claude", BaseURL: "https://app.yylx.io", Key: "x", Protocol: aichat.ProtocolAnthropic, Models: []string{"claude-sonnet-4.6"}},
			{ID: "ccswitch-codex-d", Name: "Axis · Codex", BaseURL: "https://axis.yoga/v1", Key: "x", Protocol: aichat.ProtocolResponses, Models: []string{"gpt-5.4"}},
		}, Skipped: []importer.ExternalAISkip{
			{Names: []string{"Claude Official", "OpenAI Official"}, Reason: "账号登录，没有密钥"},
			{Names: []string{"PackyCode（Codex）"}, Reason: "没写模型名"},
		}},
	}
}

func TestAISettingsImportMergesOnlyPicked(t *testing.T) {
	old := detectExternalAI
	detectExternalAI = aiFakeSources
	t.Cleanup(func() { detectExternalAI = old })
	a, tt := aiSettingsApp(t)
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{{ID: "mine", BaseURL: "https://api.deepseek.com/v1", Key: "k", Models: []string{"deepseek-chat"}}}))
	a.st.SetPref(aichat.PrefDefault, "mine/deepseek-chat")
	tt.Frame()
	if err := tt.Click("从其他工具导入…"); err != nil {
		t.Fatal(err)
	}
	aiFlush(a, tt)
	for _, want := range []string{"magpie 网关", "鱼鱼连线 · Claude", "Axis · Codex", "导不了的 · 3 条", "magpie 现在没开，账号登录的模型没列进来", "5 条，能导 2 条"} {
		if !tt.HasText(want) {
			t.Fatalf("dialog lacks %q: %v", want, tt.Texts())
		}
	}
	if a.aiSet.imp.count() != 0 {
		t.Fatal("something was picked by default")
	}
	if err := tt.Click("Axis · Codex"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("导入 1 条"); err != nil {
		t.Fatalf("%v: %v", err, tt.Texts())
	}
	tt.Frame()
	ps := aichat.ParseProviders(a.st.Pref(aichat.PrefProviders, ""))
	if len(ps) != 2 || ps[1].ID != "ccswitch-codex-d" {
		t.Fatalf("providers after import: %+v", ps)
	}
	if got := a.st.Pref(aichat.PrefDefault, ""); got != "mine/deepseek-chat" {
		t.Fatalf("default model changed to %q", got)
	}
	if a.aiSet.imp.open {
		t.Fatal("dialog still open")
	}
}

func TestAISettingsNeverShowsTheKey(t *testing.T) {
	a, tt := aiSettingsApp(t)
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{{ID: "p", Name: "packy", BaseURL: "https://www.packyapi.com/v1", Key: "sk-secret-123", Models: []string{"gpt-5.4"}}}))
	tt.Frame()
	if err := tt.Click("packy"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("已设置") {
		t.Fatalf("editor lacks key state: %v", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "sk-secret") {
			t.Fatalf("key shown: %q", s)
		}
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ps := aichat.ParseProviders(a.st.Pref(aichat.PrefProviders, "")); len(ps) != 0 {
		t.Fatalf("not deleted: %+v", ps)
	}
}

func TestMigrationOffersExternalAIBeforeReceipt(t *testing.T) {
	a := prefsTestApp(t)
	a.mig.result = &importer.Result{Items: 3, Receipts: []importer.PluginReceipt{{ID: "zotero-ocr", Name: "Zotero OCR", Route: importer.RouteBuiltin, Carried: []string{"语言：chi_sim"}}}}
	if !a.migOfferExternalAI(aiFakeSources()) {
		t.Fatal("nothing offered")
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			if a.mig.step == migStepAI {
				a.migrateAIView(c)
			} else {
				a.migrateDoneView(c)
			}
		})
	}, 580, 700)
	tt.Frame()
	if !tt.HasText("顺手导入模型配置？") || a.mig.rc.ai.count() != 0 {
		t.Fatalf("offer step: %v", tt.Texts())
	}
	if err := tt.Click("鱼鱼连线 · Claude"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("导入 1 条"); err != nil {
		t.Fatalf("%v: %v", err, tt.Texts())
	}
	tt.Frame()
	tt.Frame()
	if a.mig.step != migStepDone {
		t.Fatalf("step %d", a.mig.step)
	}
	for _, want := range []string{"迁移完成", "Gotero 自带", "原插件照跑", "用不上", "Zotero OCR", "插件和工具 · 2 个"} {
		if !tt.HasText(want) {
			t.Fatalf("receipt lacks %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("CC Switch"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("鱼鱼连线 · Claude  1 个模型") {
		t.Fatalf("receipt lacks the picked provider: %v", tt.Texts())
	}
	if ps := aichat.ParseProviders(a.st.Pref(aichat.PrefProviders, "")); len(ps) != 1 || ps[0].ID != "ccswitch-claude-a" {
		t.Fatalf("providers: %+v", ps)
	}
}

func TestAISettingsNamesServiceFromBaseURL(t *testing.T) {
	for base, want := range map[string]string{
		"https://api.siliconflow.cn/v1": "Siliconflow",
		"https://www.packyapi.com/v1":   "Packyapi",
		"https://chatapi.nloli.xyz":     "Nloli",
		"https://api.example.com.cn/v1": "Example",
		"http://127.0.0.1:11434/v1":     "127.0.0.1:11434",
		"api.deepseek.com":              "Deepseek",
	} {
		if got := aiNameFromBase(base); got != want {
			t.Errorf("%s: %q, want %q", base, got, want)
		}
	}
	f := aiSvcForm{base: "https://api.siliconflow.cn/v1"}
	f.syncName()
	if f.name != "Siliconflow" {
		t.Fatalf("auto name %q", f.name)
	}
	f.name = "硅基"
	f.base = "https://api.siliconflow.com/v1"
	f.syncName()
	if f.name != "硅基" {
		t.Fatalf("overwrote the typed name: %q", f.name)
	}
}

func TestAIContextTag(t *testing.T) {
	for n, want := range map[int]string{128000: "", 922000: "", 1000000: "1M", 1048576: "1M", 2000000: "2M", 1500000: "1.5M"} {
		if got := aiContextTag(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}

func TestAISettingsAddFillsNameAsYouType(t *testing.T) {
	a, tt := aiSettingsApp(t)
	if err := tt.Click("添加服务"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Type("https://api.siliconflow.cn/v1")
	settle(tt, 2)
	if a.aiSet.form.name != "Siliconflow" {
		t.Fatalf("name %q, base %q", a.aiSet.form.name, a.aiSet.form.base)
	}
}
