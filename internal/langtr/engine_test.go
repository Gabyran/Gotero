package langtr

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeService struct {
	name  string
	mu    sync.Mutex
	calls []Request
	fn    func(ctx context.Context, req Request) (Result, error)
	chunk int
}

func (f *fakeService) Name() string    { return f.name }
func (f *fakeService) ChunkRunes() int { return f.chunk }
func (f *fakeService) count() int      { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }
func (f *fakeService) Translate(ctx context.Context, req Request) (Result, error) {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	f.mu.Unlock()
	if f.fn != nil {
		return f.fn(ctx, req)
	}
	return Result{Text: "译文:" + req.Text, Detected: "es"}, nil
}

func newFake(fn func(ctx context.Context, req Request) (Result, error)) *fakeService {
	return &fakeService{name: "fake", fn: fn}
}

func TestEngineCachesSameTextAndDirection(t *testing.T) {
	svc := newFake(nil)
	e := NewEngine(svc)
	e.interval = 0
	if _, err := e.Translate(context.Background(), Request{Text: "hola", To: "zh-CN"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Translate(context.Background(), Request{Text: "hola", To: "zh-CN"}); err != nil {
		t.Fatal(err)
	}
	if svc.count() != 1 {
		t.Fatalf("service calls = %d, want 1", svc.count())
	}
	if _, err := e.Translate(context.Background(), Request{Text: "hola", To: "en"}); err != nil {
		t.Fatal(err)
	}
	if svc.count() != 2 {
		t.Fatalf("service calls = %d, want 2 for another target", svc.count())
	}
	svc.mu.Lock()
	got := svc.calls[0]
	svc.mu.Unlock()
	if got.From != "auto" || got.To != "zh-CN" {
		t.Fatalf("request = %+v", got)
	}
}

func TestEngineRetriesOnceThenGivesUp(t *testing.T) {
	n := 0
	svc := newFake(func(ctx context.Context, req Request) (Result, error) {
		n++
		return Result{}, &Error{Kind: ErrNetwork, Service: "fake"}
	})
	e := NewEngine(svc)
	e.interval = 0
	e.sleep = func(context.Context, time.Duration) error { return nil }
	_, err := e.Translate(context.Background(), Request{Text: "hola"})
	if err == nil || !IsKind(err, ErrNetwork) {
		t.Fatalf("error = %v, want network", err)
	}
	if n != 2 {
		t.Fatalf("calls = %d, want 2", n)
	}
}

func TestEngineRetrySucceeds(t *testing.T) {
	n := 0
	svc := newFake(func(ctx context.Context, req Request) (Result, error) {
		n++
		if n == 1 {
			return Result{}, &Error{Kind: ErrNetwork, Service: "fake"}
		}
		return Result{Text: "hola traducido"}, nil
	})
	e := NewEngine(svc)
	e.interval = 0
	e.sleep = func(context.Context, time.Duration) error { return nil }
	res, err := e.Translate(context.Background(), Request{Text: "hola"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "hola traducido" || n != 2 {
		t.Fatalf("result %+v after %d calls", res, n)
	}
}

func TestEngineDoesNotRetryAuthErrors(t *testing.T) {
	n := 0
	svc := newFake(func(ctx context.Context, req Request) (Result, error) {
		n++
		return Result{}, &Error{Kind: ErrAuth, Service: "fake"}
	})
	e := NewEngine(svc)
	e.interval = 0
	_, err := e.Translate(context.Background(), Request{Text: "hola"})
	if !IsKind(err, ErrAuth) {
		t.Fatalf("error = %v", err)
	}
	if n != 1 {
		t.Fatalf("calls = %d, want 1", n)
	}
	if strings.Contains(err.Error(), "hola") {
		t.Fatalf("error leaks text: %v", err)
	}
}

func TestEngineCancellation(t *testing.T) {
	svc := newFake(func(ctx context.Context, req Request) (Result, error) {
		<-ctx.Done()
		return Result{}, ctxError("fake", ctx.Err())
	})
	e := NewEngine(svc)
	e.interval = 0
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	_, err := e.Translate(ctx, Request{Text: "hola"})
	if !IsKind(err, ErrCanceled) {
		t.Fatalf("error = %v, want canceled", err)
	}
}

func TestEngineTimeout(t *testing.T) {
	svc := newFake(func(ctx context.Context, req Request) (Result, error) {
		<-ctx.Done()
		return Result{}, ctxError("fake", ctx.Err())
	})
	e := NewEngine(svc)
	e.interval = 0
	e.Timeout = 30 * time.Millisecond
	_, err := e.Translate(context.Background(), Request{Text: "hola"})
	if !IsKind(err, ErrTimeout) {
		t.Fatalf("error = %v, want timeout", err)
	}
}

func TestEngineEmptyText(t *testing.T) {
	svc := newFake(nil)
	e := NewEngine(svc)
	_, err := e.Translate(context.Background(), Request{Text: " \n\n "})
	if !IsKind(err, ErrEmpty) {
		t.Fatalf("error = %v", err)
	}
	if svc.count() != 0 {
		t.Fatalf("service called %d times", svc.count())
	}
}

func TestEngineRateLimitsPerService(t *testing.T) {
	svc := newFake(nil)
	e := NewEngine(svc)
	e.interval = 50 * time.Millisecond
	now := time.Unix(1000, 0)
	e.now = func() time.Time { return now }
	var slept []time.Duration
	e.sleep = func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		now = now.Add(d)
		return nil
	}
	if _, err := e.Translate(context.Background(), Request{Text: "uno"}); err != nil {
		t.Fatal(err)
	}
	if len(slept) != 0 {
		t.Fatalf("first request slept %v", slept)
	}
	if _, err := e.Translate(context.Background(), Request{Text: "dos"}); err != nil {
		t.Fatal(err)
	}
	if len(slept) != 1 || slept[0] != 50*time.Millisecond {
		t.Fatalf("slept = %v, want one 50ms wait", slept)
	}
}

func TestEngineSplitsLongText(t *testing.T) {
	svc := newFake(nil)
	svc.chunk = 40
	e := NewEngine(svc)
	e.interval = 0
	text := strings.Repeat("Frase corta. ", 12)
	res, err := e.Translate(context.Background(), Request{Text: text, To: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if svc.count() < 2 {
		t.Fatalf("service calls = %d, want several", svc.count())
	}
	if n := strings.Count(res.Text, "Frase corta."); n != 12 {
		t.Fatalf("joined text lost sentences: %d in %q", n, res.Text)
	}
	if n := strings.Count(res.Text, "译文:"); n != svc.count() {
		t.Fatalf("joined text has %d parts, service was called %d times", n, svc.count())
	}
}

func TestEngineCleansBrokenLinesBeforeSending(t *testing.T) {
	svc := newFake(nil)
	e := NewEngine(svc)
	e.interval = 0
	if _, err := e.Translate(context.Background(), Request{Text: "La tra-\nducción"}); err != nil {
		t.Fatal(err)
	}
	svc.mu.Lock()
	got := svc.calls[0].Text
	svc.mu.Unlock()
	if got != "La traducción" {
		t.Fatalf("sent %q", got)
	}
}

func TestErrorMessagesAreHumanAndLeakNothing(t *testing.T) {
	errs := []*Error{
		{Kind: ErrNetwork, Service: "x", Detail: "AKIDSecretValue"},
		{Kind: ErrAuth, Service: "x", Detail: "secret-key"},
		{Kind: ErrQuota, Service: "x"},
		{Kind: ErrRateLimit, Service: "x"},
	}
	for _, e := range errs {
		msg := e.Error()
		if msg == "" || strings.Contains(msg, "secret") || strings.Contains(msg, "AKID") {
			t.Fatalf("message %q leaks details", msg)
		}
		var target *Error
		if !errors.As(error(e), &target) {
			t.Fatal("errors.As failed")
		}
	}
}
