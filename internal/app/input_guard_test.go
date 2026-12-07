package app

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
	"gotero/internal/translate"
)

type blockingLookupTranslator struct {
	calls   atomic.Int32
	started chan struct{}
	release chan struct{}
	once    sync.Once
	items   []translate.Item
}

func (b *blockingLookupTranslator) Import(context.Context, []byte, translate.ImportOptions) (*translate.ImportResult, error) {
	return &translate.ImportResult{}, nil
}

func (b *blockingLookupTranslator) Export(context.Context, []translate.Item, translate.ExportOptions) (*translate.ExportResult, error) {
	return &translate.ExportResult{}, nil
}

func (b *blockingLookupTranslator) Lookup(ctx context.Context, id string) (*translate.LookupResult, error) {
	b.calls.Add(1)
	b.once.Do(func() { close(b.started) })
	select {
	case <-b.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &translate.LookupResult{Items: b.items}, nil
}

func TestLookupGuardSingleFlight(t *testing.T) {
	a, _ := freshApp(t)
	tr := &blockingLookupTranslator{
		started: make(chan struct{}),
		release: make(chan struct{}),
		items:   []translate.Item{{"itemType": "book", "title": "Single Flight Book"}},
	}
	a.imp.translator = func(context.Context) (translate.Translator, func(), error) {
		return tr, func() {}, nil
	}

	a.addID = "10.1038/guard-test"
	tt := newV1Tester(t, a.addView, 460, 180)
	tt.Frame()

	if info, ok := tt.AccessByRole(ui.RoleButton, "添加"); !ok || info.Disabled {
		t.Fatalf("button before lookup = (%+v, ok=%v), want enabled", info, ok)
	}

	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-tr.started:
	case <-time.After(2 * time.Second):
		t.Fatal("first lookup did not start")
	}

	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RoleButton, "添加"); !ok || !info.Disabled {
		t.Fatalf("button while lookup busy = (%+v, ok=%v), want disabled", info, ok)
	}
	if !tt.HasText("查询中…") {
		t.Fatalf("missing busy message 查询中… in %v", tt.Texts())
	}

	// Second trigger while in-flight (both via UI click and direct lookup() call) must be ignored.
	_ = tt.Click("添加")
	a.lookup()
	if got := tr.calls.Load(); got != 1 {
		t.Fatalf("lookup calls while busy = %d, want 1", got)
	}

	close(tr.release)
	a.settle()
	tt.Frame()

	if got := tr.calls.Load(); got != 1 {
		t.Fatalf("total lookup calls = %d, want 1", got)
	}
	if a.addMsg != "添加了 1 条" || !tt.HasText("添加了 1 条") {
		t.Fatalf("addMsg = %q (texts=%v), want %q", a.addMsg, tt.Texts(), "添加了 1 条")
	}
	var savedCount int
	for _, row := range a.all {
		if row.Title == "Single Flight Book" {
			savedCount++
		}
	}
	if savedCount != 1 {
		t.Fatalf("saved Single Flight Book count = %d, want 1", savedCount)
	}
	if info, ok := tt.AccessByRole(ui.RoleButton, "添加"); !ok || info.Disabled {
		t.Fatalf("button after lookup finished = (%+v, ok=%v), want enabled", info, ok)
	}

	// A subsequent lookup after completion must be allowed.
	a.lookup()
	a.settle()
	if got := tr.calls.Load(); got != 2 {
		t.Fatalf("calls after second lookup = %d, want 2", got)
	}
}

func TestLookupGuardEmptyIDDoesNotLock(t *testing.T) {
	a, _ := freshApp(t)
	a.addID = "   "
	a.lookup()
	if a.addMsg != "先填 DOI 或 ISBN" {
		t.Fatalf("addMsg = %q, want %q", a.addMsg, "先填 DOI 或 ISBN")
	}
	if a.addBusy {
		t.Fatal("empty lookup left busy=true")
	}
}

func TestSearchDebounceCoalescesRapidInput(t *testing.T) {
	a, _ := freshApp(t)
	_ = addRefreshTestBook(t, a, "Alpha Paper", 0)
	_ = addRefreshTestBook(t, a, "Target abcdefghij Book", 0)
	a.refreshLibrary(0)

	var mu sync.Mutex
	var queries []string
	a.srch.findFn = func(conds []store.Condition, opts store.FindOptions) (*store.Result, error) {
		mu.Lock()
		for _, c := range conds {
			queries = append(queries, c.Value)
		}
		mu.Unlock()
		return a.st.Find(conds, opts)
	}

	tt := newV1Tester(t, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(a.quickSearchBar)
	}, 420, 60)
	tt.Frame()
	if err := tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	for _, ch := range "abcdefghij" {
		tt.Type(string(ch))
		tt.Frame()
	}

	// Immediately after 10 keystrokes within <150ms, no filter query should have executed yet.
	a.settle()
	mu.Lock()
	earlyCount := len(queries)
	mu.Unlock()
	if earlyCount != 0 {
		t.Fatalf("queries run before 150ms debounce = %d, want 0", earlyCount)
	}

	time.Sleep(220 * time.Millisecond)
	a.settle()

	mu.Lock()
	gotQueries := append([]string(nil), queries...)
	mu.Unlock()
	if len(gotQueries) != 1 {
		t.Fatalf("queries run after 150ms debounce = %v (len=%d), want 1 query", gotQueries, len(gotQueries))
	}
	if gotQueries[0] != "abcdefghij" {
		t.Fatalf("executed query = %q, want %q", gotQueries[0], "abcdefghij")
	}
	if a.srch.text != "abcdefghij" {
		t.Fatalf("search text = %q, want %q", a.srch.text, "abcdefghij")
	}
	if items := a.sig().items.Peek(); len(items) != 1 || items[0].Title != "Target abcdefghij Book" {
		t.Fatalf("filtered items = %+v, want only Target abcdefghij Book", items)
	}
}

func TestSearchDebounceClearAndModeImmediate(t *testing.T) {
	a, _ := freshApp(t)
	_ = addRefreshTestBook(t, a, "Alpha Paper", 0)
	_ = addRefreshTestBook(t, a, "Beta Paper", 0)
	a.refreshLibrary(0)

	var findCalls atomic.Int32
	a.srch.findFn = func(conds []store.Condition, opts store.FindOptions) (*store.Result, error) {
		findCalls.Add(1)
		return a.st.Find(conds, opts)
	}

	var mu sync.Mutex
	var delays []time.Duration
	var callbacks []func()
	var timers []*time.Timer
	a.srch.debounceAfter = func(d time.Duration, fn func()) *time.Timer {
		mu.Lock()
		delays = append(delays, d)
		callbacks = append(callbacks, fn)
		tm := time.NewTimer(time.Hour)
		timers = append(timers, tm)
		mu.Unlock()
		return tm
	}
	t.Cleanup(func() {
		mu.Lock()
		for _, tm := range timers {
			tm.Stop()
		}
		mu.Unlock()
	})

	tt := newV1Tester(t, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(a.quickSearchBar)
	}, 420, 60)
	tt.Frame()
	if err := tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("Alpha")
	tt.Frame()

	mu.Lock()
	if len(delays) == 0 || delays[len(delays)-1] != 150*time.Millisecond {
		mu.Unlock()
		t.Fatalf("debounce delays = %v, want 150ms", delays)
	}
	pendingCb := callbacks[len(callbacks)-1]
	mu.Unlock()

	// Fire the latest debounce callback; settles immediately to filter to Alpha Paper.
	pendingCb()
	a.settle()
	if items := a.sig().items.Peek(); len(items) != 1 || items[0].Title != "Alpha Paper" {
		t.Fatalf("after debounced search items = %+v, want Alpha Paper", items)
	}

	// Switching search mode runs immediately without scheduling debounce.
	beforeMode := findCalls.Load()
	a.setQuickMode(store.ModeTitleCreatorYear)
	if findCalls.Load() != beforeMode+1 {
		t.Fatalf("setQuickMode find calls = %d, want %d", findCalls.Load(), beforeMode+1)
	}

	// Typing again schedules a pending debounce, then clicking clear executes immediately
	// and suppresses the stale debounce callback even if it fires afterwards.
	tt.Type("X")
	tt.Frame()
	mu.Lock()
	staleCb := callbacks[len(callbacks)-1]
	mu.Unlock()

	if err := tt.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.srch.text != "" {
		t.Fatalf("after clear text = %q, want empty", a.srch.text)
	}
	if len(a.sig().items.Peek()) != 2 {
		t.Fatalf("after immediate clear items len = %d, want 2", len(a.sig().items.Peek()))
	}

	seqAfterClear := a.srch.seq
	staleCb()
	a.settle()
	if a.srch.seq != seqAfterClear {
		t.Fatalf("stale debounce ran after clear: seq %d -> %d", seqAfterClear, a.srch.seq)
	}
}

func TestDupCountIgnoresStaleResult(t *testing.T) {
	a, _ := freshApp(t)
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var call atomic.Int32

	a.dupFindFn = func(int) ([][]int64, error) {
		n := call.Add(1)
		if n == 1 {
			close(firstStarted)
			<-releaseFirst
			return [][]int64{{1, 2}, {3, 4}, {5, 6}}, nil // count = 6 (stale)
		}
		return [][]int64{{10, 11}}, nil // count = 2 (latest)
	}

	done1 := a.refreshDupCount()
	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first refreshDupCount did not start")
	}

	done2 := a.refreshDupCount()
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		t.Fatal("second refreshDupCount did not finish")
	}
	if got := a.dupCount(); got != 2 {
		t.Fatalf("dupCount after newer call = %d, want 2", got)
	}

	close(releaseFirst)
	select {
	case <-done1:
	case <-time.After(2 * time.Second):
		t.Fatal("first refreshDupCount did not finish")
	}
	if got := a.dupCount(); got != 2 {
		t.Fatalf("dupCount overwritten by stale call = %d, want 2", got)
	}
}
