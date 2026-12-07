package app

import (
	"context"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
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

func (st *citedStub) Works(ctx context.Context, dois []string) (map[string]citations.Work, error) {
	st.mu.Lock()
	st.calls++
	out := map[string]citations.Work{}
	for _, d := range dois {
		if w, ok := st.works[d]; ok {
			out[d] = w
		}
	}
	err := st.err
	st.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (st *citedStub) Search(ctx context.Context, q citations.Query) (citations.Work, bool, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.calls++
	w, ok := st.search[q.Key()]
	return w, ok, nil
}

func (st *citedStub) Crossref(ctx context.Context, dois []string) (map[string]int, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := map[string]int{}
	for _, d := range dois {
		if n, ok := st.cross[d]; ok {
			out[d] = n
		}
	}
	return out, nil
}

func (st *citedStub) total() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.calls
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

type citedTestFixture struct {
	a    *App
	item map[string]int64
}

func newCitedApp(t *testing.T, rows []store.CitedCountRow, f citations.Fetcher) *citedTestFixture {
	t.Helper()
	a := newV1App(t)
	if err := a.st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	a.colOn = map[string]bool{"title": true, "citedCount": true}
	a.rowExtra = map[int64]store.RowExtra{}
	a.cited = citations.NewService(&citedCache{rows: rows}, f, func(drained bool) {
		a.onUI(func() { a.citedChanged(drained) })
	})
	t.Cleanup(a.cited.Close)

	seed := []struct{ key, title string }{
		{"ITEMAAAA", "Arco de la niebla"},
		{"ITEMBBBB", "Bajo la niebla"},
		{"ITEMCCCC", "Cantos de la orilla"},
		{"ITEMDDDD", "Discurso de la lluvia"},
	}
	items := map[string]int64{}
	for _, it := range seed {
		id, err := a.st.CreateItem("journalArticle", 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.st.SetField(id, "title", it.title); err != nil {
			t.Fatal(err)
		}
		items[it.key] = id
	}
	a.reload()
	if ex, err := a.st.RowExtras([]int64{items["ITEMAAAA"], items["ITEMBBBB"], items["ITEMCCCC"], items["ITEMDDDD"]}, []string{citedField}, false, false); err == nil {
		a.rowExtra = ex
	}
	return &citedTestFixture{a: a, item: items}
}

func citedLoadExtras(t *testing.T, fx *citedTestFixture) {
	t.Helper()
	ids := make([]int64, 0, len(fx.item))
	for _, id := range fx.item {
		ids = append(ids, id)
	}
	ex, err := fx.a.st.RowExtras(ids, []string{citedField}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	fx.a.rowExtra = ex
	fx.a.reload()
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

func TestCitedCellShowsCachedCount(t *testing.T) {
	f := &citedStub{}
	fx := newCitedApp(t, []store.CitedCountRow{citedCacheRow("doi:10.1000/arco", 42, time.Now())}, f)
	setDOI(t, fx.a, fx.item["ITEMAAAA"], "10.1000/ARCO")
	citedLoadExtras(t, fx)
	r, ok := fx.a.rowByID(fx.item["ITEMAAAA"])
	if !ok {
		t.Fatal("row missing")
	}
	tt := newV1Tester(t, func() {
		ui.Row().Style(s.Width(120), s.Padding(4)).Children(func() {
			fx.a.citedCell(ui.LightTheme(), r, s.Palette.Text)
		})
	}, 200, 80)
	tt.Frame()
	if !tt.HasExactText("42") {
		t.Fatalf("cell missing count: %v", tt.Texts())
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
	citedLoadExtras(t, fx)
	sortRows := func(desc bool) string {
		list := append([]store.Row(nil), fx.a.all...)
		sort.SliceStable(list, func(i, j int) bool {
			va, vb := fx.a.citedSortValue(list[i]), fx.a.citedSortValue(list[j])
			if (va == "") != (vb == "") {
				return va != ""
			}
			if desc {
				return va > vb
			}
			return va < vb
		})
		out := ""
		for _, r := range list {
			out += r.Title + " "
		}
		return out
	}
	if got := sortRows(false); got != "Arco de la niebla Cantos de la orilla Bajo la niebla Discurso de la lluvia " {
		t.Fatalf("asc = %s", got)
	}
	if got := sortRows(true); got != "Bajo la niebla Cantos de la orilla Arco de la niebla Discurso de la lluvia " {
		t.Fatalf("desc = %s", got)
	}
}

func TestCitedDetailShowsSourceAndRefreshes(t *testing.T) {
	now := time.Now()
	f := &citedStub{works: map[string]citations.Work{"10.1000/arco": {DOI: "10.1000/arco", Cited: 77}}}
	fx := newCitedApp(t, []store.CitedCountRow{citedCacheRow("doi:10.1000/arco", 42, now)}, f)
	id := fx.item["ITEMAAAA"]
	setDOI(t, fx.a, id, "10.1000/arco")
	citedLoadExtras(t, fx)
	d, err := fx.a.st.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	fx.a.sig().detail.Set(d)

	tt := newV1Tester(t, func() {
		fx.a.useTheme()
		fx.a.langScope(func() {
			ui.Column().Style(s.Width(360), s.Padding(12)).Children(func() {
				fx.a.citedInfoRow(ui.LightTheme())
			})
		})
	}, 420, 240)
	tt.Frame()
	for _, want := range []string{"被引次数", "42 次", "OpenAlex · 更新于", "刷新"} {
		if !tt.HasText(want) {
			t.Fatalf("detail missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("刷新"); err != nil {
		t.Fatalf("click refresh: %v", err)
	}
	tt.Frame()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		drainV1UI(fx.a)
		tt.Frame()
		if citedEntryFor(t, fx.a, id).Count == 77 && tt.HasText("77 次") {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if e := citedEntryFor(t, fx.a, id); e.Count != 77 {
		t.Fatalf("refresh did not update: %+v", e)
	}
	if !tt.HasText("77 次") {
		t.Fatalf("detail did not repaint: %v", tt.Texts())
	}
}

func TestCitedUpdateStartsBatch(t *testing.T) {
	f := &citedStub{works: map[string]citations.Work{"10.1000/arco": {Cited: 12}}}
	fx := newCitedApp(t, nil, f)
	setDOI(t, fx.a, fx.item["ITEMAAAA"], "10.1000/arco")
	citedLoadExtras(t, fx)
	fx.a.citedUpdate([]int64{fx.item["ITEMAAAA"]})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		drainV1UI(fx.a)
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
	tt := newV1Tester(t, func() {
		fx.a.useTheme()
		fx.a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(fx.a.settingsCited)
			})
		})
	}, 820, 900)
	tt.Frame()
	for _, want := range []string{"怎么查", "Crossref", "立即更新全部", "30 天"} {
		if !tt.HasText(want) {
			t.Fatalf("settings missing %q: %v", want, tt.Texts())
		}
	}
	if !fx.a.citedOn() {
		t.Fatal("被引次数 should default to on")
	}
	if err := fx.a.st.SetPref(prefCitedOn, "false"); err != nil {
		t.Fatal(err)
	}
	if fx.a.citedOn() {
		t.Fatal("pref did not turn off")
	}
	if err := fx.a.st.SetPref(prefCitedOn, "true"); err != nil {
		t.Fatal(err)
	}
	if !fx.a.citedOn() {
		t.Fatal("pref did not turn back on")
	}
}

func TestCitedOffKeepsCacheButStopsAsking(t *testing.T) {
	f := &citedStub{works: map[string]citations.Work{"10.1000/arco": {Cited: 9}}}
	fx := newCitedApp(t, nil, f)
	if err := fx.a.st.SetPref(prefCitedOn, "false"); err != nil {
		t.Fatal(err)
	}
	setDOI(t, fx.a, fx.item["ITEMAAAA"], "10.1000/arco")
	citedLoadExtras(t, fx)
	r, ok := fx.a.rowByID(fx.item["ITEMAAAA"])
	if !ok {
		t.Fatal("row missing")
	}
	tt := newV1Tester(t, func() {
		ui.Row().Style(s.Width(120), s.Padding(4)).Children(func() {
			fx.a.citedCell(ui.LightTheme(), r, s.Palette.Text)
		})
	}, 200, 80)
	tt.Frame()
	if f.total() != 0 {
		t.Fatalf("asked %d times while off", f.total())
	}
	if tt.HasText("9 次") {
		t.Fatalf("cell should stay empty: %v", tt.Texts())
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
