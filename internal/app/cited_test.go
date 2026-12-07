//go:build mygo_v0_pending

package app

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/citations"
	"gotero/internal/store"
	"gotero/model"
)

type citedStub struct {
	mu     sync.Mutex
	works  map[string]citations.Work
	cross  map[string]int
	search map[string]citations.Work
	calls  int
	err    error
}

func (s *citedStub) Works(ctx context.Context, dois []string) (map[string]citations.Work, error) {
	s.mu.Lock()
	s.calls++
	out := map[string]citations.Work{}
	for _, d := range dois {
		if w, ok := s.works[d]; ok {
			out[d] = w
		}
	}
	err := s.err
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *citedStub) Search(ctx context.Context, q citations.Query) (citations.Work, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	w, ok := s.search[q.Key()]
	return w, ok, nil
}

func (s *citedStub) Crossref(ctx context.Context, dois []string) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]int{}
	for _, d := range dois {
		if n, ok := s.cross[d]; ok {
			out[d] = n
		}
	}
	return out, nil
}

func (s *citedStub) total() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

type citedCache struct {
	rows []store.CitedCountRow
}

func (c *citedCache) LoadCitedCounts() ([]store.CitedCountRow, error) { return c.rows, nil }
func (c *citedCache) SaveCitedCount(store.CitedCountRow) error        { return nil }

func citedCacheRow(key string, count int, at time.Time) store.CitedCountRow {
	data := `{"c":` + strconv.Itoa(count) + `,"s":"OpenAlex","k":true,"o":true,"a":` +
		strconv.FormatInt(at.Unix(), 10) + `}`
	return store.CitedCountRow{Key: key, Data: data, Fetched: at.Unix()}
}

func newCitedApp(t *testing.T, rows []store.CitedCountRow, f citations.Fetcher) *libFixture {
	t.Helper()
	fx := newLibFixture(t)
	fx.a.cited = citations.NewService(&citedCache{rows: rows}, f, nil)
	t.Cleanup(fx.a.cited.Close)
	fx.a.colOn["citedCount"] = true
	fx.a.reload()
	fx.tt.Frame()
	return fx
}

func citedEntryFor(t *testing.T, a *App, id int64) citations.Entry {
	t.Helper()
	r, ok := a.rowByID(id)
	if !ok || a.cited == nil {
		t.Fatalf("row %d missing", id)
	}
	return a.cited.Get(a.citedQuery(r), false)
}

func setDOI(t *testing.T, a *App, id int64, doi string) {
	t.Helper()
	if err := a.st.SetField(id, "DOI", doi); err != nil {
		t.Fatal(err)
	}
}

func TestCitedColumnExistsAndSorts(t *testing.T) {
	c, ok := columnByID("citedCount")
	if !ok {
		t.Fatal("被引次数 column missing")
	}
	if c.Kind != citedKind || !c.Sortable || !columnSortable(c) || !citedIsColumn("citedCount") {
		t.Fatalf("column = %+v", c)
	}
	for _, id := range defaultColumnIDs {
		if id == "citedCount" {
			t.Fatal("被引次数 should start hidden")
		}
	}
}

func TestCitedCellShowsCachedCount(t *testing.T) {
	f := &citedStub{}
	fx := newCitedApp(t, []store.CitedCountRow{citedCacheRow("doi:10.1000/arco", 42, time.Now())}, f)
	setDOI(t, fx.a, fx.item["ITEMAAAA"], "10.1000/ARCO")
	fx.a.reload()
	fx.tt.Frame()
	if !testerHasExact(fx.tt, "42") {
		t.Fatalf("cell missing count: %v", fx.tt.Texts())
	}
}

func TestCitedSortUsesCounts(t *testing.T) {
	now := time.Now()
	rows := []store.CitedCountRow{
		citedCacheRow("doi:10.1000/a", 5, now),
		citedCacheRow("doi:10.1000/b", 90, now),
		citedCacheRow("doi:10.1000/c", 40, now),
	}
	fx := newCitedApp(t, rows, &citedStub{})
	dois := map[string]string{"ITEMAAAA": "10.1000/a", "ITEMBBBB": "10.1000/b", "ITEMCCCC": "10.1000/c"}
	for key, doi := range dois {
		setDOI(t, fx.a, fx.item[key], doi)
	}
	fx.a.reload()
	order := func() string {
		out := ""
		for _, r := range fx.a.items {
			out += r.Title + " "
		}
		return out
	}
	fx.a.sort, fx.a.desc = "citedCount", false
	fx.a.reload()
	if got := order(); got != "Arco de la niebla Cantos de la orilla Bajo la niebla Discurso de la lluvia " {
		t.Fatalf("asc = %s", got)
	}
	fx.a.desc = true
	fx.a.reload()
	if got := order(); got != "Bajo la niebla Cantos de la orilla Arco de la niebla Discurso de la lluvia " {
		t.Fatalf("desc = %s", got)
	}
}

func TestCitedDetailShowsSourceAndRefreshes(t *testing.T) {
	now := time.Now()
	f := &citedStub{works: map[string]citations.Work{"10.1000/arco": {DOI: "10.1000/arco", Cited: 77}}}
	fx := newCitedApp(t, []store.CitedCountRow{citedCacheRow("doi:10.1000/arco", 42, now)}, f)
	id := fx.item["ITEMAAAA"]
	setDOI(t, fx.a, id, "10.1000/arco")
	fx.a.reload()
	fx.tt.Frame()
	fx.click("Arco de la niebla")
	fx.tt.Frame()
	for _, want := range []string{"被引次数", "42 次", "OpenAlex · 更新于", "刷新"} {
		if !fx.tt.HasText(want) {
			t.Fatalf("detail missing %q: %v", want, fx.tt.Texts())
		}
	}
	tall := ui.NewTester(fx.a.view, 1240, 1400)
	tall.Frame()
	if err := tall.Click("刷新"); err != nil {
		t.Fatalf("click refresh: %v", err)
	}
	tall.Frame()
	fx.tt = tall
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if citedEntryFor(t, fx.a, id).Count == 77 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	fx.tt.Frame()
	if e := citedEntryFor(t, fx.a, id); e.Count != 77 {
		t.Fatalf("refresh did not update: %+v", e)
	}
	if !fx.tt.HasText("77 次") {
		t.Fatalf("detail did not repaint: %v", fx.tt.Texts())
	}
}

func TestCitedItemMenuStartsBatch(t *testing.T) {
	f := &citedStub{works: map[string]citations.Work{"10.1000/arco": {Cited: 12}}}
	fx := newCitedApp(t, nil, f)
	setDOI(t, fx.a, fx.item["ITEMAAAA"], "10.1000/arco")
	fx.a.reload()
	fx.tt.Frame()
	fx.rightClick("Arco de la niebla")
	if !fx.tt.HasText("更新被引次数") {
		t.Fatalf("menu missing entry: %v", fx.tt.Texts())
	}
	fx.click("更新被引次数")
	fx.tt.Frame()
	fx.click("更新这个条目")
	fx.tt.Frame()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if p := fx.a.cited.Batch(); !p.Running || p.Done == p.Total {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if e := citedEntryFor(t, fx.a, fx.item["ITEMAAAA"]); e.Count != 12 {
		t.Fatalf("entry = %+v", e)
	}
}

func TestCitedSettingsPaneToggleAndUpdateAll(t *testing.T) {
	fx := newCitedApp(t, nil, &citedStub{})
	fx.a.set.pane = paneCited
	st := ui.NewTester(fx.a.settingsView, 820, 900)
	st.Frame()
	for _, want := range []string{"被引次数", "Crossref", "立即更新全部", "30 天"} {
		if !st.HasText(want) {
			t.Fatalf("settings missing %q: %v", want, st.Texts())
		}
	}
	if !fx.a.citedOn() {
		t.Fatal("被引次数 should默认开着")
	}
	if err := st.Click("启用 被引次数"); err != nil {
		t.Fatalf("click toggle: %v", err)
	}
	st.Frame()
	if fx.a.citedOn() {
		t.Fatal("toggle did not turn off")
	}
	if fx.a.columnVisible("citedCount") {
		t.Fatal("column should hide together with the switch")
	}
	if err := st.Click("开启"); err != nil {
		t.Fatalf("click toggle again: %v", err)
	}
	st.Frame()
	if !fx.a.citedOn() || !fx.a.columnVisible("citedCount") {
		t.Fatal("toggle did not turn the column back on")
	}
}

func TestCitedOffKeepsCacheButStopsAsking(t *testing.T) {
	f := &citedStub{works: map[string]citations.Work{"10.1000/arco": {Cited: 9}}}
	fx := newLibFixture(t)
	fx.a.cited = citations.NewService(&citedCache{}, f, nil)
	t.Cleanup(fx.a.cited.Close)
	if err := fx.a.st.SetPref(prefCitedOn, "false"); err != nil {
		t.Fatal(err)
	}
	fx.a.colOn["citedCount"] = true
	setDOI(t, fx.a, fx.item["ITEMAAAA"], "10.1000/arco")
	fx.a.reload()
	fx.tt.Frame()
	if f.total() != 0 {
		t.Fatalf("asked %d times while off", f.total())
	}
	if fx.tt.HasText("9 次") {
		t.Fatalf("cell should stay empty: %v", fx.tt.Texts())
	}
}

func TestCitedQueryPrefersDOIAndNeedsYearForTitles(t *testing.T) {
	a := &App{}
	q := a.citedDetailQuery(&store.Detail{
		Row:    store.Row{Title: "Un título", Date: "2019-03-01"},
		Fields: []model.Field{{Name: "DOI", Value: "https://doi.org/10.1000/XyZ"}},
	})
	if q.Key() != "doi:10.1000/xyz" {
		t.Fatalf("key = %q", q.Key())
	}
	q = a.citedDetailQuery(&store.Detail{Row: store.Row{Title: "Un título"}})
	if q.Key() != "" {
		t.Fatalf("title query without year got key %q", q.Key())
	}
	if got := citations.AuthorFamily("Pérez, Ana; Ruiz, Luis"); got != "perez" {
		t.Fatalf("family = %q", got)
	}
}
