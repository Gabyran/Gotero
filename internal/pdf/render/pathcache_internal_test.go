package render

import (
	"bytes"
	"image"
	"testing"

	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/raster"
)

func TestWP2PathCacheStrictByteLimitAndTiers(t *testing.T) {
	rect := image.Rect(0, 0, 256, 256)
	dst := image.NewRGBA(rect)
	c := NewCanvas(dst, rect)
	defer c.Release()
	c.pc = newPathCache(8192)

	d := &Draw{Color: [4]uint8{40, 80, 120, 255}, Alpha: 1, Blend: BlendNormal}
	st := raster.StrokeStyle{Width: 4, Cap: raster.ButtCap, Join: raster.RoundJoin, MiterLimit: 10}

	for i := 0; i < 300; i++ {
		p := wp2CirclePath(5.0 + float64(i)*0.25)
		m := geom.Matrix{1, 0, 0, 1, 128.25, 128.75}
		for rep := 0; rep < 4; rep++ {
			c.FillPath(p, m, false, d)
			c.StrokePath(p, m, st, d)
		}
		if c.pc.bytes > c.pc.limit {
			t.Fatalf("cache bytes %d exceeded limit %d at iter %d", c.pc.bytes, c.pc.limit, i)
		}
		if c.pc.bytes < 0 {
			t.Fatalf("cache bytes went negative: %d", c.pc.bytes)
		}
	}
	if pathCacheMaxBytes != 4<<20 {
		t.Fatalf("pathCacheMaxBytes = %d, want %d", pathCacheMaxBytes, 4<<20)
	}
}

func TestWP2PathCacheTier1AndTier2Behavior(t *testing.T) {
	rect := image.Rect(0, 0, 256, 256)
	dst := image.NewRGBA(rect)
	c := NewCanvas(dst, rect)
	defer c.Release()

	circle := wp2CirclePath(12)
	d := &Draw{Color: [4]uint8{10, 20, 30, 255}, Alpha: 1, Blend: BlendNormal}
	st := raster.StrokeStyle{Width: 4, Cap: raster.ButtCap, Join: raster.RoundJoin, MiterLimit: 10}

	for i := 0; i < 5; i++ {
		m := geom.Matrix{0.5, 0, 0, -0.5, 20.13 + float64(i)*0.17, 20.29 + float64(i)*0.19}
		c.FillPath(circle, m, false, d)
		c.StrokePath(circle, m, st, d)
	}
	if c.pc == nil || len(c.pc.geoms) != 2 {
		t.Fatalf("expected 2 cached geoms (fill+stroke), got %v", len(c.pc.geoms))
	}
	if len(c.pc.masks) != 0 {
		t.Fatalf("unique phases should not pollute mask cache, got %d masks", len(c.pc.masks))
	}

	for i := 0; i < 4; i++ {
		m := geom.Matrix{0.5, 0, 0, -0.5, 40.37 + float64(i*20), 60.63}
		c.FillPath(circle, m, false, d)
		c.StrokePath(circle, m, st, d)
	}
	if len(c.pc.masks) != 2 {
		t.Fatalf("repeated exact phase should promote 2 masks (fill+stroke), got %d", len(c.pc.masks))
	}
}

func TestWP2RasterizeRGBAExactMatch(t *testing.T) {
	rect := image.Rect(0, 0, 64, 64)
	star := &geom.Path{}
	star.MoveTo(32, 6)
	star.LineTo(40, 56)
	star.LineTo(8, 22)
	star.LineTo(56, 22)
	star.LineTo(24, 56)
	star.Close()

	cases := []struct {
		name  string
		color [4]uint8
		alpha float64
		eo    bool
	}{
		{"black-opaque-nz", [4]uint8{0, 0, 0, 255}, 1.0, false},
		{"black-opaque-eo", [4]uint8{0, 0, 0, 255}, 1.0, true},
		{"color-opaque-nz", [4]uint8{180, 60, 40, 255}, 1.0, false},
		{"color-opaque-eo", [4]uint8{180, 60, 40, 255}, 1.0, true},
		{"translucent-nz", [4]uint8{30, 120, 210, 200}, 0.65, false},
		{"translucent-eo", [4]uint8{30, 120, 210, 200}, 0.65, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			imgDirect := image.NewRGBA(rect)
			imgRef := image.NewRGBA(rect)
			cDirect := NewCanvas(imgDirect, rect)
			cRef := NewCanvas(imgRef, rect)
			defer cDirect.Release()
			defer cRef.Release()
			cDirect.Fill(rect, [4]uint8{230, 225, 215, 255})
			cRef.Fill(rect, [4]uint8{230, 225, 215, 255})

			z1 := raster.NewRasterizer()
			z1.Reset(rect)
			raster.Flatten(star, geom.Identity, 0.2, z1)
			z1.RasterizeRGBA(tc.eo, imgDirect, tc.color, drawAlpha(tc.alpha))

			z2 := raster.NewRasterizer()
			z2.Reset(rect)
			raster.Flatten(star, geom.Identity, 0.2, z2)
			cov := raster.NewMask(rect)
			u := z2.Rasterize(tc.eo, cov)
			cRef.composite(cov, u, &Draw{Color: tc.color, Alpha: tc.alpha, Blend: BlendNormal})

			if !bytes.Equal(imgDirect.Pix, imgRef.Pix) {
				t.Fatalf("RasterizeRGBA mismatch for %s", tc.name)
			}
		})
	}
}

func BenchmarkWP2MarkerFillAndStrokeSamePhase(b *testing.B) {
	rect := image.Rect(0, 0, 1024, 1024)
	dst := image.NewRGBA(rect)
	circle := wp2CirclePath(15.81)
	st := raster.StrokeStyle{
		Width:      10,
		Cap:        raster.ButtCap,
		Join:       raster.RoundJoin,
		MiterLimit: 10,
		MinWidth:   1,
	}
	d := &Draw{Color: [4]uint8{143, 59, 82, 255}, Alpha: 1, Blend: BlendNormal}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c := NewCanvas(dst, rect)
		for k := 0; k < 10000; k++ {
			x := float64(16+(k%100)*10) + 0.37
			y := float64(16+((k/100)%100)*10) + 0.63
			m := geom.Matrix{0.2, 0, 0, -0.2, x, y}
			c.FillPath(circle, m, false, d)
			c.StrokePath(circle, m, st, d)
		}
		c.Release()
	}
}

func BenchmarkWP2MarkerFillAndStrokeVaryingPhase(b *testing.B) {
	rect := image.Rect(0, 0, 1024, 1024)
	dst := image.NewRGBA(rect)
	circle := wp2CirclePath(15.81)
	st := raster.StrokeStyle{
		Width:      10,
		Cap:        raster.ButtCap,
		Join:       raster.RoundJoin,
		MiterLimit: 10,
		MinWidth:   1,
	}
	d := &Draw{Color: [4]uint8{143, 59, 82, 255}, Alpha: 1, Blend: BlendNormal}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c := NewCanvas(dst, rect)
		for k := 0; k < 10000; k++ {
			x := 16.0 + float64((k*73)%990) + float64(k%97)/97.0
			y := 16.0 + float64((k*137)%990) + float64((k*3)%89)/89.0
			m := geom.Matrix{0.2, 0, 0, -0.2, x, y}
			c.FillPath(circle, m, false, d)
			c.StrokePath(circle, m, st, d)
		}
		c.Release()
	}
}

func BenchmarkWP2MarkerEarlyOutOffClip(b *testing.B) {
	rect := image.Rect(0, 0, 1024, 1024)
	dst := image.NewRGBA(rect)
	circle := wp2CirclePath(15.81)
	st := raster.StrokeStyle{
		Width:      10,
		Cap:        raster.ButtCap,
		Join:       raster.RoundJoin,
		MiterLimit: 10,
		MinWidth:   1,
	}
	clipMask := raster.NewMask(rect)
	for y := 0; y < 64; y++ {
		row := clipMask.Row(y)
		for x := 0; x < 64; x++ {
			row[x] = 255
		}
	}
	d := &Draw{
		Color: [4]uint8{143, 59, 82, 255},
		Alpha: 1,
		Blend: BlendNormal,
		Clip:  &Clip{Rect: rect, Mask: clipMask},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c := NewCanvas(dst, rect)
		for k := 0; k < 10000; k++ {
			x := 200.0 + float64((k*17)%700) + 0.37
			y := 200.0 + float64((k*31)%700) + 0.63
			m := geom.Matrix{0.2, 0, 0, -0.2, x, y}
			c.FillPath(circle, m, false, d)
			c.StrokePath(circle, m, st, d)
		}
		c.Release()
	}
}
