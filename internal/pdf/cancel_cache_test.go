package pdf

import (
	"context"
	"image"
	"os"
	"sync/atomic"
	"testing"
)

type cancelAfter struct {
	context.Context
	left int32
}

func (c *cancelAfter) Err() error {
	if atomic.AddInt32(&c.left, -1) < 0 {
		return context.Canceled
	}
	return nil
}

func specScanPage(t *testing.T) (*Document, *Page, image.Rectangle) {
	t.Helper()
	path := os.Getenv("GOTERO_PERF_SCAN")
	if path == "" {
		t.Skip("set GOTERO_PERF_SCAN")
	}
	doc, err := OpenFile(path, Options{})
	if err != nil {
		t.Skipf("open: %v", err)
	}
	if doc.NumPages() <= 8 {
		t.Skip("book too short")
	}
	p, err := doc.Page(8)
	if err != nil {
		t.Skipf("page: %v", err)
	}
	w, h := p.Size()
	return doc, p, image.Rect(0, 0, int(w*2), int(h*2))
}
