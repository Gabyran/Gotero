package jpx

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

type cancelLater struct {
	context.Context
	left  int32
	calls int32
}

func (c *cancelLater) Err() error {
	atomic.AddInt32(&c.calls, 1)
	if atomic.AddInt32(&c.left, -1) < 0 {
		return context.Canceled
	}
	return nil
}

func sameImage(a, b *Image) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Width != b.Width || a.Height != b.Height || a.NumComps != b.NumComps || len(a.Data) != len(b.Data) {
		return false
	}
	for c := range a.Data {
		if len(a.Data[c]) != len(b.Data[c]) {
			return false
		}
		for i := range a.Data[c] {
			if a.Data[c][i] != b.Data[c][i] {
				return false
			}
		}
	}
	return true
}

func decodeWithin(t *testing.T, f func() (*Image, error)) (*Image, error) {
	t.Helper()
	type res struct {
		img *Image
		err error
	}
	ch := make(chan res, 1)
	go func() {
		img, err := f()
		ch <- res{img, err}
	}()
	select {
	case r := <-ch:
		return r.img, r.err
	case <-time.After(30 * time.Second):
		t.Fatal("decode did not return within 30s")
		return nil, nil
	}
}
