package raster

import (
	"image"
	"math"
	"testing"

	"gotero/internal/pdf/geom"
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

func wp2RectPath(x0, y0, x1, y1 float64) *geom.Path {
	p := &geom.Path{}
	p.MoveTo(x0, y0)
	p.LineTo(x1, y0)
	p.LineTo(x1, y1)
	p.LineTo(x0, y1)
	p.Close()
	return p
}

func TestWP2StrokeRepeatedCircleLowAllocs(t *testing.T) {
	p := wp2CirclePath(15.81)
	m := geom.Matrix{0.2, 0, 0, -0.2, 20.37, 20.63}
	st := StrokeStyle{
		Width:      10,
		Cap:        ButtCap,
		Join:       RoundJoin,
		MiterLimit: 10,
		MinWidth:   1,
	}
	b := image.Rect(0, 0, 40, 40)
	z := NewRasterizer()
	mk := NewMask(b)

	z.Reset(b)
	Stroke(p, m, st, 0.2, z)
	z.Rasterize(false, mk)

	allocs := testing.AllocsPerRun(50, func() {
		z.Reset(b)
		Stroke(p, m, st, 0.2, z)
		z.Rasterize(false, mk)
	})
	if allocs > 2 {
		t.Fatalf("raster.Stroke allocated %.1f objects/op, want <= 2", allocs)
	}
}

func TestWP2StrokeConvexClosedAccuracy(t *testing.T) {
	cases := []struct {
		name      string
		r         float64
		width     float64
		join      Join
		scale     float64
		flipY     bool
		rotDeg    float64
		expectMid uint8
	}{
		{"annulus-round", 10, 4, RoundJoin, 1, false, 0, 0},
		{"annulus-bevel-flip", 10, 4, BevelJoin, 1, true, 0, 0},
		{"annulus-miter-rot", 10, 4, MiterJoin, 1.5, false, 30, 0},
		{"solid-small-circle", 2.5, 8, RoundJoin, 1, true, 0, 255},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := wp2CirclePath(tc.r)
			sy := tc.scale
			if tc.flipY {
				sy = -sy
			}
			m := geom.Rotate(tc.rotDeg).Mul(geom.Scale(tc.scale, sy)).Mul(geom.Translate(40.3, 40.7))
			st := StrokeStyle{Width: tc.width, Cap: ButtCap, Join: tc.join, MiterLimit: 10}
			b := image.Rect(0, 0, 80, 80)
			mk := strokeMask(p, m, st, b)

			outerR := (tc.r + tc.width/2) * tc.scale
			innerR := (tc.r - tc.width/2) * tc.scale
			wantArea := math.Pi * outerR * outerR
			if innerR > 0 {
				wantArea -= math.Pi * innerR * innerR
			}
			gotArea := sum(mk)
			if math.Abs(gotArea-wantArea)/wantArea > 0.12 {
				t.Fatalf("area got %.2f want %.2f (rel diff %.3f)", gotArea, wantArea, math.Abs(gotArea-wantArea)/wantArea)
			}
			mid := mk.At(40, 40)
			if tc.expectMid == 0 && mid != 0 {
				t.Fatalf("center pixel got %d want 0", mid)
			}
			if tc.expectMid == 255 && mid != 255 {
				t.Fatalf("center pixel got %d want 255", mid)
			}
			if got := mk.At(0, 0); got != 0 {
				t.Fatalf("corner pixel got %d want 0", got)
			}
		})
	}
}

func TestWP2StrokeOpenConcaveAndDashed(t *testing.T) {
	b := image.Rect(0, 0, 80, 80)

	concave := &geom.Path{}
	concave.MoveTo(10, 10)
	concave.LineTo(60, 10)
	concave.LineTo(60, 25)
	concave.LineTo(25, 25)
	concave.LineTo(25, 60)
	concave.LineTo(10, 60)
	concave.Close()
	mk := strokeMask(concave, geom.Identity, StrokeStyle{Width: 4, Cap: ButtCap, Join: MiterJoin, MiterLimit: 10}, b)
	if mk.At(10, 10) < 200 || mk.At(25, 25) < 200 || mk.At(45, 45) != 0 {
		t.Fatalf("concave stroke unexpected pixels: (10,10)=%d (25,25)=%d (45,45)=%d", mk.At(10, 10), mk.At(25, 25), mk.At(45, 45))
	}

	dashed := &geom.Path{}
	dashed.MoveTo(10, 40)
	dashed.LineTo(70, 40)
	dmk := strokeMask(dashed, geom.Identity, StrokeStyle{Width: 4, Cap: ButtCap, Join: MiterJoin, Dash: []float64{10, 10}}, b)
	if dmk.At(15, 40) != 255 || dmk.At(25, 40) != 0 || dmk.At(35, 40) != 255 {
		t.Fatalf("dashed stroke unexpected pixels: (15,40)=%d (25,40)=%d (35,40)=%d", dmk.At(15, 40), dmk.At(25, 40), dmk.At(35, 40))
	}

	dot := &geom.Path{}
	dot.MoveTo(40, 40)
	dotMk := strokeMask(dot, geom.Identity, StrokeStyle{Width: 8, Cap: RoundCap}, b)
	if dotMk.At(40, 40) != 255 || dotMk.At(40, 50) != 0 {
		t.Fatalf("round cap single point unexpected: (40,40)=%d (40,50)=%d", dotMk.At(40, 40), dotMk.At(40, 50))
	}
}

func TestWP2RasterizerReuseAfterAbandonedReset(t *testing.T) {
	bLarge := image.Rect(0, 0, 40, 40)
	bSmall := image.Rect(0, 0, 16, 16)
	z := NewRasterizer()

	z.Reset(bLarge)
	z.AddPath(wp2RectPath(20, 20, 35, 35), geom.Identity, 0.2)

	z.Reset(bSmall)
	z.AddPath(wp2RectPath(2, 2, 10, 10), geom.Identity, 0.2)
	mkSmall := NewMask(bSmall)
	z.Rasterize(false, mkSmall)

	z.Reset(bLarge)
	z.AddPath(wp2RectPath(2, 2, 10, 10), geom.Identity, 0.2)
	mkLarge := NewMask(bLarge)
	z.Rasterize(false, mkLarge)

	if mkLarge.At(25, 25) != 0 {
		t.Fatalf("stale accumulator leaked into (25,25): got %d want 0", mkLarge.At(25, 25))
	}
	if mkLarge.At(5, 5) != 255 {
		t.Fatalf("expected (5,5)=255, got %d", mkLarge.At(5, 5))
	}
}
