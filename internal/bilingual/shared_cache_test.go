package bilingual

import (
	"context"
	"sync"
	"testing"
)

func TestJobSharedCacheBidirectionalReuse(t *testing.T) {
	var (
		mu       sync.Mutex
		shared   = map[string]string{}
		saveCnt  int
		apiCalls int
	)

	// Pre-seed u1 as if translated earlier by pdf2zh full-PDF export.
	u1 := NewUnit(UnitText, "Attention mechanisms have become an integral part of sequence modeling.")
	u2 := NewUnit(UnitText, "Recurrent models typically factor computation along symbol positions.")
	shared[u1.Text+"|zh-CN"] = "注意力机制已成为序列建模的重要组成部分。"

	store := Store{Dir: t.TempDir()}
	j := NewJob(Options{
		Store:  store,
		Doc:    "DOC1",
		Target: "zh-CN",
		SharedGet: func(text, target string) (string, bool) {
			mu.Lock()
			defer mu.Unlock()
			v, ok := shared[text+"|"+target]
			return v, ok
		},
		SharedPut: func(text, target, translated string) {
			mu.Lock()
			defer mu.Unlock()
			shared[text+"|"+target] = translated
		},
		SharedSave: func() {
			mu.Lock()
			saveCnt++
			mu.Unlock()
		},
	}, []Unit{u1, u2})
	defer j.Close()

	// u1 should already be StateDone from SharedGet without any API call!
	e1, st1, _ := j.Get(u1.Key)
	if st1 != StateDone || e1.Text != "注意力机制已成为序列建模的重要组成部分。" {
		t.Fatalf("u1 from SharedGet: state=%v entry=%+v", st1, e1)
	}

	// Translating remaining units should ONLY invoke API for u2.
	doneCh := make(chan struct{}, 2)
	j.opts.Wake = func() {
		if j.Progress().Done == 2 {
			select {
			case doneCh <- struct{}{}:
			default:
			}
		}
	}
	n := j.Start(func(ctx context.Context, u Unit) (string, error) {
		mu.Lock()
		apiCalls++
		mu.Unlock()
		if u.Key != u2.Key {
			t.Errorf("unexpected API call for already-cached unit %q", u.Text)
		}
		return "循环模型通常沿符号位置分解计算。", nil
	})
	if n != 1 {
		t.Fatalf("expected 1 unit enqueued, got %d", n)
	}
	<-doneCh
	j.Stop()

	mu.Lock()
	gotCalls := apiCalls
	gotU2 := shared[u2.Text+"|zh-CN"]
	gotSaves := saveCnt
	mu.Unlock()
	if gotCalls != 1 {
		t.Fatalf("expected 1 API call, got %d", gotCalls)
	}
	if gotU2 != "循环模型通常沿符号位置分解计算。" {
		t.Fatalf("u2 not written back to SharedPut: %q", gotU2)
	}
	if gotSaves == 0 {
		t.Fatalf("expected SharedSave to be called")
	}

	// User edits in immersive bilingual should also propagate into SharedPut.
	j.Edit(u2.Key, "循环神经网络通常按符号位置分解计算。")
	mu.Lock()
	gotEdited := shared[u2.Text+"|zh-CN"]
	mu.Unlock()
	if gotEdited != "循环神经网络通常按符号位置分解计算。" {
		t.Fatalf("edited text not propagated to SharedPut: %q", gotEdited)
	}
}
