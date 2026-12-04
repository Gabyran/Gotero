package netlimit

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func resp(code int, retry string) *http.Response {
	r := &http.Response{StatusCode: code, Header: http.Header{}}
	if retry != "" {
		r.Header.Set("Retry-After", retry)
	}
	return r
}

func TestCheck(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		r    *http.Response
		want time.Duration
		ok   bool
	}{
		{"ok", resp(200, ""), 0, false},
		{"server error", resp(500, "30"), 0, false},
		{"503 without header", resp(503, ""), 0, false},
		{"429 seconds", resp(429, "51960"), 51960 * time.Second, true},
		{"429 no header", resp(429, ""), DefaultWait, true},
		{"429 date", resp(429, now.Add(2*time.Hour).Format(http.TimeFormat)), 2 * time.Hour, true},
		{"429 capped", resp(429, "999999"), MaxWait, true},
		{"503 seconds", resp(503, "120"), 2 * time.Minute, true},
	}
	for _, c := range cases {
		err := Check(c.r, "OpenAlex", now)
		until, ok := Until(err)
		if ok != c.ok {
			t.Fatalf("%s: limited = %v, want %v", c.name, ok, c.ok)
		}
		if ok && until.Sub(now) != c.want {
			t.Fatalf("%s: wait = %s, want %s", c.name, until.Sub(now), c.want)
		}
	}
}

func TestUntilSeesWrappedError(t *testing.T) {
	at := time.Now().Add(time.Hour)
	err := fmt.Errorf("lookup: %w", &Error{What: "OpenAlex", Until: at})
	if got, ok := Until(err); !ok || !got.Equal(at) {
		t.Fatalf("Until = %v %v", got, ok)
	}
	if _, ok := Until(errors.New("boom")); ok {
		t.Fatal("plain error is not a limit")
	}
}
