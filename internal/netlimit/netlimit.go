package netlimit

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultWait = 15 * time.Minute
	MaxWait     = 24 * time.Hour
)

type Error struct {
	What  string
	Until time.Time
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s 限流，%s 后再试", e.What, e.Until.Local().Format("01-02 15:04"))
}

func Check(resp *http.Response, what string, now time.Time) error {
	if resp == nil {
		return nil
	}
	ra := strings.TrimSpace(resp.Header.Get("Retry-After"))
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
	case resp.StatusCode == http.StatusServiceUnavailable && ra != "":
	default:
		return nil
	}
	return &Error{What: what, Until: now.Add(retryAfter(ra, now))}
}

func retryAfter(v string, now time.Time) time.Duration {
	d := DefaultWait
	if v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			d = time.Duration(n) * time.Second
		} else if t, err := http.ParseTime(v); err == nil {
			d = t.Sub(now)
		}
	}
	if d < time.Second {
		d = time.Second
	}
	return min(d, MaxWait)
}

func Until(err error) (time.Time, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e.Until, true
	}
	return time.Time{}, false
}
