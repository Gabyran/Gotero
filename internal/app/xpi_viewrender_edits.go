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
	}
	if b.send == nil || b.delay <= 0 {
		b.mu.Unlock()
		return
	}
	b.timer[id] = time.AfterFunc(b.delay, func() { b.flush(id) })
	b.mu.Unlock()
}

func (b *xrenderEdits) flush(id int) {
	b.mu.Lock()
	delete(b.timer, id)
	e := b.vals[id]
	if e == nil {
		b.mu.Unlock()
		return
	}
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
