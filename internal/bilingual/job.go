package bilingual

import (
	"context"
	"strings"
	"sync"
	"time"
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
	Store         Store
	Doc           string
	Target        string
	Title         string
	Model         string
	Concurrency   int
	SkipRefs      bool
	Wake          func()
	ClassifyError func(err error) (retryable, rateLimited bool)

	SharedGet  func(text, target string) (string, bool)
	SharedPut  func(text, target, translated string)
	SharedSave func()
}

const (
	defaultConcurrency = 6
	maxConcurrency     = 16

	fastBatchMaxUnits  = 4
	fastBatchMaxChars  = 700
	bgBatchMaxUnits    = 10
	bgBatchMaxChars    = 1600
	soloCharThreshold  = 1400
	streamWakeInterval = 55 * time.Millisecond
	saveDebounce       = 400 * time.Millisecond
)

type Job struct {
	mu      sync.Mutex
	saveMu  sync.Mutex
	opts    Options
	units   []Unit
	index   map[string]int
	entries map[string]Entry
	state   map[string]State
	partial map[string]string
	errs    map[string]error
	retries map[string]int
	noBatch map[string]bool
	prio    map[string]uint8
	pending []string
	workers int
	effConc int
	okRun   int
	coolTo  time.Time
	ctx     context.Context
	cancel  context.CancelFunc
	tr      Translator
	batchTr BatchTranslator
	lastErr error
	loadErr error

	dirty      bool
	saveTimer  *time.Timer
	lastWake   time.Time
	wakeTimer  *time.Timer
	wakeQueued bool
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
		opts.Concurrency = defaultConcurrency
	}
	opts.Concurrency = max(1, min(opts.Concurrency, maxConcurrency))
	j := &Job{
		opts:    opts,
		units:   units,
		index:   make(map[string]int, len(units)),
		state:   make(map[string]State, len(units)),
		partial: map[string]string{},
		errs:    map[string]error{},
		retries: map[string]int{},
		noBatch: map[string]bool{},
		prio:    map[string]uint8{},
		effConc: opts.Concurrency,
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
			if opts.SharedPut != nil && (u.Kind == UnitText || u.Kind == UnitHeading) {
				trimmed := strings.TrimSpace(e.Text)
				cached, hit := "", false
				if opts.SharedGet != nil {
					cached, hit = opts.SharedGet(u.Text, opts.Target)
				}
				if !hit || (e.Edited && strings.TrimSpace(cached) != trimmed) {
					opts.SharedPut(u.Text, opts.Target, trimmed)
					j.dirty = true
				}
			}
			continue
		}
		if !Translatable(u.Text) || AlreadyIn(u.Text, opts.Target) {
			j.state[u.Key] = StateSkipped
			continue
		}
		if opts.SharedGet != nil && (u.Kind == UnitText || u.Kind == UnitHeading) {
			if e, exists := j.entries[u.Key]; !exists || !e.Off {
				if txt, hit := opts.SharedGet(u.Text, opts.Target); hit && strings.TrimSpace(txt) != "" {
					j.entries[u.Key] = Entry{Text: strings.TrimSpace(txt), Model: opts.Model, At: now()}
					j.state[u.Key] = StateDone
					j.dirty = true
				}
			}
		}
	}
	if j.dirty {
		j.scheduleSaveLocked()
	}
	return j
}

func (j *Job) Units() []Unit { return j.units }

func (j *Job) wake() {
	if j.opts.Wake != nil {
		j.opts.Wake()
	}
}

func (j *Job) wakeThrottled() {
	if j.opts.Wake == nil {
		return
	}
	j.mu.Lock()
	since := time.Since(j.lastWake)
	if since >= streamWakeInterval {
		j.lastWake = time.Now()
		j.wakeQueued = false
		if j.wakeTimer != nil {
			j.wakeTimer.Stop()
			j.wakeTimer = nil
		}
		j.mu.Unlock()
		j.wake()
		return
	}
	if !j.wakeQueued {
		j.wakeQueued = true
		wait := streamWakeInterval - since
		j.wakeTimer = time.AfterFunc(wait, func() {
			j.mu.Lock()
			j.wakeQueued = false
			j.wakeTimer = nil
			j.lastWake = time.Now()
			j.mu.Unlock()
			j.wake()
		})
	}
	j.mu.Unlock()
}

func (j *Job) SetConcurrency(n int) {
	j.mu.Lock()
	c := max(1, min(n, maxConcurrency))
	j.opts.Concurrency = c
	if j.effConc > c || j.effConc <= 0 {
		j.effConc = c
	} else if c > j.effConc && time.Now().After(j.coolTo) {
		j.effConc = c
	}
	j.spawnLocked()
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

func (j *Job) Prioritize(visible, nearby []string) {
	j.mu.Lock()
	clear(j.prio)
	for _, k := range nearby {
		if k != "" {
			j.prio[k] = 1
		}
	}
	for _, k := range visible {
		if k != "" {
			j.prio[k] = 2
		}
	}
	j.mu.Unlock()
}

func (j *Job) Partial(key string) string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.partial[key]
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

func (j *Job) hasTranslatorLocked() bool {
	return j.batchTr != nil || j.tr != nil
}

func (j *Job) Start(tr Translator) int {
	j.mu.Lock()
	j.tr = tr
	j.batchTr = nil
	n := j.startLocked()
	j.mu.Unlock()
	j.wake()
	return n
}

func (j *Job) StartBatch(tr BatchTranslator) int {
	j.mu.Lock()
	j.batchTr = tr
	j.tr = nil
	n := j.startLocked()
	j.mu.Unlock()
	j.wake()
	return n
}

func (j *Job) startLocked() int {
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
	return len(keys)
}

func (j *Job) Retry() int {
	j.mu.Lock()
	var keys []string
	for _, u := range j.units {
		if j.state[u.Key] == StateFailed {
			delete(j.retries, u.Key)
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
			delete(j.retries, u.Key)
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
	if _, ok := j.index[key]; !ok || !j.hasTranslatorLocked() {
		return false
	}
	switch j.state[key] {
	case StateWaiting, StateRunning:
		return false
	}
	if e, ok := j.entries[key]; ok && e.Off {
		delete(j.entries, key)
	}
	delete(j.retries, key)
	j.noBatch[key] = true
	j.state[key] = StateNone
	j.enqueueLocked([]string{key})
	return true
}

func (j *Job) SetTranslator(tr Translator) {
	j.mu.Lock()
	j.tr = tr
	j.batchTr = nil
	j.mu.Unlock()
}

func (j *Job) SetBatchTranslator(tr BatchTranslator) {
	j.mu.Lock()
	j.batchTr = tr
	j.tr = nil
	j.mu.Unlock()
}

func (j *Job) enqueueLocked(keys []string) {
	if !j.hasTranslatorLocked() || len(keys) == 0 {
		return
	}
	for _, k := range keys {
		switch j.state[k] {
		case StateWaiting, StateRunning:
			continue
		}
		j.state[k] = StateWaiting
		delete(j.errs, k)
		delete(j.partial, k)
		j.pending = append(j.pending, k)
	}
	if j.ctx == nil {
		j.ctx, j.cancel = context.WithCancel(context.Background())
		j.lastErr = nil
	}
	j.spawnLocked()
}

func (j *Job) spawnLocked() {
	if j.ctx == nil || len(j.pending) == 0 || !j.hasTranslatorLocked() {
		return
	}
	limit := j.effConc
	if limit <= 0 {
		limit = 1
	}
	if limit > j.opts.Concurrency {
		limit = j.opts.Concurrency
	}
	need := min(limit, len(j.pending)) - j.workers
	for i := 0; i < need; i++ {
		j.workers++
		go j.work(j.ctx, j.tr, j.batchTr)
	}
}

func batchableUnit(u Unit, noBatch map[string]bool) bool {
	if noBatch[u.Key] {
		return false
	}
	if u.Kind != UnitText && u.Kind != UnitHeading {
		return false
	}
	return len(u.Text) <= soloCharThreshold
}

func (j *Job) popBatchLocked(useBatch bool) []Unit {
	if len(j.pending) == 0 {
		return nil
	}

	bestTier := uint8(0)
	firstIdx := -1
	for i, k := range j.pending {
		p := j.prio[k]
		if firstIdx < 0 || p > bestTier {
			bestTier = p
			firstIdx = i
			if bestTier == 2 {
				break
			}
		}
	}
	if firstIdx < 0 {
		return nil
	}

	firstKey := j.pending[firstIdx]
	j.pending = append(j.pending[:firstIdx], j.pending[firstIdx+1:]...)
	idx, ok := j.index[firstKey]
	if !ok {
		return nil
	}
	firstUnit := j.units[idx]
	j.state[firstKey] = StateRunning
	delete(j.partial, firstKey)
	batch := []Unit{firstUnit}

	if !useBatch || !batchableUnit(firstUnit, j.noBatch) {
		return batch
	}

	maxUnits := bgBatchMaxUnits
	maxChars := bgBatchMaxChars
	if bestTier == 2 {
		maxUnits = fastBatchMaxUnits
		maxChars = fastBatchMaxChars
	}
	chars := len(firstUnit.Text)

	kept := j.pending[:0]
	for _, k := range j.pending {
		if len(batch) >= maxUnits || chars >= maxChars {
			kept = append(kept, k)
			continue
		}
		if j.prio[k] != bestTier {
			kept = append(kept, k)
			continue
		}
		ui, ok := j.index[k]
		if !ok {
			continue
		}
		u := j.units[ui]
		if !batchableUnit(u, j.noBatch) {
			kept = append(kept, k)
			continue
		}
		if len(batch) > 0 && chars+len(u.Text) > maxChars {
			kept = append(kept, k)
			continue
		}
		j.state[k] = StateRunning
		delete(j.partial, k)
		batch = append(batch, u)
		chars += len(u.Text)
	}
	j.pending = kept
	return batch
}

func (j *Job) work(ctx context.Context, tr Translator, batchTr BatchTranslator) {
	flushed := false
	for {
		j.mu.Lock()
		limit := min(max(j.effConc, 1), j.opts.Concurrency)
		if ctx.Err() != nil || len(j.pending) == 0 || j.workers > limit {
			if j.workers == 1 && (j.needsFlushLocked() || (!flushed && j.hasSaveTargetLocked())) {
				flushed = true
				j.mu.Unlock()
				j.flushSave()
				continue
			}
			j.workers--
			if j.workers == 0 && j.ctx == ctx {
				j.cancel()
				j.ctx, j.cancel = nil, nil
			}
			j.mu.Unlock()
			j.wake()
			return
		}
		flushed = false
		wait := time.Until(j.coolTo)
		j.mu.Unlock()

		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				continue
			case <-timer.C:
			}
		}

		j.mu.Lock()
		if ctx.Err() != nil || len(j.pending) == 0 {
			j.mu.Unlock()
			continue
		}
		curTr, curBatch := j.tr, j.batchTr
		if curTr == nil && curBatch == nil {
			curTr, curBatch = tr, batchTr
		}
		batch := j.popBatchLocked(curBatch != nil)
		j.mu.Unlock()
		if len(batch) == 0 {
			continue
		}
		j.wake()

		if curBatch != nil {
			j.runBatch(ctx, curBatch, batch)
		} else {
			j.runSingle(ctx, curTr, batch[0])
		}
	}
}

func (j *Job) runSingle(ctx context.Context, tr Translator, u Unit) {
	text, err := tr(ctx, u)
	text = Clean(text)
	if err == nil && strings.TrimSpace(text) == "" {
		err = errEmpty
	}
	j.finishBatch(ctx, []Unit{u}, map[string]string{u.Key: text}, err, false)
}

func (j *Job) runBatch(ctx context.Context, batchTr BatchTranslator, batch []Unit) {
	doneKeys := map[string]bool{}
	var doneMu sync.Mutex

	onPartial := func(key, text string) {
		j.mu.Lock()
		if j.state[key] == StateRunning {
			j.partial[key] = text
		}
		j.mu.Unlock()
		j.wakeThrottled()
	}

	onDone := func(key, text string) {
		text = Clean(text)
		if strings.TrimSpace(text) == "" {
			return
		}
		doneMu.Lock()
		if doneKeys[key] {
			doneMu.Unlock()
			return
		}
		doneKeys[key] = true
		doneMu.Unlock()

		j.mu.Lock()
		var sharedUnit Unit
		var sharedOK bool
		if ctx.Err() == nil && j.state[key] == StateRunning {
			j.entries[key] = Entry{Text: text, Model: j.opts.Model, At: now()}
			j.state[key] = StateDone
			delete(j.partial, key)
			delete(j.errs, key)
			j.dirty = true
			j.scheduleSaveLocked()
			if idx, ok := j.index[key]; ok {
				sharedUnit = j.units[idx]
				sharedOK = sharedUnit.Kind == UnitText || sharedUnit.Kind == UnitHeading
			}
		}
		sharedPut := j.opts.SharedPut
		target := j.opts.Target
		j.mu.Unlock()
		if sharedOK && sharedPut != nil {
			sharedPut(sharedUnit.Text, target, text)
		}
		j.wake()
	}

	res, err := batchTr(ctx, batch, onPartial, onDone)
	j.finishBatch(ctx, batch, res, err, len(batch) > 1)
}

func (j *Job) finishBatch(ctx context.Context, batch []Unit, res map[string]string, err error, wasMulti bool) {
	j.mu.Lock()
	anySaved := false
	var requeue []string
	type sharedPair struct{ src, dst string }
	var sharedPairs []sharedPair

	for _, u := range batch {
		if j.state[u.Key] == StateDone {
			anySaved = true
			continue
		}
		if res != nil {
			if txt := Clean(res[u.Key]); strings.TrimSpace(txt) != "" && (err == nil || wasMulti) {
				j.entries[u.Key] = Entry{Text: txt, Model: j.opts.Model, At: now()}
				j.state[u.Key] = StateDone
				delete(j.partial, u.Key)
				delete(j.errs, u.Key)
				j.dirty = true
				anySaved = true
				if u.Kind == UnitText || u.Kind == UnitHeading {
					sharedPairs = append(sharedPairs, sharedPair{src: u.Text, dst: txt})
				}
				continue
			}
		}

		delete(j.partial, u.Key)
		if ctx.Err() != nil {
			j.state[u.Key] = StateNone
			continue
		}

		if err == nil {

			if wasMulti && !j.noBatch[u.Key] {
				j.noBatch[u.Key] = true
				j.state[u.Key] = StateNone
				requeue = append(requeue, u.Key)
				continue
			}
			j.state[u.Key] = StateFailed
			j.errs[u.Key] = errEmpty
			j.lastErr = errEmpty
			continue
		}

		retryable, rateLimited := false, false
		if j.opts.ClassifyError != nil {
			retryable, rateLimited = j.opts.ClassifyError(err)
		}
		maxRetries := 0
		if rateLimited || retryable {
			maxRetries = 1
		}
		if j.retries[u.Key] < maxRetries {
			j.retries[u.Key]++
			j.state[u.Key] = StateNone
			requeue = append(requeue, u.Key)
			continue
		}

		j.state[u.Key] = StateFailed
		j.errs[u.Key] = err
		j.lastErr = err
	}

	if err != nil && ctx.Err() == nil && j.opts.ClassifyError != nil {
		retryable, rateLimited := j.opts.ClassifyError(err)
		if rateLimited {
			j.okRun = 0
			if j.effConc > 1 {
				j.effConc = max(1, j.effConc/2)
			}
			delay := 700 * time.Millisecond
			if until := time.Now().Add(delay); until.After(j.coolTo) {
				j.coolTo = until
			}
		} else if retryable && len(requeue) > 0 {
			if until := time.Now().Add(400 * time.Millisecond); until.After(j.coolTo) {
				j.coolTo = until
			}
		}
	} else if err == nil && anySaved {
		j.okRun++
		if j.effConc < j.opts.Concurrency && j.okRun >= 4 {
			j.effConc++
			j.okRun = 0
		}
	}

	if len(requeue) > 0 {
		j.enqueueLocked(requeue)
	} else {
		j.spawnLocked()
	}
	if anySaved {
		j.scheduleSaveLocked()
	}
	sharedPut := j.opts.SharedPut
	target := j.opts.Target
	j.mu.Unlock()
	if sharedPut != nil {
		for _, sp := range sharedPairs {
			sharedPut(sp.src, target, sp.dst)
		}
	}
	j.wake()
}

func (j *Job) hasSaveTargetLocked() bool {
	return j.opts.Store.Dir != "" || j.opts.SharedSave != nil
}

func (j *Job) needsFlushLocked() bool {
	return j.dirty && j.hasSaveTargetLocked()
}

func (j *Job) scheduleSaveLocked() {
	if !j.needsFlushLocked() {
		return
	}
	if j.saveTimer != nil {
		return
	}
	j.saveTimer = time.AfterFunc(saveDebounce, func() {
		j.flushSave()
	})
}

func (j *Job) flushSave() {
	j.saveMu.Lock()
	defer j.saveMu.Unlock()
	j.mu.Lock()
	if j.saveTimer != nil {
		j.saveTimer.Stop()
		j.saveTimer = nil
	}
	if !j.dirty || (j.opts.Store.Dir == "" && j.opts.SharedSave == nil) {
		j.mu.Unlock()
		return
	}
	j.dirty = false
	snap := j.snapshotLocked()
	opts := j.opts
	j.mu.Unlock()
	if opts.Store.Dir != "" {
		_ = opts.Store.Save(opts.Doc, opts.Target, opts.Title, snap)
	}
	if opts.SharedSave != nil {
		opts.SharedSave()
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
	if j.wakeTimer != nil {
		j.wakeTimer.Stop()
		j.wakeTimer = nil
		j.wakeQueued = false
	}
	for _, k := range j.pending {
		if j.state[k] == StateWaiting {
			j.state[k] = StateNone
		}
	}
	j.pending = nil
	clear(j.partial)
	j.mu.Unlock()
	j.flushSave()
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
	delete(j.partial, key)
	j.dirty = true
	var sharedSrc string
	if idx, ok := j.index[key]; ok {
		u := j.units[idx]
		if u.Kind == UnitText || u.Kind == UnitHeading {
			sharedSrc = u.Text
		}
	}
	sharedPut := j.opts.SharedPut
	target := j.opts.Target
	j.mu.Unlock()
	if sharedSrc != "" && sharedPut != nil {
		sharedPut(sharedSrc, target, text)
	}
	j.flushSave()
	j.wake()
}

func (j *Job) Delete(key string) {
	j.mu.Lock()
	j.entries[key] = Entry{Off: true, At: now()}
	j.state[key] = StateNone
	delete(j.errs, key)
	delete(j.partial, key)
	j.dirty = true
	j.mu.Unlock()
	j.flushSave()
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
