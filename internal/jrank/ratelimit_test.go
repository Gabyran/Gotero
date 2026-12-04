package jrank

import (
	"sync/atomic"
	"testing"
	"time"

	"gotero/internal/netlimit"
)

func TestFreeRateLimitHoldsOnlyFreeJobs(t *testing.T) {
	var limited atomic.Bool
	limited.Store(true)
	until := time.Now().Add(150 * time.Millisecond)
	free := &fakeFree{fn: func(string, string) (Free, bool, error) {
		if limited.Load() {
			return Free{}, false, &netlimit.Error{What: "OpenAlex", Until: until}
		}
		return Free{Cited: 1, H: 1}, true, nil
	}}
	l := &fakeLookup{fn: foundAll}
	s, _ := newSvc(newPrefCache(), l)
	defer s.Close()
	s.SetFreeClient(free)
	s.SetKey(testSecret)
	for _, name := range []string{"Nature", "Science", "Cell"} {
		s.Get(name, false)
	}
	for _, name := range []string{"Nature", "Science", "Cell"} {
		waitStatus(t, s, name, Found)
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(free.names()); n != 1 {
		t.Fatalf("free calls while held = %d, want 1", n)
	}
	limited.Store(false)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		done := true
		for _, name := range []string{"Nature", "Science", "Cell"} {
			if s.Get(name, false).FreeStatus != Found {
				done = false
			}
		}
		if done {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("free jobs did not resume: %v", free.names())
}
