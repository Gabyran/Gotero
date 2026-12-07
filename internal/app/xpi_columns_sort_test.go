package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"gotero/internal/store"
	"gotero/internal/xpi"
)

type xpiasyncFetcher struct {
	vals  map[int64]string
	delay time.Duration
	err   error

	mu  sync.Mutex
	bat [][]int64
}

func (f *xpiasyncFetcher) get(ctx context.Context, pluginID, dataKey string, ids []int64) (map[int64]string, error) {
	f.mu.Lock()
	f.bat = append(f.bat, append([]int64(nil), ids...))
	delay, err, vals := f.delay, f.err, f.vals
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	out := make(map[int64]string, len(ids))
	for _, id := range ids {
		out[id] = vals[id]
	}
	return out, nil
}

func (f *xpiasyncFetcher) batch(i int) []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i < 0 || i >= len(f.bat) {
		return nil
	}
	return append([]int64(nil), f.bat[i]...)
}

func xpiasyncRows(ids ...int64) []store.Row {
	out := make([]store.Row, len(ids))
	for i, id := range ids {
		out[i] = store.Row{ID: id}
	}
	return out
}

func xpiasyncIDs(rows []store.Row) []int64 {
	out := make([]int64, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func xpiasyncEqual(got []store.Row, want ...int64) bool {
	ids := xpiasyncIDs(got)
	if len(ids) != len(want) {
		return false
	}
	for i := range ids {
		if ids[i] != want[i] {
			return false
		}
	}
	return true
}

func TestXPISortRowsByNumbers(t *testing.T) {
	rows := xpiasyncRows(1, 2, 3, 4)
	vals := map[int64]string{1: "10", 2: "2", 3: "", 4: " 3.5 "}
	xpiasyncSortRows(rows, vals, false)
	if !xpiasyncEqual(rows, 2, 4, 1, 3) {
		t.Fatalf("asc = %v", xpiasyncIDs(rows))
	}
	xpiasyncSortRows(rows, vals, true)
	if !xpiasyncEqual(rows, 1, 4, 2, 3) {
		t.Fatalf("desc = %v", xpiasyncIDs(rows))
	}
}

func TestXPISortRowsByText(t *testing.T) {
	rows := xpiasyncRows(1, 2, 3, 4)
	vals := map[int64]string{1: "擦", 2: "阿", 3: "", 4: "波"}
	xpiasyncSortRows(rows, vals, false)
	if !xpiasyncEqual(rows, 2, 4, 1, 3) {
		t.Fatalf("pinyin asc = %v", xpiasyncIDs(rows))
	}
	xpiasyncSortRows(rows, vals, true)
	if !xpiasyncEqual(rows, 1, 4, 2, 3) {
		t.Fatalf("pinyin desc = %v", xpiasyncIDs(rows))
	}
}

func TestXPISortRowsMixedNumeric(t *testing.T) {
	rows := xpiasyncRows(1, 2, 3)
	vals := map[int64]string{1: "10", 2: "9a", 3: "2"}
	xpiasyncSortRows(rows, vals, false)
	if !xpiasyncEqual(rows, 3, 2, 1) {
		t.Fatalf("mixed = %v", xpiasyncIDs(rows))
	}
}

func TestXPISortRowsStaleDropped(t *testing.T) {
	a := &App{}
	a.xpiCols.defs = xcolsDefs()
	a.sort = "xpi:score@test:score"
	a.all = xpiasyncRows(1, 2, 3)
	a.setItems(a.all)
	vals := map[int64]string{1: "3", 2: "1", 3: "2"}
	stale := xpiasyncNextSort()
	xpiasyncNextSort()
	if a.xpiasyncApplySort(stale, 3, vals, false) {
		t.Fatal("stale sort applied")
	}
	if !xpiasyncEqual(a.sig().items.Peek(), 1, 2, 3) {
		t.Fatalf("items changed: %v", xpiasyncIDs(a.sig().items.Peek()))
	}
	if !a.xpiasyncApplySort(xpiasyncSortLive.Load(), 3, vals, false) {
		t.Fatal("current sort dropped")
	}
	if !xpiasyncEqual(a.sig().items.Peek(), 2, 3, 1) {
		t.Fatalf("items = %v", xpiasyncIDs(a.sig().items.Peek()))
	}
}

func TestXPISortRowsByPluginAsync(t *testing.T) {
	a := &App{}
	a.xpiCols.defs = xcolsDefs()
	a.sort = "xpi:score@test:score"
	a.all = xpiasyncRows(1, 2, 3)
	a.setItems(a.all)
	fet := &xpiasyncFetcher{vals: map[int64]string{1: "c", 2: "a", 3: ""}}
	a.xpiCols.fetch = fet.get
	if !a.sortRowsByPlugin(a.all) {
		t.Fatal("plugin column not sorted")
	}
	wp4aSettle(a)
	if !xpiasyncEqual(a.sig().items.Peek(), 2, 1, 3) {
		t.Fatalf("items = %v", xpiasyncIDs(a.sig().items.Peek()))
	}
}

func TestXPISortRowsByPluginNotPlugin(t *testing.T) {
	a := &App{}
	a.xpiCols.defs = xcolsDefs()
	a.sort = "title"
	if a.sortRowsByPlugin(xpiasyncRows(1, 2)) {
		t.Fatal("title must not use plugin sort")
	}
}

func TestXPISortRowsByPluginLimit(t *testing.T) {
	a := &App{}
	a.xpiCols.defs = xcolsDefs()
	a.sort = "xpi:score@test:score"
	rows := make([]store.Row, xpiasyncSortLimit+50)
	for i := range rows {
		rows[i] = store.Row{ID: int64(i + 1)}
	}
	a.all = rows
	a.setItems(rows)
	fet := &xpiasyncFetcher{}
	a.xpiCols.fetch = fet.get
	if !a.sortRowsByPlugin(a.all) {
		t.Fatal("plugin column not sorted")
	}
	wp4aSettle(a)
	ids := fet.batch(0)
	if len(ids) != xpiasyncSortLimit {
		t.Fatalf("fetched %d ids, want %d", len(ids), xpiasyncSortLimit)
	}
	if ids[0] != 1 || ids[len(ids)-1] != int64(xpiasyncSortLimit) {
		t.Fatalf("ids = %d..%d", ids[0], ids[len(ids)-1])
	}
}

func TestXPISortRowsByPluginError(t *testing.T) {
	a := &App{}
	a.xpiCols.defs = xcolsDefs()
	a.sort = "xpi:score@test:score"
	a.all = xpiasyncRows(1, 2, 3)
	a.setItems(a.all)
	fet := &xpiasyncFetcher{err: context.DeadlineExceeded}
	a.xpiCols.fetch = fet.get
	a.sortRowsByPlugin(a.all)
	wp4aSettle(a)
	if !xpiasyncEqual(a.sig().items.Peek(), 1, 2, 3) {
		t.Fatalf("items changed on error: %v", xpiasyncIDs(a.sig().items.Peek()))
	}
}

func TestXPISortRowsByPluginKeepsScope(t *testing.T) {
	a := &App{}
	a.xpiCols.defs = xcolsDefs()
	a.sort = "xpi:score@test:score"
	a.all = xpiasyncRows(1, 2, 3)
	a.setItems(a.all)
	fet := &xpiasyncFetcher{delay: 60 * time.Millisecond, vals: map[int64]string{1: "3", 2: "1", 3: "2"}}
	a.xpiCols.fetch = fet.get
	if !a.sortRowsByPlugin(a.all) {
		t.Fatal("plugin column not sorted")
	}
	a.sort = "title"
	xpiasyncNextSort()
	wp4aSettle(a)
	if !xpiasyncEqual(a.sig().items.Peek(), 1, 2, 3) {
		t.Fatalf("stale result applied: %v", xpiasyncIDs(a.sig().items.Peek()))
	}
}

func TestXPISortRowsPluginValues(t *testing.T) {
	a := &App{}
	a.xpiCols.defs = []xpi.ColumnInfo{{PluginID: "score@test", PluginName: "打分", DataKey: "score", Label: "分数"}}
	a.sort = "xpi:score@test:score"
	a.all = xpiasyncRows(1, 2)
	a.setItems(a.all)
	fet := &xpiasyncFetcher{vals: map[int64]string{1: "", 2: "1"}}
	a.xpiCols.fetch = fet.get
	a.sortRowsByPlugin(a.all)
	wp4aSettle(a)
	if !xpiasyncEqual(a.sig().items.Peek(), 2, 1) {
		t.Fatalf("items = %v", xpiasyncIDs(a.sig().items.Peek()))
	}
}
