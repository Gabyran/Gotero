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
	quietDur := r.quiet
	if quietDur < 0 {
		quietDur = 0
	}

	var base int64
	var changes <-chan struct{}
	if r.st != nil {
		var unsub func()
		changes, unsub = r.st.SubscribeChanges()
		defer unsub()
	}

	r.runStep(ctx, false, &base)
	if ctx.Err() != nil {
		return
	}

	var timer *time.Timer
	var timerC <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timerC = nil
		}
	}
	defer stopTimer()

	armQuiet := func() {
		if quietDur <= 0 {
			r.runStep(ctx, false, &base)
			return
		}
		if timer == nil {
			timer = time.NewTimer(quietDur)
		} else {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(quietDur)
		}
		timerC = timer.C
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-r.kickCh:
			stopTimer()
			r.runStep(ctx, true, &base)
		case <-changes:
			cur, err := r.readCounter()
			if err != nil || cur == base {
				continue
			}
			base = cur
			armQuiet()
		case <-timerC:
			timerC = nil
			r.runStep(ctx, false, &base)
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
