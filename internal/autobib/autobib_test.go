package autobib

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gotero/internal/connector"
	"gotero/internal/store"
)

func autobibOpenStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	return st
}

func autobibAddCollection(t *testing.T, st *store.Store, key, name, parentKey string) {
	t.Helper()
	if err := st.Exec(`INSERT INTO collections(key, library, name, parent_key, version) VALUES(?, 1, ?, ?, 1)`, key, name, parentKey); err != nil {
		t.Fatal(err)
	}
}

func autobibSaveItem(t *testing.T, st *store.Store, data connector.ItemData) connector.Item {
	t.Helper()
	saved, err := st.SaveItems(context.Background(), 1, []connector.ItemData{data})
	if err != nil || len(saved) != 1 {
		t.Fatalf("save item: %+v %v", saved, err)
	}
	return saved[0]
}

func TestLoadSave(t *testing.T) {
	st := autobibOpenStore(t)
	got, err := Load(st)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty load: %+v %v", got, err)
	}

	targets := []Target{
		{ID: "t1", Path: "/tmp/a.bib", Format: FormatBibTeX, LibraryID: 1, ScopeName: "All"},
		{ID: "t2", Path: "/tmp/b.bib", Format: FormatBibLaTeX, LibraryID: 1, CollectionKey: "C1", ScopeName: "Sub"},
	}
	if err := Save(st, targets); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err = Load(st)
	if err != nil || len(got) != 2 || got[0] != targets[0] || got[1] != targets[1] {
		t.Fatalf("roundtrip load: %+v %v", got, err)
	}

	if err := st.SetPref(PrefKey, "{bad json"); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(st); err == nil {
		t.Fatal("expected error on bad json")
	}
}

func TestBuildFilteringAndHierarchy(t *testing.T) {
	st := autobibOpenStore(t)
	ctx := context.Background()

	autobibAddCollection(t, st, "ROOT", "Root", "")
	autobibAddCollection(t, st, "CHILD", "Child", "ROOT")
	autobibAddCollection(t, st, "GRAND", "Grand", "CHILD")
	autobibAddCollection(t, st, "OTHER", "Other", "")

	b1 := autobibSaveItem(t, st, connector.ItemData{ItemType: "book", Title: "Book 1", Collections: []string{"ROOT"}})
	_ = autobibSaveItem(t, st, connector.ItemData{ItemType: "journalArticle", Title: "Art 1", Collections: []string{"GRAND"}})
	_ = autobibSaveItem(t, st, connector.ItemData{ItemType: "book", Title: "Other Book", Collections: []string{"OTHER"}})
	_ = autobibSaveItem(t, st, connector.ItemData{ItemType: "attachment", Title: "Standalone Att", Collections: []string{"ROOT"}})
	_ = autobibSaveItem(t, st, connector.ItemData{ItemType: "note", Title: "Standalone Note", Collections: []string{"ROOT"}})
	_ = autobibSaveItem(t, st, connector.ItemData{ItemType: "annotation", Title: "Standalone Ann", Collections: []string{"ROOT"}})
	_ = autobibSaveItem(t, st, connector.ItemData{ItemType: "book", Title: "Child With Parent", ParentItem: b1.Key, Collections: []string{"ROOT"}})

	_, countAll, err := Build(ctx, st, Target{LibraryID: 1, Format: FormatBibTeX})
	if err != nil || countAll != 3 {
		t.Fatalf("all library build: count=%d err=%v", countAll, err)
	}

	_, countRoot, err := Build(ctx, st, Target{LibraryID: 1, CollectionKey: "ROOT", Format: FormatBibLaTeX})
	if err != nil || countRoot != 2 {
		t.Fatalf("root collection build: count=%d err=%v", countRoot, err)
	}

	_, countGrand, err := Build(ctx, st, Target{LibraryID: 1, CollectionKey: "GRAND", Format: FormatBibTeX})
	if err != nil || countGrand != 1 {
		t.Fatalf("grand collection build: count=%d err=%v", countGrand, err)
	}

	_, _, err = Build(ctx, st, Target{LibraryID: 1, CollectionKey: "MISSING", Format: FormatBibTeX})
	if err == nil || err.Error() != "分类不存在了" {
		t.Fatalf("missing collection err: %v", err)
	}
}

func TestBuildLeavesOutChosenFields(t *testing.T) {
	st := autobibOpenStore(t)
	autobibSaveItem(t, st, connector.ItemData{ItemType: "journalArticle", Title: "Deep learning", Extra: map[string]any{"DOI": "10.1038/nature14539", "abstractNote": "Resumen", "volume": "521"}})
	complete, _, err := Build(context.Background(), st, Target{Format: FormatBibTeX, LibraryID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(complete), "doi = {10.1038/nature14539}") || !strings.Contains(string(complete), "abstract = {Resumen}") {
		t.Fatalf("default output lost fields:\n%s", complete)
	}
	trimmed, _, err := Build(context.Background(), st, Target{Format: FormatBibTeX, LibraryID: 1, Omit: "doi,abstract"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(trimmed), "doi") || strings.Contains(string(trimmed), "abstract") || !strings.Contains(string(trimmed), "volume = {521}") {
		t.Fatalf("chosen fields were not left out:\n%s", trimmed)
	}
}

func TestWriteAndSync(t *testing.T) {
	dir := t.TempDir()
	bibPath := filepath.Join(dir, "refs.bib")

	changed, err := Write(bibPath, []byte("entry1"))
	if err != nil || !changed {
		t.Fatalf("first write: changed=%v err=%v", changed, err)
	}
	info1, err := os.Stat(bibPath)
	if err != nil {
		t.Fatal(err)
	}

	changed, err = Write(bibPath, []byte("entry1"))
	if err != nil || changed {
		t.Fatalf("same content write: changed=%v err=%v", changed, err)
	}
	info2, err := os.Stat(bibPath)
	if err != nil || !info1.ModTime().Equal(info2.ModTime()) {
		t.Fatalf("file was modified on identical write")
	}

	missingPath := filepath.Join(dir, "no_such_dir", "refs.bib")
	if _, err := Write(missingPath, []byte("x")); err == nil || err.Error() != "文件夹不存在" {
		t.Fatalf("missing dir err: %v", err)
	}

	if os.Geteuid() != 0 && runtime.GOOS != "windows" {
		roDir := filepath.Join(dir, "ro")
		if err := os.Mkdir(roDir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o755) })
		if _, err := Write(filepath.Join(roDir, "refs.bib"), []byte("x")); err == nil || err.Error() != "写不进去：没有权限" {
			t.Fatalf("readonly dir err: %v", err)
		}
	}

	st := autobibOpenStore(t)
	ctx := context.Background()
	autobibSaveItem(t, st, connector.ItemData{ItemType: "book", Title: "T1"})
	autobibSaveItem(t, st, connector.ItemData{ItemType: "book", Title: "T2"})

	t1 := Target{ID: "1", Path: filepath.Join(dir, "t1.bib"), Format: FormatBibTeX, LibraryID: 1}
	t2 := Target{ID: "2", Path: filepath.Join(dir, "t2.bib"), Format: FormatBibLaTeX, LibraryID: 1, CollectionKey: "NOPE"}
	if err := Save(st, []Target{t1, t2}); err != nil {
		t.Fatal(err)
	}

	results := SyncAll(ctx, st)
	if len(results) != 2 {
		t.Fatalf("syncAll len: %d", len(results))
	}
	if results[0].Count != 2 || !results[0].Changed || results[0].Err != nil {
		t.Fatalf("res[0]: %+v", results[0])
	}
	if _, err := os.Stat(t1.Path); err != nil {
		t.Fatalf("t1 file not written: %v", err)
	}
	if results[1].Err == nil || results[1].Err.Error() != "分类不存在了" {
		t.Fatalf("res[1]: %+v", results[1])
	}

	resAgain := SyncOne(ctx, st, t1)
	if resAgain.Count != 2 || resAgain.Changed || resAgain.Err != nil {
		t.Fatalf("syncOne second time: %+v", resAgain)
	}
}

func TestRunnerLifecycleDebounceKickAndRecover(t *testing.T) {
	st := autobibOpenStore(t)
	dir := t.TempDir()
	bibPath := filepath.Join(dir, "auto.bib")
	target := Target{ID: "auto", Path: bibPath, Format: FormatBibTeX, LibraryID: 1}
	if err := Save(st, []Target{target}); err != nil {
		t.Fatal(err)
	}
	autobibSaveItem(t, st, connector.ItemData{ItemType: "book", Title: "Init"})

	var calls atomic.Int32
	var lastCount atomic.Int32
	var panicOnce atomic.Bool
	panicOnce.Store(true)

	r := NewRunner(st, func(assigned int, results []Result) {
		if len(results) > 0 {
			lastCount.Store(int32(results[0].Count))
		}
		calls.Add(1)
		if panicOnce.CompareAndSwap(true, false) {
			panic("boom in callback")
		}
	})
	r.tick = 15 * time.Millisecond
	r.quiet = 35 * time.Millisecond

	r.Stop()
	r.Start()
	r.Start()

	autobibWaitFor(t, time.Second, func() bool { return calls.Load() >= 1 })
	if _, err := os.Stat(bibPath); err != nil {
		t.Fatalf("initial run did not write file: %v", err)
	}
	if lastCount.Load() != 1 {
		t.Fatalf("expected count 1, got %d", lastCount.Load())
	}

	r.Kick()
	autobibWaitFor(t, time.Second, func() bool { return calls.Load() >= 2 })

	before := calls.Load()
	_ = os.Remove(bibPath)
	autobibSaveItem(t, st, connector.ItemData{ItemType: "book", Title: "Second"})
	autobibWaitFor(t, time.Second, func() bool { return calls.Load() > before })
	if lastCount.Load() != 2 {
		t.Fatalf("expected count 2 after debounce change, got %d", lastCount.Load())
	}

	r.Stop()
	r.Stop()
}

func TestRunnerEventDrivenSyncsWithoutPolling(t *testing.T) {
	st := autobibOpenStore(t)
	dir := t.TempDir()
	bibPath := filepath.Join(dir, "event.bib")
	target := Target{ID: "event", Path: bibPath, Format: FormatBibTeX, LibraryID: 1}
	if err := Save(st, []Target{target}); err != nil {
		t.Fatal(err)
	}
	autobibSaveItem(t, st, connector.ItemData{ItemType: "book", Title: "Init"})

	var calls atomic.Int32
	var lastCount atomic.Int32
	r := NewRunner(st, func(assigned int, results []Result) {
		if len(results) > 0 {
			lastCount.Store(int32(results[0].Count))
		}
		calls.Add(1)
	})
	r.tick = 10 * time.Second
	r.quiet = 30 * time.Millisecond
	r.Start()
	t.Cleanup(r.Stop)

	autobibWaitFor(t, time.Second, func() bool { return calls.Load() >= 1 })
	before := calls.Load()
	autobibSaveItem(t, st, connector.ItemData{ItemType: "book", Title: "EventDriven"})
	autobibWaitFor(t, 400*time.Millisecond, func() bool { return calls.Load() > before })
	if lastCount.Load() != 2 {
		t.Fatalf("expected count 2 after event-driven write, got %d", lastCount.Load())
	}
}

func autobibWaitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timeout waiting for condition")
}

func TestBuildFollowsTheFieldsChosenForEachType(t *testing.T) {
	st := autobibOpenStore(t)
	autobibSaveItem(t, st, connector.ItemData{ItemType: "journalArticle", Title: "Deep learning", Extra: map[string]any{"DOI": "10.1038/nature14539", "volume": "521", "date": "2015-05-28"}})
	autobibSaveItem(t, st, connector.ItemData{ItemType: "conferencePaper", Title: "Residual", Extra: map[string]any{"DOI": "10.1109/cvpr", "volume": "4", "eventPlace": "Las Vegas"}})
	build := func() string {
		t.Helper()
		out, _, err := Build(context.Background(), st, Target{Format: FormatBibTeX, LibraryID: 1, Omit: "by-type"})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	untouched := build()
	for _, want := range []string{"volume = {521}", "address = {Las Vegas}"} {
		if !strings.Contains(untouched, want) {
			t.Errorf("starting choice lost %q:\n%s", want, untouched)
		}
	}
	for _, gone := range []string{"doi", "month", "volume = {4}"} {
		if strings.Contains(untouched, gone) {
			t.Errorf("starting choice kept %q:\n%s", gone, untouched)
		}
	}
	if err := st.SetPref("export.bibFieldsByType", `{"journalArticle":["doi"],"conferencePaper":["volume"]}`); err != nil {
		t.Fatal(err)
	}
	chosen := build()
	for _, want := range []string{"doi = {10.1038/nature14539}", "volume = {4}"} {
		if !strings.Contains(chosen, want) {
			t.Errorf("saved choice lost %q:\n%s", want, chosen)
		}
	}
	for _, gone := range []string{"volume = {521}", "10.1109/cvpr", "Las Vegas"} {
		if strings.Contains(chosen, gone) {
			t.Errorf("saved choice kept %q:\n%s", gone, chosen)
		}
	}
}
