package render

import (
	"math"

	"gotero/internal/pdf/cos"
)

type Theme struct {
	Background   [3]uint8
	Foreground   [3]uint8
	InvertImages bool
}

type colorMapper struct {
	bg          [3]float64
	fg          [3]float64
	bgRGB       [3]float64
	fgRGB       [3]float64
	bgU8        [3]uint8
	fgU8        [3]uint8
	dark        bool
	forceInvert bool
	fullPage    bool
	cache       map[[3]uint8][3]uint8
}

func newColorMapper(t *Theme) *colorMapper {
	if t == nil {
		return nil
	}
	m := &colorMapper{
		bg:    rgbToLab(t.Background),
		fg:    rgbToLab(t.Foreground),
		bgRGB: [3]float64{float64(t.Background[0]), float64(t.Background[1]), float64(t.Background[2])},
		fgRGB: [3]float64{float64(t.Foreground[0]), float64(t.Foreground[1]), float64(t.Foreground[2])},
		bgU8:  t.Background,
		fgU8:  t.Foreground,
		cache: map[[3]uint8][3]uint8{},
	}
	m.dark = m.bg[0] < m.fg[0]
	m.forceInvert = t.InvertImages
	return m
}

func (m *colorMapper) themeCacheKey(ref cos.Ref, level int, pageArea, imgArea float64) themeImgKey {
	fullPage := pageArea > 0 && math.Abs(pageArea-imgArea) < pageArea*0.25
	return themeImgKey{
		ref:    ref,
		level:  level,
		bg:     m.bgU8,
		fg:     m.fgU8,
		invert: m.forceInvert,
		full:   fullPage,
	}
}

func (m *colorMapper) noteCachedTheme(k themeImgKey) {
	if k.full && !m.fullPage {
		m.fullPage = true
		if m.dark {
			m.forceInvert = true
		}
	}
}

func (m *colorMapper) mapColor(c [4]uint8) [4]uint8 {
	if m == nil || c[3] == 0 {
		return c
	}
	rgb := [3]uint8{c[0], c[1], c[2]}
	if out, ok := m.cache[rgb]; ok {
		return [4]uint8{out[0], out[1], out[2], c[3]}
	}
	out := labToRGB(m.calcStyle(rgbToLab(rgb)))
	m.cache[rgb] = out
	return [4]uint8{out[0], out[1], out[2], c[3]}
}

func (m *colorMapper) calcStyle(lab [3]float64) [3]float64 {
	chroma := math.Hypot(lab[1], lab[2])
	if chroma > 10 {
		if m.dark {
			return m.adjustForVisibility(lab)
		}
		return lab
	}
	return m.gradient(1 - math.Max(0, math.Min(100, lab[0]))/100)
}

func (m *colorMapper) adjustForVisibility(lab [3]float64) [3]float64 {
	chroma := math.Hypot(lab[1], lab[2])
	hue := 0.0
	if chroma > 0 {
		hue = math.Atan2(lab[2], lab[1])
	}
	targetL := 25 + m.bg[0]*0.3
	if m.bg[0] < 50 {
		targetL = 50 + (100-m.bg[0])*0.3
	}
	targetC := math.Max(chroma*1.2, 20)
	return [3]float64{targetL, math.Cos(hue) * targetC, math.Sin(hue) * targetC}
}

func (m *colorMapper) gradient(p float64) [3]float64 {
	p = math.Max(0, math.Min(1, p))
	return [3]float64{
		m.bg[0] + (m.fg[0]-m.bg[0])*p,
		m.bg[1] + (m.fg[1]-m.bg[1])*p,
		m.bg[2] + (m.fg[2]-m.bg[2])*p,
	}
}

func labToRGB(lab [3]float64) [3]uint8 {
	rgb := labToLinear(lab)
	return [3]uint8{toGamma(rgb[0]), toGamma(rgb[1]), toGamma(rgb[2])}
}

func toGamma(v float64) uint8 {
	if v <= 0.0031308 {
		v *= 12.92
	} else {
		v = 1.055*math.Pow(v, 1/2.4) - 0.055
	}
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	return uint8(math.Round(v * 255))
}

func rgbToLab(rgb [3]uint8) [3]float64 {
	r := toLinear(float64(rgb[0]) / 255)
	g := toLinear(float64(rgb[1]) / 255)
	b := toLinear(float64(rgb[2]) / 255)
	x := 0.41239079926595934*r + 0.357584339383878*g + 0.1804807884018343*b
	y := 0.21263900587151027*r + 0.715168678767756*g + 0.07219231536073371*b
	z := 0.01933081871559182*r + 0.11919477979462598*g + 0.9505321522496607*b
	xn, yn, zn := x/0.9504559270516716, y/1.0, z/1.0890577507598784
	f := func(v float64) float64 {
		if v > 216.0/24389.0 {
			return math.Cbrt(v)
		}
		return (24389.0/27.0*v + 16) / 116
	}
	fx, fy, fz := f(xn), f(yn), f(zn)
	return [3]float64{116*fy - 16, 500 * (fx - fy), 200 * (fy - fz)}
}

func labToLinear(lab [3]float64) [3]float64 {
	fy := (lab[0] + 16) / 116
	fx := lab[1]/500 + fy
	fz := fy - lab[2]/200
	inv := func(v float64) float64 {
		if v > 6.0/29.0 {
			return v * v * v
		}
		return (116*v - 16) / (24389.0 / 27.0)
	}
	x := inv(fx) * 0.9504559270516716
	y := inv(fy)
	if lab[0] > 8 {
		y = math.Pow((lab[0]+16)/116, 3)
	} else {
		y = lab[0] / (24389.0 / 27.0)
	}
	z := inv(fz) * 1.0890577507598784
	r := 3.2409699419045226*x - 1.537383177570094*y - 0.4986107602930034*z
	g := -0.9692436362808796*x + 1.8759675015077202*y + 0.04155505740717559*z
	b := 0.05563007969699366*x - 0.20397695888897652*y + 1.0569715142428786*z
	return [3]float64{r, g, b}
}

func toLinear(v float64) float64 {
	if v < 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func (m *colorMapper) themeImage(p *pimage, pageArea float64, imgArea float64) (*pimage, float64) {
	if m == nil || p == nil {
		return p, 1
	}
	kind := ""
	fullPage := pageArea > 0 && math.Abs(pageArea-imgArea) < pageArea*0.25
	if m.forceInvert {
		kind = "invert"
	} else if fullPage {
		if !m.fullPage {
			m.fullPage = true
			if m.dark && imageLightness(p) >= 150 {
				kind = "invert"
				m.forceInvert = true
			}
		}
		if kind == "" && !m.dark && imageLightness(p) >= 150 && imageNeutralRatio(p) >= 0.9 {
			kind = "gradient"
		}
	} else if imageColors(p, 3) <= 2 {
		kind = "replace"
	}
	dim := 0.8
	if fullPage {
		dim = 1
	}
	if kind == "" {
		return p, dim
	}
	if p.n == 1 {
		// Precompute a 256-entry RGB lookup table directly from grayscale values.
		var lut [256][3]uint8
		tmp := &pimage{w: 256, h: 1, n: 3, pix: make([]uint8, 256*3)}
		for v := 0; v < 256; v++ {
			tmp.pix[3*v], tmp.pix[3*v+1], tmp.pix[3*v+2] = uint8(v), uint8(v), uint8(v)
		}
		switch kind {
		case "invert":
			m.invertImage(tmp)
		case "gradient":
			m.gradientImage(tmp)
		case "replace":
			m.replaceImage(tmp)
		}
		for v := 0; v < 256; v++ {
			lut[v] = [3]uint8{tmp.pix[3*v], tmp.pix[3*v+1], tmp.pix[3*v+2]}
		}
		pix := make([]uint8, len(p.pix)*3)
		src := p.pix
		parallelRows(p.h, 256*256, len(src), func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				srow := src[y*p.w : (y+1)*p.w]
				drow := pix[y*p.w*3 : (y+1)*p.w*3]
				for x, v := range srow {
					c := lut[v]
					j := x * 3
					drow[j], drow[j+1], drow[j+2] = c[0], c[1], c[2]
				}
			}
		})
		return &pimage{w: p.w, h: p.h, n: 3, pix: pix}, dim
	}
	out := &pimage{w: p.w, h: p.h, n: p.n, pix: make([]uint8, len(p.pix))}
	copy(out.pix, p.pix)
	switch kind {
	case "invert":
		m.invertImage(out)
	case "gradient":
		m.gradientImage(out)
	case "replace":
		m.replaceImage(out)
	}
	return out, dim
}

func clampInt32U8(v int32) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}

func (m *colorMapper) invertImage(p *pimage) {
	if p == nil || p.n < 3 {
		return
	}
	br, bgc, bb := int32(m.bgU8[0]), int32(m.bgU8[1]), int32(m.bgU8[2])
	fr, fgc, fb := int32(m.fgU8[0]), int32(m.fgU8[1]), int32(m.fgU8[2])
	n := p.n
	rowStride := p.w * n
	parallelRows(p.h, 128*128, p.w*p.h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			off := y * rowStride
			end := min(off+rowStride, len(p.pix))
			for i := off; i+2 < end; i += n {
				r := int32(255 - p.pix[i])
				g := int32(255 - p.pix[i+1])
				b := int32(255 - p.pix[i+2])
				// brightness in [0..65280]: (r*77 + g*150 + b*29) ~= 256*(0.299r+0.587g+0.114b)
				// factor = (brightness/65280 - 0.5)*2 in [-32640..32640] / 32640
				lum := r*77 + g*150 + b*29
				diff := lum - 32640
				if diff > 0 {
					p.pix[i] = clampInt32U8(r + (diff*(fr-r)+16320)/32640)
					p.pix[i+1] = clampInt32U8(g + (diff*(fgc-g)+16320)/32640)
					p.pix[i+2] = clampInt32U8(b + (diff*(fb-b)+16320)/32640)
				} else if diff < 0 {
					t := -diff
					p.pix[i] = clampInt32U8(r + (t*(br-r)+16320)/32640)
					p.pix[i+1] = clampInt32U8(g + (t*(bgc-g)+16320)/32640)
					p.pix[i+2] = clampInt32U8(b + (t*(bb-b)+16320)/32640)
				} else {
					p.pix[i], p.pix[i+1], p.pix[i+2] = uint8(r), uint8(g), uint8(b)
				}
			}
		}
	})
}

func (m *colorMapper) gradientImage(p *pimage) {
	if p == nil || p.n < 3 {
		return
	}
	br, bgc, bb := int32(m.bgU8[0]), int32(m.bgU8[1]), int32(m.bgU8[2])
	dr, dg, db := int32(m.fgU8[0])-br, int32(m.fgU8[1])-bgc, int32(m.fgU8[2])-bb
	n := p.n
	rowStride := p.w * n
	parallelRows(p.h, 128*128, p.w*p.h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			off := y * rowStride
			end := min(off+rowStride, len(p.pix))
			for i := off; i+2 < end; i += n {
				pr, pg, pb := p.pix[i], p.pix[i+1], p.pix[i+2]
				if !neutralRGB(pr, pg, pb, 12) {
					continue
				}
				inv := 65280 - (int32(pr)*77 + int32(pg)*150 + int32(pb)*29)
				p.pix[i] = clampInt32U8(br + (dr*inv+32640)/65280)
				p.pix[i+1] = clampInt32U8(bgc + (dg*inv+32640)/65280)
				p.pix[i+2] = clampInt32U8(bb + (db*inv+32640)/65280)
			}
		}
	})
}

func (m *colorMapper) replaceImage(p *pimage) {
	if p == nil || p.n < 3 {
		return
	}
	bg, fg := m.bgU8, m.fgU8
	n := p.n
	for i := 0; i+2 < len(p.pix); i += n {
		pr, pg, pb := p.pix[i], p.pix[i+1], p.pix[i+2]
		if pr != pg || pr != pb {
			continue
		}
		if pr > 200 {
			p.pix[i], p.pix[i+1], p.pix[i+2] = bg[0], bg[1], bg[2]
		} else if pr < 50 {
			p.pix[i], p.pix[i+1], p.pix[i+2] = fg[0], fg[1], fg[2]
		}
	}
}

func neutralRGB(r, g, b uint8, dev int) bool {
	d := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	return d(r, g) < dev && d(r, b) < dev && d(g, b) < dev
}

func imageColors(p *pimage, cutoff int) int {
	if p == nil || p.n <= 0 || cutoff <= 0 {
		return 0
	}
	seen := map[[3]uint8]bool{}
	if p.n == 1 {
		for _, v := range p.pix {
			seen[[3]uint8{v, v, v}] = true
			if len(seen) >= cutoff {
				break
			}
		}
		return len(seen)
	}
	if p.n < 3 {
		return 0
	}
	for i := 0; i+2 < len(p.pix); i += p.n {
		c := [3]uint8{p.pix[i], p.pix[i+1], p.pix[i+2]}
		seen[c] = true
		if len(seen) >= cutoff {
			break
		}
	}
	return len(seen)
}

func imageLightness(p *pimage) int {
	if p == nil || p.n <= 0 || len(p.pix) == 0 {
		return 0
	}
	var sum uint64
	n := 0
	step := 1
	if len(p.pix) > 4096*p.n {
		step = 16
	}
	if p.n == 1 {
		for i := 0; i < len(p.pix); i += step {
			sum += uint64(p.pix[i])
			n++
		}
		if n == 0 {
			return 0
		}
		return int(sum / uint64(n))
	}
	if p.n >= 3 {
		stride := p.n * step
		for i := 0; i+2 < len(p.pix); i += stride {
			sum += uint64(2126*uint32(p.pix[i]) + 7152*uint32(p.pix[i+1]) + 722*uint32(p.pix[i+2]))
			n++
		}
		if n == 0 {
			return 0
		}
		return int((sum / 10000) / uint64(n))
	}
	return 0
}

func imageNeutralRatio(p *pimage) float64 {
	if p == nil || p.n <= 0 || len(p.pix) == 0 {
		return 0
	}
	if p.n == 1 {
		return 1
	}
	if p.n < 3 {
		return 0
	}
	neutral, total := 0, 0
	step := p.n * 16
	for i := 0; i+2 < len(p.pix); i += step {
		total++
		if neutralRGB(p.pix[i], p.pix[i+1], p.pix[i+2], 12) {
			neutral++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(neutral) / float64(total)
}

func clamp8(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(math.Round(v))
}
