package citations

import (
	"testing"
	"time"

	"gotero/internal/netlimit"
)

func TestRateLimitHoldsQueueUntilRetryAfter(t *testing.T) {
	f := &stubFetcher{works: map[string]Work{
		"10.1000/a": {DOI: "10.1000/a", Cited: 3},
		"10.1000/b": {DOI: "10.1000/b", Cited: 4},
	}}
	f.err = &netlimit.Error{What: "OpenAlex", Until: time.Now().Add(150 * time.Millisecond)}
	s := testService(t, &fakeCache{}, f)
	s.Request([]Query{doiQuery("a"), doiQuery("b")})
	waitFor(t, "hold", func() bool { _, held := s.Held(); return held })
	time.Sleep(60 * time.Millisecond)
	if n := f.count(); n != 1 {
		t.Fatalf("calls while held = %d, want 1", n)
	}
	f.mu.Lock()
	f.err = nil
	f.mu.Unlock()
	waitFor(t, "resume", func() bool {
		return s.Get(doiQuery("a"), false).Status == Found && s.Get(doiQuery("b"), false).Status == Found
	})
}
