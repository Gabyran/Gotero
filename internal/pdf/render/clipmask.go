package render

import (
	"image"
	"math"

	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/raster"
)

func rectMask(b image.Rectangle, r geom.Rect) *raster.Mask {
	m := raster.NewMask(b)
	w := b.Dx()
	if w <= 0 || b.Dy() <= 0 {
		return m
	}
	x0, x1 := math.Max(r.X0, float64(b.Min.X)), math.Min(r.X1, float64(b.Max.X))
	if x1 <= x0 {
		return m
	}
	start, end := max(b.Min.X, int(math.Floor(x0))), min(b.Max.X, int(math.Ceil(x1)))
	lo, hi := max(start, int(math.Ceil(x0))), min(end, int(math.Floor(x1)))
	for y := b.Min.Y; y < b.Max.Y; y++ {
		cy := spanOverlap(float64(y), r.Y0, r.Y1)
		if cy <= 0 {
			continue
		}
		row := m.Pix[(y-b.Min.Y)*w:]
		full := uint8(cy*255 + 0.5)
		for x := start; x < lo; x++ {
			if cx := spanOverlap(float64(x), x0, x1); cx > 0 {
				row[x-b.Min.X] = coverage(cx * cy)
			}
		}
		if lo < hi {
			mid := row[lo-b.Min.X : hi-b.Min.X]
			mid[0] = full
			for filled := 1; filled < len(mid); filled *= 2 {
				copy(mid[filled:], mid[:filled])
			}
		}
		for x := hi; x < end; x++ {
			if cx := spanOverlap(float64(x), x0, x1); cx > 0 {
				row[x-b.Min.X] = coverage(cx * cy)
			}
		}
	}
	return m
}

func spanOverlap(v, lo, hi float64) float64 {
	if hi <= lo {
		return 0
	}
	if v+1 <= lo || v >= hi {
		return 0
	}
	return math.Min(v+1, hi) - math.Max(v, lo)
}

func coverage(a float64) uint8 {
	if a >= 1 {
		return 255
	}
	if a <= 0 {
		return 0
	}
	return uint8(a*255 + 0.5)
}

func maskAllZero(m *raster.Mask, r image.Rectangle) bool {
	r = r.Intersect(m.Rect)
	if r.Empty() {
		return true
	}
	w := r.Dx()
	xOff := r.Min.X - m.Rect.Min.X
	for y := r.Min.Y; y < r.Max.Y; y++ {
		off := (y-m.Rect.Min.Y)*m.Stride + xOff
		row := m.Pix[off : off+w]
		for _, v := range row {
			if v != 0 {
				return false
			}
		}
	}
	return true
}
