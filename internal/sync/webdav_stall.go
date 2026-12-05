package sync

import (
	"context"
	"errors"
	"io"
	"net/http"
	gosync "sync"
	"time"
)

// ErrWebDAVStalled is returned when a WebDAV transfer makes no forward I/O
// progress for longer than the configured stall timeout.
var ErrWebDAVStalled = errors.New("sync: webdav connection stalled")

const defaultWebDAVStallTimeout = 45 * time.Second

// webdavStallTransport wraps an http.RoundTripper so large PDF uploads and
// downloads can run as long as bytes keep moving, while hung connections fail
// promptly after stallTimeout of zero progress.
type webdavStallTransport struct {
	base         http.RoundTripper
	stallTimeout time.Duration
}

func newDefaultWebDAVHTTPClient() *http.Client {
	var base http.RoundTripper
	if dt, ok := http.DefaultTransport.(*http.Transport); ok {
		tr := dt.Clone()
		tr.TLSHandshakeTimeout = 15 * time.Second
		tr.ResponseHeaderTimeout = 60 * time.Second
		base = tr
	} else {
		base = http.DefaultTransport
	}
	return &http.Client{
		Transport: &webdavStallTransport{
			base:         base,
			stallTimeout: defaultWebDAVStallTimeout,
		},
		CheckRedirect: webdavCheckRedirect,
	}
}

type stallWatch struct {
	mu      gosync.Mutex
	timeout time.Duration
	timer   *time.Timer
	cancel  context.CancelCauseFunc
	stopped bool
}

func newStallWatch(timeout time.Duration, cancel context.CancelCauseFunc) *stallWatch {
	w := &stallWatch{
		timeout: timeout,
		cancel:  cancel,
	}
	w.timer = time.AfterFunc(timeout, func() {
		w.mu.Lock()
		stopped := w.stopped
		w.mu.Unlock()
		if !stopped {
			cancel(ErrWebDAVStalled)
		}
	})
	return w
}

func (w *stallWatch) touch() {
	w.mu.Lock()
	if !w.stopped && w.timer != nil {
		w.timer.Reset(w.timeout)
	}
	w.mu.Unlock()
}

func (w *stallWatch) stop() {
	w.mu.Lock()
	if !w.stopped {
		w.stopped = true
		if w.timer != nil {
			w.timer.Stop()
		}
		w.cancel(nil)
	}
	w.mu.Unlock()
}

type stallReadCloser struct {
	rc    io.ReadCloser
	ctx   context.Context
	watch *stallWatch
	close bool // if true, Close stops the watch (response body)
}

func (s *stallReadCloser) Read(p []byte) (int, error) {
	n, err := s.rc.Read(p)
	if n > 0 {
		s.watch.touch()
	}
	if err != nil && errors.Is(context.Cause(s.ctx), ErrWebDAVStalled) {
		return n, ErrWebDAVStalled
	}
	return n, err
}

func (s *stallReadCloser) Close() error {
	err := s.rc.Close()
	if s.close {
		s.watch.stop()
	}
	return err
}

func (t *webdavStallTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	timeout := t.stallTimeout
	if timeout <= 0 {
		return base.RoundTrip(req)
	}

	ctx, cancel := context.WithCancelCause(req.Context())
	watch := newStallWatch(timeout, cancel)

	req2 := req.Clone(ctx)
	if req2.Body != nil && req2.Body != http.NoBody {
		req2.Body = &stallReadCloser{rc: req2.Body, ctx: ctx, watch: watch, close: false}
	}

	resp, err := base.RoundTrip(req2)
	if err != nil {
		stalled := errors.Is(context.Cause(ctx), ErrWebDAVStalled)
		watch.stop()
		if stalled {
			return nil, ErrWebDAVStalled
		}
		return nil, err
	}
	watch.touch()
	if resp.Body != nil {
		resp.Body = &stallReadCloser{rc: resp.Body, ctx: ctx, watch: watch, close: true}
	} else {
		watch.stop()
	}
	return resp, nil
}
