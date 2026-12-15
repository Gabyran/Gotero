package bilingual

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func waitIdle(t *testing.T, j *Job) Progress {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		p := j.Progress()
		if !p.Active && p.Waiting == 0 && p.Running == 0 {
			return p
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job never went idle: %+v", j.Progress())
	return Progress{}
}

func units(texts ...string) []Unit {
	out := make([]Unit, len(texts))
	for i, s := range texts {
		out[i] = NewUnit(UnitText, s)
	}
	return out
}

func upper(ctx context.Context, u Unit) (string, error) {
	return "译:" + u.Text, nil
}

func TestDetectAndSkip(t *testing.T) {
	cases := []struct {
		text, target string
		already      bool
	}{
		{"注意力机制已成为序列建模中不可或缺的一部分。", "zh-CN", true},
		{"The dominant sequence transduction models are based on complex networks.", "zh-CN", false},
		{"The dominant sequence transduction models are based on complex networks.", "en", true},
		{"これは日本語の文章です。", "zh-CN", false},
		{"これは日本語の文章です。", "ja", true},
		{"Les modèles dominants sont basés sur des réseaux et la traduction.", "fr", true},
		{"Les modèles dominants sont basés sur des réseaux et la traduction.", "en", false},
		{"한국어 문장입니다", "ko", true},
	}
	for _, c := range cases {
		if got := AlreadyIn(c.text, c.target); got != c.already {
			t.Errorf("AlreadyIn(%q,%q) = %v (detect %q)", c.text, c.target, got, Detect(c.text))
		}
	}
	for _, s := range []string{"i)", "(1)", "O(n2 · d) O(1)", "28.4 41.8", "√dk"} {
		if Translatable(s) {
			t.Errorf("Translatable(%q) = true", s)
		}
	}
	for _, s := range []string{"Attention Is All You Need", "引言", "Model EN-DE EN-FR"} {
		if !Translatable(s) {
			t.Errorf("Translatable(%q) = false", s)
		}
	}
}

func TestJobTranslatesCachesAndResumes(t *testing.T) {
	dir := t.TempDir()
	us := units("First paragraph of the paper text.", "Second paragraph about attention models.", "已经是中文的段落，不用再翻译。", "(3)")
	opts := Options{Store: Store{Dir: dir}, Doc: "ABCD1234", Target: "zh-CN", Concurrency: 2}
	j := NewJob(opts, us)
	if p := j.Progress(); p.Total != 2 || p.Skipped != 2 {
		t.Fatalf("initial progress = %+v", p)
	}
	if n := j.Start(upper); n != 2 {
		t.Fatalf("queued = %d", n)
	}
	p := waitIdle(t, j)
	if p.Done != 2 || p.Failed != 0 {
		t.Fatalf("progress = %+v", p)
	}
	e, st, _ := j.Get(us[0].Key)
	if st != StateDone || e.Text != "译:"+us[0].Text {
		t.Fatalf("entry = %+v %v", e, st)
	}

	var calls int32
	counting := func(ctx context.Context, u Unit) (string, error) {
		atomic.AddInt32(&calls, 1)
		return "x", nil
	}
	j2 := NewJob(opts, append(us, NewUnit(UnitText, "A brand new third paragraph appears here.")))
	if p := j2.Progress(); p.Done != 2 || p.Missing != 1 {
		t.Fatalf("resume progress = %+v", p)
	}
	j2.Start(counting)
	waitIdle(t, j2)
	if calls != 1 {
		t.Fatalf("resume translated %d units, want only the missing one", calls)
	}
	if st := (Store{Dir: dir}).Stats(); st.Docs != 1 || st.Bytes == 0 {
		t.Fatalf("stats = %+v", st)
	}
	if err := (Store{Dir: dir}).Clear(); err != nil {
		t.Fatal(err)
	}
	if st := (Store{Dir: dir}).Stats(); st.Docs != 0 {
		t.Fatalf("stats after clear = %+v", st)
	}
}

func TestJobConcurrencyLimit(t *testing.T) {
	var cur, peak int32
	slow := func(ctx context.Context, u Unit) (string, error) {
		n := atomic.AddInt32(&cur, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if n <= p || atomic.CompareAndSwapInt32(&peak, p, n) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		atomic.AddInt32(&cur, -1)
		return "ok", nil
	}
	var texts []string
	for i := 0; i < 12; i++ {
		texts = append(texts, "Paragraph number with enough words "+strings.Repeat("x", i+1))
	}
	j := NewJob(Options{Doc: "d", Target: "zh-CN", Concurrency: 3}, units(texts...))
	j.Start(slow)
	p := waitIdle(t, j)
	if p.Done != 12 {
		t.Fatalf("done = %d", p.Done)
	}
	if peak > 3 || peak < 2 {
		t.Fatalf("peak concurrency = %d, want 2..3", peak)
	}
}

type statusErr struct{ code int }

func (e statusErr) Error() string { return "status" }

func TestJobFailureRetryAndStop(t *testing.T) {
	var mu sync.Mutex
	fail := map[string]bool{}
	us := units("Alpha paragraph that will fail first.", "Beta paragraph that works fine.", "Gamma paragraph that will fail first.")
	fail[us[0].Key], fail[us[2].Key] = true, true
	tr := func(ctx context.Context, u Unit) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if fail[u.Key] {
			return "", statusErr{429}
		}
		return "ok " + u.Text, nil
	}
	j := NewJob(Options{Doc: "d", Target: "zh-CN", Concurrency: 2}, us)
	j.Start(tr)
	p := waitIdle(t, j)
	if p.Failed != 2 || p.Done != 1 {
		t.Fatalf("progress = %+v", p)
	}
	var se statusErr
	if !errors.As(p.LastErr, &se) || se.code != 429 {
		t.Fatalf("last err = %v", p.LastErr)
	}
	if n := j.Start(tr); n != 0 {
		t.Fatalf("Start should not requeue failed units, queued %d", n)
	}
	mu.Lock()
	fail = map[string]bool{}
	mu.Unlock()
	if n := j.Retry(); n != 2 {
		t.Fatalf("retry queued %d", n)
	}
	if p := waitIdle(t, j); p.Done != 3 || p.Failed != 0 {
		t.Fatalf("after retry = %+v", p)
	}

	block := make(chan struct{})
	blocking := func(ctx context.Context, u Unit) (string, error) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-block:
			return "late", nil
		}
	}
	j2 := NewJob(Options{Doc: "d2", Target: "zh-CN", Concurrency: 1}, units("One paragraph to stop.", "Two paragraph to stop.", "Three paragraph to stop."))
	j2.Start(blocking)
	time.Sleep(20 * time.Millisecond)
	j2.Stop()
	p2 := waitIdle(t, j2)
	close(block)
	if p2.Done != 0 || p2.Failed != 0 || p2.Missing != 3 {
		t.Fatalf("after stop = %+v", p2)
	}
}

func TestEditDeleteAndRefs(t *testing.T) {
	dir := t.TempDir()
	us := units("Body paragraph with several words.", "Another body paragraph with words.")
	ref := NewUnit(UnitText, "[1] A. Author. Some referenced paper title. 2017.")
	ref.Ref = true
	us = append(us, ref)
	opts := Options{Store: Store{Dir: dir}, Doc: "doc", Target: "zh-CN", Concurrency: 2, SkipRefs: true}
	j := NewJob(opts, us)
	if p := j.Progress(); p.Total != 2 || p.Refs != 1 {
		t.Fatalf("refs progress = %+v", p)
	}
	j.Start(upper)
	waitIdle(t, j)
	if _, st, _ := j.Get(ref.Key); st != StateNone {
		t.Fatalf("reference translated despite skip: %v", st)
	}
	j.Edit(us[0].Key, "我改过的译文")
	j.Delete(us[1].Key)

	j2 := NewJob(opts, us)
	e, st, _ := j2.Get(us[0].Key)
	if !e.Edited || e.Text != "我改过的译文" || st != StateDone {
		t.Fatalf("edit not persisted: %+v %v", e, st)
	}
	var calls int32
	counting := func(ctx context.Context, u Unit) (string, error) {
		atomic.AddInt32(&calls, 1)
		return "new", nil
	}
	j2.Start(counting)
	waitIdle(t, j2)
	if calls != 0 {
		t.Fatalf("bulk start touched edited/deleted units: %d calls", calls)
	}
	if e, _, _ := j2.Get(us[0].Key); e.Text != "我改过的译文" {
		t.Fatalf("edited text overwritten: %q", e.Text)
	}
	if n := j2.TranslateRefs(); n != 1 {
		t.Fatalf("translate refs queued %d", n)
	}
	waitIdle(t, j2)
	if _, st, _ := j2.Get(ref.Key); st != StateDone {
		t.Fatalf("ref state = %v", st)
	}
	if !j2.Retranslate(us[1].Key) {
		t.Fatal("retranslate of deleted unit refused")
	}
	waitIdle(t, j2)
	if e, st, _ := j2.Get(us[1].Key); st != StateDone || e.Text != "new" {
		t.Fatalf("retranslate = %+v %v", e, st)
	}
}

func TestMessagesAndClean(t *testing.T) {
	u := NewUnit(UnitTable, "Model\tBLEU\nBig\t41.8")
	msgs := Messages("", u, "auto", "zh-CN")
	if len(msgs) != 2 || msgs[0].Role != "system" || !strings.Contains(msgs[0].Content, "Simplified Chinese") || !strings.Contains(msgs[0].Content, "tab-separated") {
		t.Fatalf("messages = %+v", msgs)
	}
	custom := Messages("Translate into {to} like a poet.", NewUnit(UnitText, "hello world there"), "en", "ja")
	if !strings.HasPrefix(custom[0].Content, "Translate into Japanese like a poet.") {
		t.Fatalf("custom prompt = %q", custom[0].Content)
	}
	if got := Clean("```\n你好\n```"); got != "你好" {
		t.Fatalf("Clean = %q", got)
	}
}

func TestJobFlushesCacheBeforeBecomingInactive(t *testing.T) {
	var saved atomic.Bool
	us := units("First paragraph of the paper text.")
	opts := Options{
		Doc:         "FLUSH001",
		Target:      "zh-CN",
		Concurrency: 1,
		SharedSave: func() {
			time.Sleep(40 * time.Millisecond)
			saved.Store(true)
		},
	}
	j := NewJob(opts, us)
	if n := j.Start(upper); n != 1 {
		t.Fatalf("queued = %d", n)
	}
	p := waitIdle(t, j)
	if p.Done != 1 || p.Active {
		t.Fatalf("progress = %+v", p)
	}
	if !saved.Load() {
		t.Fatal("job became inactive before flushing saved cache")
	}
}
