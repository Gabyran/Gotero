//go:build mygo_v0_pending

package app

import (
	"math"
	"sort"
)

type graphPoint struct {
	X float32
	Y float32
}

type graphLink struct {
	A int
	B int
}

const (
	graphLayoutSpread = 28
	graphLayoutMinGap = 26
	graphLayoutShort  = 70
	graphLayoutLong   = 120
	graphLayoutSmall  = 220
)

func graphLayout(n int, links []graphLink) []graphPoint {
	pts := make([]graphPoint, n)
	if n == 0 {
		return pts
	}
	for i := 0; i < n; i++ {
		angle := float64(i) * 2.399963229728653
		r := float64(graphLayoutSpread) * math.Sqrt(float64(i)+1)
		pts[i] = graphPoint{X: float32(math.Cos(angle) * r), Y: float32(math.Sin(angle) * r)}
	}
	if n == 1 {
		pts[0] = graphPoint{}
		return pts
	}
	iters := graphLayoutLong
	if n > graphLayoutSmall {
		iters = graphLayoutShort
	}
	k := float64(graphLayoutSpread) * math.Sqrt(float64(n))
	disp := make([]graphPoint, n)
	for it := 0; it < iters; it++ {
		for i := range disp {
			disp[i] = graphPoint{}
		}
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				dx := float64(pts[i].X - pts[j].X)
				dy := float64(pts[i].Y - pts[j].Y)
				d := math.Hypot(dx, dy)
				if d < 0.01 {
					dx, dy, d = 0.01+0.001*float64(i), 0.001*float64(j), 0.02
				}
				f := k * k / d
				ux, uy := dx/d, dy/d
				disp[i].X += float32(f * ux)
				disp[i].Y += float32(f * uy)
				disp[j].X -= float32(f * ux)
				disp[j].Y -= float32(f * uy)
			}
		}
		for _, l := range links {
			if l.A < 0 || l.B < 0 || l.A >= n || l.B >= n || l.A == l.B {
				continue
			}
			dx := float64(pts[l.A].X - pts[l.B].X)
			dy := float64(pts[l.A].Y - pts[l.B].Y)
			d := math.Hypot(dx, dy)
			if d < 0.01 {
				dx, dy, d = 0.01, 0, 0.01
			}
			f := d * d / k
			ux, uy := dx/d, dy/d
			disp[l.A].X -= float32(f * ux)
			disp[l.A].Y -= float32(f * uy)
			disp[l.B].X += float32(f * ux)
			disp[l.B].Y += float32(f * uy)
		}
		temp := k * 0.12 * (1 - float64(it)/float64(iters))
		if temp < 1.2 {
			temp = 1.2
		}
		for i := 0; i < n; i++ {
			length := math.Hypot(float64(disp[i].X), float64(disp[i].Y))
			if length < 1e-6 {
				continue
			}
			step := math.Min(length, temp)
			pts[i].X += float32(float64(disp[i].X) / length * step)
			pts[i].Y += float32(float64(disp[i].Y) / length * step)
		}
	}
	graphSeparate(pts, graphLayoutMinGap)
	graphCenter(pts)
	return pts
}

func graphSeparate(pts []graphPoint, gap float32) {
	n := len(pts)
	for pass := 0; pass < 60; pass++ {
		moved := false
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				dx := float64(pts[i].X - pts[j].X)
				dy := float64(pts[i].Y - pts[j].Y)
				d := math.Hypot(dx, dy)
				if d >= float64(gap) {
					continue
				}
				if d < 1e-3 {
					dx, dy, d = 1+0.01*float64(i%7), 0.01*float64(j%5), 1.0001
				}
				push := (float64(gap) - d) / 2 * 1.02
				ux, uy := dx/d, dy/d
				pts[i].X += float32(ux * push)
				pts[i].Y += float32(uy * push)
				pts[j].X -= float32(ux * push)
				pts[j].Y -= float32(uy * push)
				moved = true
			}
		}
		if !moved {
			break
		}
	}
	graphUnstick(pts, gap)
}

func graphUnstick(pts []graphPoint, gap float32) {
	for i := range pts {
		if graphFree(pts, i, gap) {
			continue
		}
		baseX, baseY := pts[i].X, pts[i].Y
		placed := false
		for ring := 1; ring <= 400 && !placed; ring++ {
			step := float64(gap) * float64(ring)
			count := 6 + ring*6
			for s := 0; s < count; s++ {
				angle := 2 * math.Pi * float64(s) / float64(count)
				pts[i].X = baseX + float32(math.Cos(angle)*step)
				pts[i].Y = baseY + float32(math.Sin(angle)*step)
				if graphFree(pts, i, gap) {
					placed = true
					break
				}
			}
		}
	}
}

func graphFree(pts []graphPoint, i int, gap float32) bool {
	for j := 0; j < i; j++ {
		dx := float64(pts[i].X - pts[j].X)
		dy := float64(pts[i].Y - pts[j].Y)
		if math.Hypot(dx, dy) < float64(gap) {
			return false
		}
	}
	return true
}

func graphCenter(pts []graphPoint) {
	if len(pts) == 0 {
		return
	}
	minX, minY := float64(math.MaxFloat64), float64(math.MaxFloat64)
	maxX, maxY := -math.MaxFloat64, -math.MaxFloat64
	for _, p := range pts {
		minX = math.Min(minX, float64(p.X))
		minY = math.Min(minY, float64(p.Y))
		maxX = math.Max(maxX, float64(p.X))
		maxY = math.Max(maxY, float64(p.Y))
	}
	cx := float32((minX + maxX) / 2)
	cy := float32((minY + maxY) / 2)
	for i := range pts {
		pts[i].X -= cx
		pts[i].Y -= cy
	}
}

func graphSortPoints(pts []graphPoint) []graphPoint {
	out := append([]graphPoint(nil), pts...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].X != out[j].X {
			return out[i].X < out[j].X
		}
		return out[i].Y < out[j].Y
	})
	return out
}
