package ocr

import (
	"image"
	"math"
)

const minBitmapSide = 40

type floatRect struct {
	X, Y, W, H float64
}

type bitmapScale struct {
	srcW, srcH int
	dstW, dstH int
	off        image.Point
}

func newBitmapScale(bounds image.Rectangle, dstW, dstH int) bitmapScale {
	return bitmapScale{
		srcW: bounds.Dx(),
		srcH: bounds.Dy(),
		dstW: dstW,
		dstH: dstH,
		off:  bounds.Min,
	}
}

func (s bitmapScale) toImage(r floatRect) image.Rectangle {
	if s.srcW <= 0 || s.srcH <= 0 || s.dstW <= 0 || s.dstH <= 0 {
		return image.Rectangle{}
	}
	sx := float64(s.dstW) / float64(s.srcW)
	sy := float64(s.dstH) / float64(s.srcH)
	x0 := clampInt(int(math.Round(r.X/sx)), 0, s.srcW-1)
	x1 := clampInt(int(math.Round((r.X+r.W)/sx)), x0+1, s.srcW)
	y0 := clampInt(int(math.Round(r.Y/sy)), 0, s.srcH-1)
	y1 := clampInt(int(math.Round((r.Y+r.H)/sy)), y0+1, s.srcH)
	return image.Rect(x0, y0, x1, y1).Add(s.off)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func fitBitmapSize(w, h, maxSide, minSide int) (int, int) {
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	dw, dh := w, h
	if maxSide > 0 && max(dw, dh) > maxSide {
		f := float64(maxSide) / float64(max(dw, dh))
		dw, dh = scaleDim(dw, f), scaleDim(dh, f)
	}
	if minSide > 0 && min(dw, dh) < minSide {
		f := float64(minSide) / float64(min(dw, dh))
		nw, nh := scaleDim(dw, f), scaleDim(dh, f)
		if maxSide <= 0 || max(nw, nh) <= maxSide {
			dw, dh = nw, nh
		}
	}
	return dw, dh
}

func scaleDim(v int, f float64) int {
	n := int(math.Round(float64(v) * f))
	if n < 1 {
		return 1
	}
	return n
}

func bgraPixels(img *image.RGBA, dstW, dstH int) []byte {
	if img == nil || dstW <= 0 || dstH <= 0 {
		return nil
	}
	src := img.Rect
	sw, sh := src.Dx(), src.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	out := make([]byte, dstW*dstH*4)
	if sw == dstW && sh == dstH {
		for y := 0; y < dstH; y++ {
			row := img.Pix[img.PixOffset(src.Min.X, src.Min.Y+y):]
			o := y * dstW * 4
			for x := 0; x < dstW; x++ {
				i := x * 4
				a := int(row[i+3])
				o0 := o + x*4
				out[o0] = byte((int(row[i+2])*a)/255 + (255 - a))
				out[o0+1] = byte((int(row[i+1])*a)/255 + (255 - a))
				out[o0+2] = byte((int(row[i])*a)/255 + (255 - a))
				out[o0+3] = 255
			}
		}
		return out
	}
	for dy := 0; dy < dstH; dy++ {
		sy0 := src.Min.Y + dy*sh/dstH
		sy1 := src.Min.Y + (dy+1)*sh/dstH
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		if sy1 > src.Max.Y {
			sy1 = src.Max.Y
		}
		for dx := 0; dx < dstW; dx++ {
			sx0 := src.Min.X + dx*sw/dstW
			sx1 := src.Min.X + (dx+1)*sw/dstW
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			if sx1 > src.Max.X {
				sx1 = src.Max.X
			}
			r, g, b, n := 0, 0, 0, 0
			for y := sy0; y < sy1; y++ {
				row := img.Pix[img.PixOffset(src.Min.X, y):]
				for x := sx0; x < sx1; x++ {
					i := (x - src.Min.X) * 4
					a := int(row[i+3])
					r += (int(row[i])*a)/255 + (255 - a)
					g += (int(row[i+1])*a)/255 + (255 - a)
					b += (int(row[i+2])*a)/255 + (255 - a)
					n++
				}
			}
			if n == 0 {
				continue
			}
			o := (dy*dstW + dx) * 4
			out[o] = byte(b / n)
			out[o+1] = byte(g / n)
			out[o+2] = byte(r / n)
			out[o+3] = 255
		}
	}
	return out
}
