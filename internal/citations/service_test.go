package citations

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"gotero/internal/store"
)

type fakeCache struct {
	mu     sync.Mutex
	rows   map[string]store.CitedCountRow
	saves  int
	loaded []store.CitedCountRow
}

func (c *fakeCache) LoadCitedCounts() ([]store.CitedCountRow, error) {
	return c.loaded, nil
}

func (c *fakeCache) SaveCitedCount(row store.CitedCountRow) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rows == nil {
		c.rows = map[string]store.CitedCountRow{}
	}
	c.rows[row.Key] = row
	c.saves++
	return nil
}

func (c *fakeCache) saved(key string) (store.CitedCountRow, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	row, ok := c.rows[key]
	return row, ok
}

type stubFetcher struct {
	mu      sync.Mutex
	works   map[string]Work
	cross   map[string]int
	search  map[string]Work
	titleOk map[string]bool
	calls   int
	dois    [][]string
	block   chan struct{}
	entered chan struct{}
	err     error
}

func (f *stubFetcher) Works(ctx context.Context, dois []string) (map[string]Work, error) {
	f.mu.Lock()
	f.calls++
	f.dois = append(f.dois, append([]string(nil), dois...))
	err, block, entered := f.err, f.block, f.entered
	out := map[string]Work{}
	for _, d := range dois {
		if w, ok := f.works[d]; ok {
			out[d] = w
		}
	}
	f.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (f *stubFetcher) Search(ctx context.Context, q Query) (Work, bool, error) {
	f.mu.Lock()
	f.calls++
	ok := f.titleOk[q.Key()]
	w := f.search[q.Key()]
	f.mu.Unlock()
	return w, ok, nil
}

func (f *stubFetcher) Crossref(ctx context.Context, dois []string) (map[string]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	out := map[string]int{}
	for _, d := range dois {
		if n, ok := f.cross[d]; ok {
			out[d] = n
		}
	}
	return out, nil
}

func (f *stubFetcher) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func doiQuery(id string) Query {
	return Query{DOI: "10.1000/" + id}
}

func TestParseWorksKeepsCitationCount(t *testing.T) {
	body := []byte(`{"results":[{"doi":"https://doi.org/10.1038/NATURE12373","display_name":"X","cited_by_count":42}]}`)
	got, err := parseWorks(body)
	if err != nil {
		t.Fatal(err)
	}
	w, ok := got["10.1038/nature12373"]
	if !ok {
		t.Fatalf("doi missing: %+v", got)
	}
	if w.Cited != 42 || w.Title != "X" {
		t.Fatalf("work = %+v", w)
	}
}

func TestParseWorksRejectsBrokenJSON(t *testing.T) {
	if _, err := parseWorks([]byte(`nope`)); err == nil {
		t.Fatal("broken json accepted")
	}
}

func TestParseCrossref(t *testing.T) {
	body := []byte(`{"message":{"items":[{"DOI":"10.1000/abc","is-referenced-by-count":7}]}}`)
	got, err := parseCrossref(body)
	if err != nil {
		t.Fatal(err)
	}
	if got["10.1000/abc"] != 7 {
		t.Fatalf("crossref = %+v", got)
	}
}

func TestSearchIgnoresWrongYearAuthorOrTitle(t *testing.T) {
	q := Query{Title: "Nanometre-scale thermometry in a living cell", Author: "Kucsko", Year: "2013"}
	base := oaWork{DOI: "https://doi.org/10.1038/nature12373", Title: "Nanometre-scale thermometry in a living cell",
		Cited: 1951, Year: 2013}
	base.Authors = []oaAuthorship{authorship("Georg Kucsko")}

	cases := []struct {
		name string
		mut  func(w *oaWork)
		want bool
	}{
		{"exact", func(w *oaWork) {}, true},
		{"other year", func(w *oaWork) { w.Year = 2012 }, false},
		{"other author", func(w *oaWork) { w.Authors[0].Author.Name = "Georg Muster" }, false},
		{"other title", func(w *oaWork) { w.Title = "Nanometre-scale thermometry in a dead cell" }, false},
	}
	for _, tc := range cases {
		w := base
		w.Authors = []oaAuthorship{authorship(base.Authors[0].Author.Name)}
		tc.mut(&w)
		body, err := json.Marshal(oaResponse{Results: []oaWork{w}})
		if err != nil {
			t.Fatal(err)
		}
		got, ok, err := parseSearch(body, q)
		if err != nil {
			t.Fatal(err)
		}
		if ok != tc.want {
			t.Fatalf("%s: ok = %v", tc.name, ok)
		}
		if ok && got.Cited != 1951 {
			t.Fatalf("%s: work = %+v", tc.name, got)
		}
	}
}

func TestSearchPicksHighestCountAmongExactMatches(t *testing.T) {
	q := Query{Title: "Same title", Author: "Lee", Year: "2020"}
	mk := func(doi string, cited int) oaWork {
		return oaWork{DOI: doi, Title: "Same title", Cited: cited, Year: 2020,
			Authors: []oaAuthorship{authorship("Min Lee")}}
	}
	body, err := json.Marshal(oaResponse{Results: []oaWork{mk("https://doi.org/10.1/a", 3), mk("https://doi.org/10.1/b", 9)}})
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := parseSearch(body, q)
	if err != nil || !ok {
		t.Fatalf("ok %v err %v", ok, err)
	}
	if got.Cited != 9 || got.DOI != "10.1/b" {
		t.Fatalf("work = %+v", got)
	}
}

func TestWorksPaginationSplitsFifty(t *testing.T) {
	var mu sync.Mutex
	var sizes []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		filter := r.URL.Query().Get("filter")
		parts := splitFilter(filter)
		mu.Lock()
		sizes = append(sizes, len(parts))
		mu.Unlock()
		results := make([]map[string]any, 0, len(parts))
		for _, d := range parts {
			results = append(results, map[string]any{
				"doi":            "https://doi.org/" + d,
				"display_name":   "t",
				"cited_by_count": 5,
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	}))
	defer srv.Close()

	c := NewClient()
	c.works = srv.URL
	c.doiSpan = 0
	var dois []string
	for i := 0; i < 120; i++ {
		dois = append(dois, "10.1000/x"+strconv.Itoa(i))
	}
	got, err := c.Works(context.Background(), dois)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 120 {
		t.Fatalf("got %d works", len(got))
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sizes) != 3 || sizes[0] != 50 || sizes[1] != 50 || sizes[2] != 20 {
		t.Fatalf("requests = %v", sizes)
	}
}

func splitFilter(filter string) []string {
	const prefix = "doi:"
	out := []string{}
	rest := filter
	if len(rest) >= len(prefix) && rest[:len(prefix)] == prefix {
		rest = rest[len(prefix):]
	}
	cur := ""
	for _, r := range rest {
		if r == '|' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

func TestClientSendsUserAgent(t *testing.T) {
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua = r.Header.Get("User-Agent")
		w.Write([]byte(`{"results":[]}`))
	}))
	defer srv.Close()
	c := NewClient()
	c.works = srv.URL
	c.doiSpan = 0
	if _, err := c.Works(context.Background(), []string{"10.1000/a"}); err != nil {
		t.Fatal(err)
	}
	if ua != userAgent {
		t.Fatalf("ua = %q", ua)
	}
}

func testService(t *testing.T, cache Cache, f Fetcher) *Service {
	t.Helper()
	s := NewService(cache, f, nil)
	s.SetTTL(30 * 24 * time.Hour)
	s.pause = time.Millisecond
	t.Cleanup(s.Close)
	return s
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func TestServiceCachesAndSkipsFreshRows(t *testing.T) {
	cache := &fakeCache{}
	f := &stubFetcher{works: map[string]Work{"10.1000/a": {DOI: "10.1000/a", Cited: 12}}}
	s := testService(t, cache, f)
	q := doiQuery("a")
	if e := s.Get(q, false); e.Status != Pending {
		t.Fatalf("first status = %v", e.Status)
	}
	waitFor(t, "count", func() bool { return s.Get(q, false).Status == Found })
	e := s.Get(q, false)
	if e.Count != 12 || e.Source != SourceOpenAlex {
		t.Fatalf("entry = %+v", e)
	}
	if _, ok := cache.saved(q.Key()); !ok {
		t.Fatal("not cached")
	}
	before := f.count()
	for i := 0; i < 5; i++ {
		s.Get(q, false)
	}
	time.Sleep(30 * time.Millisecond)
	if f.count() != before {
		t.Fatalf("fresh row queried again: %d -> %d", before, f.count())
	}
}

func TestServiceRefreshesExpiredRowsInBackground(t *testing.T) {
	stale := cacheRec{Count: 3, Source: SourceOpenAlex, At: time.Now().Add(-31 * 24 * time.Hour).Unix(), Set: true, OK: true}
	key := doiQuery("a").Key()
	data, _ := json.Marshal(stale)
	cache := &fakeCache{loaded: []store.CitedCountRow{{Key: key, Data: string(data), Fetched: stale.At}}}
	f := &stubFetcher{works: map[string]Work{"10.1000/a": {DOI: "10.1000/a", Cited: 77}}}
	s := testService(t, cache, f)

	e := s.Get(doiQuery("a"), false)
	if e.Status != Found || e.Count != 3 {
		t.Fatalf("stale entry = %+v", e)
	}
	waitFor(t, "refresh", func() bool { return s.Get(doiQuery("a"), false).Count == 77 })
}

func TestServiceKeepsFreshRowsFromNetwork(t *testing.T) {
	fresh := cacheRec{Count: 5, Source: SourceOpenAlex, At: time.Now().Add(-time.Hour).Unix(), Set: true, OK: true}
	key := doiQuery("a").Key()
	data, _ := json.Marshal(fresh)
	cache := &fakeCache{loaded: []store.CitedCountRow{{Key: key, Data: string(data), Fetched: fresh.At}}}
	f := &stubFetcher{works: map[string]Work{"10.1000/a": {Cited: 9}}}
	s := testService(t, cache, f)
	if e := s.Get(doiQuery("a"), false); e.Count != 5 || e.Status != Found {
		t.Fatalf("entry = %+v", e)
	}
	time.Sleep(20 * time.Millisecond)
	if f.count() != 0 {
		t.Fatalf("fresh row hit the network %d times", f.count())
	}
}

func TestServiceTakesLargerSource(t *testing.T) {
	cache := &fakeCache{}
	f := &stubFetcher{
		works: map[string]Work{"10.1000/a": {DOI: "10.1000/a", Cited: 4}},
		cross: map[string]int{"10.1000/a": 11},
	}
	s := testService(t, cache, f)
	s.Get(doiQuery("a"), false)
	waitFor(t, "count", func() bool { return s.Get(doiQuery("a"), false).Status == Found })
	e := s.Get(doiQuery("a"), false)
	if e.Count != 11 || e.Source != SourceCrossref {
		t.Fatalf("entry = %+v", e)
	}
}

func TestServiceMarksMissingWithoutError(t *testing.T) {
	cache := &fakeCache{}
	s := testService(t, cache, &stubFetcher{})
	q := doiQuery("nothing")
	s.Get(q, false)
	waitFor(t, "missing", func() bool { return s.Get(q, false).Status == Missing })
}

func TestServiceTitleQueryNeedsTitleAuthorYear(t *testing.T) {
	if k := (Query{Title: "Some Title", Author: "Lee"}).Key(); k != "" {
		t.Fatalf("key without year = %q", k)
	}
	if k := (Query{DOI: "https://doi.org/10.1/ABC."}).Key(); k != "doi:10.1/abc" {
		t.Fatalf("doi key = %q", k)
	}
	q := Query{Title: "Some Title", Author: "Lee", Year: "2020"}
	if k := q.Key(); k == "" {
		t.Fatal("title key empty")
	}
	cache := &fakeCache{}
	f := &stubFetcher{search: map[string]Work{q.Key(): {DOI: "10.1/x", Cited: 2}}, titleOk: map[string]bool{q.Key(): true}}
	s := testService(t, cache, f)
	s.Get(q, false)
	waitFor(t, "found", func() bool { return s.Get(q, false).Status == Found })
	if e := s.Get(q, false); e.Count != 2 {
		t.Fatalf("entry = %+v", e)
	}
}

func TestBatchSplitsAndCounts(t *testing.T) {
	cache := &fakeCache{}
	works := map[string]Work{}
	for i := 0; i < 60; i++ {
		d := "10.1000/b" + strconv.Itoa(i)
		works[d] = Work{DOI: d, Cited: i}
	}
	f := &stubFetcher{works: works}
	s := testService(t, cache, f)
	qs := make([]Query, 0, 60)
	for i := 0; i < 60; i++ {
		qs = append(qs, doiQuery("b"+strconv.Itoa(i)))
	}
	s.StartBatch(qs)
	waitFor(t, "batch", func() bool {
		p := s.Batch()
		return !p.Running && p.Done == p.Total
	})
	p := s.Batch()
	if p.Total != 60 || p.Found != 60 || p.Missing != 0 {
		t.Fatalf("progress = %+v", p)
	}
	f.mu.Lock()
	groups := len(f.dois)
	f.mu.Unlock()
	if groups != 2 {
		t.Fatalf("doi requests = %d", groups)
	}
}

func TestBatchCancelStopsRequests(t *testing.T) {
	cache := &fakeCache{}
	block := make(chan struct{})
	entered := make(chan struct{}, 1)
	f := &stubFetcher{works: map[string]Work{}, block: block, entered: entered}
	s := testService(t, cache, f)
	qs := make([]Query, 0, 60)
	for i := 0; i < 60; i++ {
		qs = append(qs, doiQuery("c"+strconv.Itoa(i)))
	}
	s.StartBatch(qs)
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("batch never started")
	}
	s.CancelBatch()
	waitFor(t, "cancel", func() bool { return !s.Batch().Running })
	p := s.Batch()
	if !p.Paused || p.Remaining == 0 {
		t.Fatalf("progress = %+v", p)
	}
	close(block)
	time.Sleep(20 * time.Millisecond)
	if g := s.Batch(); g.Done != p.Done {
		t.Fatalf("batch kept running after cancel: %+v", g)
	}
}

func TestRefreshIgnoresFreshTTL(t *testing.T) {
	fresh := cacheRec{Count: 1, Source: SourceOpenAlex, At: time.Now().Unix(), Set: true, OK: true}
	key := doiQuery("a").Key()
	data, _ := json.Marshal(fresh)
	cache := &fakeCache{loaded: []store.CitedCountRow{{Key: key, Data: string(data), Fetched: fresh.At}}}
	f := &stubFetcher{works: map[string]Work{"10.1000/a": {Cited: 8}}}
	s := testService(t, cache, f)
	if n := s.Refresh([]Query{doiQuery("a")}); n != 1 {
		t.Fatalf("refresh queued %d", n)
	}
	waitFor(t, "refresh", func() bool { return s.Get(doiQuery("a"), false).Count == 8 })
}
