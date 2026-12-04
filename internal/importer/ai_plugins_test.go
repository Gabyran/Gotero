package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/aichat"
	"gotero/internal/store"
)

func TestOtherAIPluginsFoldIntoOneProviderList(t *testing.T) {
	all := map[string]any{
		ariaPrefix + "OPENAI_API_KEY":         "sk-aria",
		ariaPrefix + "OPENAI_BASE_URL":        "https://aria.example.com/v1",
		papersGPTPrefix + "usingPublisher":    "Claude",
		papersGPTPrefix + "usingAPIURL":       "https://api.anthropic.com/v1/messages",
		papersGPTPrefix + "usingAPIKEY":       "sk-pg",
		papersGPTPrefix + "usingModel":        "claude-sonnet-4",
		aiButlerPrefix + "provider":           "google",
		aiButlerPrefix + "geminiApiKey":       "g-key",
		aiButlerPrefix + "openaiCompatApiKey": "sk-aria",
		aiButlerPrefix + "openaiCompatApiUrl": "https://aria.example.com/v1/chat/completions",
		aiButlerPrefix + "openaiCompatModel":  "deepseek-chat",
		aiButlerPrefix + "llmEndpoints":       `[{"id":"e1","name":"本地","providerType":"ollama","apiUrl":"http://localhost:11434","apiKey":"","model":"qwen3","enabled":true},{"id":"e2","providerType":"openai-compat","apiUrl":"https://off.example.com/v1","apiKey":"k","model":"m","enabled":false}]`,
		aiSidebarPrefix + "presets":           `[{"id":"p1","label":"Mi Claude","provider":"anthropic","apiKey":"sk-sb","baseUrl":"","model":"claude-opus-4","models":["claude-opus-4","claude-haiku-4"]},{"id":"p2","provider":"openai","apiKey":"","baseUrl":"","model":"gpt-5"}]`,
		aiSidebarPrefix + "selectedPresetID":  "p1",
		translatePrefix + "secretObj":         `{"claude":"sk-trc","gemini":"g-tr","azuregpt":"az"}`,
	}
	c := collectMappedPrefs(all)
	ps := aichat.ParseProviders(c.byTarget[aichat.PrefProviders].Value)
	byID := map[string]aichat.Provider{}
	for _, p := range ps {
		byID[p.ID] = p
	}
	want := map[string]aichat.Protocol{
		"aisidebar-p1": aichat.ProtocolAnthropic, "aibutler-e1": aichat.ProtocolChat, "aibutler-google": aichat.ProtocolChat,
		"papersgpt": aichat.ProtocolAnthropic, "aibutler-openai-compat": aichat.ProtocolChat, "translate-claude": aichat.ProtocolAnthropic, "translate-gemini": aichat.ProtocolChat,
	}
	for id, proto := range want {
		p, ok := byID[id]
		if !ok || p.Protocol != proto {
			t.Errorf("%s = %+v (ok=%v)", id, p, ok)
		}
	}
	if _, ok := byID["aisidebar-p2"]; ok {
		t.Error("没密钥的预设不该搬")
	}
	if _, ok := byID["aibutler-e2"]; ok {
		t.Error("停用的接口不该搬")
	}
	if _, ok := byID["aria"]; ok {
		t.Error("跟 ARIA 同一个接口和密钥，应该合成一条")
	}
	if m := byID["aibutler-openai-compat"].Models; len(m) != 2 || m[1] != "gpt-4o" {
		t.Errorf("merged models = %v", m)
	}
	if g := byID["aibutler-google"]; g.BaseURL != geminiOpenAIBase || g.Models[0] != "gemini-2.5-pro" {
		t.Errorf("gemini = %+v", g)
	}
	if g := byID["translate-gemini"]; g.Models[0] != "gemini-2.5-flash-lite" {
		t.Errorf("translate gemini model = %v", g.Models)
	}
	if m := byID["aisidebar-p1"].Models; len(m) != 2 {
		t.Errorf("sidebar models = %v", m)
	}
	if c.byTarget[aichat.PrefDefault].Value != "aisidebar-p1/claude-opus-4" {
		t.Errorf("default = %q", c.byTarget[aichat.PrefDefault].Value)
	}
	if c.byTarget[aichat.PrefProviders].Plugin != familyAISidebar {
		t.Errorf("owner = %q", c.byTarget[aichat.PrefProviders].Plugin)
	}

	exts := []ProfileExtension{
		{ID: "aria@apex974.com", Name: "Aria"}, {ID: "papersgpt@papersgpt.com", Name: "PapersGPT"},
		{ID: "zotero-ai-butler@github.com", Name: "Zotero AI Butler"}, {ID: "zotero-ai-sidebar@local", Name: "Zotero AI Sidebar"},
		{ID: "zoterochatbot@foxmail.com", Name: "Zotero ChatGPT"},
	}
	for _, e := range exts {
		if ok, _ := classifyBuiltinPlugin(e.ID, e.Name); !ok {
			t.Errorf("%s 应当走内置", e.ID)
		}
	}
	var text strings.Builder
	for _, r := range buildReceipts(exts, c.prefs(), nil, c) {
		text.WriteString(r.ID + ":" + strings.Join(r.Carried, "|") + strings.Join(r.Dropped, "|") + strings.Join(r.Notes, "|") + "\n")
	}
	got := text.String()
	for _, secret := range []string{"sk-aria", "sk-pg", "g-key", "sk-sb", "sk-trc", "g-tr"} {
		if strings.Contains(got, secret) {
			t.Fatalf("回执漏了密钥 %q", secret)
		}
	}
	for _, w := range []string{"ARIA 把所有对话存成一条", ".papersgpt", "并进了 AI 问答，跟 zotero-ai-sidebar"} {
		if !strings.Contains(got, w) {
			t.Errorf("回执缺 %q:\n%s", w, got)
		}
	}
	if ok, _ := classifyBuiltinPlugin("variable@x.org", "Variable Names"); ok {
		t.Error("名字里带 aria 的无关插件不该算进来")
	}
}

func TestImportChatFilesFromAIButlerAndSidebar(t *testing.T) {
	zdir, prof := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(prof, "ai-butler-chat"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(prof, "ai-butler-chat", "threads.json"), []byte(`{"version":1,"items":{"42":{"activeThreadId":"t1","threads":[{"id":"t1","title":"方法","createdAt":1000,"updatedAt":2000,"messages":[{"role":"system","content":"x"},{"role":"user","content":"¿qué método?"},{"role":"assistant","content":"回归"}]},{"id":"t2","title":"空","createdAt":1,"updatedAt":1,"messages":[]}]},"bad":{"threads":[]}}}`), 0o644)
	os.WriteFile(filepath.Join(zdir, "zotero-ai-sidebar-chat-history.json"), []byte(`{"item:42":{"itemID":42,"updatedAt":"2026-11-01T00:00:00Z","activeConversationID":"c1","conversations":[{"id":"c1","title":"样本","createdAt":"2026-11-01T00:00:00Z","updatedAt":"2026-11-02T00:00:00Z","messages":[{"role":"user","content":"n?"},{"role":"assistant","content":"120"}]}]},"global":{"itemID":null,"updatedAt":"2026-11-03T00:00:00Z","messages":[{"role":"user","content":"hola"}]}}`), 0o644)

	db, err := store.Open(filepath.Join(t.TempDir(), "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	total, by := importAIConversations(db, nil, zdir, prof)
	if total != 3 || by[familyAIButler] != 1 || by[familyAISidebar] != 2 {
		t.Fatalf("total=%d by=%v", total, by)
	}
	convs, err := db.AIConversations(42)
	if err != nil || len(convs) != 2 {
		t.Fatalf("item 42 convs = %+v %v", convs, err)
	}
	for _, c := range convs {
		msgs, _ := db.AIMessages(c.ID)
		if len(msgs) != 2 {
			t.Fatalf("%s msgs = %+v", c.SourceKey, msgs)
		}
	}
	if again, _ := importAIConversations(db, nil, zdir, prof); again != 0 {
		t.Fatalf("再导一次不该重复：%d", again)
	}
	rs := withAIReceipt([]PluginReceipt{{ID: "zotero-ai-sidebar@local", Family: familyAISidebar}}, by)
	if !strings.Contains(strings.Join(rs[0].Carried, ""), "AI 对话 2 段") {
		t.Fatalf("receipt = %+v", rs[0])
	}
}
