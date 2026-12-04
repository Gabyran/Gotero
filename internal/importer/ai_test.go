package importer

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"

	"gotero/internal/aichat"
	"gotero/internal/store"
)

func execSQL(t *testing.T, path string, stmts ...string) {
	t.Helper()
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{BusyTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range stmts {
		if _, err := db.Execute(context.Background(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func addLLMTables(t *testing.T, zoteroDir string) {
	t.Helper()
	execSQL(t, filepath.Join(zoteroDir, "zotero.sqlite"),
		`CREATE TABLE llm_for_zotero_paper_conversations (conversation_key INTEGER PRIMARY KEY, library_id INTEGER, paper_item_id INTEGER NOT NULL, created_at INTEGER, title TEXT, first_user_title TEXT, last_activity_at INTEGER)`,
		`CREATE TABLE llm_for_zotero_global_conversations (conversation_key INTEGER PRIMARY KEY, library_id INTEGER, created_at INTEGER, title TEXT, first_user_title TEXT, last_activity_at INTEGER)`,
		`CREATE TABLE llm_for_zotero_chat_messages (id INTEGER PRIMARY KEY AUTOINCREMENT, conversation_key INTEGER NOT NULL, role TEXT, text TEXT, timestamp INTEGER, selected_text TEXT, model_name TEXT)`,
		`INSERT INTO llm_for_zotero_paper_conversations VALUES (10, 1, 1, 1000, '', '这篇讲什么', 2000), (11, 1, 1, 3000, '空的', '', 3000)`,
		`INSERT INTO llm_for_zotero_global_conversations VALUES (20, 1, 4000, '随便聊', '', 5000)`,
		`INSERT INTO llm_for_zotero_chat_messages(conversation_key, role, text, timestamp, selected_text, model_name) VALUES
			(10, 'user', '这篇讲什么', 1100, '  一段原文  ', ''),
			(10, 'assistant', '讲的是……', 1200, '', 'gpt-5.4'),
			(20, 'user', '你好', 4100, '', ''),
			(99, 'user', '孤儿消息', 9000, '', '')`,
	)
}

func TestMigrateImportsLLMConversationsAndKeepsGoteroOnes(t *testing.T) {
	zoteroDir := fakeZotero(t)
	addLLMTables(t, zoteroDir)
	before := snapshotDir(t, zoteroDir)

	dst := filepath.Join(t.TempDir(), "gotero")
	res, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: zoteroDir, DataDir: dst, Replace: true})
	if err != nil {
		t.Fatal(err)
	}
	assertSnapshotUnchanged(t, "zoteroDir", before, snapshotDir(t, zoteroDir))
	if res.ImportedAIConvs != 2 {
		t.Fatalf("ImportedAIConvs = %d", res.ImportedAIConvs)
	}

	db, err := store.Open(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	paper, err := db.AIConversations(1)
	if err != nil || len(paper) != 1 {
		t.Fatalf("paper convs = %+v, %v", paper, err)
	}
	if paper[0].Title != "这篇讲什么" || paper[0].Source != llmConversationSource || paper[0].SourceKey != "paper:10" {
		t.Fatalf("paper conv = %+v", paper[0])
	}
	msgs, err := db.AIMessages(paper[0].ID)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("msgs = %+v, %v", msgs, err)
	}
	if msgs[0].Quote != "一段原文" || msgs[1].Model != "gpt-5.4" || msgs[1].Role != "assistant" {
		t.Fatalf("msgs = %+v", msgs)
	}
	if _, err := db.AddAIMessage(store.AIMessage{Conv: paper[0].ID, Role: "user", Text: "在 Gotero 里追问"}); err != nil {
		t.Fatal(err)
	}
	mine, err := db.NewAIConversation(1, "Gotero 新开的")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddAIMessage(store.AIMessage{Conv: mine, Role: "user", Text: "hola"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	res2, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: zoteroDir, DataDir: dst, Replace: true})
	if err != nil {
		t.Fatal(err)
	}
	if res2.PreservedAIConvs != 3 {
		t.Fatalf("PreservedAIConvs = %d", res2.PreservedAIConvs)
	}
	db, err = store.Open(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	paper, err = db.AIConversations(1)
	if err != nil || len(paper) != 2 {
		t.Fatalf("再迁一次后文献 1 的对话 = %+v, %v", paper, err)
	}
	total := 0
	for _, c := range paper {
		m, err := db.AIMessages(c.ID)
		if err != nil {
			t.Fatal(err)
		}
		total += len(m)
		if c.SourceKey == "paper:10" && len(m) != 3 {
			t.Fatalf("Gotero 里追问的那句丢了或重复了：%+v", m)
		}
	}
	if total != 4 {
		t.Fatalf("messages total = %d", total)
	}
	all, err := db.AllAIConversations()
	if err != nil || len(all) != 3 {
		t.Fatalf("all convs = %d, %v", len(all), err)
	}
}

func aiTestPrefs() map[string]any {
	return map[string]any{
		llmPrefPrefix + "modelProviderGroups": `[
			{"id":"g1","apiBase":"https://chat.example.com/v1","apiKey":"sk-one","providerProtocol":"openai_chat_compat","models":[{"id":"m1","model":"gemini-3-flash","temperature":0.4}]},
			{"id":"g2","apiBase":"https://resp.example.com/v1","apiKey":"sk-two","providerProtocol":"responses_api","models":[{"id":"m2","model":"gpt-5.4"}]},
			{"id":"g3","apiBase":"","apiKey":"","models":[{"id":"m3","model":""}]}
		]`,
		llmPrefPrefix + "lastUsedModelEntryId": "m2",
		llmPrefPrefix + "mineruEnabled":        true,
		llmPrefPrefix + "embeddingModel":       "text-embedding-3-small",
		gptPrefPrefix + "api":                  "https://gpt.example.com",
		gptPrefPrefix + "secretKey":            "sk-gpt",
		gptPrefPrefix + "model":                "gpt-3.5-turbo-16k",
		gptPrefPrefix + "temperature":          "0.3",
	}
}

func TestExtractAIPrefsRelaysProvidersWithoutLeakingKeys(t *testing.T) {
	c := collectMappedPrefs(aiTestPrefs())
	var providersPref, modelPref *RelayedPref
	for _, p := range c.prefs() {
		p := p
		switch p.TargetKey {
		case aichat.PrefProviders:
			providersPref = &p
		case aichat.PrefDefault:
			modelPref = &p
		}
	}
	if providersPref == nil || modelPref == nil {
		t.Fatal("没接力 AI 模型配置")
	}
	if !providersPref.Secret {
		t.Fatal("模型配置里有密钥，必须标成 Secret")
	}
	ps := aichat.ParseProviders(providersPref.Value)
	if len(ps) != 3 {
		t.Fatalf("providers = %d", len(ps))
	}
	if ps[0].Protocol != aichat.ProtocolChat || ps[1].Protocol != aichat.ProtocolResponses || ps[0].Temperature != 0.4 {
		t.Fatalf("providers = %+v", ps)
	}
	if ps[2].ID != "zoterogpt" || ps[2].BaseURL != "https://gpt.example.com/v1" || ps[2].Temperature != 0.3 || ps[2].Key != "sk-gpt" {
		t.Fatalf("awesome gpt = %+v", ps[2])
	}
	if modelPref.Value != "llm-g2/gpt-5.4" {
		t.Fatalf("default model = %q", modelPref.Value)
	}
	if _, model, ok := aichat.Resolve(ps, modelPref.Value); !ok || model != "gpt-5.4" {
		t.Fatalf("resolve = %q %v", model, ok)
	}

	exts := []ProfileExtension{
		{ID: "zotero-llm@github.com.yilewang", Name: "LLM for Zotero", Builtin: true},
		{ID: "zoterogpt@polygon.org", Name: "Awesome GPT", Builtin: true},
	}
	rs := buildReceipts(exts, c.prefs(), nil, c)
	rs = withAIReceipt(rs, map[string]int{familyLLM: 6})
	var text strings.Builder
	for _, r := range rs {
		text.WriteString(strings.Join(r.Carried, "\n") + strings.Join(r.Dropped, "\n") + strings.Join(r.Notes, "\n") + r.Reason)
	}
	got := text.String()
	for _, secret := range []string{"sk-one", "sk-two", "sk-gpt"} {
		if strings.Contains(got, secret) {
			t.Fatalf("回执里出现了密钥 %q", secret)
		}
	}
	for _, want := range []string{"AI 问答模型配置 3 组", "AI 对话 6 段", "MinerU", "向量检索", "并进了 AI 问答"} {
		if !strings.Contains(got, want) {
			t.Errorf("回执缺 %q：%s", want, got)
		}
	}
}

func TestAwesomeGPTAloneIsBuiltin(t *testing.T) {
	for _, ext := range [][2]string{{"zotero-llm@github.com.yilewang", "LLM for Zotero"}, {"zoterogpt@polygon.org", "Awesome GPT"}} {
		if ok, reason := classifyBuiltinPlugin(ext[0], ext[1]); !ok || reason == "" {
			t.Fatalf("%s 应当走内置", ext[1])
		}
	}
	all := aiTestPrefs()
	for k := range all {
		if strings.HasPrefix(k, llmPrefPrefix) {
			delete(all, k)
		}
	}
	c := collectMappedPrefs(all)
	ps := aichat.ParseProviders(c.byTarget[aichat.PrefProviders].Value)
	if len(ps) != 1 || c.byTarget[aichat.PrefProviders].Plugin != familyGPT {
		t.Fatalf("只装了 Awesome GPT 时 = %+v", c.byTarget[aichat.PrefProviders])
	}
	if c.byTarget[aichat.PrefDefault].Value != "zoterogpt/gpt-3.5-turbo-16k" {
		t.Fatalf("default = %q", c.byTarget[aichat.PrefDefault].Value)
	}
	if c.bits[familyLLM] != nil {
		t.Fatalf("没装 LLM for Zotero 时不该报它的缺项：%+v", c.bits[familyLLM])
	}
}

func TestTranslateChatGPTJoinsAIProvidersAndDedupes(t *testing.T) {
	all := aiTestPrefs()
	all[translatePrefix+"secretObj"] = `{"chatgpt":"sk-tr","deepl":""}`
	all[translatePrefix+"chatGPT.endPoint"] = "https://tr.example.org/v1/chat/completions"
	all[translatePrefix+"chatGPT.temperature"] = "0.2"
	c := collectMappedPrefs(all)
	ps := aichat.ParseProviders(c.byTarget[aichat.PrefProviders].Value)
	if len(ps) != 4 {
		t.Fatalf("providers = %+v", ps)
	}
	tr := ps[3]
	if tr.ID != "translate-openai" || tr.Key != "sk-tr" || tr.Models[0] != translateDefaultModel || tr.Temperature != 0.2 || !strings.HasPrefix(tr.Name, "Translate · tr.example.org") {
		t.Fatalf("translate provider = %+v", tr)
	}
	if c.byTarget[aichat.PrefProviders].Plugin != familyLLM {
		t.Fatalf("owner = %q", c.byTarget[aichat.PrefProviders].Plugin)
	}
	if b := c.bits[familyTranslate]; b == nil || !strings.Contains(strings.Join(b.notes, ""), "AI 问答") {
		t.Fatalf("translate notes = %+v", b)
	}

	all[translatePrefix+"secretObj"] = `{"chatgpt":"sk-gpt"}`
	all[translatePrefix+"chatGPT.endPoint"] = "https://gpt.example.com/v1/chat/completions"
	all[translatePrefix+"chatGPT.model"] = "gpt-4o"
	ps = aichat.ParseProviders(collectMappedPrefs(all).byTarget[aichat.PrefProviders].Value)
	if len(ps) != 3 || len(ps[2].Models) != 2 || ps[2].Models[1] != "gpt-4o" {
		t.Fatalf("同一个接口和密钥应当合成一条：%+v", ps)
	}
}
