package jpeg_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"sync/atomic"
	"testing"
	"time"

	"gotero/internal/pdf/filter/jpeg"
)

func noiseImage(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	var seed uint32 = 12345
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			seed = seed*1664525 + 1013904223
			m.Set(x, y, color.RGBA{uint8(seed >> 24), uint8(seed >> 16), uint8(seed >> 8), 255})
		}
	}
	return m
}

func encodeJPEG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func samePixels(a, b image.Image) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	ba := a.Bounds()
	for y := ba.Min.Y; y < ba.Max.Y; y++ {
		for x := ba.Min.X; x < ba.Max.X; x++ {
			ra, ga, bla, _ := a.At(x, y).RGBA()
			rb, gb, blb, _ := b.At(x, y).RGBA()
			if ra != rb || ga != gb || bla != blb {
				return false
			}
		}
	}
	return true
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

func decodeWithin(t *testing.T, f func() (image.Image, error)) (image.Image, error) {
	t.Helper()
	type res struct {
		img image.Image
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
