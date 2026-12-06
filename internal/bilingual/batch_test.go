package bilingual

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBatchParserChunkBoundariesAndNoFlicker(t *testing.T) {
	keys := []string{"k1", "k2", "k3"}
	var partials []string
	var doneOrder []string
	doneMap := map[string]string{}

	p := newBatchParser(keys, func(k, txt string) {
		if strings.Contains(txt, "</") || strings.Contains(txt, "<u") {
			t.Errorf("leaked raw tag in partial for %s: %q", k, txt)
		}
		partials = append(partials, k+":"+txt)
	}, func(k, txt string) {
		doneOrder = append(doneOrder, k)
		doneMap[k] = txt
	})

	stream := "<u id=\"1\">第一段" + "译文</u>\n<u id='2' kind=\"heading\">标题" + "二</u>\n<u id=3>最后一段"
	// Feed 2 bytes at a time to stress every possible split boundary.
	for i := 0; i < len(stream); i += 2 {
		end := min(i+2, len(stream))
		p.Feed(stream[i:end])
	}
	p.Finish()

	if len(doneOrder) != 3 || doneOrder[0] != "k1" || doneOrder[1] != "k2" || doneOrder[2] != "k3" {
		t.Fatalf("doneOrder = %v", doneOrder)
	}
	if doneMap["k1"] != "第一段译文" || doneMap["k2"] != "标题二" || doneMap["k3"] != "最后一段" {
		t.Fatalf("doneMap = %+v", doneMap)
	}
	if len(partials) == 0 {
		t.Fatal("expected streaming partial callbacks")
	}
}

func TestJobBatchingStreamingAndFallback(t *testing.T) {
	dir := t.TempDir()
	var us []Unit
	for i := 0; i < 16; i++ {
		us = append(us, NewUnit(UnitText, fmt.Sprintf("Academic paragraph %d discussing sequence transduction and attention weights.", i+1)))
	}

	var calls int32
	var sawPartial atomic.Bool
	// Drop segment #2 on the first multi-unit call to prove automatic single-unit fallback.
	var dropOnce atomic.Bool
	stream := func(ctx context.Context, msgs []Message, onDelta func(string)) (string, error) {
		atomic.AddInt32(&calls, 1)
		user := msgs[1].Content
		if !strings.Contains(user, `<u id="`) {
			out := "单段译文:" + user
			onDelta(out)
			return out, nil
		}
		skipSecond := dropOnce.CompareAndSwap(false, true)
		var out strings.Builder
		lines := strings.Split(user, "\n")
		for idx := range lines {
			if skipSecond && idx == 1 {
				continue
			}
			id := idx + 1
			seg := fmt.Sprintf(`<u id="%d">批翻_%d</u>`, id, id)
			for _, ch := range []string{seg[:len(seg)/2], seg[len(seg)/2:]} {
				onDelta(ch)
				out.WriteString(ch)
			}
		}
		return out.String(), nil
	}

	bt := NewBatchTranslator("", "en", "zh-CN", stream)
	var j *Job
	j = NewJob(Options{
		Store:       Store{Dir: dir},
		Doc:         "batchdoc",
		Target:      "zh-CN",
		Concurrency: 2,
		Wake: func() {
			for _, u := range us {
				if j != nil && j.Partial(u.Key) != "" {
					sawPartial.Store(true)
				}
			}
		},
	}, us)
	j.StartBatch(bt)
	p := waitIdle(t, j)
	if p.Done != 16 || p.Failed != 0 {
		t.Fatalf("progress = %+v", p)
	}
	// 16 paragraphs packed into batches of up to 10 + 1 single fallback = ~3 calls (vs 16 before!).
	if got := atomic.LoadInt32(&calls); got > 5 {
		t.Fatalf("expected batched calls <= 5, got %d", got)
	}
	// Verify persistence after idle flush.
	deadline := time.Now().Add(3 * time.Second)
	for {
		j2 := NewJob(Options{Store: Store{Dir: dir}, Doc: "batchdoc", Target: "zh-CN"}, us)
		p2 := j2.Progress()
		if p2.Done == 16 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("reloaded done = %d, want 16", p2.Done)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestJobViewportPriorityFirst(t *testing.T) {
	var us []Unit
	for i := 0; i < 30; i++ {
		us = append(us, NewUnit(UnitText, fmt.Sprintf("Paragraph number %d with distinct academic content.", i)))
	}
	var mu sync.Mutex
	var firstKeys []string
	bt := func(ctx context.Context, batch []Unit, onPartial, onDone func(string, string)) (map[string]string, error) {
		mu.Lock()
		if len(firstKeys) == 0 {
			for _, u := range batch {
				firstKeys = append(firstKeys, u.Key)
			}
		}
		mu.Unlock()
		time.Sleep(10 * time.Millisecond)
		out := make(map[string]string, len(batch))
		for _, u := range batch {
			out[u.Key] = "译:" + u.Text
			onDone(u.Key, out[u.Key])
		}
		return out, nil
	}

	j := NewJob(Options{Doc: "vp", Target: "zh-CN", Concurrency: 1}, us)
	// User is viewing paragraphs 25..27!
	j.Prioritize([]string{us[25].Key, us[26].Key, us[27].Key}, []string{us[28].Key, us[29].Key})
	j.StartBatch(bt)
	p := waitIdle(t, j)
	if p.Done != 30 {
		t.Fatalf("done = %d", p.Done)
	}
	if len(firstKeys) == 0 || firstKeys[0] != us[25].Key {
		t.Fatalf("expected visible unit %s first, got %v", us[25].Key, firstKeys)
	}
}

func TestJobAutoRetries429(t *testing.T) {
	us := units("Paragraph one for rate limit recovery.", "Paragraph two for rate limit recovery.")
	var attempts int32
	bt := func(ctx context.Context, batch []Unit, onPartial, onDone func(string, string)) (map[string]string, error) {
		if atomic.AddInt32(&attempts, 1) == 1 {
			return nil, statusErr{429}
		}
		out := make(map[string]string, len(batch))
		for _, u := range batch {
			out[u.Key] = "译:" + u.Text
			onDone(u.Key, out[u.Key])
		}
		return out, nil
	}
	j := NewJob(Options{
		Doc:         "rl",
		Target:      "zh-CN",
		Concurrency: 4,
		ClassifyError: func(err error) (bool, bool) {
			if se, ok := err.(statusErr); ok && se.code == 429 {
				return true, true
			}
			return false, false
		},
	}, us)
	j.StartBatch(bt)
	p := waitIdle(t, j)
	if p.Done != 2 || p.Failed != 0 {
		t.Fatalf("expected auto-retry success, got %+v", p)
	}
}

func TestBilingualSpeedupComparison(t *testing.T) {
	// Simulate realistic LLM network+TTFT (80ms) + per-segment generation (10ms)
	// across 80 academic paragraphs (~90 chars each) to measure real throughput
	// and viewport latency speedup: single-unit conc=3 vs streaming batch conc=6.
	const n = 80
	const ttft = 80 * time.Millisecond
	const perSeg = 10 * time.Millisecond

	us := make([]Unit, n)
	for i := 0; i < n; i++ {
		us[i] = NewUnit(UnitText, fmt.Sprintf("Paragraph %02d studies transformer self-attention and scaling behavior across benchmarks.", i+1))
	}

	// Legacy baseline: 1 unit per request, concurrency 3.
	var oldCalls int32
	var oldFirstVP time.Duration
	oldStart := time.Now()
	oldTr := func(ctx context.Context, u Unit) (string, error) {
		atomic.AddInt32(&oldCalls, 1)
		time.Sleep(ttft + perSeg)
		if u.Key == us[60].Key && oldFirstVP == 0 {
			oldFirstVP = time.Since(oldStart)
		}
		return "译:" + u.Text, nil
	}
	jOld := NewJob(Options{Doc: "old", Target: "zh-CN", Concurrency: 3}, us)
	jOld.Start(oldTr)
	waitIdle(t, jOld)
	oldTotal := time.Since(oldStart)

	// New engine: streaming multi-paragraph batching, concurrency 6, viewport-first at paragraph 60..63.
	var newCalls int32
	var newFirstVP atomic.Int64
	newStart := time.Now()
	stream := func(ctx context.Context, msgs []Message, onDelta func(string)) (string, error) {
		atomic.AddInt32(&newCalls, 1)
		time.Sleep(ttft)
		lines := strings.Split(msgs[1].Content, "\n")
		var out strings.Builder
		for idx := range lines {
			time.Sleep(perSeg)
			seg := fmt.Sprintf(`<u id="%d">译_%d</u>`, idx+1, idx+1)
			onDelta(seg)
			out.WriteString(seg)
		}
		return out.String(), nil
	}
	var jNew *Job
	jNew = NewJob(Options{
		Doc:         "new",
		Target:      "zh-CN",
		Concurrency: 6,
		Wake: func() {
			if jNew != nil && newFirstVP.Load() == 0 {
				if _, st, _ := jNew.Get(us[60].Key); st == StateDone {
					newFirstVP.CompareAndSwap(0, int64(time.Since(newStart)))
				}
			}
		},
	}, us)
	jNew.Prioritize([]string{us[60].Key, us[61].Key, us[62].Key, us[63].Key}, []string{us[64].Key, us[65].Key})
	jNew.StartBatch(NewBatchTranslator("", "en", "zh-CN", stream))
	waitIdle(t, jNew)
	newTotal := time.Since(newStart)
	vpDur := time.Duration(newFirstVP.Load())

	speedupTotal := float64(oldTotal) / float64(newTotal)
	speedupVP := float64(oldFirstVP) / float64(vpDur)
	t.Logf("80 paras (TTFT=%v, gen=%v): OLD total=%v calls=%d vp@60=%v | NEW total=%v calls=%d vp@60=%v | total=%.1fx, viewport=%.1fx",
		ttft, perSeg, oldTotal, oldCalls, oldFirstVP, newTotal, newCalls, vpDur, speedupTotal, speedupVP)
	if newCalls >= oldCalls/4 {
		t.Fatalf("expected >=4x fewer requests: old=%d new=%d", oldCalls, newCalls)
	}
	if speedupTotal < 4 {
		t.Fatalf("expected >=4x total speedup, got %.1fx", speedupTotal)
	}
	if speedupVP < 8 {
		t.Fatalf("expected >=8x viewport speedup, got %.1fx", speedupVP)
	}
}

