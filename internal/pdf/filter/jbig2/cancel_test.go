package jbig2

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func genericStream(t *testing.T, size int) []byte {
	t.Helper()
	m := syntheticImage(size, size, 3)
	coded := encodeGeneric(m, 0, nominalAT[0], true)
	region := append(regionInfo32(uint32(size), uint32(size), 0, 0, opOr), 8)
	region = append(region, atBytes(nominalAT[0])...)
	region = append(region, coded...)
	var stream []byte
	stream = append(stream, makeSegment(0, 48, nil, pageInfo(uint32(size), uint32(size), 0, 0))...)
	stream = append(stream, makeSegment(1, 38, nil, region)...)
	return stream
}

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

func decodeWithin(t *testing.T, f func() ([]byte, error)) ([]byte, error) {
	t.Helper()
	type res struct {
		pix []byte
		err error
	}
	ch := make(chan res, 1)
	go func() {
		pix, err := f()
		ch <- res{pix, err}
	}()
	select {
	case r := <-ch:
		return r.pix, r.err
	case <-time.After(30 * time.Second):
		t.Fatal("decode did not return within 30s")
		return nil, nil
	}
}
