package app

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/ocr"
	goterosync "gotero/internal/sync"
)

func wp3bAIReaderApp(t *testing.T, count int) (*App, []int64) {
	t.Helper()
	a, ids := tabsApp(t, count)
	st := a.st
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		r := demoReaderFor(t, st, tab.key, 12, st)
		r.opts.NoteDB = st
		r.opts.NoteHub = a.noteHub()
		r.opts.OnNoteSaved = a.noteSaved
		r.opts.OnShowItem = a.showItemInLibrary
		r.opts.App = a
		return r, nil
	}
	return a, ids
}

func wp3bAIV1View(a *App, r *nativeReader) func() {
	if wp3aActive() {
		return a.rootView
	}
	tabSig := ui.NewSignal(paneAIChat)
	return func() {
		a.useTheme()
		a.langScope(func() {
			ui.Column().Style(s.Width(aiPaneWidth), s.Height(s.Fill), s.Background(s.Palette.Surface)).Children(func() {
				ui.Row().Style(s.Padding(6, 8), s.Gap(4), s.Align(s.Center)).Children(func() {
					for _, it := range []struct{ id, icon, label string }{
						{paneInfo, "file-text", "条目信息"},
						{paneNotes, "notebook-pen", "笔记"},
						{paneAIChat, "message-square-text", "问答"},
					} {
						id, ic, lbl := it.id, it.icon, tr(it.label)
						ui.ButtonBase().Key("context-" + id).Label(lbl).Tooltip(lbl).OnClick(func() {
							r.setContextTab(id)
							tabSig.Set(id)
						}).Style(
							s.Padding(3, 7), s.Radius(5), s.Gap(4), s.Align(s.Center),
							s.Dynamic(func() s.Attr {
								if tabSig.Get() == id {
									return s.Of(s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
								}
								return s.Hover(s.Background(s.Palette.SurfaceHover))
							}),
						).Children(func() {
							ui.Icon(icons.Get(ic)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							ui.Text(lbl).Style(s.FontSize(11))
						})
					}
				})
				ui.Divider()
				ui.DynamicOn(tabSig.Get, func(cur string) {
					switch cur {
					case paneNotes:
						r.notesView()
					default:
						r.aiView()
					}
				})
			})
		})
	}
}

func aiReaderApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a, ids := wp3bAIReaderApp(t, 2)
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

func aiWaitFor(t *testing.T, a *App, tt *ui.Tester, text string) {
	t.Helper()
	for i := 0; i < 400; i++ {
		drainV1UI(a)
		tt.Advance(20 * time.Millisecond)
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
	if cur == nil || cur.r == nil {
		t.Fatal("reader tab missing")
	}
	if wp3aActive() && cur.r.contextTab() != paneAIChat {
		t.Fatal("reader left the AI tab")
	}
}

func TestReaderAIAsksStreamsAndCitesPages(t *testing.T) {
	var seen []string
	srv := aiFakeServer(t, "这篇讲的是渲染。关键在第二页 [p.2]。\n\n【追问】\n- 第二页用了什么方法？\n- 有没有对比实验？\n- 局限在哪？", &seen)
	a, ids := wp3bAIReaderApp(t, 2)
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
	aiWaitFor(t, a, tt, "第二页用了什么方法？")
	if !tt.HasText("讲了什么") || !tt.HasText("gpt-test") {
		t.Fatalf("thread lacks the turn: %v", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "【追问】") {
			t.Fatalf("follow-up marker leaked: %q", s)
		}
	}
	if len(seen) < 2 || !strings.HasPrefix(seen[1], "user: ") || !strings.Contains(seen[1], "[p.1]") || !strings.Contains(seen[1], "讲了什么\n\n") || !strings.Contains(seen[1], "【追问】") {
		t.Fatalf("user message lacks paged text: %.200q", seen)
	}
	r := a.tabs().cur.r
	if err := tt.Click("p.2"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 4)
	if wp3aActive() {
		if got := r.currentPage(); got != 1 {
			t.Fatalf("page chip went to page %d, want index 1", got)
		}
	}
	msgs, _ := a.st.AIMessages(r.aiState().conv)
	if len(msgs) != 2 || msgs[1].Role != "assistant" || msgs[1].Model != "gpt-test" {
		t.Fatalf("stored %+v", msgs)
	}
}

func aiReaderAppFrom(t *testing.T, a *App, ids []int64) (*App, *ui.Tester) {
	t.Helper()
	a.openSettingsFn = func() {}
	if !wp3aActive() {
		a.openTab(ids[0])
		r := a.tabs().cur.r
		r.notesPtr().open = true
		r.setContextTab(paneAIChat)
		tt := newV1Tester(t, wp3bAIV1View(a, r), 1400, 900)
		wp3bSettle(tt, 3)
		return a, tt
	}
	tt := newV1Tester(t, a.rootView, 1400, 900)
	a.openTab(ids[0])
	wp3bSettle(tt, 6)
	if err := tt.Click("开/合内容窗格"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if err := tt.Click("问答"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	return a, tt
}

func TestReaderAIShowsHostInError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"bad key"}}`)
	}))
	t.Cleanup(srv.Close)
	a, ids := wp3bAIReaderApp(t, 2)
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{{ID: "t", BaseURL: srv.URL + "/v1", Key: "k", Models: []string{"m"}}}))
	_, tt := aiReaderAppFrom(t, a, ids)
	tt.Click("提问")
	tt.Type("hi")
	tt.Key(0, ui.KeyEnter)
	aiWaitFor(t, a, tt, "去设置")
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
	a, ids := wp3bAIReaderApp(t, 2)
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{
		{ID: "packy", BaseURL: "https://www.packyapi.com/v1", Key: "k", Models: []string{"claude-sonnet-4-6", "gpt-5.4", "gpt-5.4-mini"}},
		{ID: "nl", Name: "Nloli", BaseURL: "https://chatapi.nloli.xyz/v1", Key: "k", Models: []string{"gemini-3-flash-preview"}},
	}))
	a.st.SetPref(aichat.PrefDefault, "packy/gpt-5.4")
	_, tt := aiReaderAppFrom(t, a, ids)
	if err := tt.Click("换模型"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	for _, want := range []string{"Packyapi", "Nloli", "gemini-3-flash-preview", "管理模型服务…"} {
		if !tt.HasText(want) {
			t.Fatalf("picker lacks %q: %v", want, tt.Texts())
		}
	}
	tt.Type("gemini")
	wp3bSettle(tt, 2)
	if tt.HasText("gpt-5.4-mini") || !tt.HasText("gemini-3-flash-preview") {
		t.Fatalf("search did not filter: %v", tt.Texts())
	}
	r := a.tabs().cur.r
	r.aiState().pickQ = ""
	if r.aiState().pickQSig != nil {
		r.aiState().pickQSig.Set("")
	}
	r.aiToggleFavorite("nl/gemini-3-flash-preview")
	if err := tt.Click("收藏"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if tt.HasText("gpt-5.4-mini") || !tt.HasText("gemini-3-flash-preview") {
		t.Fatalf("favorites rail shows others: %v", tt.Texts())
	}
	if err := tt.Click("gemini-3-flash-preview"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if got := a.st.Pref(aichat.PrefDefault, ""); got != "nl/gemini-3-flash-preview" {
		t.Fatalf("picked %q", got)
	}
	if r.aiState().pickOpen {
		t.Fatal("picker stayed open")
	}
}

func TestReaderContextTabsFollowUILanguage(t *testing.T) {
	a, tt := aiReaderApp(t)
	prev := i18n.Requested()
	i18n.SetLocale(i18n.EnUS)
	bumpRev(a.sig().langRev)
	t.Cleanup(func() {
		i18n.SetLocale(prev)
		bumpRev(a.sig().langRev)
	})
	wp3bSettle(tt, 2)
	for _, want := range []string{"Item Info", "Notes", "Q&A"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
	if got := aiConvCount(1); got != "· 1 chat" {
		t.Fatalf("one conversation reads %q", got)
	}
}

func aiHangingServer(t *testing.T, first string) (*httptest.Server, chan struct{}) {
	t.Helper()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": first}}}})
		fmt.Fprintf(w, "data: %s\n\n", b)
		w.(http.Flusher).Flush()
		select {
		case <-release:
			b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": "后半句。"}}}})
			fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		srv.Close()
	})
	return srv, release
}

func aiStartHanging(t *testing.T, first string) (*App, *ui.Tester, *nativeReader, chan struct{}) {
	t.Helper()
	srv, release := aiHangingServer(t, first)
	a, ids := wp3bAIReaderApp(t, 2)
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{{ID: "t", BaseURL: srv.URL + "/v1", Key: "k", Models: []string{"m"}}}))
	a.st.SetPref(aichat.PrefDefault, "t/m")
	_, tt := aiReaderAppFrom(t, a, ids)
	tt.Click("提问")
	tt.Type("讲了什么")
	tt.Key(0, ui.KeyEnter)
	aiWaitFor(t, a, tt, first)
	return a, tt, a.tabs().cur.r, release
}

func aiAnswers(t *testing.T, a *App, conv int64) []string {
	t.Helper()
	msgs, err := a.st.AIMessages(conv)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range msgs {
		if m.Role == "assistant" {
			out = append(out, m.Text)
		}
	}
	return out
}

func TestReaderAIStopKeepsPartialAtOnce(t *testing.T) {
	a, tt, r, _ := aiStartHanging(t, "前半句，")
	conv := r.aiState().conv
	if err := tt.Click("停下"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if r.aiState().run != nil || tt.HasText("正在写…") {
		t.Fatalf("still streaming after stop: %v", tt.Texts())
	}
	if got := aiAnswers(t, a, conv); len(got) != 1 || got[0] != "前半句，" {
		t.Fatalf("stored %q", got)
	}
}

func TestReaderAISwitchConversationMidStream(t *testing.T) {
	a, tt, r, _ := aiStartHanging(t, "前半句，")
	conv := r.aiState().conv
	if err := tt.Click("新对话"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if !tt.HasText("问这篇文献") || tt.HasText("正在写…") || tt.HasText("前半句，") {
		t.Fatalf("old stream leaked into new conversation: %v", tt.Texts())
	}
	if got := aiAnswers(t, a, conv); len(got) != 1 || got[0] != "前半句，" {
		t.Fatalf("old conversation stored %q", got)
	}
}

func TestReaderAISettlesWhileTabHidden(t *testing.T) {
	a, tt, r, release := aiStartHanging(t, "前半句，")
	conv := r.aiState().conv
	if err := tt.Click("笔记"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	close(release)
	for i := 0; i < 400 && r.aiState().run != nil; i++ {
		drainV1UI(a)
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if got := aiAnswers(t, a, conv); len(got) != 1 || got[0] != "前半句，后半句。" {
		t.Fatalf("hidden tab stored %q", got)
	}
}

func TestReaderAICloseKeepsPartial(t *testing.T) {
	a, _, r, _ := aiStartHanging(t, "前半句，")
	conv := r.aiState().conv
	if wp3aActive() {
		r.close()
	} else {
		r.aiStop()
	}
	if got := aiAnswers(t, a, conv); len(got) != 1 || got[0] != "前半句，" {
		t.Fatalf("close stored %q", got)
	}
}

func TestReaderAIRevealsBurstGradually(t *testing.T) {
	reply := strings.Repeat("渲染管线里的缓存失效。", 40) + "\n\n【追问】\n- 下一步呢？"
	srv := aiFakeServer(t, reply, new([]string))
	a, ids := wp3bAIReaderApp(t, 2)
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{{ID: "t", BaseURL: srv.URL + "/v1", Key: "k", Models: []string{"m"}}}))
	a.st.SetPref(aichat.PrefDefault, "t/m")
	_, tt := aiReaderAppFrom(t, a, ids)
	r := a.tabs().cur.r
	tt.Click("提问")
	tt.Type("讲了什么")
	tt.Key(0, ui.KeyEnter)
	for i := 0; i < 400 && r.aiState().run != nil; i++ {
		drainV1UI(a)
		time.Sleep(2 * time.Millisecond)
	}
	if r.aiState().run != nil {
		t.Fatal("stream never finished")
	}
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	rv := r.aiState().rev
	if rv == nil || rv.shown == 0 || rv.shown >= len(reply)/2 {
		t.Fatalf("burst not paced: %+v", rv)
	}
	if tt.HasText("下一步呢？") {
		t.Fatal("follow-ups showed before the answer finished revealing")
	}
	aiWaitFor(t, a, tt, "下一步呢？")
	if r.aiState().rev != nil {
		t.Fatal("reveal state left over")
	}
}

func TestReaderAIGetsFullTextAfterOCR(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	ocrSetRecognize(t, func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		return []ocr.Line{{
			Text:   "这是识别出的正文内容 hola",
			Bounds: image.Rect(10, 10, 260, 28),
		}}, nil
	})

	var mu sync.Mutex
	var paperPrompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		for _, m := range body.Messages {
			if m.Role == "user" {
				paperPrompts = append(paperPrompts, m.Content)
				break
			}
		}
		n := len(paperPrompts)
		mu.Unlock()
		reply := fmt.Sprintf("第%d次回答完毕。", n)
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": reply}}}})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b)
		w.(http.Flusher).Flush()
	}))
	t.Cleanup(srv.Close)

	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{{
		ID: "t", Name: "测试服务", BaseURL: srv.URL + "/v1", Key: "k", Models: []string{"gpt-test"},
	}}))
	a.st.SetPref(aichat.PrefDefault, "t/gpt-test")
	a.openSettingsFn = func() {}

	doc, done := wp3bOpenReal(t, path)
	t.Cleanup(done)
	opts := nativeOptions{
		Key:         key,
		Author:      "Gabi",
		Store:       a.st,
		LibraryID:   1,
		LibraryType: "user",
		Notes:       a.st,
		NoteDB:      a.st,
		App:         a,
		Pref:        a.st.Pref,
		PrefSet:     a.st.SetPref,
	}
	setOptField(&opts, "Title", filepath.Base(path))
	r := newNativeReader(doc, opts)
	r.dispose = done
	t.Cleanup(r.close)
	tab := &readerTab{att: att, key: key, title: filepath.Base(path), r: r}
	a.tabs().list = append(a.tabs().list, tab)
	a.tabs().cur = tab

	tt := newV1Tester(t, r.view, 1200, 900)
	wp3bSettle(tt, 3)

	r.notesPtr().open = true
	r.setContextTab(paneAIChat)
	r.wp3bBump()
	wp3bSettle(tt, 3)

	r.aiAsk("OCR前问一次")
	aiWaitFor(t, a, tt, "第1次回答完毕。")

	mu.Lock()
	if len(paperPrompts) != 1 {
		mu.Unlock()
		t.Fatalf("got %d paper prompts before OCR, want 1", len(paperPrompts))
	}
	beforePrompt := paperPrompts[0]
	mu.Unlock()
	if !strings.Contains(beforePrompt, "还没有可用的正文") {
		t.Fatalf("expected pre-OCR prompt to lack body text, got: %q", beforePrompt)
	}

	a.startOCR(att, key, path, nil)
	ocrWait(t, a, key)
	wp3bSettle(tt, 3)

	ft, _, ok, err := a.st.GetFullText(context.Background(), goterosync.Library{Type: goterosync.UserLibrary, ID: 1}, key)
	if err != nil || !ok || !strings.Contains(ft, "这是识别出的正文内容") {
		t.Fatalf("fulltext_doc after GUI OCR: ok=%v err=%v text=%q", ok, err, ft)
	}

	r.aiAsk("OCR后再问一次")
	aiWaitFor(t, a, tt, "第2次回答完毕。")

	mu.Lock()
	if len(paperPrompts) != 2 {
		mu.Unlock()
		t.Fatalf("got %d paper prompts after OCR, want 2", len(paperPrompts))
	}
	afterPrompt := paperPrompts[1]
	mu.Unlock()
	if strings.Contains(afterPrompt, "还没有可用的正文") {
		t.Fatalf("post-OCR paper prompt still says no body text: %q", afterPrompt)
	}
	if !strings.Contains(afterPrompt, "这是识别出的正文内容") || !strings.Contains(afterPrompt, "hola") {
		t.Fatalf("post-OCR paper prompt missing OCR text: %q", afterPrompt)
	}
}

func TestReaderAIInFlightBeforeOCRDoesNotPoisonCache(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	ocrSetRecognize(t, func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		return []ocr.Line{{
			Text:   "并发场景识别出的正文",
			Bounds: image.Rect(10, 10, 260, 28),
		}}, nil
	})

	req1Hit := make(chan struct{}, 1)
	releaseReq1 := make(chan struct{})
	var mu sync.Mutex
	var paperPrompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		for _, m := range body.Messages {
			if m.Role == "user" {
				paperPrompts = append(paperPrompts, m.Content)
				break
			}
		}
		n := len(paperPrompts)
		mu.Unlock()
		if n == 1 {
			select {
			case req1Hit <- struct{}{}:
			default:
			}
			<-releaseReq1
		}
		reply := fmt.Sprintf("并发第%d次回答。", n)
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": reply}}}})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b)
		w.(http.Flusher).Flush()
	}))
	t.Cleanup(srv.Close)

	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{{
		ID: "t", Name: "测试服务", BaseURL: srv.URL + "/v1", Key: "k", Models: []string{"gpt-test"},
	}}))
	a.st.SetPref(aichat.PrefDefault, "t/gpt-test")
	a.openSettingsFn = func() {}

	doc, done := wp3bOpenReal(t, path)
	t.Cleanup(done)
	opts := nativeOptions{
		Key:         key,
		Author:      "Gabi",
		Store:       a.st,
		LibraryID:   1,
		LibraryType: "user",
		Notes:       a.st,
		NoteDB:      a.st,
		App:         a,
		Pref:        a.st.Pref,
		PrefSet:     a.st.SetPref,
	}
	setOptField(&opts, "Title", filepath.Base(path))
	r := newNativeReader(doc, opts)
	r.dispose = done
	t.Cleanup(r.close)
	tab := &readerTab{att: att, key: key, title: filepath.Base(path), r: r}
	a.tabs().list = append(a.tabs().list, tab)
	a.tabs().cur = tab

	tt := newV1Tester(t, r.view, 1200, 900)
	r.notesPtr().open = true
	r.setContextTab(paneAIChat)
	r.wp3bBump()
	wp3bSettle(tt, 3)

	r.aiAsk("并发问题1")
	select {
	case <-req1Hit:
	case <-time.After(10 * time.Second):
		t.Fatal("first AI request did not reach server")
	}

	a.startOCR(att, key, path, nil)
	ocrWait(t, a, key)

	close(releaseReq1)
	aiWaitFor(t, a, tt, "并发第1次回答。")

	r.aiAsk("并发问题2")
	aiWaitFor(t, a, tt, "并发第2次回答。")

	mu.Lock()
	afterPrompt := paperPrompts[len(paperPrompts)-1]
	mu.Unlock()
	if !strings.Contains(afterPrompt, "并发场景识别出的正文") {
		t.Fatalf("post-OCR prompt after concurrent settle missing OCR text: %q", afterPrompt)
	}
}

func TestReaderAIKeepLoadedGuardsActiveRunAndDraft(t *testing.T) {
	a, ids := wp3bAIReaderApp(t, 4)
	a.st.SetPref("reader.loadedTabs", "1")
	a.openTab(ids[0])
	r0 := a.tabs().list[0].r
	r0.aiState().setInput("未发送的问题草稿")
	if !r0.aiKeepLoaded() {
		t.Fatal("draft input should keep AI reader loaded")
	}
	a.openTab(ids[1])
	if a.tabs().list[0].r == nil {
		t.Fatal("tab 0 was unloaded while AI input had a draft")
	}
	r0.aiState().setInput("")
	r0.aiState().run = &aiRun{done: false}
	a.openTab(ids[2])
	if a.tabs().list[0].r == nil {
		t.Fatal("tab 0 was unloaded while AI run was active")
	}
	r0.aiState().run.done = true
	a.openTab(ids[3])
	if a.tabs().list[0].r != nil {
		t.Fatal("tab 0 stayed loaded after AI run finished and draft was empty")
	}
}

func TestAIMarkdownRendersBlocksAndCopiesCode(t *testing.T) {
	var jumped string
	var copied string
	src := "# 标题\n\n正文 **加粗** *斜体* `code` 见 [p.3] 与 [p.99]。\n\n> 引用段落 [p.3]\n\n- 列表一\n- 列表二\n\n```go\nfmt.Println(42)\n```\n\n| 列A | 列B |\n|---|---|\n| 1 | 2 |\n"
	body := parseAIMarkdown(src)
	if body == nil {
		t.Fatal("parseAIMarkdown returned nil")
	}
	tt := newV1Tester(t, func() {
		md := &aiMarkdown{
			key:    "test",
			size:   14,
			line:   22,
			gap:    8,
			caret:  true,
			onPage: func(l string) { jumped = l },
			onCopy: func(s string) { copied = s },
			pageOK: func(l string) bool { return l == "3" },
		}
		md.render(body)
	}, 440, 800)
	wp3bSettle(tt, 2)
	for _, want := range []string{"标题", "加粗", "列表一", "fmt.Println(42)", "列A", "原文"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
	if err := tt.Click("p.3"); err != nil {
		t.Fatal(err)
	}
	if jumped != "3" {
		t.Fatalf("jumped = %q, want 3", jumped)
	}
	if err := tt.Click("复制代码"); err != nil {
		t.Fatal(err)
	}
	if copied != "fmt.Println(42)" {
		t.Fatalf("copied = %q", copied)
	}
}
