package jrank

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"gotero/internal/store"
)

type fakeCache struct {
	mu   sync.Mutex
	rows []store.JournalRankRow
}

func (f *fakeCache) LoadJournalRanks() ([]store.JournalRankRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]store.JournalRankRow(nil), f.rows...), nil
}

func (f *fakeCache) SaveJournalRank(r store.JournalRankRow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows = append(f.rows, r)
	return nil
}

func (f *fakeCache) saved() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.rows)
}

type fakeLookup struct {
	mu    sync.Mutex
	calls []string
	gate  chan struct{}
	fn    func(name string) (Rank, bool, error)
}

func (f *fakeLookup) Lookup(ctx context.Context, key, name string) (Rank, bool, error) {
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return Rank{}, false, ctx.Err()
		}
	}
	f.mu.Lock()
	f.calls = append(f.calls, name)
	f.mu.Unlock()
	return f.fn(name)
}

func (f *fakeLookup) Verify(context.Context, string) error { return nil }

func (f *fakeLookup) names() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func sampleRank() Rank { return Rank{Official: map[string]string{"sci": "Q1"}} }

func foundAll(string) (Rank, bool, error) { return sampleRank(), true, nil }

func newSvc(c Cache, l Lookup) (*Service, chan bool) {
	ch := make(chan bool, 256)
	s := NewService(c, l, func(d bool) { ch <- d })
	s.pause = 0
	return s, ch
}

func waitStatus(t *testing.T, s *Service, name string, want Status) Entry {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if e := s.Get(name, false); e.Status == want {
			return e
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("%s did not reach status %d, last %+v", name, want, s.Get(name, false))
	return Entry{}
}

func waitSaved(t *testing.T, c *fakeCache, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if c.saved() == want {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("saved = %d, want %d", c.saved(), want)
}

func TestNoKeyMeansNoRequests(t *testing.T) {
	l := &fakeLookup{fn: foundAll}
	s, _ := newSvc(&fakeCache{}, l)
	defer s.Close()
	if e := s.Get("Nature", true); e.Status != None {
		t.Fatalf("status = %d", e.Status)
	}
	if len(l.names()) != 0 {
		t.Fatal("should not query without a key")
	}
}

func TestFetchCachesAndDedupes(t *testing.T) {
	l := &fakeLookup{fn: foundAll}
	c := &fakeCache{}
	s, _ := newSvc(c, l)
	defer s.Close()
	s.SetKey(testSecret)
	s.Get("Nature", false)
	s.Get(" NATURE ", false)
	e := waitStatus(t, s, "nature", Found)
	if e.Rank.Official["sci"] != "Q1" {
		t.Fatalf("rank = %+v", e.Rank)
	}
	if got := l.names(); len(got) != 1 {
		t.Fatalf("calls = %v", got)
	}
	waitSaved(t, c, 1)
}

func TestMissingIsCachedAndExpires(t *testing.T) {
	l := &fakeLookup{fn: func(string) (Rank, bool, error) { return Rank{}, false, nil }}
	s, _ := newSvc(&fakeCache{}, l)
	defer s.Close()
	s.SetKey(testSecret)
	s.Get("Unknown Journal", false)
	waitStatus(t, s, "Unknown Journal", Missing)
	if len(l.names()) != 1 {
		t.Fatalf("calls = %v", l.names())
	}
	base := time.Now()
	s.mu.Lock()
	s.now = func() time.Time { return base.Add(missingTTL + time.Hour) }
	s.mu.Unlock()
	s.Get("Unknown Journal", false)
	deadline := time.Now().Add(3 * time.Second)
	for len(l.names()) < 2 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if len(l.names()) != 2 {
		t.Fatalf("expired entry was not fetched again: %v", l.names())
	}
}

func TestStaleEntryStillShows(t *testing.T) {
	data, _ := json.Marshal(sampleRank())
	c := &fakeCache{rows: []store.JournalRankRow{{Key: Normalize("Nature"), Name: "Nature", Data: string(data), Found: true,
		Fetched: time.Now().Add(-2 * foundTTL).Unix()}}}
	l := &fakeLookup{fn: foundAll}
	s, _ := newSvc(c, l)
	defer s.Close()
	s.SetKey(testSecret)
	if e := s.Get("Nature", false); e.Status != Found {
		t.Fatalf("status = %d", e.Status)
	}
	deadline := time.Now().Add(3 * time.Second)
	for len(l.names()) < 1 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if len(l.names()) != 1 {
		t.Fatal("stale entry should refresh in the background")
	}
}

func TestBadKeyStopsQueue(t *testing.T) {
	l := &fakeLookup{fn: func(string) (Rank, bool, error) { return Rank{}, false, ErrBadKey }, gate: make(chan struct{})}
	s, _ := newSvc(&fakeCache{}, l)
	defer s.Close()
	s.SetKey(testSecret)
	s.Get("A", false)
	s.Get("B", false)
	s.Get("C", false)
	close(l.gate)
	waitStatus(t, s, "A", BadKey)
	if !s.KeyRejected() {
		t.Fatal("key should be rejected")
	}
	time.Sleep(20 * time.Millisecond)
	if got := l.names(); len(got) != 1 {
		t.Fatalf("bad key should stop further requests: %v", got)
	}
	l.fn = foundAll
	s.SetKey("another")
	if s.KeyRejected() {
		t.Fatal("new key should clear the rejection")
	}
	waitStatus(t, s, "A", Pending)
	s.Get("A", false)
	waitStatus(t, s, "A", Found)
}

func TestNetworkFailureIsNotCached(t *testing.T) {
	fail := errors.New("offline")
	l := &fakeLookup{fn: func(string) (Rank, bool, error) { return Rank{}, false, fail }}
	c := &fakeCache{}
	s, _ := newSvc(c, l)
	defer s.Close()
	s.SetKey(testSecret)
	s.Get("Nature", false)
	waitStatus(t, s, "Nature", Failed)
	if c.saved() != 0 {
		t.Fatal("failure must not be cached")
	}
	if len(l.names()) != 1 {
		t.Fatalf("should not retry at once: %v", l.names())
	}
	base := time.Now()
	s.mu.Lock()
	s.now = func() time.Time { return base.Add(failRetry + time.Minute) }
	s.mu.Unlock()
	l.mu.Lock()
	l.fn = foundAll
	l.mu.Unlock()
	s.Get("Nature", false)
	waitStatus(t, s, "Nature", Found)
}

func TestFrontRequestJumpsQueue(t *testing.T) {
	l := &fakeLookup{fn: foundAll, gate: make(chan struct{}, 8)}
	s, _ := newSvc(&fakeCache{}, l)
	defer s.Close()
	s.SetKey(testSecret)
	s.Get("First", false)
	s.Get("Second", false)
	s.Get("Third", false)
	s.Get("Third", true)
	for i := 0; i < 3; i++ {
		l.gate <- struct{}{}
	}
	waitStatus(t, s, "Second", Found)
	got := l.names()
	if len(got) != 3 || got[2] != "Second" {
		t.Fatalf("order = %v", got)
	}
}

func TestRequestAllCountsDistinctPending(t *testing.T) {
	l := &fakeLookup{fn: foundAll, gate: make(chan struct{})}
	s, ch := newSvc(&fakeCache{}, l)
	defer s.Close()
	s.SetKey(testSecret)
	<-ch
	n := s.RequestAll([]string{"A", "a", "B", "", "B"})
	if n != 2 {
		t.Fatalf("n = %d", n)
	}
	close(l.gate)
	deadline := time.After(3 * time.Second)
	for {
		select {
		case d := <-ch:
			if d {
				return
			}
		case <-deadline:
			t.Fatal("never drained")
		}
	}
}

func TestClearingKeyStopsLookups(t *testing.T) {
	l := &fakeLookup{fn: foundAll, gate: make(chan struct{}, 8)}
	s, _ := newSvc(&fakeCache{}, l)
	defer s.Close()
	s.SetKey(testSecret)
	s.Get("A", false)
	s.Get("B", false)
	s.SetKey("")
	l.gate <- struct{}{}
	time.Sleep(20 * time.Millisecond)
	if got := l.names(); len(got) > 1 {
		t.Fatalf("calls = %v", got)
	}
	if e := s.Get("A", false); e.Status != None {
		t.Fatalf("status = %d", e.Status)
	}
}

func TestCloseCancelsInFlight(t *testing.T) {
	l := &fakeLookup{fn: foundAll, gate: make(chan struct{})}
	s, _ := newSvc(&fakeCache{}, l)
	s.SetKey(testSecret)
	s.Get("A", false)
	done := make(chan struct{})
	go func() { s.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close hung")
	}
}
