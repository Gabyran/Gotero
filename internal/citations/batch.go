package citations

import "context"

type Progress struct {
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
	qs      []Query
	gen     int
	i       int
	found   int
	missing int
	failed  int
	running bool
	paused  bool
	cur     string
}

func dedupeQueries(qs []Query) []Query {
	out := make([]Query, 0, len(qs))
	seen := map[string]bool{}
	for _, q := range qs {
		key := q.Key()
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, q)
	}
	return out
}

func (s *Service) StartBatch(qs []Query) {
	qs = dedupeQueries(qs)
	if len(qs) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.mu.Lock()
	if s.batchOf != nil {
		s.batchOf()
	}
	b := &batchState{qs: qs, running: true}
	s.batch = b
	s.batchOf = cancel
	s.wg.Add(1)
	b.gen++
	gen := b.gen
	s.mu.Unlock()
	go s.runBatch(ctx, b, gen)
	s.notify(false)
}

func (s *Service) CancelBatch() {
	s.mu.Lock()
	off := s.batchOf
	s.batchOf = nil
	if s.batch != nil {
		s.batch.running = false
		s.batch.gen++
		s.batch.paused = s.batch.i < len(s.batch.qs)
	}
	s.mu.Unlock()
	if off != nil {
		off()
	}
	s.notify(false)
}

func (s *Service) Batch() Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.batch
	if b == nil {
		return Progress{}
	}
	return Progress{
		Running:   b.running,
		Paused:    b.paused,
		Total:     len(b.qs),
		Done:      min(b.i, len(b.qs)),
		Found:     b.found,
		Missing:   b.missing,
		Failed:    b.failed,
		Current:   b.cur,
		Remaining: max(0, len(b.qs)-b.i),
	}
}

func (s *Service) runBatch(ctx context.Context, b *batchState, gen int) {
	defer s.wg.Done()
	for {
		s.mu.Lock()
		if s.closed || b.gen != gen || !b.running || b.i >= len(b.qs) {
			if b.gen == gen {
				b.running = false
				b.paused = b.i < len(b.qs)
				b.cur = ""
			}
			s.mu.Unlock()
			s.notify(true)
			return
		}
		group := b.qs[b.i:]
		if NormalizeDOI(group[0].DOI) != "" {
			if len(group) > maxDOIs {
				group = group[:maxDOIs]
			}
		} else {
			group = group[:1]
		}
		b.cur = group[0].Title
		if b.cur == "" {
			b.cur = group[0].DOI
		}
		s.mu.Unlock()
		s.notify(false)

		_, st := s.resolve(ctx, group)
		if ctx.Err() != nil || st.limited || s.stoppedBatch(b, gen) {
			s.mu.Lock()
			if b.gen == gen {
				b.running = false
				b.paused = b.i < len(b.qs)
				b.cur = ""
			}
			s.mu.Unlock()
			s.notify(false)
			return
		}
		s.mu.Lock()
		b.i += len(group)
		b.found += st.found
		b.missing += st.missing
		b.failed += st.failed
		s.mu.Unlock()
	}
}

func (s *Service) stoppedBatch(b *batchState, gen int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return b.gen != gen || !b.running
}
