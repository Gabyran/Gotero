package bilingual

import (
	"context"
	"strings"
	"sync"
)

type UnitKind int

const (
	UnitText UnitKind = iota
	UnitHeading
	UnitTable
	UnitTOC
)

type Unit struct {
	Key  string
	Kind UnitKind
	Text string
	Ref  bool
}

func NewUnit(kind UnitKind, text string) Unit {
	return Unit{Key: KeyOf(kind, text), Kind: kind, Text: text}
}

type State int

const (
	StateNone State = iota
	StateWaiting
	StateRunning
	StateDone
	StateFailed
	StateSkipped
)

type Translator func(ctx context.Context, u Unit) (string, error)

type Options struct {
	Store       Store
	Doc         string
	Target      string
	Title       string
	Model       string
	Concurrency int
	SkipRefs    bool
	Wake        func()
}

type Job struct {
	mu      sync.Mutex
	opts    Options
	units   []Unit
	index   map[string]int
	entries map[string]Entry
	state   map[string]State
	errs    map[string]error
	pending []string
	workers int
	ctx     context.Context
	cancel  context.CancelFunc
	tr      Translator
	lastErr error
	loadErr error
}

type Progress struct {
	Total    int
	Done     int
	Failed   int
	Waiting  int
	Running  int
	Skipped  int
	Refs     int
	Active   bool
	LastErr  error
	Missing  int
	LoadFail error
}

func NewJob(opts Options, units []Unit) *Job {
	if opts.Concurrency <= 0 {
		opts.Concurrency = 3
	}
	j := &Job{
		opts:  opts,
		units: units,
		index: make(map[string]int, len(units)),
		state: make(map[string]State, len(units)),
		errs:  map[string]error{},
	}
	for i, u := range units {
		if _, ok := j.index[u.Key]; !ok {
			j.index[u.Key] = i
		}
	}
	j.entries, j.loadErr = opts.Store.Load(opts.Doc, opts.Target)
	for _, u := range units {
		if e, ok := j.entries[u.Key]; ok && !e.Off && strings.TrimSpace(e.Text) != "" {
			j.state[u.Key] = StateDone
			continue
		}
		if !Translatable(u.Text) || AlreadyIn(u.Text, opts.Target) {
			j.state[u.Key] = StateSkipped
		}
	}
	return j
}

func (j *Job) Units() []Unit { return j.units }

func (j *Job) wake() {
	if j.opts.Wake != nil {
		j.opts.Wake()
	}
}

func (j *Job) SetConcurrency(n int) {
	j.mu.Lock()
	j.opts.Concurrency = max(1, min(n, 8))
	j.mu.Unlock()
}

func (j *Job) SetSkipRefs(v bool) {
	j.mu.Lock()
	j.opts.SkipRefs = v
	j.mu.Unlock()
}

func (j *Job) SetModel(m string) {
	j.mu.Lock()
	j.opts.Model = m
	j.mu.Unlock()
}

func (j *Job) wantsLocked(u Unit) bool {
	if u.Ref && j.opts.SkipRefs {
		return false
	}
	switch j.state[u.Key] {
	case StateNone, StateFailed:
	default:
		return false
	}
	if e, ok := j.entries[u.Key]; ok && e.Off {
		return false
	}
	return true
}

func (j *Job) Start(tr Translator) int {
	j.mu.Lock()
	j.tr = tr
	var keys []string
	for _, u := range j.units {
		if j.state[u.Key] == StateFailed {
			continue
		}
		if j.wantsLocked(u) {
			keys = append(keys, u.Key)
		}
	}
	j.enqueueLocked(keys)
	n := len(keys)
	j.mu.Unlock()
	j.wake()
	return n
}

func (j *Job) Retry() int {
	j.mu.Lock()
	var keys []string
	for _, u := range j.units {
		if j.state[u.Key] == StateFailed {
			keys = append(keys, u.Key)
		}
	}
	j.enqueueLocked(keys)
	j.mu.Unlock()
	j.wake()
	return len(keys)
}

func (j *Job) TranslateRefs() int {
	j.mu.Lock()
	var keys []string
	for _, u := range j.units {
		if !u.Ref {
			continue
		}
		switch j.state[u.Key] {
		case StateNone, StateFailed:
			keys = append(keys, u.Key)
		}
	}
	j.opts.SkipRefs = false
	j.enqueueLocked(keys)
	j.mu.Unlock()
	j.wake()
	return len(keys)
}

func (j *Job) Retranslate(key string) bool {
	j.mu.Lock()
	defer j.wake()
	defer j.mu.Unlock()
	if _, ok := j.index[key]; !ok || j.tr == nil {
		return false
	}
	switch j.state[key] {
	case StateWaiting, StateRunning:
		return false
	}
	if e, ok := j.entries[key]; ok && e.Off {
		delete(j.entries, key)
	}
	j.state[key] = StateNone
	j.enqueueLocked([]string{key})
	return true
}

func (j *Job) SetTranslator(tr Translator) {
	j.mu.Lock()
	j.tr = tr
	j.mu.Unlock()
}

func (j *Job) enqueueLocked(keys []string) {
	if j.tr == nil || len(keys) == 0 {
		return
	}
	for _, k := range keys {
		switch j.state[k] {
		case StateWaiting, StateRunning:
			continue
		}
		j.state[k] = StateWaiting
		delete(j.errs, k)
		j.pending = append(j.pending, k)
	}
	if j.ctx == nil {
		j.ctx, j.cancel = context.WithCancel(context.Background())
		j.lastErr = nil
	}
	need := min(j.opts.Concurrency, len(j.pending)) - j.workers
	for i := 0; i < need; i++ {
		j.workers++
		go j.work(j.ctx, j.tr)
	}
}

func (j *Job) work(ctx context.Context, tr Translator) {
	for {
		j.mu.Lock()
		if ctx.Err() != nil || len(j.pending) == 0 || j.workers > j.opts.Concurrency {
			j.workers--
			if j.workers == 0 && j.ctx == ctx {
				j.cancel()
				j.ctx, j.cancel = nil, nil
			}
			j.mu.Unlock()
			j.wake()
			return
		}
		key := j.pending[0]
		j.pending = j.pending[1:]
		i, ok := j.index[key]
		if !ok {
			j.mu.Unlock()
			continue
		}
		u := j.units[i]
		j.state[key] = StateRunning
		j.mu.Unlock()
		j.wake()

		text, err := tr(ctx, u)
		text = Clean(text)
		if err == nil && strings.TrimSpace(text) == "" {
			err = errEmpty
		}

		j.mu.Lock()
		save := false
		switch {
		case err != nil && ctx.Err() != nil:
			j.state[key] = StateNone
		case err != nil:
			j.state[key] = StateFailed
			j.errs[key] = err
			j.lastErr = err
		default:
			j.entries[key] = Entry{Text: text, Model: j.opts.Model, At: now()}
			j.state[key] = StateDone
			save = true
		}
		var snap map[string]Entry
		if save {
			snap = j.snapshotLocked()
		}
		opts := j.opts
		j.mu.Unlock()
		if save {
			_ = opts.Store.Save(opts.Doc, opts.Target, opts.Title, snap)
		}
		j.wake()
	}
}

type emptyErr struct{}

func (emptyErr) Error() string { return "empty translation" }

var errEmpty error = emptyErr{}

func IsEmpty(err error) bool {
	_, ok := err.(emptyErr)
	return ok
}

func (j *Job) snapshotLocked() map[string]Entry {
	out := make(map[string]Entry, len(j.entries))
	for k, v := range j.entries {
		out[k] = v
	}
	return out
}

func (j *Job) Stop() {
	j.mu.Lock()
	if j.cancel != nil {
		j.cancel()
	}
	for _, k := range j.pending {
		if j.state[k] == StateWaiting {
			j.state[k] = StateNone
		}
	}
	j.pending = nil
	j.mu.Unlock()
	j.wake()
}

func (j *Job) Close() { j.Stop() }

func (j *Job) Get(key string) (Entry, State, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.entries[key], j.state[key], j.errs[key]
}

func (j *Job) Edit(key, text string) {
	j.mu.Lock()
	text = strings.TrimSpace(text)
	if text == "" {
		j.mu.Unlock()
		j.Delete(key)
		return
	}
	e := j.entries[key]
	e.Text, e.Edited, e.Off, e.At = text, true, false, now()
	j.entries[key] = e
	j.state[key] = StateDone
	delete(j.errs, key)
	snap := j.snapshotLocked()
	opts := j.opts
	j.mu.Unlock()
	_ = opts.Store.Save(opts.Doc, opts.Target, opts.Title, snap)
	j.wake()
}

func (j *Job) Delete(key string) {
	j.mu.Lock()
	j.entries[key] = Entry{Off: true, At: now()}
	j.state[key] = StateNone
	delete(j.errs, key)
	snap := j.snapshotLocked()
	opts := j.opts
	j.mu.Unlock()
	_ = opts.Store.Save(opts.Doc, opts.Target, opts.Title, snap)
	j.wake()
}

func (j *Job) Progress() Progress {
	j.mu.Lock()
	defer j.mu.Unlock()
	p := Progress{Active: j.workers > 0, LastErr: j.lastErr, LoadFail: j.loadErr}
	for _, u := range j.units {
		st := j.state[u.Key]
		if st == StateSkipped {
			p.Skipped++
			continue
		}
		if e, ok := j.entries[u.Key]; ok && e.Off {
			continue
		}
		if u.Ref && j.opts.SkipRefs && st != StateDone && st != StateWaiting && st != StateRunning {
			p.Refs++
			continue
		}
		p.Total++
		switch st {
		case StateDone:
			p.Done++
		case StateFailed:
			p.Failed++
		case StateWaiting:
			p.Waiting++
		case StateRunning:
			p.Running++
		default:
			p.Missing++
		}
	}
	return p
}

func Clean(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i >= 0 {
			s = s[i+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
		s = strings.TrimSpace(s)
	}
	return s
}
