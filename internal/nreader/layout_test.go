package nreader

import (
	"bytes"
	"context"
	"image"
	"sync"
	"testing"
	"time"

	"gotero/internal/pdfapi"
)

type fakeDoc struct {
	pages   int
	size    pdfapi.Size
	mu      sync.Mutex
	renders []int
	block   bool
	gate    chan struct{}
	err     error
}

func newFake(pages int) *fakeDoc {
	return &fakeDoc{pages: pages, size: pdfapi.Size{W: 600, H: 800}}
}

func (f *fakeDoc) PageCount() int { return f.pages }

func (f *fakeDoc) Size(page int) (pdfapi.Size, error) {
	if page < 0 || page >= f.pages {
		return pdfapi.Size{}, pdfapi.ErrPageRange
	}
	return f.size, nil
}

func (f *fakeDoc) Label(page int) (string, error) { return "1", nil }

func (f *fakeDoc) Outline(ctx context.Context) ([]pdfapi.OutlineItem, error) { return nil, nil }

func (f *fakeDoc) Text(ctx context.Context, page int) ([]pdfapi.Quad, error) { return nil, nil }

func (f *fakeDoc) FileAnnotations(ctx context.Context) ([]pdfapi.FileAnnotation, error) {
	return nil, nil
}

func (f *fakeDoc) Close() error { return nil }

func (f *fakeDoc) Render(ctx context.Context, req pdfapi.RenderRequest, dst *image.RGBA) error {
	f.mu.Lock()
	f.renders = append(f.renders, req.Page)
	block := f.block
	gate := f.gate
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if !block && gate == nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Millisecond):
		}
	}
	return nil
}

func (f *fakeDoc) setGate(block bool, gate chan struct{}) {
	f.mu.Lock()
	f.block = block
	f.gate = gate
	f.mu.Unlock()
}

func (f *fakeDoc) releaseGate() {
	f.mu.Lock()
	gate := f.gate
	f.gate = nil
	f.mu.Unlock()
	if gate != nil {
		close(gate)
	}
}

func (f *fakeDoc) rendered() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]int, len(f.renders))
	copy(out, f.renders)
	return out
}

func TestRotateSwapsSizeAndRoundTripsPoints(t *testing.T) {
	doc, _ := pdfapi.Demo{Pages: 3}.Open(context.Background(), bytes.NewReader(nil), 0)
	for _, rot := range []int{0, 90, 180, 270} {
		l, err := BuildLayout(doc, LayoutOptions{Zoom: 1, Width: 900, Rotate: rot, Gap: 16, Margin: 16})
		if err != nil {
			t.Fatal(err)
		}
		box := l.Pages[0]
		if rot%180 == 90 {
			if box.W != 792 || box.H != 612 {
				t.Fatalf("rot %d size %v x %v", rot, box.W, box.H)
			}
		} else if box.W != 612 || box.H != 792 {
			t.Fatalf("rot %d size %v x %v", rot, box.W, box.H)
		}
		for _, p := range [][2]float32{{0, 0}, {100, 200}, {612, 792}} {
			dx, dy := l.DisplayPoint(box, p[0], p[1])
			x, y := l.PagePoint(box, dx, dy)
			if abs(x-p[0]) > 0.01 || abs(y-p[1]) > 0.01 {
				t.Fatalf("rot %d point %v round trip = %v,%v", rot, p, x, y)
			}
		}
	}
}

func abs(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}
