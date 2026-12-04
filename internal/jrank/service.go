package jrank

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"gotero/internal/netlimit"
	"gotero/internal/store"
)

const (
	foundTTL   = 180 * 24 * time.Hour
	missingTTL = 30 * 24 * time.Hour
	failRetry  = 5 * time.Minute
	failPause  = 2 * time.Second
)

type Status int

const (
	None Status = iota
	Pending
	Found
	Missing
	Failed
	BadKey
)

type Venue struct {
	Name string
	ISSN string
}

type Entry struct {
	Status     Status
	Rank       Rank
	FreeStatus Status
	Free       Free
}

type Cache interface {
	LoadJournalRanks() ([]store.JournalRankRow, error)
	SaveJournalRank(store.JournalRankRow) error
}

type Lookup interface {
	Lookup(ctx context.Context, key, name string) (Rank, bool, error)
	Verify(ctx context.Context, key string) error
}

type FreeLookup interface {
	Lookup(ctx context.Context, name, issn string) (Free, bool, error)
}

type prefStore interface {
	Pref(key, def string) string
	SetPref(key, val string) error
}

type memo struct {
	rank    Rank
	rankOK  bool
	rankAt  time.Time
	rankSet bool
	free    Free
	freeOK  bool
	freeAt  time.Time
	freeSet bool
}

type cacheRec struct {
	Rank   *Rank  `json:"r,omitempty"`
	Free   *Free  `json:"f,omitempty"`
	RankAt int64  `json:"ra,omitempty"`
	FreeAt int64  `json:"fa,omitempty"`
	RankOK bool   `json:"rk,omitempty"`
	FreeOK bool   `json:"fk,omitempty"`
	Name   string `json:"n,omitempty"`
}

type scan int

const (
	srcRank scan = iota
	srcFree
)

type job struct {
	key  string
	name string
	issn string
	src  scan
}

type Service struct {
	cache    Cache
	client   Lookup
	free     FreeLookup
	onChange func(drained bool)
	prefs    prefStore
	now      func() time.Time
	pause    time.Duration

	mu       sync.Mutex
	secret   string
	badKey   bool
	freeOn   bool
	mem      map[string]memo
	failed   map[string]time.Time
	queue    []job
	queued   map[string]bool
	running  bool
	closed   bool
	hold     map[scan]time.Time
	holdT    *time.Timer
	batch    *batchState
	batchCtx context.Context
	batchOff context.CancelFunc
	wg       sync.WaitGroup
	ctx      context.Context
	cancel   context.CancelFunc
}

func NewService(cache Cache, client Lookup, onChange func(drained bool)) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		cache:    cache,
		client:   client,
		onChange: onChange,
		now:      time.Now,
		pause:    failPause,
		mem:      map[string]memo{},
		failed:   map[string]time.Time{},
		queued:   map[string]bool{},
		ctx:      ctx,
		cancel:   cancel,
	}
	if p, ok := cache.(prefStore); ok {
		s.prefs = p
	}
	rows, err := s.cacheRows()
	if err != nil {
		return s
	}
	for _, row := range rows {
		s.mem[legacyKey(row.Key)] = decodeRow(row)
	}
	s.loadBatch()
	return s
}

func (s *Service) SetFreeClient(f FreeLookup) {
	s.mu.Lock()
	s.free = f
	s.freeOn = f != nil
	s.mu.Unlock()
	s.notify(false)
}

func (s *Service) cacheRows() ([]store.JournalRankRow, error) {
	return s.cache.LoadJournalRanks()
}

func decodeRow(row store.JournalRankRow) memo {
	var rec cacheRec
	if json.Unmarshal([]byte(row.Data), &rec) == nil && (rec.Rank != nil || rec.Free != nil || rec.RankAt != 0 || rec.FreeAt != 0) {
		m := memo{freeSet: rec.FreeAt != 0, rankSet: rec.RankAt != 0}
		if rec.Rank != nil {
			m.rank, m.rankOK = *rec.Rank, rec.RankOK
			m.rankSet = true
		}
		if rec.Free != nil {
			m.free, m.freeOK = *rec.Free, rec.FreeOK
			m.freeSet = true
		}
		if rec.RankAt != 0 {
			m.rankAt = time.Unix(rec.RankAt, 0)
		}
		if rec.FreeAt != 0 {
			m.freeAt = time.Unix(rec.FreeAt, 0)
		}
		return m
	}
	var rank Rank
	m := memo{rankSet: true, rankOK: row.Found, rankAt: time.Unix(row.Fetched, 0)}
	if row.Found && json.Unmarshal([]byte(row.Data), &rank) == nil {
		m.rank = rank
	}
	return m
}

func (s *Service) encodeRow(v Venue, m memo) store.JournalRankRow {
	rec := cacheRec{RankOK: m.rankOK, FreeOK: m.freeOK}
	if m.rankSet {
		r := m.rank
		rec.Rank = &r
		rec.RankAt = m.rankAt.Unix()
	}
	if m.freeSet {
		f := m.free
		rec.Free = &f
		rec.FreeAt = m.freeAt.Unix()
	}
	data, err := json.Marshal(rec)
	if err != nil {
		data = nil
	}
	at := m.rankAt
	if m.freeAt.After(at) {
		at = m.freeAt
	}
	return store.JournalRankRow{Key: Key(v.Name, v.ISSN), Name: strings.TrimSpace(v.Name),
		Data: string(data), Found: m.rankSet && m.rankOK, Fetched: at.Unix()}
}

func (s *Service) SetKey(key string) {
	key = strings.TrimSpace(key)
	s.mu.Lock()
	s.secret = key
	s.badKey = false
	s.failed = map[string]time.Time{}
	if key == "" {
		s.queue = s.dropJobs(srcRank)
	}
	s.mu.Unlock()
	s.notify(true)
}

func (s *Service) dropJobs(src scan) []job {
	var keep []job
	for _, j := range s.queue {
		if j.src == src {
			delete(s.queued, jobID(j))
			continue
		}
		keep = append(keep, j)
	}
	return keep
}

func (s *Service) HasKey() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.secret != ""
}

func (s *Service) KeyRejected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.badKey
}

func (s *Service) SetFree(on bool) {
	s.mu.Lock()
	s.freeOn = on
	if !on {
		s.queue = s.dropJobs(srcFree)
	}
	s.mu.Unlock()
	s.notify(true)
}

func (s *Service) FreeOn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.freeOn
}

func (s *Service) Verify(ctx context.Context, key string) error {
	return s.client.Verify(ctx, strings.TrimSpace(key))
}

func jobID(j job) string {
	if j.src == srcFree {
		return j.key + "|f"
	}
	return j.key + "|r"
}

func (s *Service) Get(name string, front bool) Entry {
	return s.GetISSN(name, "", front)
}

func (s *Service) GetISSN(name, issn string, front bool) Entry {
	key := Key(name, issn)
	if key == "" {
		return Entry{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getLocked(key, Venue{Name: name, ISSN: issn}, front, false)
}

func (s *Service) getLocked(key string, v Venue, front, force bool) Entry {
	m := s.mem[key]
	e := Entry{}
	if s.secret != "" {
		switch {
		case m.rankSet && s.fresh(m.rankAt, m.rankOK) && !force:
			e.Status = foundStatus(m.rankOK)
			e.Rank = m.rank
		case s.badKey:
			e.Status = BadKey
			if m.rankSet {
				e.Status, e.Rank = foundStatus(m.rankOK), m.rank
			}
		case s.recentlyFailed(key + "|r"):
			e.Status = Failed
			if m.rankSet && m.rankOK {
				e.Status, e.Rank = Found, m.rank
			}
		default:
			s.enqueueLocked(job{key: key, name: v.Name, issn: v.ISSN, src: srcRank}, front)
			if m.rankSet {
				e.Status, e.Rank = foundStatus(m.rankOK), m.rank
			} else {
				e.Status = Pending
			}
		}
	}
	if s.freeOn && s.free != nil {
		switch {
		case m.freeSet && s.fresh(m.freeAt, m.freeOK) && !force:
			e.FreeStatus, e.Free = foundStatus(m.freeOK), m.free
		case s.recentlyFailed(key + "|f"):
			e.FreeStatus = Failed
			if m.freeSet && m.freeOK {
				e.FreeStatus, e.Free = Found, m.free
			}
		default:
			s.enqueueLocked(job{key: key, name: v.Name, issn: v.ISSN, src: srcFree}, front)
			if m.freeSet {
				e.FreeStatus, e.Free = foundStatus(m.freeOK), m.free
			} else {
				e.FreeStatus = Pending
			}
		}
	}
	return e
}

func foundStatus(ok bool) Status {
	if ok {
		return Found
	}
	return Missing
}

func (s *Service) RequestAll(names []string) int {
	venues := make([]Venue, 0, len(names))
	for _, n := range names {
		venues = append(venues, Venue{Name: n})
	}
	return s.RequestVenues(venues)
}

func (s *Service) RequestVenues(venues []Venue) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := 0
	seen := map[string]bool{}
	for _, v := range venues {
		key := Key(v.Name, v.ISSN)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		e := s.getLocked(key, v, false, false)
		if e.Status == Pending || e.FreeStatus == Pending {
			pending++
		}
	}
	return pending
}

func (s *Service) RefreshVenues(venues []Venue) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	seen := map[string]bool{}
	for _, v := range venues {
		key := Key(v.Name, v.ISSN)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		delete(s.failed, key+"|r")
		delete(s.failed, key+"|f")
		before := len(s.queued)
		s.getLocked(key, v, true, true)
		if len(s.queued) > before {
			n++
		}
	}
	return n
}

func (s *Service) Fresh(name, issn string) bool {
	key := Key(name, issn)
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.mem[key]
	return m.rankSet && s.fresh(m.rankAt, m.rankOK) && (!s.freeOn || (m.freeSet && s.fresh(m.freeAt, m.freeOK)))
}

func (s *Service) fresh(at time.Time, ok bool) bool {
	ttl := missingTTL
	if ok {
		ttl = foundTTL
	}
	return s.now().Sub(at) < ttl
}

func (s *Service) recentlyFailed(id string) bool {
	at, ok := s.failed[id]
	return ok && s.now().Sub(at) < failRetry
}

func (s *Service) enqueueLocked(j job, front bool) {
	if s.closed {
		return
	}
	id := jobID(j)
	if s.queued[id] {
		if front {
			s.promoteLocked(id)
		}
		return
	}
	s.queued[id] = true
	if front {
		s.queue = append([]job{j}, s.queue...)
	} else {
		s.queue = append(s.queue, j)
	}
	if !s.running && !s.heldLocked(j.src) {
		s.running = true
		s.wg.Add(1)
		go s.run()
	}
}

func (s *Service) promoteLocked(id string) {
	for i, j := range s.queue {
		if jobID(j) == id {
			if i == 0 {
				return
			}
			copy(s.queue[1:i+1], s.queue[:i])
			s.queue[0] = j
			return
		}
	}
}

func (s *Service) run() {
	defer s.wg.Done()
	for {
		s.mu.Lock()
		next := s.nextLocked()
		if s.closed || next < 0 || (s.secret == "" && !s.anyFree()) || s.badKey {
			s.running = false
			s.mu.Unlock()
			return
		}
		j := s.queue[next]
		if next == 0 {
			s.queue = s.queue[1:]
		} else {
			s.queue = append(s.queue[:next:next], s.queue[next+1:]...)
		}
		secret := s.secret
		s.mu.Unlock()

		ok := s.process(j, secret)
		if s.ctx.Err() != nil {
			s.mu.Lock()
			s.running = false
			s.mu.Unlock()
			return
		}
		if !ok {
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

func (s *Service) heldLocked(src scan) bool {
	return s.now().Before(s.hold[src])
}

func (s *Service) nextLocked() int {
	for i, j := range s.queue {
		if !s.heldLocked(j.src) {
			return i
		}
	}
	return -1
}

func (s *Service) holdLocked(src scan, until time.Time) {
	if s.closed {
		return
	}
	if s.hold == nil {
		s.hold = map[scan]time.Time{}
	}
	if until.After(s.hold[src]) {
		s.hold[src] = until
	}
	var first time.Time
	for _, t := range s.hold {
		if t.After(s.now()) && (first.IsZero() || t.Before(first)) {
			first = t
		}
	}
	if s.holdT != nil {
		s.holdT.Stop()
	}
	if !first.IsZero() {
		s.holdT = time.AfterFunc(first.Sub(s.now()), s.resume)
	}
}

func (s *Service) resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.running || s.nextLocked() < 0 {
		return
	}
	s.running = true
	s.wg.Add(1)
	go s.run()
}

func (s *Service) anyFree() bool {
	for _, j := range s.queue {
		if j.src == srcFree {
			return true
		}
	}
	return false
}

func (s *Service) process(j job, secret string) bool {
	var (
		rank  Rank
		free  Free
		found bool
		err   error
	)
	if j.src == srcFree {
		free, found, err = s.free.Lookup(s.ctx, j.name, j.issn)
	} else {
		rank, found, err = s.client.Lookup(s.ctx, secret, j.name)
	}
	return s.finish(j, secret, rank, free, found, err)
}

func (s *Service) finish(j job, secret string, rank Rank, free Free, found bool, err error) bool {
	s.mu.Lock()
	delete(s.queued, jobID(j))
	if j.src == srcRank && s.secret != secret {
		s.mu.Unlock()
		return false
	}
	wait := false
	m := s.mem[j.key]
	until, limited := netlimit.Until(err)
	switch {
	case limited:
		s.holdLocked(j.src, until)
		s.queued[jobID(j)] = true
		s.queue = append([]job{j}, s.queue...)
	case errors.Is(err, ErrBadKey):
		s.badKey = true
		s.queue = nil
		s.queued = map[string]bool{}
	case err != nil:
		s.failed[jobID(j)] = s.now()
		wait = true
	default:
		delete(s.failed, jobID(j))
		at := s.now()
		if j.src == srcFree {
			m.free, m.freeOK, m.freeAt, m.freeSet = free, found, at, true
		} else {
			m.rank, m.rankOK, m.rankAt, m.rankSet = rank, found, at, true
		}
		s.mem[j.key] = m
	}
	drained := len(s.queue) == 0
	s.mu.Unlock()
	if err == nil {
		_ = s.cache.SaveJournalRank(s.encodeRow(Venue{Name: j.name, ISSN: j.issn}, m))
	}
	s.notify(drained)
	return wait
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
	if s.batch != nil && s.batch.i < len(s.batch.venues) {
		s.batch.running = false
		s.batch.paused = true
		s.batch.gen++
		s.persistBatchLocked()
	}
	off := s.batchOff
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
