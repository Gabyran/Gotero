package aichat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStreamChatCompletions(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer sk-x" {
			t.Errorf("path=%s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"样本\"}}]}\n\n: keep-alive\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"120 人\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	p := Provider{ID: "a", BaseURL: srv.URL + "/v1", Key: "sk-x", Models: []string{"m"}, Temperature: 0.3}
	var deltas []string
	text, err := Stream(context.Background(), srv.Client(), p, "m", []Message{{Role: "system", Content: "s"}, {Role: "user", Content: "q"}}, func(s string) { deltas = append(deltas, s) })
	if err != nil || text != "样本120 人" || len(deltas) != 2 {
		t.Fatalf("text=%q deltas=%v err=%v", text, deltas, err)
	}
	if got["model"] != "m" || got["stream"] != true || got["temperature"] != 0.3 {
		t.Fatalf("body = %v", got)
	}
}

func TestStreamResponsesAPI(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			t.Errorf("path=%s", r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"Hola\"}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\"}\n\n")
	}))
	defer srv.Close()
	p := Provider{ID: "b", BaseURL: srv.URL + "/v1", Protocol: ProtocolResponses, Models: []string{"gpt-5.4"}}
	text, err := Stream(context.Background(), srv.Client(), p, "gpt-5.4", []Message{{Role: "system", Content: "s"}, {Role: "user", Content: "q"}}, nil)
	if err != nil || text != "Hola" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	if got["instructions"] != "s" || len(got["input"].([]any)) != 1 {
		t.Fatalf("body = %v", got)
	}
}

func TestStreamErrorsAndPlainJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad/chat/completions":
			w.WriteHeader(http.StatusUnauthorized)
		case "/plain/chat/completions":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"choices":[{"message":{"content":"entero"}}]}`)
		}
	}))
	defer srv.Close()
	_, err := Stream(context.Background(), srv.Client(), Provider{ID: "x", BaseURL: srv.URL + "/bad", Models: []string{"m"}}, "m", nil, nil)
	var e *Error
	if !errors.As(err, &e) || e.Kind != ErrAuth {
		t.Fatalf("err = %v", err)
	}
	text, err := Stream(context.Background(), srv.Client(), Provider{ID: "x", BaseURL: srv.URL + "/plain", Models: []string{"m"}}, "m", nil, nil)
	if err != nil || text != "entero" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	if _, err := Stream(context.Background(), nil, Provider{}, "", nil, nil); !errors.As(err, &e) || e.Kind != ErrConfig {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveAndParse(t *testing.T) {
	ps := ParseProviders(`[{"id":"a","baseURL":"","models":["x"]},{"id":"b","baseURL":"https://h/v1","models":["m1","m2"],"protocol":"weird"},{"baseURL":"https://n/v1","models":["z"]}]`)
	if len(ps) != 2 || ps[1].Protocol != ProtocolChat {
		t.Fatalf("ps = %+v", ps)
	}
	if p, m, ok := Resolve(ps, "b/m2"); !ok || p.ID != "b" || m != "m2" {
		t.Fatalf("resolve = %v %v %v", p.ID, m, ok)
	}
	if p, m, ok := Resolve(ps, "a/x"); !ok || p.ID != "b" || m != "m1" {
		t.Fatalf("不可用的要跳到下一个可用的：%v %v %v", p.ID, m, ok)
	}
}

func TestBuildMessages(t *testing.T) {
	msgs := BuildMessages(Paper{Title: "T", FullText: strings.Repeat("字", 50)}, []Turn{
		{Role: "user", Text: "这句什么意思", Quote: "línea uno\nlínea dos"},
		{Role: "assistant", Text: ""},
		{Role: "assistant", Text: "意思是"},
	}, 10)
	if len(msgs) != 3 || msgs[0].Role != "system" {
		t.Fatalf("msgs = %+v", msgs)
	}
	if !strings.Contains(msgs[1].Content, "后面截掉了") || strings.Count(msgs[1].Content[strings.Index(msgs[1].Content, "正文："):], "字") != 10 {
		t.Fatalf("paper = %q", msgs[1].Content)
	}
	if !strings.HasSuffix(msgs[1].Content, "\n\n> línea uno\n> línea dos\n\n这句什么意思") {
		t.Fatalf("user = %q", msgs[1].Content)
	}
	if !strings.Contains(BuildMessages(Paper{Title: "T"}, []Turn{{Role: "user", Text: "q"}}, 0)[1].Content, "还没有可用的正文") {
		t.Fatal("没正文要说明")
	}
}

func TestErrorHintsNameTheHost(t *testing.T) {
	e := &Error{Kind: ErrAuth, Status: 401}
	if e.Error() != "密钥不对或没有权限" || !strings.Contains(e.Hint("www.packyapi.com"), "www.packyapi.com 拒绝了这个密钥（401）") {
		t.Fatalf("auth = %q / %q", e.Error(), e.Hint("www.packyapi.com"))
	}
	if s := (&Error{Kind: ErrStatus, Status: 502}).Error(); s != "服务出错了（502）" {
		t.Fatalf("status = %q", s)
	}
}

func TestBuildMessagesIncludesAnnotationsOnlyWhenGiven(t *testing.T) {
	p := Paper{Title: "T", FullText: "body", Annotations: []Annotation{{Page: "3", Text: "a\n  key   line", Comment: "重要"}, {}}}
	sent := BuildMessages(p, []Turn{{Role: "user", Text: "q"}}, 0)[1].Content
	if !strings.Contains(sent, "- 第 3 页 「a key line」 批：重要") {
		t.Fatalf("paper = %q", sent)
	}
	p.Annotations = nil
	if strings.Contains(BuildMessages(p, []Turn{{Role: "user", Text: "q"}}, 0)[1].Content, "读者的批注") {
		t.Fatal("关掉批注后不该带上")
	}
}

func TestStreamAnthropicMessages(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != "sk-ant" || r.Header.Get("anthropic-version") == "" || r.Header.Get("Authorization") != "Bearer sk-ant" {
			t.Errorf("path=%s headers=%v", r.URL.Path, r.Header)
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Buenas\"}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\" tardes\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer srv.Close()
	for _, base := range []string{srv.URL, srv.URL + "/v1", srv.URL + "/v1/messages"} {
		p := Provider{ID: "c", BaseURL: base, Key: "sk-ant", Protocol: ProtocolAnthropic, Models: []string{"claude-x"}}
		text, err := Stream(context.Background(), srv.Client(), p, "claude-x", []Message{{Role: "system", Content: "s"}, {Role: "user", Content: "q"}}, nil)
		if err != nil || text != "Buenas tardes" {
			t.Fatalf("%s: text=%q err=%v", base, text, err)
		}
	}
	if got["system"] != "s" || got["max_tokens"] == nil || len(got["messages"].([]any)) != 1 {
		t.Fatalf("body = %v", got)
	}
	if ps := ParseProviders(EncodeProviders([]Provider{{ID: "c", Protocol: ProtocolAnthropic}})); ps[0].Protocol != ProtocolAnthropic {
		t.Fatalf("protocol lost: %+v", ps)
	}
}

func TestContextOfReadsCachedCatalog(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "models.json"), []byte(`{"a":{"models":{"gpt-5.4":{"limit":{"context":1050000}},"tiny":{"limit":{"context":8000}}}},"b":{"models":{"openai/gpt-5.4":{"limit":{"context":1050000,"input":922000}}}}}`), 0o644)
	old := catalogPaths
	catalogPaths = func() []string { return []string{filepath.Join(dir, "models.json")} }
	catMu.Lock()
	catState, catWindows = 0, nil
	catMu.Unlock()
	t.Cleanup(func() {
		catalogPaths = old
		catMu.Lock()
		catState, catWindows = 0, nil
		catMu.Unlock()
	})
	done := make(chan struct{})
	if ContextOf("gpt-5.4", func() { close(done) }) != 0 {
		t.Fatal("answered before loading")
	}
	<-done
	if got := ContextOf("vendor/GPT-5.4", nil); got != 922000 {
		t.Fatalf("gpt-5.4 = %d", got)
	}
	if got := ContextOf("tiny:free", nil); got != 8000 {
		t.Fatalf("tiny = %d", got)
	}
	if ContextOf("nope", nil) != 0 {
		t.Fatal("unknown model has a size")
	}
}

func TestBuildMessagesWithOptionsAppliesPromptLanguageBudgetAndFollowUps(t *testing.T) {
	paper := Paper{
		Title:    "Drop Impact",
		FullText: strings.Repeat("水滴撞击界面动力学", 30),
	}
	msgs := BuildMessagesWithOptions(paper, []Turn{{Role: "user", Text: "推导界面方程"}}, PromptOptions{
		TextBudget:   20,
		SystemPrompt: "推导公式时写出每一步假设。",
		Language:     "en",
		NoFollowUps:  true,
	})
	if len(msgs) != 2 || msgs[0].Role != "system" {
		t.Fatalf("msgs = %+v", msgs)
	}
	sys := msgs[0].Content
	if !strings.Contains(sys, "推导公式时写出每一步假设。") {
		t.Fatalf("missing custom system prompt: %q", sys)
	}
	if !strings.Contains(sys, "English") {
		t.Fatalf("missing language directive: %q", sys)
	}
	if strings.Contains(sys, followUpMarker) {
		t.Fatalf("follow-up prompt should be omitted when NoFollowUps is true: %q", sys)
	}
	if !strings.Contains(msgs[1].Content, "正文太长，后面截掉了") {
		t.Fatalf("budget was not applied: %q", msgs[1].Content)
	}

	withFollow := BuildMessagesWithOptions(paper, []Turn{{Role: "user", Text: "hi"}}, PromptOptions{Language: "zh-CN"})
	if !strings.Contains(withFollow[0].Content, followUpMarker) || !strings.Contains(withFollow[0].Content, "简体中文") {
		t.Fatalf("system prompt = %q", withFollow[0].Content)
	}
}

func TestQuickPromptsRoundTripAndDefaults(t *testing.T) {
	defs := DefaultQuickPrompts()
	if len(defs) != 3 {
		t.Fatalf("defaults = %+v", defs)
	}
	if got := EffectiveQuickPrompts(""); len(got) != 3 || got[0].Name != defs[0].Name {
		t.Fatalf("effective default = %+v", got)
	}
	encoded := EncodeQuickPrompts([]QuickPrompt{
		{ID: "sum", Name: "总结全文", Content: "请用三点总结核心贡献"},
		{ID: "bad", Name: "   ", Content: "   "},
		{Name: "公式推导", Content: "逐行解释主要公式"},
	})
	parsed := ParseQuickPrompts(encoded)
	if len(parsed) != 2 || parsed[0].Name != "总结全文" || parsed[0].Content != "请用三点总结核心贡献" || parsed[1].Name != "公式推导" || parsed[1].ID == "" {
		t.Fatalf("parsed = %+v", parsed)
	}
}
