package nreader

import (
	"context"
	"image"
	"sync"
	"time"

	"gotero/internal/pdfapi"
)

type Request struct {
	Page       int
	Scale      float32
	Rotate     int
	SkipMarkup bool
	X          int
	Y          int
	W          int
	H          int
	Theme      string
	ThemeDef   *pdfapi.PageTheme
}

func (r Request) Key() TileKey {
	return TileKey{Page: r.Page, SkipMarkup: r.SkipMarkup, Rotate: r.Rotate, X: r.X, Y: r.Y, W: r.W, H: r.H, Scale: r.Scale, Theme: r.Theme}
}

type Result struct {
	Cached bool
	Req    Request
	Img    *image.RGBA
	Err    error
	Took   time.Duration
}

type inflight struct {
	cancel   context.CancelFunc
	canceled bool
}

type Scheduler struct {
	doc   pdfapi.Document
	pool  *Pool
	cache *Cache

	mu       sync.Mutex
	cond     *sync.Cond
	want     []Request
	wanting  map[TileKey]bool
	inflight map[TileKey]*inflight
	workers  int
	started  bool
	stopped  bool
	seq      int64
	out      chan Result
	stop     chan struct{}
	wg       sync.WaitGroup

	Notify func()

	renders  int
	canceled int
	rendered time.Duration
}

func NewScheduler(doc pdfapi.Document, pool *Pool, cache *Cache, workers int) *Scheduler {
	if workers < 1 {
		workers = 1
	}
	if pool == nil {
		pool = NewPool(8, 64<<20)
	}
	if cache == nil {
		cache = NewCache(pool, 96<<20)
	}
	s := &Scheduler{
		doc:      doc,
		pool:     pool,
		cache:    cache,
		wanting:  map[TileKey]bool{},
		inflight: map[TileKey]*inflight{},
		workers:  workers,
		out:      make(chan Result, 32),
		stop:     make(chan struct{}),
	}
	s.cond = sync.NewCond(&s.mu)
	return s
}

func (s *Scheduler) Start() {
	s.mu.Lock()
	if s.started || s.stopped {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.mu.Unlock()
	for i := 0; i < s.workers; i++ {
		s.wg.Add(1)
		go s.work()
	}
}

func (s *Scheduler) Stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	for _, it := range s.inflight {
		it.cancel()
	}
	s.inflight = map[TileKey]*inflight{}
	s.want = nil
	s.wanting = map[TileKey]bool{}
	s.mu.Unlock()
	close(s.stop)
	s.cond.Broadcast()
	s.wg.Wait()
	close(s.out)
}

func (s *Scheduler) Results() <-chan Result { return s.out }

func (s *Scheduler) Cache() *Cache { return s.cache }

func (s *Scheduler) Want(reqs []Request) {
	if len(reqs) == 0 {
		s.mu.Lock()
		idle := len(s.want) == 0 && len(s.inflight) == 0
		s.mu.Unlock()
		if idle {
			return
		}
	}
	next := map[TileKey]bool{}
	list := make([]Request, 0, len(reqs))
	for _, r := range reqs {
		if r.W < 1 || r.H < 1 || r.Page < 0 {
			continue
		}
		k := r.Key()
		if next[k] {
			continue
		}
		next[k] = true
		list = append(list, r)
	}
	s.mu.Lock()
	activeCount := len(s.want)
	for _, it := range s.inflight {
		if !it.canceled {
			activeCount++
		}
	}
	if activeCount == len(list) {
		same := true
		for k, it := range s.inflight {
			if !it.canceled && !next[k] {
				same = false
				break
			}
		}
		if same {
			for _, w := range s.want {
				if !next[w.Key()] {
					same = false
					break
				}
			}
		}
		if same {
			s.mu.Unlock()
			return
		}
	}
	for k, it := range s.inflight {
		if next[k] || it.canceled {
			continue
		}
		it.canceled = true
		it.cancel()
		s.canceled++
	}
	queued := make([]Request, 0, len(list))
	for _, r := range list {
		if s.inflight[r.Key()] != nil {
			continue
		}
		queued = append(queued, r)
	}
	s.want = queued
	s.wanting = next
	s.cond.Broadcast()
	s.mu.Unlock()
}

func (s *Scheduler) next() (Request, context.Context, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		if s.stopped {
			return Request{}, nil, false
		}
		var pick Request
		found := false
		skipped := false
		for i := 0; i < len(s.want); {
			r := s.want[i]
			k := r.Key()
			if s.inflight[k] != nil {
				i++
				continue
			}
			if s.cache.Has(k) {
				s.want = append(s.want[:i], s.want[i+1:]...)
				delete(s.wanting, k)
				skipped = true
				break
			}
			pick = r
			found = true
			s.want = append(s.want[:i], s.want[i+1:]...)
			break
		}
		if found {
			ctx, cancel := context.WithCancel(context.Background())
			s.inflight[pick.Key()] = &inflight{cancel: cancel}
			return pick, ctx, true
		}
		if skipped {
			continue
		}
		s.cond.Wait()
	}
}

func (s *Scheduler) work() {
	defer s.wg.Done()
	for {
		req, ctx, ok := s.next()
		if !ok {
			return
		}
		start := time.Now()
		img, err := s.render(ctx, req)
		took := time.Since(start)
		key := req.Key()
		s.mu.Lock()
		it := s.inflight[key]
		s.renders++
		s.rendered += took
		writeback := s.wanting[key] && err == nil && img != nil
		if writeback {
			s.cache.Put(key, img)
		}
		delete(s.inflight, key)
		s.cond.Broadcast()
		s.mu.Unlock()
		if it != nil {
			it.cancel()
		}
		if err == nil && img != nil && !writeback {
			s.pool.Put(img)
			continue
		}
		select {
		case s.out <- Result{Req: req, Img: img, Err: err, Took: took, Cached: writeback}:
			if s.Notify != nil {
				s.Notify()
			}
		case <-s.stop:
			return
		}
	}
}

func (s *Scheduler) render(ctx context.Context, r Request) (*image.RGBA, error) {
	img := s.pool.Get(r.W, r.H)
	area := pdfapi.Rect{}
	scale := r.Scale
	if scale <= 0 {
		sz, err := s.doc.Size(r.Page)
		if err != nil {
			s.pool.Put(img)
			return nil, err
		}
		scale = float32(r.W) / sz.W
	}
	if r.X != 0 || r.Y != 0 {
		area = pdfapi.Rect{X0: float32(r.X) / scale, Y0: float32(r.Y) / scale, X1: float32(r.X+r.W) / scale, Y1: float32(r.Y+r.H) / scale}
	}
	err := s.doc.Render(ctx, pdfapi.RenderRequest{Page: r.Page, Scale: scale, Rotate: r.Rotate, SkipMarkup: r.SkipMarkup, Area: area, Theme: r.ThemeDef}, img)
	if err != nil {
		s.pool.Put(img)
		return nil, err
	}
	return img, nil
}

type SchedulerStats struct {
	Renders  int
	Canceled int
	Average  time.Duration
	Pending  int
	Inflight int
}

func (s *Scheduler) Stats() SchedulerStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := SchedulerStats{Renders: s.renders, Canceled: s.canceled, Pending: len(s.want), Inflight: len(s.inflight)}
	if s.renders > 0 {
		st.Average = s.rendered / time.Duration(s.renders)
	}
	return st
}
