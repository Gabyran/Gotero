package render

import "math"

type BlendMode uint8

const (
	BlendNormal BlendMode = iota
	BlendMultiply
	BlendScreen
	BlendOverlay
	BlendDarken
	BlendLighten
	BlendColorDodge
	BlendColorBurn
	BlendHardLight
	BlendSoftLight
	BlendDifference
	BlendExclusion
	BlendHue
	BlendSaturation
	BlendColor
	BlendLuminosity
)

var blendNames = map[string]BlendMode{
	"Normal": BlendNormal, "Compatible": BlendNormal, "Multiply": BlendMultiply, "Screen": BlendScreen,
	"Overlay": BlendOverlay, "Darken": BlendDarken, "Lighten": BlendLighten, "ColorDodge": BlendColorDodge,
	"ColorBurn": BlendColorBurn, "HardLight": BlendHardLight, "SoftLight": BlendSoftLight,
	"Difference": BlendDifference, "Exclusion": BlendExclusion, "Hue": BlendHue,
	"Saturation": BlendSaturation, "Color": BlendColor, "Luminosity": BlendLuminosity,
}

func BlendByName(n string) (BlendMode, bool) {
	m, ok := blendNames[n]
	return m, ok
}

func blendSep(m BlendMode, b, s float32) float32 {
	switch m {
	case BlendMultiply:
		return b * s
	case BlendScreen:
		return b + s - b*s
	case BlendOverlay:
		return blendSep(BlendHardLight, s, b)
	case BlendDarken:
		return min(b, s)
	case BlendLighten:
		return max(b, s)
	case BlendColorDodge:
		if b == 0 {
			return 0
		}
		if s >= 1 {
			return 1
		}
		return min(1, b/(1-s))
	case BlendColorBurn:
		if b >= 1 {
			return 1
		}
		if s <= 0 {
			return 0
		}
		return 1 - min(1, (1-b)/s)
	case BlendHardLight:
		if s <= 0.5 {
			return b * 2 * s
		}
		t := 2*s - 1
		return b + t - b*t
	case BlendSoftLight:
		if s <= 0.5 {
			return b - (1-2*s)*b*(1-b)
		}
		var d float32
		if b <= 0.25 {
			d = ((16*b-12)*b + 4) * b
		} else {
			d = float32(math.Sqrt(float64(b)))
		}
		return b + (2*s-1)*(d-b)
	case BlendDifference:
		if b > s {
			return b - s
		}
		return s - b
	case BlendExclusion:
		return b + s - 2*b*s
	}
	return s
}

func lum(r, g, b float32) float32 { return 0.3*r + 0.59*g + 0.11*b }

func clipColor(r, g, b float32) (float32, float32, float32) {
	l := lum(r, g, b)
	n := min(r, g, b)
	x := max(r, g, b)
	if n < 0 && l-n != 0 {
		r = l + (r-l)*l/(l-n)
		g = l + (g-l)*l/(l-n)
		b = l + (b-l)*l/(l-n)
	}
	if x > 1 && x-l != 0 {
		r = l + (r-l)*(1-l)/(x-l)
		g = l + (g-l)*(1-l)/(x-l)
		b = l + (b-l)*(1-l)/(x-l)
	}
	return r, g, b
}

func setLum(r, g, b, l float32) (float32, float32, float32) {
	d := l - lum(r, g, b)
	return clipColor(r+d, g+d, b+d)
}

func sat(r, g, b float32) float32 { return max(r, g, b) - min(r, g, b) }

func setSat(r, g, b, s float32) (float32, float32, float32) {
	c := [3]float32{r, g, b}
	imax, imin := 0, 0
	for i := 1; i < 3; i++ {
		if c[i] > c[imax] {
			imax = i
		}
		if c[i] < c[imin] {
			imin = i
		}
	}
	if imax == imin {
		return 0, 0, 0
	}
	imid := 3 - imax - imin
	if c[imax] > c[imin] {
		c[imid] = (c[imid] - c[imin]) * s / (c[imax] - c[imin])
		c[imax] = s
	} else {
		c[imid], c[imax] = 0, 0
	}
	c[imin] = 0
	return c[0], c[1], c[2]
}

func blendRGB(m BlendMode, br, bg, bb, sr, sg, sb float32) (float32, float32, float32) {
	switch m {
	case BlendHue:
		r, g, b := setSat(sr, sg, sb, sat(br, bg, bb))
		return setLum(r, g, b, lum(br, bg, bb))
	case BlendSaturation:
		r, g, b := setSat(br, bg, bb, sat(sr, sg, sb))
		return setLum(r, g, b, lum(br, bg, bb))
	case BlendColor:
		return setLum(sr, sg, sb, lum(br, bg, bb))
	case BlendLuminosity:
		return setLum(br, bg, bb, lum(sr, sg, sb))
	}
	return blendSep(m, br, sr), blendSep(m, bg, sg), blendSep(m, bb, sb)
}

func blendPixel(m BlendMode, d []uint8, sr, sg, sb, sa float32) {
	ab := float32(d[3]) / 255
	var cbr, cbg, cbb float32
	if ab > 0 {
		cbr = float32(d[0]) / 255 / ab
		cbg = float32(d[1]) / 255 / ab
		cbb = float32(d[2]) / 255 / ab
	}
	var csr, csg, csb float32
	if sa > 0 {
		csr, csg, csb = sr/sa, sg/sa, sb/sa
	}
	br, bg, bb := blendRGB(m, cbr, cbg, cbb, csr, csg, csb)
	ao := sa + ab - sa*ab
	k := sa * ab
	r := (1-ab)*sr + (1-sa)*cbr*ab + k*br
	g := (1-ab)*sg + (1-sa)*cbg*ab + k*bg
	b := (1-ab)*sb + (1-sa)*cbb*ab + k*bb
	d[0] = to8(r)
	d[1] = to8(g)
	d[2] = to8(b)
	d[3] = to8(ao)
}

func to8(v float32) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	return uint8(v*255 + 0.5)
}
