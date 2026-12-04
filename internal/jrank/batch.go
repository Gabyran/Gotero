package jrank

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"gotero/internal/netlimit"
)

const prefBatch = "jrank.batchPending"

type BatchProgress struct {
	Running   bool
	Paused    bool
	Total     int
	Done      int
	Found     int
	Missing   int
	Failed    int
	Current   string
	Remaining int
}

type batchState struct {
	venues  []Venue
	gen     int
	i       int
	total   int
	found   int
	missing int
	failed  int
	running bool
	paused  bool
	cur     string
}

func (b *batchState) progress() BatchProgress {
	p := BatchProgress{Total: b.total, Done: min(b.i, b.total), Found: b.found, Missing: b.missing,
		Failed: b.failed, Running: b.running, Paused: b.paused, Current: b.cur,
		Remaining: max(0, b.total-b.i)}
	return p
}

func dedupeVenues(venues []Venue) []Venue {
	out := make([]Venue, 0, len(venues))
	seen := map[string]bool{}
	for _, v := range venues {
		v.Name = strings.TrimSpace(v.Name)
		key := Key(v.Name, v.ISSN)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, v)
	}
	return out
}

func (s *Service) StartBatch(venues []Venue) {
	venues = dedupeVenues(venues)
	if len(venues) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.mu.Lock()
	if s.batchOff != nil {
		s.batchOff()
	}
	s.batch = &batchState{venues: venues, total: len(venues), running: true}
	s.batchCtx, s.batchOff = ctx, cancel
	s.wg.Add(1)
	s.batch.gen++
	gen := s.batch.gen
	s.mu.Unlock()
	go s.runBatch(ctx, s.batch, gen)
	s.notify(false)
}

func (s *Service) CancelBatch() {
	s.mu.Lock()
	off := s.batchOff
	s.batchOff = nil
	if s.batch != nil {
		s.batch.running = false
		s.batch.gen++
		s.batch.paused = s.batch.i < len(s.batch.venues)
	}
	s.persistBatchLocked()
	s.mu.Unlock()
	if off != nil {
		off()
	}
	s.notify(false)
}

func (s *Service) DiscardBatch() {
	s.mu.Lock()
	if s.batch == nil {
		s.mu.Unlock()
		return
	}
	s.batch.running = false
	s.batch.gen++
	s.batch.i = len(s.batch.venues)
	s.batch.cur = ""
	s.batch.paused = false
	if s.batchOff != nil {
		s.batchOff()
		s.batchOff = nil
	}
	s.batch = nil
	if s.prefs != nil {
		_ = s.prefs.SetPref(prefBatch, "")
	}
	s.mu.Unlock()
	s.notify(false)
}

func (s *Service) ResumeBatch() {
	s.mu.Lock()
	b := s.batch
	if b == nil || b.running || b.i >= len(b.venues) {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	if s.batchOff != nil {
		s.batchOff()
	}
	b.gen++
	gen := b.gen
	b.paused = false
	b.running = true
	s.batchCtx, s.batchOff = ctx, cancel
	s.wg.Add(1)
	s.mu.Unlock()
	go s.runBatch(ctx, b, gen)
	s.notify(false)
}

func (s *Service) Batch() BatchProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.batch == nil {
		return BatchProgress{}
	}
	return s.batch.progress()
}

func (s *Service) runBatch(ctx context.Context, b *batchState, gen int) {
	defer s.wg.Done()
	defer func() {
		s.mu.Lock()
		if s.batchCtx == ctx {
			s.batchCtx, s.batchOff = nil, nil
		}
		s.mu.Unlock()
	}()
	for {
		s.mu.Lock()
		if s.closed || b.gen != gen || b.i >= len(b.venues) || !b.running {
			if b.gen == gen {
				b.running = false
				b.paused = b.i < len(b.venues)
				b.cur = ""
				s.persistBatchLocked()
			}
			s.mu.Unlock()
			s.notify(true)
			return
		}
		v := b.venues[b.i]
		b.cur = v.Name
		secret, freeOn, badKey := s.secret, s.freeOn, s.badKey
		s.mu.Unlock()
		s.notify(false)

		found, failed, limited := false, false, false
		if secret != "" && !badKey {
			if f, err := s.fetchRank(ctx, v, secret); err != nil {
				failed = true
				limited = s.limitedBy(srcRank, err) || limited
			} else if f {
				found = true
			}
		}
		if freeOn {
			if f, err := s.fetchFree(ctx, v); err != nil {
				failed = true
				limited = s.limitedBy(srcFree, err) || limited
			} else if f {
				found = true
			}
		}
		if ctx.Err() != nil || limited || s.stopped(b, gen) {
			s.mu.Lock()
			if b.gen == gen {
				b.running = false
				b.paused = b.i < len(b.venues)
				b.cur = ""
				s.persistBatchLocked()
			}
			s.mu.Unlock()
			s.notify(false)
			return
		}
		s.mu.Lock()
		b.i++
		switch {
		case found:
			b.found++
		case failed:
			b.failed++
		default:
			b.missing++
		}
		s.persistBatchLocked()
		s.mu.Unlock()
	}
}

func (s *Service) limitedBy(src scan, err error) bool {
	until, ok := netlimit.Until(err)
	if !ok {
		return false
	}
	s.mu.Lock()
	s.holdLocked(src, until)
	s.mu.Unlock()
	return true
}

func (s *Service) stopped(b *batchState, gen int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return b.gen != gen || !b.running
}

func (s *Service) persistBatchLocked() {
	if s.prefs == nil || s.batch == nil {
		return
	}
	rest := s.batch.venues[min(s.batch.i, len(s.batch.venues)):]
	if len(rest) == 0 || s.batch.running {
		_ = s.prefs.SetPref(prefBatch, "")
		return
	}
	data, err := json.Marshal(rest)
	if err != nil {
		return
	}
	_ = s.prefs.SetPref(prefBatch, string(data))
}

func (s *Service) loadBatch() {
	if s.prefs == nil {
		return
	}
	raw := strings.TrimSpace(s.prefs.Pref(prefBatch, ""))
	if raw == "" {
		return
	}
	var venues []Venue
	if json.Unmarshal([]byte(raw), &venues) != nil {
		_ = s.prefs.SetPref(prefBatch, "")
		return
	}
	venues = dedupeVenues(venues)
	if len(venues) == 0 {
		_ = s.prefs.SetPref(prefBatch, "")
		return
	}
	s.batch = &batchState{venues: venues, total: len(venues), paused: true}
}

func (s *Service) fetchRank(ctx context.Context, v Venue, secret string) (bool, error) {
	key := Key(v.Name, v.ISSN)
	rank, found, err := s.client.Lookup(ctx, secret, v.Name)
	if err != nil {
		s.mu.Lock()
		s.failed[key+"|r"] = s.now()
		if errors.Is(err, ErrBadKey) {
			s.badKey = true
			s.queue = nil
			s.queued = map[string]bool{}
		}
		s.mu.Unlock()
		return false, err
	}
	s.mu.Lock()
	m := s.mem[key]
	m.rank, m.rankOK, m.rankAt, m.rankSet = rank, found, s.now(), true
	s.mem[key] = m
	delete(s.failed, key+"|r")
	s.mu.Unlock()
	_ = s.cache.SaveJournalRank(s.encodeRow(v, m))
	return found, nil
}

func (s *Service) fetchFree(ctx context.Context, v Venue) (bool, error) {
	key := Key(v.Name, v.ISSN)
	if s.free == nil {
		return false, nil
	}
	free, found, err := s.free.Lookup(ctx, v.Name, v.ISSN)
	if err != nil {
		s.mu.Lock()
		s.failed[key+"|f"] = s.now()
		s.mu.Unlock()
		return false, err
	}
	s.mu.Lock()
	m := s.mem[key]
	m.free, m.freeOK, m.freeAt, m.freeSet = free, found, s.now(), true
	s.mem[key] = m
	delete(s.failed, key+"|f")
	s.mu.Unlock()
	_ = s.cache.SaveJournalRank(s.encodeRow(v, m))
	return found, nil
}

func (s *Service) ClearCache(names []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range names {
		delete(s.mem, Key(n, ""))
	}
}
