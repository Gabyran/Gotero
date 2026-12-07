//go:build mygo_v0_pending

package app

import (
	"sync"
	"time"

	"gotero/internal/xpi"
)

const (
	xrenderEditDelay  = 300 * time.Millisecond
	xrenderEditSettle = time.Second
)

type xrenderEdit struct {
	value string
	sent  time.Time
	gen   uint64
}

type xrenderEdits struct {
	mu    sync.Mutex
	vals  map[int]*xrenderEdit
	timer map[int]*time.Timer
	delay time.Duration
	send  func(id int, value string)
	now   func() time.Time
}

func newXrenderEdits(send func(id int, value string)) *xrenderEdits {
	return &xrenderEdits{
		vals:  map[int]*xrenderEdit{},
		timer: map[int]*time.Timer{},
		delay: xrenderEditDelay,
		send:  send,
		now:   time.Now,
	}
}

func (b *xrenderEdits) get(id int) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.vals[id]
	if e == nil {
		return "", false
	}
	return e.value, true
}

func (b *xrenderEdits) set(id int, value string) {
	b.mu.Lock()
	e := b.vals[id]
	if e == nil {
		e = &xrenderEdit{}
		b.vals[id] = e
	}
	e.value = value
	e.sent = time.Time{}
	b.mu.Unlock()
	b.schedule(id)
}

func (b *xrenderEdits) schedule(id int) {
	b.mu.Lock()
	if t := b.timer[id]; t != nil {
		t.Stop()
		delete(b.timer, id)
	}
	e := b.vals[id]
	if e == nil || b.send == nil || b.delay <= 0 {
		b.mu.Unlock()
		return
	}
	e.gen++
	gen := e.gen
	b.timer[id] = time.AfterFunc(b.delay, func() { b.flushGen(id, gen) })
	b.mu.Unlock()
}

func (b *xrenderEdits) flush(id int) {
	b.flushGen(id, 0)
}

func (b *xrenderEdits) flushGen(id int, gen uint64) {
	b.mu.Lock()
	e := b.vals[id]
	if e == nil {
		delete(b.timer, id)
		b.mu.Unlock()
		return
	}
	if gen != 0 && e.gen != gen {
		b.mu.Unlock()
		return
	}
	if gen == 0 {
		if t := b.timer[id]; t != nil {
			t.Stop()
		}
		e.gen++
	}
	delete(b.timer, id)
	e.sent = b.now()
	value := e.value
	send := b.send
	b.mu.Unlock()
	if send != nil {
		send(id, value)
	}
}

func (b *xrenderEdits) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, t := range b.timer {
		t.Stop()
		delete(b.timer, id)
	}
}

func (b *xrenderEdits) reconcile(root *xpi.ViewNode, now time.Time) {
	vals := xrenderValues(root)
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, e := range b.vals {
		v, ok := vals[id]
		if !ok {
			delete(b.vals, id)
			continue
		}
		if e.sent.IsZero() {
			continue
		}
		if v == e.value || now.Sub(e.sent) > xrenderEditSettle {
			delete(b.vals, id)
		}
	}
}

func xrenderFieldValue(b *xrenderEdits, n *xpi.ViewNode) string {
	if n == nil {
		return ""
	}
	if b != nil {
		if v, ok := b.get(n.ID); ok {
			return v
		}
	}
	return n.Value
}
