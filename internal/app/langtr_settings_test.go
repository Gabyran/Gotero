//go:build mygo_v0_pending

package app

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
)

type trTransport func(*http.Request) (*http.Response, error)

func (f trTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func trJSONResponse(body string) (*http.Response, error) {
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func trSettingsApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := testApp(t)
	a.set.pane = paneTranslate
	tt := ui.NewTester(a.settingsView, 760, 900)
	tt.Frame()
	return a, tt
}

func TestTranslateSettingsPaneRendersAllServices(t *testing.T) {
	a, tt := trSettingsApp(t)
	for _, want := range []string{
		"翻译",
		"选中一段文字就出译文，条目的标题和摘要也能一键翻。",
		"用哪家翻",
		"选中的文字只发给这一家",
		"翻译服务",
		"翻成",
		"原文语言自动识别",
		"选中文字后自动翻译",
	} {
		if !tt.HasText(want) {
			t.Fatalf("settings pane misses %q: %v", want, tt.Texts())
		}
	}
	if a.set.pane != panePlugins || a.set.plug != builtinPluginKey("translate") {
		t.Fatalf("pane = %d plug = %q", a.set.pane, a.set.plug)
	}
	for _, svc := range trServices {
		if err := a.st.SetPref(prefTrSvc, svc.Kind); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if len(svc.Fields) == 0 {
			if !tt.HasText(svc.Note) {
				t.Errorf("free service %s note missing: %v", svc.Name, tt.Texts())
			}
			continue
		}
		if !tt.HasText("试一下") {
			t.Errorf("service %s missing test button: %v", svc.Name, tt.Texts())
		}
		for _, f := range svc.Fields {
			want := f.Label
			if len(svc.Fields) == 1 {
				want = svc.Name + " " + f.Label
			}
			if !tt.HasText(want) {
				t.Errorf("service %s missing field %q: %v", svc.Name, want, tt.Texts())
			}
		}
	}
}

func TestTranslateSettingsSelectsServiceAndTarget(t *testing.T) {
	a, tt := trSettingsApp(t)
	if err := tt.Click("微软翻译"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for i := 0; i < 3; i++ {
		tt.Key(0, ui.KeyDown)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := a.st.Pref(prefTrSvc, ""); got != "baidu" {
		t.Fatalf("service pref = %q", got)
	}
	if err := tt.Click("简体中文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for i := 0; i < 3; i++ {
		tt.Key(0, ui.KeyDown)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := a.st.Pref(prefTrTo, ""); got != "es" {
		t.Fatalf("target pref = %q", got)
	}
}

func TestTranslateSettingsSavesKeysAndAutoToggle(t *testing.T) {
	a, tt := trSettingsApp(t)
	if err := tt.Click("微软翻译"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for i := 0; i < 3; i++ {
		tt.Key(0, ui.KeyDown)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if err := tt.Click("百度翻译 AppID"); err != nil {
		t.Fatalf("appid input: %v", err)
	}
	tt.Type("app-123")
	tt.Frame()
	if err := tt.Click("百度翻译 密钥"); err != nil {
		t.Fatalf("key input: %v", err)
	}
	tt.Type("secret-456")
	tt.Frame()
	if got := a.st.Pref(trPrefKey("baidu", "appid"), ""); got != "app-123" {
		t.Fatalf("appid = %q", got)
	}
	if got := a.st.Pref(trPrefKey("baidu", "key"), ""); got != "secret-456" {
		t.Fatalf("key = %q", got)
	}
	if err := tt.Click("选中文字后自动翻译"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.trAuto() {
		t.Fatal("auto translate pref not stored after label click")
	}
	if err := tt.Click("选中文字后自动翻译"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.trAuto() {
		t.Fatal("auto translate pref not cleared after second label click")
	}
}

func TestTranslateSettingsTestButtonUsesFakeService(t *testing.T) {
	a, tt := trSettingsApp(t)
	a.langtr.client = &http.Client{Transport: trTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/trans/vip/translate" {
			t.Errorf("unexpected request %s", r.URL)
		}
		return trJSONResponse(`{"from":"es","to":"zh","trans_result":[{"src":"Hola","dst":"你好吗？"}]}`)
	})}
	if err := tt.Click("微软翻译"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for i := 0; i < 3; i++ {
		tt.Key(0, ui.KeyDown)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if err := tt.Click("百度翻译 AppID"); err != nil {
		t.Fatal(err)
	}
	tt.Type("app-123")
	tt.Frame()
	if err := tt.Click("百度翻译 密钥"); err != nil {
		t.Fatal(err)
	}
	tt.Type("secret-456")
	tt.Frame()
	if err := tt.Click("测试百度翻译"); err != nil {
		t.Fatalf("test button: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		trFlushUI(a)
		tt.Frame()
		if tt.HasText("连上了，译文：你好吗？") {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("test message never shown: %v", tt.Texts())
}

func trFlushUI(a *App) {
	a.imp.mu.Lock()
	q := a.imp.queue
	a.imp.queue = nil
	a.imp.mu.Unlock()
	for _, f := range q {
		f()
	}
}

func TestTranslateSettingsImportsMagpieAndTranslates(t *testing.T) {
	old := detectExternalAI
	detectExternalAI = aiFakeSources
	t.Cleanup(func() { detectExternalAI = old })

	a, tt := trSettingsApp(t)
	if err := a.st.SetPref(prefTrSvc, "ai"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if err := tt.Click("从 magpie / CC Switch 导入…"); err != nil {
		t.Fatalf("import button: %v (texts=%v)", err, tt.Texts())
	}
	aiFlush(a, tt)
	if err := tt.Click("magpie 网关"); err != nil {
		t.Fatalf("pick magpie: %v", err)
	}
	tt.Frame()
	if err := tt.Click("导入 1 条"); err != nil {
		t.Fatalf("confirm import: %v", err)
	}
	tt.Frame()

	if got := a.st.Pref(prefTrAIModel, ""); got != "magpie/gpt-5.4" {
		t.Fatalf("prefTrAIModel = %q, want magpie/gpt-5.4", got)
	}

	var gotPath, gotAuth string
	a.langtr.client = &http.Client{Transport: trTransport(func(r *http.Request) (*http.Response, error) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		return trJSONResponse(`{"choices":[{"message":{"content":"你好，最近怎么样？"}}]}`)
	})}

	res, err := a.trTranslate(context.Background(), trTestText, false)
	if err != nil {
		t.Fatalf("trTranslate with magpie: %v", err)
	}
	if res.Text != "你好，最近怎么样？" || res.Service != "magpie 网关" {
		t.Fatalf("res = %+v", res)
	}
	if gotPath != "/v1/chat/completions" || gotAuth != "Bearer magpie" {
		t.Fatalf("magpie request path=%q auth=%q", gotPath, gotAuth)
	}
	if !tt.HasText("gpt-5.4") || !tt.HasText("从其他工具导入…") {
		t.Fatalf("expected model chip and header import button: %v", tt.Texts())
	}
}

func TestTranslateAIProtocolsForCCSwitch(t *testing.T) {
	tests := []struct {
		name      string
		provider  aichat.Provider
		wantPath  string
		wantHead  string
		wantVal   string
		respBody  string
		wantText  string
		wantTitle string
	}{
		{
			name:      "CC Switch Claude (Anthropic)",
			provider:  aichat.Provider{ID: "ccswitch-claude-a", Name: "鱼鱼连线 · Claude", BaseURL: "https://app.yylx.io", Key: "k-anth", Protocol: aichat.ProtocolAnthropic, Models: []string{"claude-sonnet-4.6"}},
			wantPath:  "/v1/messages",
			wantHead:  "x-api-key",
			wantVal:   "k-anth",
			respBody:  `{"type":"message","content":[{"type":"text","text":"你好世界"}]}`,
			wantText:  "你好世界",
			wantTitle: "鱼鱼连线 · Claude",
		},
		{
			name:      "CC Switch Codex (Responses)",
			provider:  aichat.Provider{ID: "ccswitch-codex-d", Name: "Axis · Codex", BaseURL: "https://axis.yoga/v1", Key: "k-resp", Protocol: aichat.ProtocolResponses, Models: []string{"gpt-5.4"}},
			wantPath:  "/v1/responses",
			wantHead:  "Authorization",
			wantVal:   "Bearer k-resp",
			respBody:  `{"output_text":"你好世界"}`,
			wantText:  "你好世界",
			wantTitle: "Axis · Codex",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			_ = a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{tc.provider}))
			_ = a.st.SetPref(prefTrSvc, "ai")
			_ = a.st.SetPref(prefTrAIModel, aichat.Selection(tc.provider.ID, tc.provider.Models[0]))

			var gotPath, gotHeader string
			a.langtr.client = &http.Client{Transport: trTransport(func(r *http.Request) (*http.Response, error) {
				gotPath = r.URL.Path
				gotHeader = r.Header.Get(tc.wantHead)
				return trJSONResponse(tc.respBody)
			})}

			res, err := a.trTranslate(context.Background(), "Hello world", false)
			if err != nil {
				t.Fatalf("trTranslate: %v", err)
			}
			if res.Text != tc.wantText {
				t.Fatalf("Text = %q, want %q", res.Text, tc.wantText)
			}
			if res.Service != tc.wantTitle {
				t.Fatalf("Service = %q, want %q", res.Service, tc.wantTitle)
			}
			if gotPath != tc.wantPath || gotHeader != tc.wantVal {
				t.Fatalf("request path=%q %s=%q, want path=%q val=%q", gotPath, tc.wantHead, gotHeader, tc.wantPath, tc.wantVal)
			}
		})
	}
}


