package app

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
)

func setIssue171Field(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	if err := tt.Focus(label); err != nil {
		t.Fatalf("focus %q: %v (%v)", label, err, tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Type(value)
	tt.Frame()
}

func TestAIMarkdownRendersIssue171FormulasWithoutRawBrackets(t *testing.T) {
	a := newV1App(t)
	src := "设竖直方向为 \\(z\\)，初始远处水面为 \\(z=0\\)，轴对称气液界面局部写为\n\n\\[\nr=a(z,t).\n\\]\n\n另见 $\\frac{\\alpha_1 + \\beta^2}{2}$ 与\n\n$$\nE = mc^2\n$$"
	var copied string
	body := parseAIMarkdown(src)
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.Column().Style(s.Width(420), s.Padding(spaceInset), s.Background(s.Palette.Surface)).Children(func() {
				(&aiMarkdown{
					key:    "issue171",
					size:   14,
					line:   23,
					gap:    10,
					onCopy: func(txt string) { copied = txt },
				}).render(body)
			})
		})
	}, 460, 420)
	tt.Frame()

	texts := tt.Texts()
	joined := strings.Join(texts, "\n")
	for _, bad := range []string{"(z)", "(z=0)", "复制代码", "\\frac"} {
		if strings.Contains(joined, bad) {
			t.Fatalf("rendered raw or broken formula artifact %q in %v", bad, texts)
		}
	}
	for _, tok := range texts {
		trimmed := strings.TrimSpace(tok)
		if trimmed == "[" || trimmed == "]" {
			t.Fatalf("rendered stray bracket line %q in %v", trimmed, texts)
		}
	}
	for _, want := range []string{"设竖直方向为", "r=a(z,t).", "α₁", "β²", "E = mc²"} {
		if !tt.HasText(want) {
			t.Fatalf("missing rendered formula content %q in %v", want, texts)
		}
	}
	if err := tt.Click("r=a(z,t)."); err != nil {
		t.Fatalf("click block math: %v (%v)", err, texts)
	}
	if copied != "r=a(z,t)." {
		t.Fatalf("copied latex = %q, want %q", copied, "r=a(z,t).")
	}
}

func TestAIReaderUsesReadingSettingsAndQuickPrompts(t *testing.T) {
	a, tt := aiReaderApp(t)
	var seen []string
	srv := aiFakeServer(t, "结论见 \\(r=a(z,t)\\) [p.2]。", &seen)
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{
		{ID: "t", Name: "测试服务", BaseURL: srv.URL + "/v1", Key: "k", Models: []string{"gpt-test"}, Temperature: 0.25},
	}))
	a.st.SetPref(aichat.PrefDefault, "t/gpt-test")
	a.st.SetPref(aichat.PrefSystemPrompt, "回答请先列出物理假设。")
	a.st.SetPref(aichat.PrefLanguage, "en")
	a.st.SetPref(aichat.PrefFollowUps, "false")
	a.st.SetPref(aichat.PrefPrompts, aichat.EncodeQuickPrompts([]aichat.QuickPrompt{
		{ID: "sum", Name: "总结全文", Content: "请总结这篇论文的核心贡献"},
		{ID: "eq", Name: "解释公式", Content: "逐项解释主要控制方程"},
	}))
	r := a.tabs().cur.r
	r.aiState().bump()
	tt.Frame()

	if !tt.HasText("总结全文") || !tt.HasText("解释公式") {
		t.Fatalf("fresh view missing custom quick prompts: %v", tt.Texts())
	}
	if err := tt.Click("总结全文"); err != nil {
		t.Fatal(err)
	}
	aiWaitFor(t, a, tt, "结论见")

	joined := strings.Join(seen, "\n")
	if !strings.Contains(joined, "回答请先列出物理假设。") {
		t.Fatalf("system prompt not sent: %s", joined)
	}
	if !strings.Contains(joined, "English") {
		t.Fatalf("language setting not sent: %s", joined)
	}
	if strings.Contains(joined, "【追问】") {
		t.Fatalf("follow-up prompt sent despite ai.followUps=false: %s", joined)
	}
	if !strings.Contains(joined, "请总结这篇论文的核心贡献") {
		t.Fatalf("quick prompt content not sent: %s", joined)
	}
	if !tt.HasText("r=a(z,t)") || tt.HasText("(r=a(z,t))") {
		t.Fatalf("reader reply math broken: %v", tt.Texts())
	}
}

func TestAISettingsEditsReadingPrefsTemperatureAndQuickPrompts(t *testing.T) {
	a, tt := aiSettingsApp(t)
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{
		{ID: "p1", Name: "packy", BaseURL: "https://api.example.com/v1", Key: "sk-1", Models: []string{"gpt-5.4"}, Temperature: 0.3},
	}))
	a.prefsChanged()
	tt.Frame()

	for _, want := range []string{"阅读与回答", "回答语言", "正文上限", "生成追问建议", "系统提示词", "快捷指令"} {
		if !tt.HasText(want) {
			t.Fatalf("AI settings missing %q: %v", want, tt.Texts())
		}
	}

	if err := tt.Click("packy"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("温度") {
		t.Fatalf("provider editor missing 温度: %v", tt.Texts())
	}
	setIssue171Field(t, tt, "温度", "0.7")
	ps := aichat.ParseProviders(a.st.Pref(aichat.PrefProviders, ""))
	if len(ps) != 1 || ps[0].Temperature != 0.7 {
		t.Fatalf("saved temperature = %+v", ps)
	}

	setIssue171Field(t, tt, "系统提示词", "公式推导务必完整。")
	if got := a.st.Pref(aichat.PrefSystemPrompt, ""); got != "公式推导务必完整。" {
		t.Fatalf("PrefSystemPrompt = %q", got)
	}

	if err := tt.Click("添加快捷指令"); err != nil {
		t.Fatalf("click add prompt: %v", err)
	}
	tt.Frame()
	setIssue171Field(t, tt, "指令名称", "推导公式")
	setIssue171Field(t, tt, "指令内容", "把关键公式按步骤推导一遍")
	if err := tt.Click("保存指令"); err != nil {
		t.Fatalf("save prompt: %v", err)
	}
	tt.Frame()
	qps := aichat.ParseQuickPrompts(a.st.Pref(aichat.PrefPrompts, ""))
	found := false
	for _, qp := range qps {
		if qp.Name == "推导公式" && qp.Content == "把关键公式按步骤推导一遍" {
			found = true
		}
	}
	if !found {
		t.Fatalf("saved quick prompts = %+v", qps)
	}
}
