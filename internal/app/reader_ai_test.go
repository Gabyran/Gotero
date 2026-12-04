package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/i18n"
)

func aiReaderApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a, ids := readerInfoTabsApp(t)
	return aiReaderAppFrom(t, a, ids)
}

func aiFakeServer(t *testing.T, reply string, seen *[]string) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
		}
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		for _, m := range body.Messages {
			*seen = append(*seen, m.Role+": "+m.Content)
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		for _, part := range strings.SplitAfter(reply, "。") {
			b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": part}}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
			w.(http.Flusher).Flush()
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

func aiWaitFor(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	for i := 0; i < 400; i++ {
		tt.Frame()
		if tt.HasText(text) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("never showed %q: %v", text, tt.Texts())
}

func TestReaderAIWithoutModelSendsToSettings(t *testing.T) {
	a, tt := aiReaderApp(t)
	if !tt.HasText("还没配好模型") {
		t.Fatalf("no empty state: %v", tt.Texts())
	}
	if err := tt.Click("去设置"); err != nil {
		t.Fatal(err)
	}
	if a.set.pane != paneAI {
		t.Fatalf("settings pane %d, want AI", a.set.pane)
	}
	cur := a.tabs().cur
	if cur == nil || cur.r == nil || cur.r.contextTab() != paneAIChat {
		t.Fatal("reader left the AI tab")
	}
}

func TestReaderAIAsksStreamsAndCitesPages(t *testing.T) {
	var seen []string
	srv := aiFakeServer(t, "这篇讲的是渲染。关键在第二页 [p.2]。\n\n【追问】\n- 第二页用了什么方法？\n- 有没有对比实验？\n- 局限在哪？", &seen)
	a, ids := readerInfoTabsApp(t)
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{{ID: "t", Name: "测试服务", BaseURL: srv.URL + "/v1", Key: "k", Models: []string{"gpt-test"}}}))
	a.st.SetPref(aichat.PrefDefault, "t/gpt-test")
	_, tt := aiReaderAppFrom(t, a, ids)
	if !tt.HasText("问这篇文献") {
		t.Fatalf("no fresh state: %v", tt.Texts())
	}
	if err := tt.Click("提问"); err != nil {
		t.Fatal(err)
	}
	tt.Type("讲了什么")
	tt.Key(0, ui.KeyEnter)
	aiWaitFor(t, tt, "第二页用了什么方法？")
	if !tt.HasText("讲了什么") || !tt.HasText("gpt-test") {
		t.Fatalf("thread lacks the turn: %v", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "【追问】") {
			t.Fatalf("follow-up marker leaked: %q", s)
		}
	}
	if len(seen) == 0 || !strings.HasPrefix(seen[0], "system: ") || !strings.Contains(seen[0], "[p.") {
		t.Fatalf("system prompt lacks paged text: %.200q", seen)
	}
	r := a.tabs().cur.r
	if err := tt.Click("p.2"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if got := r.currentPage(); got != 1 {
		t.Fatalf("page chip went to page %d, want index 1", got)
	}
	msgs, _ := a.st.AIMessages(r.aiState().conv)
	if len(msgs) != 2 || msgs[1].Role != "assistant" || msgs[1].Model != "gpt-test" {
		t.Fatalf("stored %+v", msgs)
	}
}

func aiReaderAppFrom(t *testing.T, a *App, ids []int64) (*App, *ui.Tester) {
	t.Helper()
	a.openSettingsFn = func() {}
	tt := ui.NewTester(a.rootView, 1400, 900)
	a.openTab(ids[0])
	settle(tt, 6)
	if err := tt.Click("开/合内容窗格"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if err := tt.Click("问答"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	return a, tt
}

func TestReaderAIShowsHostInError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"bad key"}}`)
	}))
	t.Cleanup(srv.Close)
	a, ids := readerInfoTabsApp(t)
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{{ID: "t", BaseURL: srv.URL + "/v1", Key: "k", Models: []string{"m"}}}))
	_, tt := aiReaderAppFrom(t, a, ids)
	tt.Click("提问")
	tt.Type("hi")
	tt.Key(0, ui.KeyEnter)
	aiWaitFor(t, tt, "去设置")
	host := strings.TrimPrefix(srv.URL, "http://")
	found := false
	for _, s := range tt.Texts() {
		if strings.Contains(s, host) && strings.Contains(s, "401") {
			found = true
		}
	}
	if !found {
		t.Fatalf("error does not name %s (401): %v", host, tt.Texts())
	}
}

func TestReaderAIPickerGroupsSearchesAndStars(t *testing.T) {
	a, ids := readerInfoTabsApp(t)
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{
		{ID: "packy", BaseURL: "https://www.packyapi.com/v1", Key: "k", Models: []string{"claude-sonnet-4-6", "gpt-5.4", "gpt-5.4-mini"}},
		{ID: "nl", Name: "Nloli", BaseURL: "https://chatapi.nloli.xyz/v1", Key: "k", Models: []string{"gemini-3-flash-preview"}},
	}))
	a.st.SetPref(aichat.PrefDefault, "packy/gpt-5.4")
	_, tt := aiReaderAppFrom(t, a, ids)
	if err := tt.Click("换模型"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	for _, want := range []string{"Packyapi", "Nloli", "gemini-3-flash-preview", "管理模型服务…"} {
		if !tt.HasText(want) {
			t.Fatalf("picker lacks %q: %v", want, tt.Texts())
		}
	}
	tt.Type("gemini")
	settle(tt, 2)
	if tt.HasText("gpt-5.4-mini") || !tt.HasText("gemini-3-flash-preview") {
		t.Fatalf("search did not filter: %v", tt.Texts())
	}
	r := a.tabs().cur.r
	r.aiState().pickQ = ""
	r.aiToggleFavorite("nl/gemini-3-flash-preview")
	if err := tt.Click("收藏"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if tt.HasText("gpt-5.4-mini") || !tt.HasText("gemini-3-flash-preview") {
		t.Fatalf("favorites rail shows others: %v", tt.Texts())
	}
	if err := tt.Click("gemini-3-flash-preview"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if got := a.st.Pref(aichat.PrefDefault, ""); got != "nl/gemini-3-flash-preview" {
		t.Fatalf("picked %q", got)
	}
	if r.aiState().pickOpen {
		t.Fatal("picker stayed open")
	}
}

func TestReaderContextTabsFollowUILanguage(t *testing.T) {
	_, tt := aiReaderApp(t)
	prev := i18n.Requested()
	i18n.SetLocale(i18n.EnUS)
	t.Cleanup(func() { i18n.SetLocale(prev) })
	settle(tt, 2)
	for _, want := range []string{"Item Info", "Notes", "Q&A"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
	if got := aiConvCount(1); got != "· 1 chat" {
		t.Fatalf("one conversation reads %q", got)
	}
}
