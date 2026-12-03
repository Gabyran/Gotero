package jrank

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gotero/internal/store"
)

type prefCache struct {
	*fakeCache
	mu    sync.Mutex
	prefs map[string]string
}

func newPrefCache(rows ...store.JournalRankRow) *prefCache {
	return &prefCache{fakeCache: &fakeCache{rows: rows}, prefs: map[string]string{}}
}

func (p *prefCache) Pref(key, def string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v, ok := p.prefs[key]; ok {
		return v
	}
	return def
}

func (p *prefCache) SetPref(key, val string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if val == "" {
		delete(p.prefs, key)
		return nil
	}
	p.prefs[key] = val
	return nil
}

type fakeFree struct {
	mu    sync.Mutex
	calls []string
	gate  chan struct{}
	fn    func(name, issn string) (Free, bool, error)
}

func (f *fakeFree) Lookup(ctx context.Context, name, issn string) (Free, bool, error) {
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return Free{}, false, ctx.Err()
		}
	}
	f.mu.Lock()
	f.calls = append(f.calls, name+"|"+issn)
	f.mu.Unlock()
	if f.fn == nil {
		return Free{}, false, nil
	}
	return f.fn(name, issn)
}

func (f *fakeFree) names() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func waitBatch(t *testing.T, s *Service, want func(BatchProgress) bool) BatchProgress {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if p := s.Batch(); want(p) {
			return p
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("batch never matched, last %+v", s.Batch())
	return BatchProgress{}
}

func TestFoundCacheLastsHalfAYear(t *testing.T) {
	now := time.Now().Unix()
	data := `{"r":{"o":{"sci":"Q1"}},"ra":` + itoa64(now) + `,"rk":true}`
	row := store.JournalRankRow{Key: Key("Nature", ""), Name: "Nature", Found: true, Fetched: now, Data: data}
	c := newPrefCache(row)
	l := &fakeLookup{fn: foundAll}
	s, _ := newSvc(c, l)
	defer s.Close()
	s.SetKey(testSecret)
	if e := s.Get("Nature", false); e.Status != Found || e.Rank.Official["sci"] != "Q1" {
		t.Fatalf("entry = %+v", e)
	}
	time.Sleep(20 * time.Millisecond)
	if len(l.names()) != 0 {
		t.Fatalf("fresh cache should not refetch: %v", l.names())
	}
}

func TestLegacyCacheRowStillLoads(t *testing.T) {
	row := store.JournalRankRow{Key: "nature", Name: "Nature", Found: true, Fetched: time.Now().Unix(),
		Data: `{"o":{"sciif":"48.5"}}`}
	s, _ := newSvc(newPrefCache(row), &fakeLookup{fn: foundAll})
	defer s.Close()
	s.SetKey(testSecret)
	if e := s.Get("Nature", false); e.Status != Found || e.Rank.Official["sciif"] != "48.5" {
		t.Fatalf("entry = %+v", e)
	}
}

func TestStaleRankRefreshesButStaysVisible(t *testing.T) {
	row := store.JournalRankRow{Key: Key("Nature", ""), Name: "Nature", Found: true,
		Fetched: time.Now().Add(-foundTTL - time.Hour).Unix(), Data: `{"o":{"sciif":"1.0"}}`}
	l := &fakeLookup{fn: func(string) (Rank, bool, error) {
		return Rank{Official: map[string]string{"sciif": "2.0"}}, true, nil
	}}
	s, _ := newSvc(newPrefCache(row), l)
	defer s.Close()
	s.SetKey(testSecret)
	if e := s.Get("Nature", false); e.Rank.Official["sciif"] != "1.0" {
		t.Fatalf("stale value should show first: %+v", e)
	}
	waitStatus(t, s, "Nature", Found)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && s.Get("Nature", false).Rank.Official["sciif"] != "2.0" {
		time.Sleep(2 * time.Millisecond)
	}
	if got := s.Get("Nature", false).Rank.Official["sciif"]; got != "2.0" {
		t.Fatalf("refreshed value = %q", got)
	}
}

func TestRefreshIgnoresFreshCache(t *testing.T) {
	l := &fakeLookup{fn: foundAll}
	s, _ := newSvc(newPrefCache(), l)
	defer s.Close()
	s.SetKey(testSecret)
	s.Get("Nature", false)
	waitStatus(t, s, "Nature", Found)
	if n := s.RefreshVenues([]Venue{{Name: "Nature"}}); n != 1 {
		t.Fatalf("pending = %d", n)
	}
	deadline := time.Now().Add(3 * time.Second)
	for len(l.names()) < 2 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if len(l.names()) != 2 {
		t.Fatalf("refresh should refetch: %v", l.names())
	}
}

func TestISSNWinsOverName(t *testing.T) {
	l := &fakeLookup{fn: foundAll}
	s, _ := newSvc(newPrefCache(), l)
	defer s.Close()
	s.SetKey(testSecret)
	s.GetISSN("Nature", "0028-0836", false)
	s.GetISSN("NATURE (London)", "00280836", false)
	waitStatusISSN(t, s, "NATURE (London)", "0028-0836", Found)
	if got := l.names(); len(got) != 1 {
		t.Fatalf("calls = %v", got)
	}
}

func waitStatusISSN(t *testing.T, s *Service, name, issn string, want Status) Entry {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if e := s.GetISSN(name, issn, false); e.Status == want {
			return e
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("%s did not reach %d", name, want)
	return Entry{}
}

func TestFreeSourceWorksWithoutKey(t *testing.T) {
	free := &fakeFree{fn: func(string, string) (Free, bool, error) {
		return Free{Name: "Nature", Cited: 24.19, H: 1861, DOAJ: true}, true, nil
	}}
	l := &fakeLookup{fn: foundAll}
	s, _ := newSvc(newPrefCache(), l)
	defer s.Close()
	s.SetFreeClient(free)
	e := s.Get("Nature", false)
	if e.Status != None || e.FreeStatus != Pending {
		t.Fatalf("entry = %+v", e)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && s.Get("Nature", false).FreeStatus != Found {
		time.Sleep(2 * time.Millisecond)
	}
	e = s.Get("Nature", false)
	if e.FreeStatus != Found || e.Free.Cited != 24.19 {
		t.Fatalf("entry = %+v", e)
	}
	if len(l.names()) != 0 {
		t.Fatal("no key means no easyScholar request")
	}
	if len(free.names()) != 1 {
		t.Fatalf("free calls = %v", free.names())
	}
}

func TestFreeCanBeTurnedOff(t *testing.T) {
	free := &fakeFree{fn: func(string, string) (Free, bool, error) { return Free{Cited: 1, H: 1}, true, nil }}
	s, _ := newSvc(newPrefCache(), &fakeLookup{fn: foundAll})
	defer s.Close()
	s.SetFreeClient(free)
	s.SetFree(false)
	if e := s.Get("Nature", false); e.FreeStatus != None || e.Status != None {
		t.Fatalf("entry = %+v", e)
	}
	if len(free.names()) != 0 {
		t.Fatal("free source is off")
	}
}

func TestCacheRowKeepsBothSources(t *testing.T) {
	free := &fakeFree{fn: func(string, string) (Free, bool, error) { return Free{Cited: 1.5, H: 3}, true, nil }}
	c := newPrefCache()
	l := &fakeLookup{fn: foundAll}
	s, _ := newSvc(c, l)
	s.SetFreeClient(free)
	s.SetKey(testSecret)
	s.Get("Nature", false)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		e := s.Get("Nature", false)
		if e.Status == Found && e.FreeStatus == Found {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	s.Close()
	rows := c.fakeCache.rows
	if len(rows) == 0 {
		t.Fatal("nothing saved")
	}
	last := rows[len(rows)-1]
	s2, _ := newSvc(c, &fakeLookup{fn: foundAll})
	defer s2.Close()
	s2.SetKey(testSecret)
	s2.SetFreeClient(free)
	if e := s2.Get("Nature", false); e.Status != Found || e.FreeStatus != Found || e.Free.Cited != 1.5 {
		t.Fatalf("restored = %+v from %+v", e, last)
	}
}

func TestBatchCountsEachVenueOnce(t *testing.T) {
	l := &fakeLookup{fn: func(name string) (Rank, bool, error) {
		if name == "Missing" {
			return Rank{}, false, nil
		}
		return sampleRank(), true, nil
	}}
	s, _ := newSvc(newPrefCache(), l)
	defer s.Close()
	s.SetKey(testSecret)
	s.StartBatch([]Venue{{Name: "A"}, {Name: "A"}, {Name: "B"}, {Name: "Missing"}})
	p := waitBatch(t, s, func(p BatchProgress) bool { return !p.Running && p.Done == p.Total })
	if p.Total != 3 || p.Found != 2 || p.Missing != 1 {
		t.Fatalf("progress = %+v", p)
	}
	if len(l.names()) != 3 {
		t.Fatalf("calls = %v", l.names())
	}
}

func TestBatchCancelAndResume(t *testing.T) {
	gate := make(chan struct{}, 1)
	l := &fakeLookup{fn: foundAll, gate: gate}
	s, _ := newSvc(newPrefCache(), l)
	defer s.Close()
	s.SetKey(testSecret)
	s.StartBatch([]Venue{{Name: "A"}, {Name: "B"}, {Name: "C"}})
	gate <- struct{}{}
	waitBatch(t, s, func(p BatchProgress) bool { return p.Done >= 1 })
	s.CancelBatch()
	p := waitBatch(t, s, func(p BatchProgress) bool { return !p.Running })
	if p.Remaining < 1 {
		t.Fatalf("remaining = %+v", p)
	}
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case gate <- struct{}{}:
			case <-stop:
				return
			}
		}
	}()
	defer close(stop)
	s.ResumeBatch()
	waitBatch(t, s, func(p BatchProgress) bool { return !p.Running && p.Remaining == 0 })
	done := s.Batch()
	if done.Done != 3 || done.Found != 3 {
		t.Fatalf("progress = %+v", done)
	}
}

func TestBatchSurvivesRestart(t *testing.T) {
	c := newPrefCache()
	gate := make(chan struct{}, 1)
	l := &fakeLookup{fn: foundAll, gate: gate}
	s, _ := newSvc(c, l)
	s.SetKey(testSecret)
	s.StartBatch([]Venue{{Name: "A"}, {Name: "B"}, {Name: "C"}})
	gate <- struct{}{}
	waitBatch(t, s, func(p BatchProgress) bool { return p.Done >= 1 })
	s.CancelBatch()
	waitBatch(t, s, func(p BatchProgress) bool { return !p.Running })
	s.Close()
	if c.Pref(prefBatch, "") == "" {
		t.Fatal("remaining venues should be persisted")
	}
	s2, _ := newSvc(c, &fakeLookup{fn: foundAll})
	defer s2.Close()
	s2.SetKey(testSecret)
	p := s2.Batch()
	if !p.Paused || p.Remaining == 0 {
		t.Fatalf("restored = %+v", p)
	}
	s2.ResumeBatch()
	waitBatch(t, s2, func(p BatchProgress) bool { return !p.Running && p.Remaining == 0 })
	if p := s2.Batch(); p.Done != p.Total {
		t.Fatalf("resumed = %+v", p)
	}
	if c.Pref(prefBatch, "") != "" {
		t.Fatal("finished batch should be cleared")
	}
}

func TestBatchStopsOnBadKey(t *testing.T) {
	l := &fakeLookup{fn: func(string) (Rank, bool, error) { return Rank{}, false, ErrBadKey }}
	s, _ := newSvc(newPrefCache(), l)
	defer s.Close()
	s.SetKey(testSecret)
	s.StartBatch([]Venue{{Name: "A"}, {Name: "B"}})
	p := waitBatch(t, s, func(p BatchProgress) bool { return !p.Running })
	if p.Failed == 0 && p.Missing == 0 {
		t.Fatalf("progress = %+v", p)
	}
	if !s.KeyRejected() {
		t.Fatal("key should be rejected")
	}
}

func TestBatchRecordsFreeSourceToo(t *testing.T) {
	free := &fakeFree{fn: func(string, string) (Free, bool, error) { return Free{Cited: 0.5, H: 2}, true, nil }}
	s, _ := newSvc(newPrefCache(), &fakeLookup{fn: foundAll})
	defer s.Close()
	s.SetFreeClient(free)
	s.StartBatch([]Venue{{Name: "Revista de Filología Española"}})
	p := waitBatch(t, s, func(p BatchProgress) bool { return !p.Running })
	if p.Found != 1 || p.Total != 1 {
		t.Fatalf("progress = %+v", p)
	}
	if e := s.Get("Revista de Filología Española", false); e.FreeStatus != Found {
		t.Fatalf("entry = %+v", e)
	}
}

func TestRefreshClearsFailureBackoff(t *testing.T) {
	boom := errors.New("offline")
	l := &fakeLookup{fn: func(string) (Rank, bool, error) { return Rank{}, false, boom }}
	s, _ := newSvc(newPrefCache(), l)
	defer s.Close()
	s.SetKey(testSecret)
	s.Get("Nature", false)
	waitStatus(t, s, "Nature", Failed)
	l.mu.Lock()
	l.fn = foundAll
	l.mu.Unlock()
	if n := s.RefreshVenues([]Venue{{Name: "Nature"}}); n != 1 {
		t.Fatalf("pending = %d", n)
	}
	waitStatus(t, s, "Nature", Found)
}

func TestErrorMessagesStayShort(t *testing.T) {
	s, _ := newSvc(newPrefCache(), &fakeLookup{fn: func(string) (Rank, bool, error) {
		return Rank{}, false, errors.New("连不上 easyScholar: dial tcp: no such host")
	}})
	defer s.Close()
	s.SetKey(testSecret)
	s.Get("Nature", false)
	e := waitStatus(t, s, "Nature", Failed)
	if strings.Contains(e.Rank.Official["sciif"], "test") {
		t.Fatal("no secrets in entries")
	}
}

func itoa64(v int64) string { return strconv.FormatInt(v, 10) }

func TestBatchProgressIsSavedWhenQuitting(t *testing.T) {
	c := newPrefCache()
	gate := make(chan struct{}, 1)
	s, _ := newSvc(c, &fakeLookup{fn: foundAll, gate: gate})
	s.SetKey(testSecret)
	s.StartBatch([]Venue{{Name: "A"}, {Name: "B"}, {Name: "C"}})
	gate <- struct{}{}
	waitBatch(t, s, func(p BatchProgress) bool { return p.Done >= 1 })
	s.Close()
	if c.Pref(prefBatch, "") == "" {
		t.Fatal("quitting in the middle should keep the rest for later")
	}
}
