package render

import (
	"bytes"
	"image"
	"math"
	"runtime"
	"sync"
	"testing"

	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/raster"
)

func wp2CirclePath(r float64) *geom.Path {
	k := 0.5522847498307936 * r
	p := &geom.Path{}
	p.MoveTo(0, -r)
	p.CubeTo(k, -r, r, -k, r, 0)
	p.CubeTo(r, k, k, r, 0, r)
	p.CubeTo(-k, r, -r, k, -r, 0)
	p.CubeTo(-r, -k, -k, -r, 0, -r)
	p.Close()
	return p
}

func wp2CompareRGBA(a, b *image.RGBA) (maxDiff int, nonzero int) {
	for i := 0; i < len(a.Pix); i += 4 {
		d := 0
		for ch := 0; ch < 4; ch++ {
			diff := int(a.Pix[i+ch]) - int(b.Pix[i+ch])
			if diff < 0 {
				diff = -diff
			}
			if diff > d {
				d = diff
			}
		}
		if d > 0 {
			nonzero++
			if d > maxDiff {
				maxDiff = d
			}
		}
	}
	return maxDiff, nonzero
}

func TestWP2GeomIsRectZeroAllocs(t *testing.T) {
	var p geom.Path
	p.MoveTo(0, 0)
	p.LineTo(10, 0)
	p.LineTo(10, 20)
	p.LineTo(0, 20)
	p.Close()
	r, ok := p.IsRect()
	if !ok || r != (geom.Rect{X0: 0, Y0: 0, X1: 10, Y1: 20}) {
		t.Fatalf("IsRect got (%v, %v)", r, ok)
	}
	allocs := testing.AllocsPerRun(50, func() {
		_, _ = p.IsRect()
	})
	if allocs > 0 {
		t.Fatalf("Path.IsRect allocated %.1f objects/op, want 0", allocs)
	}
}

func TestWP2RepeatedMarkerFillAndStrokeLowAllocs(t *testing.T) {
	rect := image.Rect(0, 0, 256, 256)
	dst := image.NewRGBA(rect)
	c := NewCanvas(dst, rect)
	defer c.Release()

	circle := wp2CirclePath(15.81)
	st := raster.StrokeStyle{
		Width:      10,
		Cap:        raster.ButtCap,
		Join:       raster.RoundJoin,
		MiterLimit: 10,
		MinWidth:   1,
	}
	d := &Draw{Color: [4]uint8{143, 59, 82, 255}, Alpha: 1, Blend: BlendNormal}

	t.Run("same-subpixel-phase", func(t *testing.T) {
		for i := 0; i < 4; i++ {
			m := geom.Matrix{0.2, 0, 0, -0.2, 20.37 + float64(i*10), 20.63}
			c.FillPath(circle, m, false, d)
			c.StrokePath(circle, m, st, d)
		}
		idx := 0
		allocs := testing.AllocsPerRun(100, func() {
			x := float64(20+(idx%20)*10) + 0.37
			y := float64(20+((idx/20)%20)*10) + 0.63
			idx++
			m := geom.Matrix{0.2, 0, 0, -0.2, x, y}
			c.FillPath(circle, m, false, d)
			c.StrokePath(circle, m, st, d)
		})
		if allocs > 1 {
			t.Fatalf("same-phase FillPath+StrokePath allocated %.1f objects/op, want <= 1", allocs)
		}
	})

	t.Run("varying-subpixel-phase", func(t *testing.T) {
		for i := 0; i < 4; i++ {
			m := geom.Matrix{0.2, 0, 0, -0.2, 30.11 + float64(i)*0.17, 30.29 + float64(i)*0.13}
			c.FillPath(circle, m, false, d)
			c.StrokePath(circle, m, st, d)
		}
		idx := 0
		allocs := testing.AllocsPerRun(100, func() {
			x := 20.0 + math.Mod(float64(idx)*7.31, 210.0)
			y := 20.0 + math.Mod(float64(idx)*11.19, 210.0)
			idx++
			m := geom.Matrix{0.2, 0, 0, -0.2, x, y}
			c.FillPath(circle, m, false, d)
			c.StrokePath(circle, m, st, d)
		})
		if allocs > 1 {
			t.Fatalf("varying-phase FillPath+StrokePath allocated %.1f objects/op, want <= 1", allocs)
		}
	})
}

func TestWP2EarlyOutOutsideClipAndSoftMaskZeroAllocs(t *testing.T) {
	rect := image.Rect(0, 0, 128, 128)
	dst := image.NewRGBA(rect)
	c := NewCanvas(dst, rect)
	defer c.Release()
	c.Fill(rect, [4]uint8{255, 255, 255, 255})
	orig := append([]uint8(nil), dst.Pix...)

	circle := wp2CirclePath(15.81)
	st := raster.StrokeStyle{
		Width:      10,
		Cap:        raster.ButtCap,
		Join:       raster.RoundJoin,
		MiterLimit: 10,
		MinWidth:   1,
	}

	clipMask := raster.NewMask(rect)
	for y := 0; y < 32; y++ {
		row := clipMask.Row(y)
		for x := 0; x < 32; x++ {
			row[x] = 255
		}
	}
	softMask := raster.NewMask(image.Rect(0, 0, 32, 32))
	softMask.Fill(255)

	cases := []struct {
		name string
		m    geom.Matrix
		d    *Draw
	}{
		{
			name: "off-canvas",
			m:    geom.Matrix{0.2, 0, 0, -0.2, 200, 200},
			d:    &Draw{Color: [4]uint8{10, 20, 30, 255}, Alpha: 1, Blend: BlendNormal},
		},
		{
			name: "zero-alpha",
			m:    geom.Matrix{0.2, 0, 0, -0.2, 64, 64},
			d:    &Draw{Color: [4]uint8{10, 20, 30, 255}, Alpha: 0, Blend: BlendNormal},
		},
		{
			name: "disjoint-softmask",
			m:    geom.Matrix{0.2, 0, 0, -0.2, 96, 96},
			d:    &Draw{Color: [4]uint8{10, 20, 30, 255}, Alpha: 1, Blend: BlendNormal, SoftMask: softMask},
		},
		{
			name: "zero-region-in-clipmask",
			m:    geom.Matrix{0.2, 0, 0, -0.2, 96, 96},
			d: &Draw{
				Color: [4]uint8{10, 20, 30, 255},
				Alpha: 1,
				Blend: BlendNormal,
				Clip:  &Clip{Rect: rect, Mask: clipMask},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			allocs := testing.AllocsPerRun(50, func() {
				c.FillPath(circle, tc.m, false, tc.d)
				c.StrokePath(circle, tc.m, st, tc.d)
			})
			if allocs > 0 {
				t.Fatalf("%s allocated %.1f objects/op, want 0", tc.name, allocs)
			}
			if !bytes.Equal(dst.Pix, orig) {
				t.Fatalf("%s modified canvas pixels", tc.name)
			}
		})
	}
}

func TestWP2TileSeamsAndCacheEquivalence(t *testing.T) {
	fullRect := image.Rect(0, 0, 256, 256)
	circle := wp2CirclePath(15.81)
	smallCircle := wp2CirclePath(2.5)
	st := raster.StrokeStyle{
		Width:      10,
		Cap:        raster.ButtCap,
		Join:       raster.RoundJoin,
		MiterLimit: 10,
		MinWidth:   1,
	}
	stSmall := raster.StrokeStyle{
		Width:      8,
		Cap:        raster.ButtCap,
		Join:       raster.RoundJoin,
		MiterLimit: 10,
		MinWidth:   1,
	}
	d1 := &Draw{Color: [4]uint8{143, 59, 82, 255}, Alpha: 1, Blend: BlendNormal}
	d2 := &Draw{Color: [4]uint8{30, 90, 180, 255}, Alpha: 0.7, Blend: BlendNormal}

	type marker struct {
		p      *geom.Path
		x, y   float64
		st     raster.StrokeStyle
		d      *Draw
		stroke bool
	}
	markers := make([]marker, 0, 400)
	for i := 0; i < 200; i++ {
		x := 8.0 + math.Mod(float64(i)*17.37, 240.0)
		y := 8.0 + math.Mod(float64(i)*23.61, 240.0)
		if i%5 == 0 {
			x = 128.0 + float64(i%3-1)*0.4
		}
		if i%7 == 0 {
			y = 128.0 + float64(i%3-1)*0.4
		}
		p := circle
		s := st
		d := d1
		if i%2 == 1 {
			p = smallCircle
			s = stSmall
			d = d2
		}
		markers = append(markers, marker{p: p, x: x, y: y, st: s, d: d, stroke: false})
		markers = append(markers, marker{p: p, x: x, y: y, st: s, d: d, stroke: true})
	}
	for i := 0; i < 20; i++ {
		x := 16.37 + float64(i*10)
		y := 128.25
		markers = append(markers, marker{p: circle, x: x, y: y, st: st, d: d1, stroke: false})
		markers = append(markers, marker{p: circle, x: x, y: y, st: st, d: d1, stroke: true})
	}

	fullImg := image.NewRGBA(fullRect)
	cFull := NewCanvas(fullImg, fullRect)
	cFull.Fill(fullRect, [4]uint8{255, 255, 255, 255})
	for _, mk := range markers {
		m := geom.Matrix{0.2, 0, 0, -0.2, mk.x, mk.y}
		if mk.stroke {
			cFull.StrokePath(mk.p, m, mk.st, mk.d)
		} else {
			cFull.FillPath(mk.p, m, false, mk.d)
		}
	}
	cFull.Release()

	stitched := image.NewRGBA(fullRect)
	for ty := 0; ty < 2; ty++ {
		for tx := 0; tx < 2; tx++ {
			ox, oy := tx*128, ty*128
			tRect := image.Rect(0, 0, 128, 128)
			tImg := image.NewRGBA(tRect)
			ct := NewCanvas(tImg, tRect)
			ct.Fill(tRect, [4]uint8{255, 255, 255, 255})
			for _, mk := range markers {
				m := geom.Matrix{0.2, 0, 0, -0.2, mk.x - float64(ox), mk.y - float64(oy)}
				if mk.stroke {
					ct.StrokePath(mk.p, m, mk.st, mk.d)
				} else {
					ct.FillPath(mk.p, m, false, mk.d)
				}
			}
			ct.Release()
			for y := 0; y < 128; y++ {
				srcOff := tImg.PixOffset(0, y)
				dstOff := stitched.PixOffset(ox, oy+y)
				copy(stitched.Pix[dstOff:dstOff+128*4], tImg.Pix[srcOff:srcOff+128*4])
			}
		}
	}

	maxDiff, nonzero := wp2CompareRGBA(fullImg, stitched)
	if maxDiff != 0 || nonzero != 0 {
		t.Fatalf("tile seam mismatch: maxDiff=%d nonzero=%d", maxDiff, nonzero)
	}

	uncachedImg := image.NewRGBA(fullRect)
	cBg := NewCanvas(uncachedImg, fullRect)
	cBg.Fill(fullRect, [4]uint8{255, 255, 255, 255})
	cBg.Release()
	for _, mk := range markers[:40] {
		cOne := NewCanvas(uncachedImg, fullRect)
		m := geom.Matrix{0.2, 0, 0, -0.2, mk.x, mk.y}
		if mk.stroke {
			cOne.StrokePath(mk.p, m, mk.st, mk.d)
		} else {
			cOne.FillPath(mk.p, m, false, mk.d)
		}
		cOne.Release()
	}
	sharedImg := image.NewRGBA(fullRect)
	cShared := NewCanvas(sharedImg, fullRect)
	cShared.Fill(fullRect, [4]uint8{255, 255, 255, 255})
	for _, mk := range markers[:40] {
		m := geom.Matrix{0.2, 0, 0, -0.2, mk.x, mk.y}
		if mk.stroke {
			cShared.StrokePath(mk.p, m, mk.st, mk.d)
		} else {
			cShared.FillPath(mk.p, m, false, mk.d)
		}
	}
	cShared.Release()
	md, nz := wp2CompareRGBA(uncachedImg, sharedImg)
	if md != 0 || nz != 0 {
		t.Fatalf("cached vs uncached mismatch: maxDiff=%d nonzero=%d", md, nz)
	}
}

func TestWP2ConcurrentCanvasesRaceSafe(t *testing.T) {
	circle := wp2CirclePath(12)
	st := raster.StrokeStyle{Width: 6, Cap: raster.RoundCap, Join: raster.RoundJoin, MiterLimit: 10, MinWidth: 1}
	d := &Draw{Color: [4]uint8{20, 40, 60, 255}, Alpha: 1, Blend: BlendNormal}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			r := image.Rect(0, 0, 128, 128)
			img := image.NewRGBA(r)
			c := NewCanvas(img, r)
			defer c.Release()
			for i := 0; i < 100; i++ {
				x := 16.0 + float64((i*7+id*3)%96) + float64(i%5)*0.2
				y := 16.0 + float64((i*11+id*5)%96) + float64(i%3)*0.3
				m := geom.Matrix{0.25, 0, 0, -0.25, x, y}
				c.FillPath(circle, m, false, d)
				c.StrokePath(circle, m, st, d)
			}
		}(g)
	}
	wg.Wait()
}

func TestWP2PathCacheMemoryBounded(t *testing.T) {
	rect := image.Rect(0, 0, 256, 256)
	dst := image.NewRGBA(rect)
	c := NewCanvas(dst, rect)
	defer c.Release()
	d := &Draw{Color: [4]uint8{0, 0, 0, 255}, Alpha: 1, Blend: BlendNormal}
	st := raster.StrokeStyle{Width: 2, Cap: raster.ButtCap, Join: raster.RoundJoin, MiterLimit: 10}

	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	for i := 0; i < 6000; i++ {
		r := 4.0 + float64(i)*0.003
		p := wp2CirclePath(r)
		m := geom.Matrix{1, 0, 0, 1, 128.25, 128.75}
		c.FillPath(p, m, false, d)
		c.StrokePath(p, m, st, d)
	}

	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if after.HeapAlloc > before.HeapAlloc && after.HeapAlloc-before.HeapAlloc > 12<<20 {
		t.Fatalf("live heap grew by %d bytes while Canvas held, cache may be unbounded", after.HeapAlloc-before.HeapAlloc)
	}
	runtime.KeepAlive(c)
}
