package pdf

import (
	"context"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"gotero/internal/pdf/font"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/render"
	"gotero/internal/pdf/text"
)

func (p *Page) View() [4]float64 {
	b := p.CropBox
	return [4]float64{b.X0, b.Y0, b.X1, b.Y1}
}

func (p *Page) RawChars(ctx context.Context) ([]text.Char, error) {
	d := p.doc
	d.mu.Lock()
	closed := d.closed
	d.mu.Unlock()
	if closed {
		return nil, ErrClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cacheKey := uint64(p.Index)<<1 | 0
	if cached, ok := d.cache.LookupText(cacheKey); ok {
		if raw, ok := cached.([]text.Char); ok {
			return slices.Clone(raw), nil
		}
	}
	chars := make([]text.Char, 0, 512)
	cx := charCtx{norm: map[string]string{}}
	r := render.New(d.cos, nil, geom.Identity, render.Options{
		Cache:      d.cache,
		NoPaint:    true,
		TextCompat: true,
		OnGlyph: func(ev *render.GlyphEvent) {
			if c, ok := cx.char(ev); ok {
				chars = append(chars, c)
			}
		},
	})
	content, _ := p.Contents()
	if err := r.Run(ctx, content, p.Resources); err != nil {
		return nil, err
	}
	d.cache.StoreText(cacheKey, slices.Clone(chars), int64(len(chars))*256+128)
	return chars, nil
}

func (p *Page) Chars(ctx context.Context) ([]text.Char, error) {
	d := p.doc
	d.mu.Lock()
	closed := d.closed
	d.mu.Unlock()
	if closed {
		return nil, ErrClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cacheKey := uint64(p.Index)<<1 | 1
	if cached, ok := d.cache.LookupText(cacheKey); ok {
		if structured, ok := cached.([]text.Char); ok {
			return slices.Clone(structured), nil
		}
	}
	raw, err := p.RawChars(ctx)
	if err != nil {
		return nil, err
	}
	out := text.Structure(raw, p.View())
	d.cache.StoreText(cacheKey, slices.Clone(out), int64(len(out))*256+128)
	return out, nil
}

type charCtx struct {
	norm map[string]string
}

var specialNorm = map[string]string{
	"é": "é", "á": "á", "í": "í", "ó": "ó", "ú": "ú",
	"è": "è", "à": "à", "ì": "ì", "ò": "ò", "ù": "ù",
	"ê": "ê", "â": "â", "î": "î", "ô": "ô", "û": "û",
	"ë": "ë", "ä": "ä", "ï": "ï", "ö": "ö", "ü": "ü",
	"ç": "ç", "ñ": "ñ",
}

func (cx *charCtx) normalize(s string) string {
	if len(s) == 1 && s[0] < 0x80 {
		return s
	}
	if v, ok := cx.norm[s]; ok {
		return v
	}
	v := norm.NFKD.String(s)
	if sp, ok := specialNorm[v]; ok {
		v = sp
	}
	if len(cx.norm) < 4096 {
		cx.norm[s] = v
	}
	return v
}

func glyphUnicode(g *font.Glyph) string {
	if g.Unicode != "" {
		return g.Unicode
	}
	c := rune(g.Code & 0xffff)
	if c >= 0xd800 && c < 0xe000 {
		return "�"
	}
	return string(c)
}

func (cx *charCtx) char(ev *render.GlyphEvent) (text.Char, bool) {
	f, g := ev.Font, ev.Glyph
	u := glyphUnicode(g)
	r0, _ := utf8.DecodeRuneInString(u)
	if u == " " || r0 <= 0x1f || (r0 >= 0x7f && r0 <= 0x9f) || isJSSpace(r0) {
		return text.Char{}, false
	}
	ti := &f.Text
	fs := ev.FontSize
	asc, desc := ti.Ascent, ti.Descent
	if desc > 0 {
		desc = -desc
	}
	if asc != 0 && desc != 0 && !math.IsNaN(asc) && !math.IsNaN(desc) {
		if asc > 1 {
			asc = 0.75
		}
		if desc < -0.5 {
			desc = -0.25
		}
	} else {
		asc, desc = 0.75, -0.25
	}
	if ch := ti.CapHeight; ch > 0 && ch < asc {
		asc = ch
	}
	fm0, fm3 := 0.001, 0.001
	type3FM := false
	if f.Type3 != nil {
		fm0, fm3 = f.Type3.Matrix[0], f.Type3.Matrix[3]
		type3FM = f.Type3.Matrix != geom.Matrix{0.001, 0, 0, 0.001, 0, 0}
	}
	glyphHeight := 0.0
	if type3FM {
		glyphHeight = ti.BBox.Y1 - ti.BBox.Y0
	}
	t3adj := fs <= 1 && glyphHeight > 0
	fsy := fs
	if type3FM && fs <= 1 && glyphHeight > 0 {
		fsy *= glyphHeight * fm3
	}
	var gw float64
	if f.Type3 != nil {
		if fm0 != 0 {
			gw = g.Advance / fm0
		}
	} else {
		gw = g.Advance * 1000
	}
	if f.Vertical {
		gw = g.VAdvance * 1000
	}
	sd := gw * (fm0 * fs)
	var rr [4]float64
	if !f.Vertical {
		sd *= ev.HScale
		rr = [4]float64{0, fs * desc, sd, fs * asc}
		if t3adj {
			rr[1], rr[3] = ti.BBox.Y0*fm3, ti.BBox.Y1*fm3
		}
	} else {
		rr = [4]float64{fs * desc, math.Min(0, sd), fs * asc, math.Max(0, sd)}
		if t3adj {
			rr[0], rr[2] = ti.BBox.Y0*fm3, ti.BBox.Y1*fm3
		}
	}
	tm, ctm := ev.TM, ev.CTM
	var m geom.Matrix
	m[0] = ctm[0]*tm[0] + ctm[2]*tm[1]
	m[1] = ctm[1]*tm[0] + ctm[3]*tm[1]
	m[2] = ctm[0]*tm[2] + ctm[2]*tm[3]
	m[3] = ctm[1]*tm[2] + ctm[3]*tm[3]
	m[4] = ctm[0]*tm[4] + ctm[2]*tm[5] + ctm[4]
	m[5] = ctm[1]*tm[4] + ctm[3]*tm[5] + ctm[5]
	rect := aabb(rr, m)
	var quad [8]float64
	for i, pt := range [4][2]float64{{rr[0], rr[1]}, {rr[2], rr[1]}, {rr[2], rr[3]}, {rr[0], rr[3]}} {
		quad[2*i] = m[0]*pt[0] + m[2]*pt[1] + m[4]
		quad[2*i+1] = m[1]*pt[0] + m[3]*pt[1] + m[5]
	}
	rot := degrees(m)
	if rot == 0 && f.Vertical {
		rot = 270
	}
	base := 0.0
	switch rot {
	case 0, 180:
		base = m[5]
	case 90, 270:
		base = m[4]
	}
	rise := ev.Rise
	ident := ctm == geom.Identity
	var size float64
	switch {
	case ident && rise == 0 && tm[2] == 0:
		size = math.Abs(tm[5] - (tm[3]*fsy + tm[5]))
	case ident && rise == 0 && tm[3] == 0:
		size = math.Abs(tm[4] - (tm[2]*fsy + tm[4]))
	case ident:
		f4 := tm[2]*rise + tm[4]
		f5 := tm[3]*rise + tm[5]
		size = math.Hypot(f4-(tm[2]*fsy+f4), f5-(tm[3]*fsy+f5))
	default:
		i2 := tm[2] * fsy
		i3 := tm[3] * fsy
		i4 := tm[2]*rise + tm[4]
		i5 := tm[3]*rise + tm[5]
		f2 := ctm[0]*i2 + ctm[2]*i3
		f3 := ctm[1]*i2 + ctm[3]*i3
		f4 := ctm[0]*i4 + ctm[2]*i5 + ctm[4]
		f5 := ctm[1]*i4 + ctm[3]*i5 + ctm[5]
		size = math.Hypot(f4-(f2+f4), f5-(f3+f5))
	}
	if size == 0 || math.IsNaN(size) {
		return text.Char{}, false
	}
	return text.Char{
		C:           cx.normalize(u),
		U:           u,
		Rect:        rect,
		Quad:        quad,
		FontSize:    size,
		FontName:    ti.Name,
		Bold:        ti.Bold,
		Italic:      ti.Italic,
		IsMonospace: ti.Monospace,
		GlyphWidth:  gw,
		Baseline:    base,
		Rotation:    rot,
		Diagonal:    rot%90 != 0,
		Invisible:   ev.Mode == 3 || strings.Contains(ti.Name, "GoteroOCR"),
	}, true
}

func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func aabb(r [4]float64, m geom.Matrix) [4]float64 {
	out := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, p := range [4][2]float64{{r[0], r[1]}, {r[0], r[3]}, {r[2], r[1]}, {r[2], r[3]}} {
		x := m[0]*p[0] + m[2]*p[1] + m[4]
		y := m[1]*p[0] + m[3]*p[1] + m[5]
		out[0] = math.Min(out[0], x)
		out[1] = math.Min(out[1], y)
		out[2] = math.Max(out[2], x)
		out[3] = math.Max(out[3], y)
	}
	return out
}

func degrees(m geom.Matrix) int {
	rad := math.Atan2(m[1], m[0])
	if rad < 0 {
		rad += 2 * math.Pi
	}
	d := int(math.Floor(rad*(180/math.Pi) + 0.5))
	d %= 360
	if d < 0 {
		d += 360
	}
	best, diff := 0, math.Abs(float64(d))
	for _, a := range []int{90, 180, 270} {
		if v := math.Abs(float64(d - a)); v < diff {
			best, diff = a, v
		}
	}
	return best
}
