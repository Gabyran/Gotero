package bilingual

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sync"
	"testing"
)

func TestSavePreservesEditedAndDiskOnlyWhenStaleSnapshotSaved(t *testing.T) {
	st := Store{Dir: t.TempDir()}
	const doc, target = "doc-1", "zh-CN"

	initEntries := map[string]Entry{
		"k1": {Text: "初始译文1", Model: "m1", At: 100},
		"k2": {Text: "初始译文2", Model: "m1", At: 100},
	}
	if err := st.Save(doc, target, "paper.pdf", initEntries); err != nil {
		t.Fatalf("initial save: %v", err)
	}

	// A 读取快照
	snapA, err := st.Load(doc, target)
	if err != nil {
		t.Fatalf("load A: %v", err)
	}

	// B 读取并写入手改条目（k1 At 更大）以及一条新条目 k3
	snapB, err := st.Load(doc, target)
	if err != nil {
		t.Fatalf("load B: %v", err)
	}
	snapB["k1"] = Entry{Text: "用户手改译文", Edited: true, Model: "m1", At: 200}
	snapB["k3"] = Entry{Text: "B 新增条目", Model: "m2", At: 200}
	if err := st.Save(doc, target, "paper.pdf", snapB); err != nil {
		t.Fatalf("save B: %v", err)
	}

	// A 更新 k2 后将旧快照整份写回（其中 k1 仍是 At=100，且不含 k3）
	snapA["k2"] = Entry{Text: "A 更新译文2", Model: "m1", At: 250}
	if err := st.Save(doc, target, "paper.pdf", snapA); err != nil {
		t.Fatalf("save A: %v", err)
	}

	got, err := st.Load(doc, target)
	if err != nil {
		t.Fatalf("load final: %v", err)
	}
	if got["k1"].Text != "用户手改译文" || !got["k1"].Edited || got["k1"].At != 200 {
		t.Fatalf("k1 overwritten by stale snapshot: %+v", got["k1"])
	}
	if got["k2"].Text != "A 更新译文2" || got["k2"].At != 250 {
		t.Fatalf("k2 not updated: %+v", got["k2"])
	}
	if got["k3"].Text != "B 新增条目" || got["k3"].At != 200 {
		t.Fatalf("k3 lost after A save: %+v", got["k3"])
	}
}

func TestSaveMergeRulesAndInputMapImmutable(t *testing.T) {
	st := Store{Dir: t.TempDir()}
	const doc, target = "doc-merge", "zh-CN"

	onDisk := map[string]Entry{
		"newer-incoming": {Text: "旧盘上", Edited: true, At: 100},
		"equal-at":       {Text: "盘上同时间戳", Model: "m1", At: 200},
		"older-incoming": {Text: "盘上更新", Edited: true, At: 300},
		"disk-only":      {Text: "仅盘上有", Off: true, At: 150},
	}
	if err := st.Save(doc, target, "doc.pdf", onDisk); err != nil {
		t.Fatalf("seed save: %v", err)
	}

	incoming := map[string]Entry{
		"newer-incoming": {Text: "传入更新", Model: "m2", At: 101},
		"equal-at":       {Text: "传入同时间戳", Model: "m2", At: 200},
		"older-incoming": {Text: "传入更旧", Model: "m2", At: 250},
		"incoming-only":  {Text: "仅传入有", Model: "m2", At: 50},
	}
	incomingCopy := make(map[string]Entry, len(incoming))
	for k, v := range incoming {
		incomingCopy[k] = v
	}

	if err := st.Save(doc, target, "doc.pdf", incoming); err != nil {
		t.Fatalf("merge save: %v", err)
	}

	if !reflect.DeepEqual(incoming, incomingCopy) {
		t.Fatalf("Save mutated caller map: got %+v, want %+v", incoming, incomingCopy)
	}

	got, err := st.Load(doc, target)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := map[string]Entry{
		"newer-incoming": {Text: "传入更新", Model: "m2", At: 101},
		"equal-at":       {Text: "传入同时间戳", Model: "m2", At: 200},
		"older-incoming": {Text: "盘上更新", Edited: true, At: 300},
		"disk-only":      {Text: "仅盘上有", Off: true, At: 150},
		"incoming-only":  {Text: "仅传入有", Model: "m2", At: 50},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("merged entries = %+v, want %+v", got, want)
	}
}

func TestSaveCorruptFileTreatedAsEmptyAndFormatPreserved(t *testing.T) {
	st := Store{Dir: t.TempDir()}
	const doc, target = "doc-corrupt", "zh-CN"

	if err := os.WriteFile(st.path(doc, target), []byte("{not-json"), 0o644); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	in := map[string]Entry{
		"k1": {Text: "译文", Edited: true, Model: "gpt", At: 42},
	}
	if err := st.Save(doc, target, "title.pdf", in); err != nil {
		t.Fatalf("save over corrupt file: %v", err)
	}

	raw, err := os.ReadFile(st.path(doc, target))
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal raw json: %v", err)
	}
	if parsed["v"] != float64(1) || parsed["doc"] != doc || parsed["target"] != target || parsed["title"] != "title.pdf" {
		t.Fatalf("unexpected file header: %+v", parsed)
	}
	got, err := st.Load(doc, target)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("got %+v, want %+v", got, in)
	}
	if stats := st.Stats(); stats.Docs != 1 || stats.Bytes == 0 {
		t.Fatalf("stats = %+v", stats)
	}
	if err := st.Clear(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if stats := st.Stats(); stats.Docs != 0 {
		t.Fatalf("stats after clear = %+v", stats)
	}
}

func TestConcurrentSaveDifferentKeysPreserved(t *testing.T) {
	st := Store{Dir: t.TempDir()}
	const doc, target = "doc-conc", "zh-CN"
	const workers = 2
	const perWorker = 25

	var wg sync.WaitGroup
	errs := make(chan error, workers*perWorker)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				k := fmt.Sprintf("w%d-k%d", id, i)
				m := map[string]Entry{
					k: {Text: "t-" + k, Model: "m", At: int64(100 + i)},
				}
				if err := st.Save(doc, target, "conc.pdf", m); err != nil {
					errs <- err
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent save err: %v", err)
	}

	got, err := st.Load(doc, target)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(got) != workers*perWorker {
		t.Fatalf("got %d entries, want %d", len(got), workers*perWorker)
	}
	for w := 0; w < workers; w++ {
		for i := 0; i < perWorker; i++ {
			k := fmt.Sprintf("w%d-k%d", w, i)
			if e, ok := got[k]; !ok || e.Text != "t-"+k {
				t.Fatalf("missing or wrong entry %s: %+v (ok=%v)", k, e, ok)
			}
		}
	}
}
