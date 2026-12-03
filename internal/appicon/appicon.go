package appicon

import (
	"image"
	"image/color"
	"math"
)

const supersample = 4

func Render(size int) *image.NRGBA {
	if size <= 0 {
		return image.NewNRGBA(image.Rect(0, 0, 0, 0))
	}
	big := size * supersample
	canvas := image.NewNRGBA(image.Rect(0, 0, big, big))
	for y := 0; y < big; y++ {
		for x := 0; x < big; x++ {
			c, ok := shade((float64(x)+0.5)/float64(big), (float64(y)+0.5)/float64(big))
			if ok {
				canvas.SetNRGBA(x, y, c)
			}
		}
	}
	return downsample(canvas, size)
}

const (
	bodyHalf = 0.4023
	bodyR    = 0.18
	foldC    = 1.47
	foldK    = 0.42
	gR       = 0.152
	oR       = gR * 5 / 6.8
	oRi      = oR * 1.9 / 5
	gCX      = 0.5 - (2*gR+gR/6.8+2*oR)/2 + gR
	oCX      = gCX + gR + gR/6.8 + oR
	gTop     = 0.5 - gR
	gBot     = 0.5 + gR
	oCY      = gBot - oR
)

var (
	paperTop = color.NRGBA{R: 248, G: 248, B: 248, A: 255}
	paperBot = color.NRGBA{R: 241, G: 241, B: 241, A: 255}
	inkTop   = color.NRGBA{R: 247, G: 97, B: 98, A: 255}
	inkBot   = color.NRGBA{R: 215, G: 44, B: 58, A: 255}
	under    = color.NRGBA{R: 235, G: 235, B: 235, A: 255}
	foldDark = color.NRGBA{R: 184, G: 184, B: 184, A: 255}
	flapDark = color.NRGBA{R: 201, G: 201, B: 201, A: 255}
	flapLite = color.NRGBA{R: 251, G: 251, B: 251, A: 255}
	yellow   = color.NRGBA{R: 240, G: 203, B: 60, A: 255}
	textGray = color.NRGBA{R: 154, G: 154, B: 154, A: 255}
)

type tab struct {
	x0, y0, x1, y1 float64
	top, bot       color.NRGBA
}

var tabs = []tab{
	{0.275, 0.05, 0.523, 0.174, color.NRGBA{R: 218, G: 118, B: 169, A: 255}, color.NRGBA{R: 188, G: 94, B: 142, A: 255}},
	{0.826, 0.275, 0.95, 0.523, color.NRGBA{R: 125, G: 144, B: 248, A: 255}, color.NRGBA{R: 103, G: 121, B: 212, A: 255}},
	{0.05, 0.476, 0.174, 0.723, color.NRGBA{R: 249, G: 138, B: 93, A: 255}, color.NRGBA{R: 236, G: 119, B: 79, A: 255}},
}

func shade(x, y float64) (color.NRGBA, bool) {
	if sdBody(x, y) > 0 {
		return color.NRGBA{}, false
	}
	s := x + y
	if s > foldC {
		dist := (s - foldC) / math.Sqrt2
		return lerp(underPage(x, y), foldDark, 0.55*(1-smoothstep(0, 0.05, dist))), true
	}
	dist := (foldC - s) / math.Sqrt2
	back := (dist + dist/foldK) / math.Sqrt2
	if rx, ry := x+back, y+back; sdBody(rx, ry) <= 0 && rx+ry > foldC {
		return lerp(flapDark, flapLite, smoothstep(0, 0.7, clamp01(dist/0.10))), true
	}
	return page(x, y), true
}

func page(x, y float64) color.NRGBA {
	if insideGo(x, y) {
		return lerp(inkTop, inkBot, (y-gTop)/(gBot-gTop))
	}
	for _, t := range tabs {
		if sdRoundRect(x, y, (t.x0+t.x1)/2, (t.y0+t.y1)/2, (t.x1-t.x0)/2, (t.y1-t.y0)/2, 0.014) <= 0 {
			return lerp(t.top, t.bot, (y-t.y0)/(t.y1-t.y0))
		}
	}
	return lerp(paperTop, paperBot, (y-0.1)/0.82)
}

func underPage(x, y float64) color.NRGBA {
	for i := 0; i < 4; i++ {
		y0 := 0.665 + float64(i)*0.0305
		if y >= y0 && y <= y0+0.022 && x >= 0.60 && x <= 0.815 {
			return yellow
		}
	}
	if y >= 0.79 && y <= 0.798 && x >= 0.64 && x <= 0.80 {
		return textGray
	}
	return under
}

func insideGo(x, y float64) bool {
	if insideG(x, y, gCX, 0.5, gR) {
		return true
	}
	d := math.Hypot(x-oCX, y-oCY)
	return d <= oR && d >= oRi
}

func insideG(x, y, cx, cy, ro float64) bool {
	k := ro / 10.4
	u, v := (x-cx)/k, (y-cy)/k
	if u >= 5.4 && u <= 10.4 && v >= -1.4 && v <= 6.6 {
		return true
	}
	if u >= -0.4 && u <= 10.4 && v >= -1.4 && v <= 2.8 {
		return true
	}
	d := math.Hypot(u, v)
	angle := math.Atan2(v, u) * 180 / math.Pi
	return d <= 10.4 && d >= 5.4 && !(angle > -40 && angle < 0)
}

func sdBody(x, y float64) float64 {
	return sdRoundRect(x, y, 0.5, 0.5, bodyHalf, bodyHalf, bodyR)
}

func sdRoundRect(x, y, cx, cy, hw, hh, r float64) float64 {
	qx := math.Abs(x-cx) - hw + r
	qy := math.Abs(y-cy) - hh + r
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func lerp(a, b color.NRGBA, t float64) color.NRGBA {
	t = clamp01(t)
	mix := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return color.NRGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: 255}
}

func clamp01(t float64) float64 { return math.Max(0, math.Min(1, t)) }

func smoothstep(e0, e1, x float64) float64 {
	t := clamp01((x - e0) / (e1 - e0))
	return t * t * (3 - 2*t)
}

func downsample(src *image.NRGBA, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	sw := src.Bounds().Dx()
	scale := sw / size
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a uint32
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					c := src.NRGBAAt(x*scale+dx, y*scale+dy)
					ca := uint32(c.A)
					r += uint32(c.R) * ca
					g += uint32(c.G) * ca
					b += uint32(c.B) * ca
					a += ca
				}
			}
			n := uint32(scale * scale)
			if a == 0 {
				dst.SetNRGBA(x, y, color.NRGBA{})
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(r / a),
				G: uint8(g / a),
				B: uint8(b / a),
				A: uint8(a / n),
			})
		}
	}
	return dst
}
