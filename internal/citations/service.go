package citations

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"gotero/internal/netlimit"
	"gotero/internal/store"
)

const (
	DefaultTTL = 30 * 24 * time.Hour
	failRetry  = 5 * time.Minute
	failPause  = 2 * time.Second
)

type Cache interface {
	LoadCitedCounts() ([]store.CitedCountRow, error)
	SaveCitedCount(store.CitedCountRow) error
}

type cacheRec struct {
	Count  int    `json:"c"`
	Source string `json:"s,omitempty"`
	DOI    string `json:"d,omitempty"`
	Title  string `json:"t,omitempty"`
	At     int64  `json:"a,omitempty"`
	Set    bool   `json:"k,omitempty"`
	OK     bool   `json:"o,omitempty"`
}

type Service struct {
	cache    Cache
	client   Fetcher
	onChange func(drained bool)
	now      func() time.Time
	ttl      time.Duration
	pause    time.Duration
	crossOn  bool

	mu      sync.Mutex
	mem     map[string]cacheRec
	queue   []Query
	queued  map[string]bool
	failed  map[string]time.Time
	running bool
	closed  bool
	hold    time.Time
	holdT   *time.Timer
	batch   *batchState
	batchOf context.CancelFunc
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func NewService(cache Cache, client Fetcher, onChange func(drained bool)) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		cache:    cache,
		client:   client,
		onChange: onChange,
		now:      time.Now,
		ttl:      DefaultTTL,
		pause:    failPause,
		crossOn:  true,
		mem:      map[string]cacheRec{},
		queued:   map[string]bool{},
		failed:   map[string]time.Time{},
		ctx:      ctx,
		cancel:   cancel,
	}
	rows, err := cache.LoadCitedCounts()
	if err != nil {
		return s
	}
	for _, row := range rows {
		var rec cacheRec
		if json.Unmarshal([]byte(row.Data), &rec) != nil {
			continue
		}
		if rec.At == 0 {
			rec.At = row.Fetched
		}
		s.mem[row.Key] = rec
	}
	return s
}

func (s *Service) SetCrossref(on bool) {
	s.mu.Lock()
	s.crossOn = on
	s.mu.Unlock()
}

func (s *Service) crossrefOn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.crossOn
}

func (s *Service) SetTTL(d time.Duration) {
	s.mu.Lock()
	s.ttl = d
	s.mu.Unlock()
}

func (s *Service) Peek(q Query) Entry {
	key := q.Key()
	if key == "" {
		return Entry{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return entryOf(s.mem[key])
}

func (s *Service) Get(q Query, front bool) Entry {
	key := q.Key()
	if key == "" {
		return Entry{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getLocked(key, q, front, false)
}

func entryOf(rec cacheRec) Entry {
	e := Entry{Count: rec.Count, Source: rec.Source, DOI: rec.DOI}
	if rec.At != 0 {
		e.At = time.Unix(rec.At, 0)
	}
	if rec.Set && rec.OK {
		e.Status = Found
	} else if rec.Set {
		e.Status = Missing
	}
	return e
}

func (s *Service) getLocked(key string, q Query, front, force bool) Entry {
	rec, ok := s.mem[key]
	e := entryOf(rec)
	if ok && rec.Set && !force {
		if s.fresh(rec.At) {
			return e
		}
		s.enqueueLocked(q, false)
		return e
	}
	if force {
		s.enqueueLocked(q, front)
		return e
	}
	if s.recentlyFailed(key) {
		if ok && rec.Set {
			return e
		}
		e.Status = Failed
		return e
	}
	s.enqueueLocked(q, front)
	if !ok || !rec.Set {
		e.Status = Pending
	}
	return e
}

func (s *Service) fresh(at int64) bool {
	if at == 0 {
		return false
	}
	return s.now().Sub(time.Unix(at, 0)) < s.ttl
}

func (s *Service) recentlyFailed(key string) bool {
	at, ok := s.failed[key]
	return ok && s.now().Sub(at) < failRetry
}

func (s *Service) Request(qs []Query) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, q := range qs {
		key := q.Key()
		if key == "" || s.recentlyFailed(key) {
			continue
		}
		if rec, ok := s.mem[key]; ok && rec.Set && s.fresh(rec.At) {
			continue
		}
		if s.enqueueLocked(q, false) {
			n++
		}
	}
	return n
}

func (s *Service) Refresh(qs []Query) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, q := range qs {
		key := q.Key()
		if key == "" {
			continue
		}
		delete(s.failed, key)
		if s.enqueueLocked(q, true) {
			n++
		}
	}
	return n
}

func (s *Service) enqueueLocked(q Query, front bool) bool {
	if s.closed {
		return false
	}
	key := q.Key()
	if key == "" || s.queued[key] {
		return false
	}
	s.queued[key] = true
	if front {
		s.queue = append([]Query{q}, s.queue...)
	} else {
		s.queue = append(s.queue, q)
	}
	if !s.running && !s.heldLocked() {
		s.running = true
		s.wg.Add(1)
		go s.run()
	}
	return true
}

func (s *Service) takeGroupLocked() []Query {
	if len(s.queue) == 0 {
		return nil
	}
	first := s.queue[0]
	s.queue = s.queue[1:]
	delete(s.queued, first.Key())
	group := []Query{first}
	if NormalizeDOI(first.DOI) == "" {
		return group
	}
	for len(group) < maxDOIs && len(s.queue) > 0 {
		next := s.queue[0]
		if NormalizeDOI(next.DOI) == "" {
			break
		}
		s.queue = s.queue[1:]
		delete(s.queued, next.Key())
		group = append(group, next)
	}
	return group
}

func (s *Service) run() {
	defer s.wg.Done()
	for {
		s.mu.Lock()
		if s.closed || len(s.queue) == 0 || s.heldLocked() {
			s.running = false
			s.mu.Unlock()
			return
		}
		group := s.takeGroupLocked()
		s.mu.Unlock()

		wait, st := s.resolve(s.ctx, group)
		if st.limited {
			s.requeue(st.rest)
		}
		if s.ctx.Err() != nil {
			s.mu.Lock()
			s.running = false
			s.mu.Unlock()
			return
		}
		if !wait {
			continue
		}
		timer := time.NewTimer(s.pause)
		select {
		case <-timer.C:
		case <-s.ctx.Done():
		}
		timer.Stop()
	}
}

type resolveStats struct {
	found   int
	missing int
	failed  int
	limited bool
	rest    []Query
}

func (s *Service) resolve(ctx context.Context, group []Query) (bool, resolveStats) {
	var st resolveStats
	var dois []string
	seen := map[string]bool{}
	for _, q := range group {
		if d := NormalizeDOI(q.DOI); d != "" && !seen[d] {
			seen[d] = true
			dois = append(dois, d)
		}
	}
	works := map[string]Work{}
	cross := map[string]int{}
	wait := false
	worksErr := false
	if len(dois) > 0 {
		w, err := s.client.Works(ctx, dois)
		if until, ok := netlimit.Until(err); ok {
			s.holdOff(until)
			st.limited, st.rest = true, group
			return false, st
		}
		if err != nil {
			worksErr, wait = true, true
		} else {
			works = w
			if s.crossrefOn() {
				if c, err := s.client.Crossref(ctx, dois); err == nil {
					cross = c
				}
			}
		}
	}
	for i, q := range group {
		key := q.Key()
		if key == "" {
			continue
		}
		if d := NormalizeDOI(q.DOI); d != "" {
			if worksErr {
				s.markFailed(key)
				st.failed++
				continue
			}
			w, ok := works[d]
			count, sources := 0, ""
			if ok {
				count, sources = w.Cited, SourceOpenAlex
			}
			if n, ok := cross[d]; ok {
				switch {
				case n > count:
					count, sources = n, SourceCrossref
				case n == count && n > 0 && sources != "":
					sources += " + " + SourceCrossref
				}
			}
			s.save(key, cacheRec{Count: count, Source: sources, DOI: d, At: s.now().Unix(), Set: true, OK: ok || sources != ""})
			if ok || sources != "" {
				st.found++
			} else {
				st.missing++
			}
			continue
		}
		if ctx.Err() != nil {
			return wait, st
		}
		w, ok, err := s.client.Search(ctx, q)
		if until, limited := netlimit.Until(err); limited {
			s.holdOff(until)
			st.limited, st.rest = true, group[i:]
			return false, st
		}
		if err != nil {
			s.markFailed(key)
			st.failed++
			wait = true
			continue
		}
		rec := cacheRec{Count: w.Cited, DOI: w.DOI, Title: w.Title, At: s.now().Unix(), Set: true, OK: ok}
		if ok {
			rec.Source = SourceOpenAlex
			st.found++
		} else {
			st.missing++
		}
		s.save(key, rec)
	}
	s.notifyDrained()
	return wait, st
}

func (s *Service) heldLocked() bool {
	return s.now().Before(s.hold)
}

func (s *Service) Held() (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hold, s.heldLocked()
}

func (s *Service) holdOff(until time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if until.After(s.hold) {
		s.hold = until
	}
	if s.holdT != nil {
		s.holdT.Stop()
	}
	s.holdT = time.AfterFunc(s.hold.Sub(s.now()), s.resume)
}

func (s *Service) requeue(rest []Query) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	var back []Query
	for _, q := range rest {
		key := q.Key()
		if key == "" || s.queued[key] {
			continue
		}
		s.queued[key] = true
		back = append(back, q)
	}
	s.queue = append(back, s.queue...)
}

func (s *Service) resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.running || len(s.queue) == 0 || s.heldLocked() {
		return
	}
	s.running = true
	s.wg.Add(1)
	go s.run()
}

func (s *Service) notifyDrained() bool {
	s.mu.Lock()
	drained := len(s.queue) == 0
	s.mu.Unlock()
	s.notify(drained)
	return drained
}

func (s *Service) markFailed(key string) {
	s.mu.Lock()
	s.failed[key] = s.now()
	s.mu.Unlock()
}

func (s *Service) save(key string, rec cacheRec) {
	s.mu.Lock()
	delete(s.failed, key)
	s.mem[key] = rec
	s.mu.Unlock()
	_ = s.cache.SaveCitedCount(store.CitedCountRow{Key: key, Data: encode(rec), Fetched: rec.At})
}

func encode(rec cacheRec) string {
	data, err := json.Marshal(rec)
	if err != nil {
		return "{}"
	}
	return string(data)
}

func (s *Service) notify(drained bool) {
	if s.onChange != nil {
		s.onChange(drained)
	}
}

func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	s.queue = nil
	s.queued = map[string]bool{}
	if s.batch != nil {
		s.batch.running = false
		s.batch.gen++
	}
	off := s.batchOf
	if s.holdT != nil {
		s.holdT.Stop()
	}
	s.mu.Unlock()
	if off != nil {
		off()
	}
	s.cancel()
	s.wg.Wait()
}
