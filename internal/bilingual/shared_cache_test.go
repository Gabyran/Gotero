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

	e1, st1, _ := j.Get(u1.Key)
	if st1 != StateDone || e1.Text != "注意力机制已成为序列建模的重要组成部分。" {
		t.Fatalf("u1 from SharedGet: state=%v entry=%+v", st1, e1)
	}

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

	j.Edit(u2.Key, "循环神经网络通常按符号位置分解计算。")
	mu.Lock()
	gotEdited := shared[u2.Text+"|zh-CN"]
	mu.Unlock()
	if gotEdited != "循环神经网络通常按符号位置分解计算。" {
		t.Fatalf("edited text not propagated to SharedPut: %q", gotEdited)
	}
}

func TestJobBackfillsExistingStoreEntriesToSharedCache(t *testing.T) {
	u1 := NewUnit(UnitText, "Attention mechanisms have become an integral part of sequence modeling.")
	u2 := NewUnit(UnitHeading, "Model Architecture")
	store := Store{Dir: t.TempDir()}
	if err := store.Save("DOC_LEGACY", "zh-CN", "Paper", map[string]Entry{
		u1.Key: {Text: "旧缓存里的第一段译文。", At: 100},
		u2.Key: {Text: "人工修改过的标题译文", Edited: true, At: 200},
	}); err != nil {
		t.Fatal(err)
	}

	var (
		mu      sync.Mutex
		shared  = map[string]string{u2.Text + "|zh-CN": "旧的共享标题译文"}
		saveCnt int
	)
	j := NewJob(Options{
		Store:  store,
		Doc:    "DOC_LEGACY",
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
	j.Close()

	mu.Lock()
	got1 := shared[u1.Text+"|zh-CN"]
	got2 := shared[u2.Text+"|zh-CN"]
	gotSaves := saveCnt
	mu.Unlock()
	if got1 != "旧缓存里的第一段译文。" {
		t.Fatalf("existing store entry not backfilled to SharedPut: %q", got1)
	}
	if got2 != "人工修改过的标题译文" {
		t.Fatalf("edited store entry did not update SharedPut: %q", got2)
	}
	if gotSaves == 0 {
		t.Fatal("expected SharedSave to persist backfilled entries")
	}
}
