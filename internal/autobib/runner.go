package autobib

import (
	"context"
	"sync"
	"time"

	"gotero/internal/citekey"
	"gotero/internal/store"
)

type Runner struct {
	st       *store.Store
	onResult func(assigned int, results []Result)
	tick     time.Duration
	quiet    time.Duration

	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	done    chan struct{}
	kickCh  chan struct{}
}

func NewRunner(st *store.Store, onResult func(assigned int, results []Result)) *Runner {
	return &Runner{
		st:       st,
		onResult: onResult,
		tick:     2 * time.Second,
		quiet:    3 * time.Second,
		kickCh:   make(chan struct{}, 1),
	}
}

func (r *Runner) Start() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	r.running = true
	r.cancel = cancel
	r.done = done
	go func() {
		defer close(done)
		r.loop(ctx)
	}()
}

func (r *Runner) Stop() {
	r.mu.Lock()
	if !r.running {
		r.mu.Unlock()
		return
	}
	cancel := r.cancel
	done := r.done
	r.running = false
	r.cancel = nil
	r.done = nil
	r.mu.Unlock()

	cancel()
	<-done
}

func (r *Runner) Kick() {
	select {
	case r.kickCh <- struct{}{}:
	default:
	}
}

func (r *Runner) loop(ctx context.Context) {
	tickDur := r.tick
	if tickDur <= 0 {
		tickDur = 2 * time.Second
	}
	quietDur := r.quiet
	if quietDur < 0 {
		quietDur = 0
	}

	var base int64
	var dirty bool
	var lastChange time.Time

	r.runStep(ctx, false, &base)
	if ctx.Err() != nil {
		return
	}

	ticker := time.NewTicker(tickDur)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-r.kickCh:
			dirty = false
			r.runStep(ctx, true, &base)
		case now := <-ticker.C:
			cur, err := r.readCounter()
			if err != nil {
				continue
			}
			if cur != base {
				base = cur
				dirty = true
				lastChange = now
				continue
			}
			if dirty && now.Sub(lastChange) >= quietDur {
				dirty = false
				r.runStep(ctx, false, &base)
			}
		}
	}
}

func (r *Runner) readCounter() (n int64, err error) {
	defer func() {
		if recover() != nil {
			err = context.Canceled
		}
	}()
	if r.st == nil {
		return 0, nil
	}
	return r.st.ChangeCounter()
}

func (r *Runner) runStep(ctx context.Context, kicked bool, base *int64) {
	defer func() {
		_ = recover()
	}()
	if ctx.Err() != nil {
		return
	}
	assigned, _ := citekey.Assign(ctx, r.st)
	if ctx.Err() != nil {
		return
	}
	if r.st != nil {
		if c, err := r.st.ChangeCounter(); err == nil {
			*base = c
		}
	}
	results := SyncAll(ctx, r.st)
	if ctx.Err() != nil || r.onResult == nil {
		return
	}
	notify := kicked || assigned > 0
	if !notify {
		for _, res := range results {
			if res.Changed || res.Err != nil {
				notify = true
				break
			}
		}
	}
	if notify {
		r.onResult(assigned, results)
	}
}
