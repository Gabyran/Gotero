package filter

import (
	"bytes"
	"compress/zlib"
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

func flatePayload(t *testing.T, size int) []byte {
	t.Helper()
	var raw bytes.Buffer
	var seed uint32 = 7
	chunk := make([]byte, 4096)
	for raw.Len() < size {
		for i := range chunk {
			seed = seed*1664525 + 1013904223
			chunk[i] = byte(seed >> 24)
		}
		raw.Write(chunk)
	}
	var out bytes.Buffer
	zw := zlib.NewWriter(&out)
	if _, err := zw.Write(raw.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func flateWithin(t *testing.T, f func() ([]byte, error)) ([]byte, error) {
	t.Helper()
	type res struct {
		out []byte
		err error
	}
	ch := make(chan res, 1)
	go func() {
		out, err := f()
		ch <- res{out, err}
	}()
	select {
	case r := <-ch:
		return r.out, r.err
	case <-time.After(30 * time.Second):
		t.Fatal("inflate did not return within 30s")
		return nil, nil
	}
}
