package nreader

import (
	"context"
	"image"
	"sync"
	"testing"
	"time"

	"gotero/internal/pdfapi"
)

type gatedDoc struct {
	mu      sync.Mutex
	started map[int]chan struct{}
	hit     map[int]int
	release chan struct{}
}

func newGatedDoc() *gatedDoc {
	return &gatedDoc{started: map[int]chan struct{}{}, hit: map[int]int{}, release: make(chan struct{})}
}

func (d *gatedDoc) PageCount() int { return 8 }

func (d *gatedDoc) Size(page int) (pdfapi.Size, error) { return pdfapi.Size{W: 8, H: 8}, nil }

func (d *gatedDoc) Label(page int) (string, error) { return "", nil }

func (d *gatedDoc) Outline(ctx context.Context) ([]pdfapi.OutlineItem, error) { return nil, nil }

func (d *gatedDoc) Text(ctx context.Context, page int) ([]pdfapi.Quad, error) { return nil, nil }

func (d *gatedDoc) FileAnnotations(ctx context.Context) ([]pdfapi.FileAnnotation, error) {
	return nil, nil
}

func (d *gatedDoc) Close() error { return nil }

func (d *gatedDoc) Render(ctx context.Context, req pdfapi.RenderRequest, dst *image.RGBA) error {
	d.mu.Lock()
	d.hit[req.Page]++
	ch := d.started[req.Page]
	if ch == nil {
		ch = make(chan struct{})
		d.started[req.Page] = ch
	}
	d.mu.Unlock()
	select {
	case <-ch:
	default:
		close(ch)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-d.release:
		return nil
	}
}

func (d *gatedDoc) waitStarted(t *testing.T, page int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		d.mu.Lock()
		ch := d.started[page]
		d.mu.Unlock()
		if ch != nil {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("page %d never started rendering", page)
}

func (d *gatedDoc) startedPages() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.started)
}

func schedulerRequest(page int) Request {
	return Request{Page: page, Scale: 1, W: 8, H: 8}
}

func newTestScheduler(doc pdfapi.Document) *Scheduler {
	pool := NewPool(2, 8<<20)
	cache := NewCache(pool, 8<<20)
	return NewScheduler(doc, pool, cache, 2)
}

type ignoreCancelDoc struct {
	gatedDoc
}

func (d *ignoreCancelDoc) Render(ctx context.Context, req pdfapi.RenderRequest, dst *image.RGBA) error {
	d.mu.Lock()
	ch := d.started[req.Page]
	if ch == nil {
		ch = make(chan struct{})
		d.started[req.Page] = ch
	}
	d.mu.Unlock()
	select {
	case <-ch:
	default:
		close(ch)
	}
	<-d.release
	return nil
}

func TestSchedulerReturnsBufferOnCancelAndStop(t *testing.T) {
	// Case 1: Want(nil) cancels while render completes with err==nil (non-writeback path).
	doc := &ignoreCancelDoc{gatedDoc: *newGatedDoc()}
	pool := NewPool(4, 8<<20)
	cache := NewCache(pool, 8<<20)
	s := NewScheduler(doc, pool, cache, 2)
	s.Start()
	s.Want([]Request{schedulerRequest(0), schedulerRequest(1)})
	doc.waitStarted(t, 0)
	doc.waitStarted(t, 1)
	s.Want(nil)
	close(doc.release)
	s.Stop()
	cache.Clear()
	if st := pool.Stats(); st.Live != 0 {
		t.Fatalf("pool leaked %d live buffers after Want(nil)+Stop: %+v", st.Live, st)
	}
	// Verify no stale canceled results were queued into s.out.
	for range s.Results() {
		t.Fatalf("unexpected stale result delivered after Want(nil)")
	}
}
