package render

import (
	"bytes"
	"image"
	"math"
	"sync"
	"sync/atomic"
	"testing"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

func ref1BitImage(data []byte, w, h, k int, v0, v1 uint8) *pimage {
	f := 1 << k
	ow, oh := (w+f-1)/f, (h+f-1)/f
	ds := newDownsampler(w, h, 1, k)
	stride := (w + 7) >> 3
	vals := make([]uint8, w)
	out := make([]uint8, w)
	lut := [2]uint8{v0, v1}
	for y := 0; y < h; y++ {
		unpackRow(data[y*stride:], w, 1, 1, vals)
		for x := 0; x < w; x++ {
			out[x] = lut[vals[x]]
		}
		ds.push(out)
	}
	if ds.out.w != ow || ds.out.h != oh {
		panic("unexpected ref dims")
	}
	return ds.out
}

func TestBuild1BitImageExact(t *testing.T) {
	sizes := [][2]int{
		{1, 1}, {2, 3}, {7, 7}, {8, 8}, {9, 11}, {15, 17},
		{31, 33}, {64, 64}, {65, 67}, {130, 129}, {257, 259},
	}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		stride := (w + 7) >> 3
		data := make([]byte, stride*h)
		var seed uint32 = 0x12345678 ^ uint32(w*31+h*17)
		for i := range data {
			seed = seed*1664525 + 1013904223
			// Intentionally leave random trailing padding bits in the last byte of each row.
			data[i] = byte(seed >> 24)
		}
		for _, k := range []int{0, 1, 2, 3, 4, 5} {
			if k > 0 && (w>>k == 0 || h>>k == 0) {
				continue
			}
			for _, polarity := range [][2]uint8{{0, 255}, {255, 0}} {
				got := build1BitImage(data, w, h, k, polarity[0], polarity[1])
				want := ref1BitImage(data, w, h, k, polarity[0], polarity[1])
				if got.w != want.w || got.h != want.h || got.n != want.n {
					t.Fatalf("size=%dx%d k=%d: shape (%d,%d,%d) != (%d,%d,%d)", w, h, k, got.w, got.h, got.n, want.w, want.h, want.n)
				}
				if !bytes.Equal(got.pix, want.pix) {
					for i := range got.pix {
						if got.pix[i] != want.pix[i] {
							t.Fatalf("size=%dx%d k=%d pol=%v: pixel %d (%d,%d) got=%d want=%d",
								w, h, k, polarity, i, i%got.w, i/got.w, got.pix[i], want.pix[i])
						}
					}
				}
			}
		}
	}
}

func TestBuild8BitDownsampleExact(t *testing.T) {
	sizes := [][2]int{
		{3, 5}, {8, 8}, {15, 17}, {33, 31}, {129, 131},
	}
	for _, n := range []int{1, 3} {
		for _, sz := range sizes {
			w, h := sz[0], sz[1]
			data := make([]byte, w*h*n)
			var seed uint32 = 0xabcdef01 ^ uint32(w*13+h*29+n)
			for i := range data {
				seed = seed*1664525 + 1013904223
				data[i] = byte(seed >> 24)
			}
			for _, k := range []int{1, 2, 3} {
				if w>>k == 0 || h>>k == 0 {
					continue
				}
				got := build8BitDownsample(data, w, h, n, k)
				ds := newDownsampler(w, h, n, k)
				for y := 0; y < h; y++ {
					ds.push(data[y*w*n : (y+1)*w*n])
				}
				want := ds.out
				if got.w != want.w || got.h != want.h || !bytes.Equal(got.pix, want.pix) {
					t.Fatalf("n=%d size=%dx%d k=%d mismatch", n, w, h, k)
				}
			}
		}
	}
}

func makeTestPImage(w, h, n int) *pimage {
	pix := make([]uint8, w*h*n)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if n == 1 {
				pix[y*w+x] = uint8((x*3 + y*5) & 255)
			} else {
				o := (y*w + x) * 3
				pix[o] = uint8((x * 255) / max(1, w-1))
				pix[o+1] = uint8((y * 255) / max(1, h-1))
				pix[o+2] = uint8(((x + y) * 3) & 255)
			}
		}
	}
	return &pimage{w: w, h: h, n: n, pix: pix}
}

func maxMeanDiff(a, b *image.RGBA) (maxD int, meanD float64) {
	var sum int64
	n := len(a.Pix)
	for i := 0; i < n; i++ {
		d := int(a.Pix[i]) - int(b.Pix[i])
		if d < 0 {
			d = -d
		}
		if d > maxD {
			maxD = d
		}
		sum += int64(d)
	}
	return maxD, float64(sum) / float64(max(1, n))
}

func TestBlitAlignedOpaqueMatchesReference(t *testing.T) {
	for _, n := range []int{1, 3} {
		src := makeTestPImage(120, 160, n)
		// Test 0° upscale/bilinear, 0° downscale (area), 180°, 90°, 270°, nearest
		cases := []struct {
			name   string
			dw, dh int
			m      geom.Matrix
			smooth bool
			maxTol int
		}{
			{"bilinear_up", 150, 200, geom.Matrix{150, 0, 0, -200, 0, 200}, true, 2},
			{"bilinear_near", 100, 134, geom.Matrix{100, 0, 0, -134, 0, 134}, true, 2},
			{"area_down", 80, 107, geom.Matrix{80, 0, 0, -107, 0, 107}, true, 32},
			{"nearest", 150, 200, geom.Matrix{150, 0, 0, -200, 0, 200}, false, 0},
			{"rot180", 110, 145, geom.Matrix{-110, 0, 0, 145, 110, 0}, true, 2},
			{"rot90", 160, 120, geom.Matrix{0, 120, 160, 0, 0, 0}, true, 2},
			{"rot270", 160, 120, geom.Matrix{0, -120, -160, 0, 160, 120}, true, 2},
		}
		for _, tc := range cases {
			dstFast := image.NewRGBA(image.Rect(0, 0, tc.dw, tc.dh))
			dstRef := image.NewRGBA(image.Rect(0, 0, tc.dw, tc.dh))
			cFast := NewCanvas(dstFast, dstFast.Rect)
			cRef := NewCanvas(dstRef, dstRef.Rect)
			cFast.Fill(dstFast.Rect, [4]uint8{255, 255, 255, 255})
			cRef.Fill(dstRef.Rect, [4]uint8{255, 255, 255, 255})

			inv, ok := tc.m.Invert()
			if !ok {
				t.Fatalf("%s: non-invertible", tc.name)
			}
			d := &Draw{Alpha: 1, Blend: BlendNormal, Clip: &Clip{Rect: dstFast.Rect}}
			if !cFast.tryBlitAlignedOpaque(dstFast.Rect, d, src, inv, tc.smooth) {
				t.Fatalf("n=%d %s: fast path declined", n, tc.name)
			}
			dRef := *d
			dRef.Paint = &imagePaint{img: newSampler(src, inv, tc.smooth)}
			cRef.FillRect(dstRef.Rect, &dRef)

			maxD, meanD := maxMeanDiff(dstFast, dstRef)
			if maxD > tc.maxTol || meanD > 1.5 {
				t.Fatalf("n=%d %s: maxDiff=%d meanDiff=%.3f (tol %d)", n, tc.name, maxD, meanD, tc.maxTol)
			}
			cFast.Release()
			cRef.Release()
		}
	}
}

func TestBlitAlignedMaskedMatchesReference(t *testing.T) {
	fg := makeTestPImage(80, 100, 3)
	mask := &pimage{w: 160, h: 200, n: 1, pix: make([]uint8, 160*200)}
	for y := 40; y < 160; y++ {
		for x := 30; x < 130; x++ {
			if (x/5+y/7)%3 == 0 {
				mask.pix[y*160+x] = 255
			}
		}
	}
	dw, dh := 100, 125
	m := geom.Matrix{float64(dw), 0, 0, -float64(dh), 0, float64(dh)}
	inv, _ := m.Invert()

	// 1) Stencil (solid color + mask)
	dstFast := image.NewRGBA(image.Rect(0, 0, dw, dh))
	dstRef := image.NewRGBA(image.Rect(0, 0, dw, dh))
	cFast := NewCanvas(dstFast, dstFast.Rect)
	cRef := NewCanvas(dstRef, dstRef.Rect)
	cFast.Fill(dstFast.Rect, [4]uint8{240, 238, 230, 255})
	cRef.Fill(dstRef.Rect, [4]uint8{240, 238, 230, 255})
	d := &Draw{Color: [4]uint8{20, 40, 180, 255}, Alpha: 1, Blend: BlendNormal, Clip: &Clip{Rect: dstFast.Rect}}
	if !cFast.tryBlitAlignedMasked(dstFast.Rect, d, nil, mask, inv, true, 1) {
		t.Fatal("stencil fast path declined")
	}
	dRef := *d
	dRef.Paint = &imagePaint{alpha: newSampler(mask, inv, true), color: d.Color}
	cRef.FillRect(dstRef.Rect, &dRef)
	_, meanD := maxMeanDiff(dstFast, dstRef)
	if meanD > 3.0 {
		t.Fatalf("stencil meanDiff=%.3f", meanD)
	}
	cFast.Release()
	cRef.Release()

	// 2) Masked MRC foreground image
	dstFast2 := image.NewRGBA(image.Rect(0, 0, dw, dh))
	dstRef2 := image.NewRGBA(image.Rect(0, 0, dw, dh))
	cFast2 := NewCanvas(dstFast2, dstFast2.Rect)
	cRef2 := NewCanvas(dstRef2, dstRef2.Rect)
	cFast2.Fill(dstFast2.Rect, [4]uint8{240, 238, 230, 255})
	cRef2.Fill(dstRef2.Rect, [4]uint8{240, 238, 230, 255})
	d2 := &Draw{Alpha: 1, Blend: BlendNormal, Clip: &Clip{Rect: dstFast2.Rect}}
	if !cFast2.tryBlitAlignedMasked(dstFast2.Rect, d2, fg, mask, inv, true, 1) {
		t.Fatal("masked image fast path declined")
	}
	dRef2 := *d2
	dRef2.Paint = &imagePaint{img: newSampler(fg, inv, true), alpha: newSampler(mask, inv, true)}
	cRef2.FillRect(dstRef2.Rect, &dRef2)
	_, meanD2 := maxMeanDiff(dstFast2, dstRef2)
	if meanD2 > 3.0 {
		t.Fatalf("masked image meanDiff=%.3f", meanD2)
	}
	cFast2.Release()
	cRef2.Release()
}

func TestCacheSingleflightAndHigherLevel(t *testing.T) {
	c := NewCache(0)
	ref := cos.Ref{Num: 42}
	key := imgKey{ref: ref, level: 0, kind: kindColor}
	var calls atomic.Int32
	var wg sync.WaitGroup
	const goroutines = 16
	res := make([]*pimage, goroutines)
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func(idx int) {
			defer wg.Done()
			img, _ := c.doImage(key, func() (*pimage, *pimage) {
				calls.Add(1)
				return makeTestPImage(64, 64, 3), nil
			})
			res[idx] = img
		}(i)
	}
	wg.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("singleflight load calls = %d, want 1", got)
	}
	for i := 1; i < goroutines; i++ {
		if res[i] == nil || res[i] != res[0] {
			t.Fatalf("goroutine %d got different pimage pointer", i)
		}
	}
	hi, lvl, ok := c.imageHigher(ref, 2, kindColor)
	if !ok || lvl != 0 || hi != res[0] {
		t.Fatalf("imageHigher = (%v, %d, %v), want (res[0], 0, true)", hi != nil, lvl, ok)
	}
	// Verify fractional CropBox OpaqueRect is populated
	dst := image.NewRGBA(image.Rect(0, 0, 100, 100))
	cv := NewCanvas(dst, dst.Rect)
	defer cv.Release()
	var p geom.Path
	p.MoveTo(0, 0)
	p.LineTo(99.5, 0)
	p.LineTo(99.5, 99.5)
	p.LineTo(0, 99.5)
	p.Close()
	clip := cv.ClipPath(&Clip{Rect: dst.Rect}, &p, geom.Identity, false)
	if clip.OpaqueRect != image.Rect(0, 0, 99, 99) {
		t.Fatalf("OpaqueRect = %v, want (0,0)-(99,99)", clip.OpaqueRect)
	}
	if math.IsNaN(float64(clip.OpaqueRect.Dx())) {
		t.Fatal("unreachable")
	}
}
