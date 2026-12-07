package nreader

import (
	"image"
	"math"
	"sort"

	"gotero/internal/pdfapi"
)

func parseHexColor(s string) (r, g, b uint8, ok bool) {
	if len(s) == 7 && s[0] == '#' {
		var v [3]uint8
		for i := 0; i < 3; i++ {
			hi := hexVal(s[1+i*2])
			lo := hexVal(s[2+i*2])
			if hi < 0 || lo < 0 {
				return 0, 0, 0, false
			}
			v[i] = uint8(hi<<4 | lo)
		}
		return v[0], v[1], v[2], true
	}
	return 0, 0, 0, false
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

type pageFrame struct {
	points pdfapi.Size
	rotate int
	scale  float32
}

func (f pageFrame) mapPoint(x, y float32) (float32, float32) {
	switch f.rotate {
	case 90:
		return (f.points.H - y) * f.scale, x * f.scale
	case 180:
		return (f.points.W - x) * f.scale, (f.points.H - y) * f.scale
	case 270:
		return y * f.scale, (f.points.W - x) * f.scale
	}
	return x * f.scale, y * f.scale
}

func (f pageFrame) rect(r pdfapi.Rect) (int, int, int, int, bool) {
	x0, y0 := f.mapPoint(r.X0, r.Y0)
	x1, y1 := f.mapPoint(r.X1, r.Y1)
	left, right := min(x0, x1), max(x0, x1)
	top, bottom := min(y0, y1), max(y0, y1)
	return int(left + 0.5), int(top + 0.5), int(right + 0.5), int(bottom + 0.5), right > left && bottom > top
}

func multiplyPixel(img *image.RGBA, x, y int, r, g, b uint8, alpha float32) {
	if !(image.Point{X: x, Y: y}).In(img.Rect) {
		return
	}
	a := float32(alpha)
	mul := func(dst, src uint8) uint8 {
		m := float32(uint16(dst) * uint16(src) / 255)
		return uint8(float32(dst)*(1-a) + m*a + 0.5)
	}
	i := img.PixOffset(x, y)
	img.Pix[i] = mul(img.Pix[i], r)
	img.Pix[i+1] = mul(img.Pix[i+1], g)
	img.Pix[i+2] = mul(img.Pix[i+2], b)
	img.Pix[i+3] = 255
}

func addPixel(img *image.RGBA, x, y int, r, g, b uint8, alpha float32) {
	if !(image.Point{X: x, Y: y}).In(img.Rect) {
		return
	}
	add := func(dst, src uint8) uint8 {
		v := float32(dst) + float32(src)*alpha + 0.5
		if v > 255 {
			v = 255
		}
		return uint8(v)
	}
	i := img.PixOffset(x, y)
	img.Pix[i] = add(img.Pix[i], r)
	img.Pix[i+1] = add(img.Pix[i+1], g)
	img.Pix[i+2] = add(img.Pix[i+2], b)
	img.Pix[i+3] = 255
}

func overPixel(img *image.RGBA, x, y int, r, g, b uint8, alpha float32) {
	if !(image.Point{X: x, Y: y}).In(img.Rect) {
		return
	}
	a := float32(alpha)
	mix := func(dst, src uint8) uint8 {
		return uint8(float32(dst)*(1-a) + float32(src)*a + 0.5)
	}
	i := img.PixOffset(x, y)
	img.Pix[i] = mix(img.Pix[i], r)
	img.Pix[i+1] = mix(img.Pix[i+1], g)
	img.Pix[i+2] = mix(img.Pix[i+2], b)
	img.Pix[i+3] = 255
}

func markupLuminance(c [3]uint8) float64 {
	lin := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c[0]) + 0.7152*lin(c[1]) + 0.0722*lin(c[2])
}

func markupDark(theme *pdfapi.PageTheme) bool {
	if theme == nil {
		return false
	}
	return markupLuminance(theme.Background) <= markupLuminance(theme.Foreground)
}

func isVerticalStrip(r pdfapi.Rect) bool {
	return r.H() > 24 && r.H() > r.W()*2.5
}

func sameLineBand(by0, by1 float32, r pdfapi.Rect) bool {
	bh := by1 - by0
	rh := r.H()
	if bh <= 0 || rh <= 0 {
		return false
	}
	ov := min(by1, r.Y1) - max(by0, r.Y0)
	if ov <= 0 {
		return false
	}
	hMin := min(bh, rh)
	hMax := max(bh, rh)
	if ov < hMin*0.5 || hMax > hMin*2.5 {
		return false
	}
	bcy := (by0 + by1) / 2
	rcy := (r.Y0 + r.Y1) / 2
	return absF(bcy-rcy) <= hMax*0.5
}

// MergeLineRects merges horizontally adjacent or overlapping rectangles on the
// same text line (including inter-word spaces) into continuous line rectangles.
func MergeLineRects(rects []pdfapi.Rect) []pdfapi.Rect {
	if len(rects) <= 1 {
		out := make([]pdfapi.Rect, 0, len(rects))
		for _, r := range rects {
			if !r.Empty() {
				out = append(out, r)
			}
		}
		return out
	}
	type band struct {
		y0, y1 float32
		items  []pdfapi.Rect
	}
	var bands []band
	for _, r := range rects {
		if r.Empty() {
			continue
		}
		placed := false
		for i := range bands {
			if sameLineBand(bands[i].y0, bands[i].y1, r) {
				bands[i].items = append(bands[i].items, r)
				if r.Y0 < bands[i].y0 {
					bands[i].y0 = r.Y0
				}
				if r.Y1 > bands[i].y1 {
					bands[i].y1 = r.Y1
				}
				placed = true
				break
			}
		}
		if !placed {
			bands = append(bands, band{y0: r.Y0, y1: r.Y1, items: []pdfapi.Rect{r}})
		}
	}
	sort.SliceStable(bands, func(i, j int) bool {
		return bands[i].y0 < bands[j].y0
	})
	var out []pdfapi.Rect
	for _, b := range bands {
		sort.SliceStable(b.items, func(i, j int) bool {
			return b.items[i].X0 < b.items[j].X0
		})
		cur := b.items[0]
		for _, r := range b.items[1:] {
			if !(isVerticalStrip(cur) && isVerticalStrip(r)) {
				lineH := max(cur.H(), r.H())
				maxGap := max(lineH*1.25, float32(4))
				if r.X0-cur.X1 <= maxGap {
					cur = cur.Union(r)
					continue
				}
			}
			out = append(out, cur)
			cur = r
		}
		out = append(out, cur)
	}
	return out
}

// UnderlineThickness returns the underline stroke thickness in pixels (or DIPs
// when scale is logical zoom) for text line rect r.
func UnderlineThickness(r pdfapi.Rect, scale float32) float32 {
	if scale <= 0 {
		scale = 1
	}
	pt := max(float32(1.5), min(r.H()*0.1, float32(2.6)))
	return max(float32(1.5), pt*scale)
}

func MultiplyMarkup(dst *image.RGBA, page int, points pdfapi.Size, rotate int, scale float32, annots []Annotation, theme *pdfapi.PageTheme) int {
	if dst == nil || scale <= 0 {
		return 0
	}
	f := pageFrame{points: points, rotate: pdfapi.NormalizeRotate(rotate), scale: scale}
	dark := markupDark(theme)
	painted := 0
	for _, a := range annots {
		if a.Page != page {
			continue
		}
		if a.Type != TypeHighlight && a.Type != TypeUnderline {
			continue
		}
		cr, cg, cb, ok := parseHexColor(ColorHex(a.Color))
		if !ok {
			continue
		}
		for _, r := range MergeLineRects(a.Rects) {
			if a.Type == TypeUnderline {
				ax, ay := f.mapPoint(r.X0, r.Y1)
				bx, by := f.mapPoint(r.X1, r.Y1)
				fillUnderline(dst, ax, ay, bx, by, UnderlineThickness(r, scale), cr, cg, cb, dark)
				painted++
				continue
			}
			x0, y0, x1, y1, ok := f.rect(r)
			if !ok {
				continue
			}
			for y := max(y0, dst.Rect.Min.Y); y < min(y1, dst.Rect.Max.Y); y++ {
				for x := max(x0, dst.Rect.Min.X); x < min(x1, dst.Rect.Max.X); x++ {
					if dark {
						addPixel(dst, x, y, cr, cg, cb, 0.3)
					} else {
						multiplyPixel(dst, x, y, cr, cg, cb, 0.4)
					}
				}
			}
			painted++
		}
	}
	return painted
}

func fillUnderline(dst *image.RGBA, x0, y0, x1, y1, thick float32, r, g, b uint8, dark bool) {
	half := thick / 2
	left, right := min(x0, x1), max(x0, x1)
	top, bottom := min(y0, y1), max(y0, y1)
	if right-left >= bottom-top {
		top -= half
		bottom += half
	} else {
		left -= half
		right += half
	}
	ux0 := int(math.Floor(float64(left) + 0.5))
	ux1 := int(math.Floor(float64(right) + 0.5))
	uy0 := int(math.Floor(float64(top) + 0.5))
	uy1 := int(math.Floor(float64(bottom) + 0.5))
	if ux1 <= ux0 {
		ux1 = ux0 + 1
	}
	if uy1 <= uy0 {
		uy1 = uy0 + 1
	}
	ix0 := max(ux0, dst.Rect.Min.X)
	ix1 := min(ux1, dst.Rect.Max.X)
	iy0 := max(uy0, dst.Rect.Min.Y)
	iy1 := min(uy1, dst.Rect.Max.Y)
	for y := iy0; y < iy1; y++ {
		for x := ix0; x < ix1; x++ {
			if dark {
				overPixel(dst, x, y, r, g, b, 0.9)
			} else {
				multiplyPixel(dst, x, y, r, g, b, 1)
			}
		}
	}
}
