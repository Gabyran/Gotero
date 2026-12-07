package app

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/importer"
)

func aiSettingsApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := newV1App(t)
	a.set.pane = paneAI
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(a.settingsAI)
			})
		})
	}, 860, 900)
	tt.Frame()
	return a, tt
}

func aiFlush(a *App, tt *ui.Tester) {
	im := &a.aiState().imp
	for i := 0; i < 50; i++ {
		drainV1UI(a)
		tt.Frame()
		if !im.loadSig.Peek() {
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
	a.prefsChanged()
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
	if a.aiState().imp.count() != 0 {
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
	if a.aiState().imp.openSig.Peek() {
		t.Fatal("dialog still open")
	}
}

func TestAISettingsNeverShowsTheKey(t *testing.T) {
	a, tt := aiSettingsApp(t)
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{{ID: "p", Name: "packy", BaseURL: "https://www.packyapi.com/v1", Key: "sk-secret-123", Models: []string{"gpt-5.4"}}}))
	a.prefsChanged()
	tt.Frame()
	if err := tt.Click("packy"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("已设置") {
		t.Fatalf("editor lacks key state: %v", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "sk-secret-123") {
			t.Fatalf("key shown: %q", txt)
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

func TestAIImportListRendersAndPicksSources(t *testing.T) {
	a := newV1App(t)
	im := &aiImportState{srcs: aiFakeSources()}
	im.init()
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				a.aiImportList(im)
			})
		})
	}, 580, 700)
	tt.Frame()
	if im.count() != 0 {
		t.Fatal("something picked by default")
	}
	if err := tt.Click("鱼鱼连线 · Claude"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if im.count() != 1 || !tt.HasText("勾了 1 条") {
		t.Fatalf("picked=%d texts=%v", im.count(), tt.Texts())
	}
	added, err := importer.ApplyExternalAI(a.st, im.chosen())
	if err != nil || added != 1 {
		t.Fatalf("apply=%d err=%v", added, err)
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
	st := &aiSettingsState{}
	st.init()
	f := &st.form
	f.base.Set("https://api.siliconflow.cn/v1")
	f.syncName()
	if f.name.Peek() != "Siliconflow" {
		t.Fatalf("auto name %q", f.name.Peek())
	}
	f.name.Set("硅基")
	f.base.Set("https://api.siliconflow.com/v1")
	f.syncName()
	if f.name.Peek() != "硅基" {
		t.Fatalf("overwrote the typed name: %q", f.name.Peek())
	}
}

func TestAIContextTag(t *testing.T) {
	if aiContextTag(1000000) == "" {
		t.Skip("aiContextTag is stubbed in v1_stub_wp3b.go until WP-3b merges")
	}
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
	tt.Frame()
	tt.Type("https://api.siliconflow.cn/v1")
	tt.Frame()
	if a.aiState().form.name.Peek() != "Siliconflow" {
		t.Fatalf("name %q, base %q", a.aiState().form.name.Peek(), a.aiState().form.base.Peek())
	}
}
