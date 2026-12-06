package render

import (
	"image"
	"math"
	"unicode"
	"unicode/utf8"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/font"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/raster"
)

type fontRef struct {
	f *font.Font
}

type GlyphEvent struct {
	Font     *font.Font
	Glyph    *font.Glyph
	Trm      geom.Matrix
	Size     float64
	Quad     [4]geom.Point
	Origin   geom.Point
	Advance  geom.Point
	Vertical bool
	Mode     int
	Visible  bool
	Color    [4]uint8
	TM       geom.Matrix
	CTM      geom.Matrix
	FontSize float64
	HScale   float64
	Rise     float64
}

func (r *Renderer) loadFont(o cos.Object) *fontRef {
	ref, isRef := o.(cos.Ref)
	if isRef {
		if f, ok := r.cache.font(ref); ok {
			if f == nil {
				return nil
			}
			return &fontRef{f: f}
		}
	}
	f, err := font.Load(r.doc, o)
	if err != nil {
		f = nil
	}
	if isRef {
		r.cache.putFont(ref, f)
	}
	if f == nil {
		return nil
	}
	return &fontRef{f: f}
}

func (r *Renderer) setFont(o cos.Object, size float64) {
	r.gs.text.font = r.loadFont(o)
	r.gs.text.size = size
}

func (r *Renderer) textOp(op string, a []cos.Object) {
	ts := &r.gs.text
	switch op {
	case "BT":
		ts.tm = geom.Identity
		ts.tlm = geom.Identity
		ts.inText = true
		ts.clipPath = nil
	case "ET":
		ts.inText = false
		if ts.clipPath != nil {
			r.gs.clip = r.c.ClipPath(r.gs.clip, ts.clipPath, geom.Identity, false)
			ts.clipPath = nil
		}
	case "Tc":
		if len(a) > 0 {
			ts.charSpace = num(a[0])
		}
	case "Tw":
		if len(a) > 0 {
			ts.wordSpace = num(a[0])
		}
	case "Tz":
		if len(a) > 0 {
			ts.hscale = num(a[0]) / 100
		}
	case "TL":
		if len(a) > 0 {
			ts.leading = num(a[0])
		}
	case "Tf":
		if len(a) >= 2 {
			if n, ok := a[0].(cos.Name); ok {
				ts.font = r.loadFontByName(n)
			}
			ts.size = num(a[1])
		}
	case "Tr":
		if len(a) > 0 {
			ts.render = int(num(a[0]))
		}
	case "Ts":
		if len(a) > 0 {
			ts.rise = num(a[0])
		}
	case "Td":
		if len(a) >= 2 {
			ts.tlm = geom.Translate(num(a[0]), num(a[1])).Mul(ts.tlm)
			ts.tm = ts.tlm
		}
	case "TD":
		if len(a) >= 2 {
			ts.leading = -num(a[1])
			ts.tlm = geom.Translate(num(a[0]), num(a[1])).Mul(ts.tlm)
			ts.tm = ts.tlm
		}
	case "Tm":
		if m, ok := matrixFrom(a); ok {
			ts.tlm = m
			ts.tm = m
		}
	case "T*":
		r.nextLine()
	case "Tj":
		if len(a) > 0 {
			if s, ok := a[len(a)-1].(cos.String); ok {
				r.showText([]byte(s))
			}
		}
	case "'":
		r.nextLine()
		if len(a) > 0 {
			if s, ok := a[len(a)-1].(cos.String); ok {
				r.showText([]byte(s))
			}
		}
	case "\"":
		if len(a) >= 3 {
			ts.wordSpace = num(a[0])
			ts.charSpace = num(a[1])
			r.nextLine()
			if s, ok := a[2].(cos.String); ok {
				r.showText([]byte(s))
			}
		}
	case "TJ":
		if len(a) > 0 {
			arr, _ := cos.AsArray(a[len(a)-1])
			last := false
			for _, e := range arr {
				switch v := e.(type) {
				case cos.String:
					if len(v) > 0 {
						last = r.showText([]byte(v))
					}
				case cos.Int, cos.Real:
					n := num(v)
					if !r.opt.TextCompat {
						r.adjust(n)
					} else if n != 0 {
						if last {
							r.adjust(n)
						}
						last = false
					}
				}
			}
		}
	}
}

func (r *Renderer) loadFontByName(n cos.Name) *fontRef {
	o := r.lookupRaw("Font", n)
	if o == nil {
		return nil
	}
	return r.loadFont(o)
}

func (r *Renderer) nextLine() {
	ts := &r.gs.text
	ts.tlm = geom.Translate(0, -ts.leading).Mul(ts.tlm)
	ts.tm = ts.tlm
}

func (r *Renderer) adjust(v float64) {
	ts := &r.gs.text
	if ts.font != nil && ts.font.f.Vertical {
		ts.tm = geom.Translate(0, -v/1000*ts.size).Mul(ts.tm)
		return
	}
	ts.tm = geom.Translate(-v/1000*ts.size*ts.hscale, 0).Mul(ts.tm)
}

func (r *Renderer) showText(s []byte) bool {
	ts := &r.gs.text
	if ts.font == nil {
		ts.font = r.defaultFont()
		if ts.font == nil {
			return false
		}
	}
	f := ts.font.f
	glyphs := f.Decode(s, r.glyphBuf[:0])
	r.glyphBuf = glyphs
	fs := ts.size
	compat := r.opt.TextCompat
	last := false
	for i := range glyphs {
		g := &glyphs[i]
		ws := g.Space
		if compat {
			var cf bool
			ws, cf = unicodeClass(g.Unicode)
			if cf {
				last = false
				continue
			}
		}
		last = true
		if ts.render != 3 || r.opt.OnGlyph != nil {
			r.drawGlyph(f, g)
		}
		var tx, ty float64
		switch {
		case f.Vertical && compat:
			ty = g.VAdvance*fs - ts.charSpace
			if ws {
				ty -= ts.wordSpace
			}
		case f.Vertical:
			ty = g.VAdvance*fs + ts.charSpace
			if ws {
				ty += ts.wordSpace
			}
		default:
			tx = (g.Advance*fs + ts.charSpace) * ts.hscale
			if ws {
				tx += ts.wordSpace * ts.hscale
			}
		}
		ts.tm = geom.Translate(tx, ty).Mul(ts.tm)
	}
	return last
}

func unicodeClass(s string) (ws, cf bool) {
	if s == "" {
		return false, false
	}
	r0, _ := utf8.DecodeRuneInString(s)
	switch r0 {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true, false
	}
	if r0 >= 0x2000 && r0 <= 0x200a {
		return true, false
	}
	rl, _ := utf8.DecodeLastRuneInString(s)
	if !unicode.Is(unicode.Cf, rl) {
		return false, false
	}
	for _, c := range s {
		if unicode.Is(unicode.Mn, c) {
			return false, false
		}
	}
	return false, true
}

func (r *Renderer) defaultFont() *fontRef {
	if r.fallbackFont == nil {
		f, err := font.Load(r.doc, cos.Dict{"Type": cos.Name("Font"), "Subtype": cos.Name("Type1"), "BaseFont": cos.Name("Helvetica")})
		if err != nil {
			return nil
		}
		r.fallbackFont = &fontRef{f: f}
	}
	return r.fallbackFont
}

func (r *Renderer) glyphMatrix(f *font.Font, g *font.Glyph) geom.Matrix {
	ts := &r.gs.text
	fs := ts.size
	hs := ts.hscale
	if g.HScale > 0 {
		hs *= g.HScale
	}
	m := geom.Matrix{fs * hs, 0, 0, fs, 0, ts.rise}
	if f.Vertical {
		m = geom.Matrix{fs * ts.hscale, 0, 0, fs, -g.VOrigin.X * fs * ts.hscale, -g.VOrigin.Y*fs + ts.rise}
		if g.HScale > 0 {
			m[0] *= g.HScale
		}
	}
	return m.Mul(ts.tm)
}

func (r *Renderer) drawGlyph(f *font.Font, g *font.Glyph) {
	ts := &r.gs.text
	mode := ts.render
	if r.opt.NoPaint {
		if r.opt.OnGlyph != nil {
			if r.opt.TextCompat {
				r.glyphEv = GlyphEvent{
					Font:     f,
					Glyph:    g,
					Mode:     mode,
					TM:       ts.tm,
					CTM:      r.gs.ctm,
					FontSize: ts.size,
					HScale:   ts.hscale,
					Rise:     ts.rise,
				}
				r.opt.OnGlyph(&r.glyphEv)
			} else {
				r.emitGlyph(f, g, r.glyphMatrix(f, g), mode)
			}
		}
		return
	}
	gm := r.glyphMatrix(f, g)
	if r.opt.OnGlyph != nil {
		r.emitGlyph(f, g, gm, mode)
	}
	if !r.visible() || r.opt.NoText {
		return
	}
	if f.Type3 != nil {
		if mode != 3 && mode != 7 {
			r.drawType3(f, g, gm)
		}
		return
	}
	if mode == 3 {
		return
	}
	p, pb := f.PathBounds(g)
	if p == nil || p.Empty() {
		return
	}
	dm := gm.Mul(r.gs.ctm)
	switch mode {
	case 0, 4:
		r.fillGlyph(f, g, p, pb, dm)
	case 1, 5:
		r.strokeGlyph(p, gm)
	case 2, 6:
		r.fillGlyph(f, g, p, pb, dm)
		r.strokeGlyph(p, gm)
	}
	if mode >= 4 {
		if ts.clipPath == nil {
			ts.clipPath = &geom.Path{}
		}
		ts.clipPath.Append(p, dm)
	}
}

func (r *Renderer) strokeGlyph(p *geom.Path, gm geom.Matrix) {
	if det := gm.Det(); det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return
	}
	// ISO 32000-1 §9.3.6: text stroking parameters (line width, dash pattern,
	// miter limit) are in user space, transformed by CTM rather than the text
	// matrix or font size. Transform the glyph outline into user space first.
	r.strokeBuf.Reset()
	r.strokeBuf.Append(p, gm)
	st := r.strokeStyle()
	if st.Width > 0 {
		// Faux-bold text (Tr 2) routinely uses sub-pixel user-space stroke widths
		// (e.g. 0.2–0.5pt); clamping non-zero text strokes up to MinLineWidth
		// bloats small or zoomed-out glyphs. Keep hairline fallback only for 0 w.
		st.MinWidth = 0
	}
	r.strokePathWithStyle(&r.strokeBuf, r.gs.ctm, st)
}

func (r *Renderer) fillGlyph(f *font.Font, g *font.Glyph, p *geom.Path, pb geom.Rect, dm geom.Matrix) {
	gs := r.gs
	if gs.fill.pattern != nil || dm.MaxExpansion() > 200 || gs.clip == nil {
		r.fillPath(p, dm, false)
		return
	}
	db := dm.TransformRect(pb)
	lim := r.c.Bounds.Intersect(gs.clip.Rect)
	if db.X1 < float64(lim.Min.X)-1 || db.X0 > float64(lim.Max.X)+1 || db.Y1 < float64(lim.Min.Y)-1 || db.Y0 > float64(lim.Max.Y)+1 {
		return
	}
	ox := math.Floor(dm[4])
	oy := math.Floor(dm[5])
	fx := uint8((dm[4] - ox) * 4)
	fy := uint8((dm[5] - oy) * 4)
	hs := int32(0)
	if g.HScale > 0 {
		hs = int32(g.HScale * 1000)
	}
	k := glyphKey{f: f, gid: g.GID, a: q64(dm[0]), b: q64(dm[1]), c: q64(dm[2]), d: q64(dm[3]), fx: fx, fy: fy, hs: hs}
	e, ok := r.cache.glyph(k)
	if !ok {
		m := geom.Matrix{dm[0], dm[1], dm[2], dm[3], float64(fx) / 4, float64(fy) / 4}
		b := raster.DeviceRect(m.TransformRect(pb), image.Rect(-1<<20, -1<<20, 1<<20, 1<<20))
		if b.Empty() || b.Dx()*b.Dy() > 1<<20 {
			r.fillPath(p, dm, false)
			return
		}
		z := r.c.z
		z.Reset(b)
		raster.Flatten(p, m, r.c.Tol, z)
		mk := raster.NewMask(b)
		z.Rasterize(false, mk)
		e = &glyphEntry{key: k, mask: mk}
		r.cache.putGlyph(e)
	}
	mk := *e.mask
	mk.Rect = mk.Rect.Add(image.Pt(int(ox), int(oy)))
	d := r.drawFor(&gs.fill, gs.fillAlpha)
	r.c.composite(&mk, mk.Rect, d)
}

func q64(v float64) int32 { return int32(math.Round(v * 64)) }

func (r *Renderer) drawType3(f *font.Font, g *font.Glyph, gm geom.Matrix) {
	t := f.Type3
	if t.Procs == nil || g.Name == "" || r.depth > 24 {
		return
	}
	s, ok := r.resolve(t.Procs[cos.Name(g.Name)]).(*cos.Stream)
	if !ok || r.forms[s] {
		return
	}
	data, err := r.doc.StreamData(s)
	if err != nil && len(data) == 0 {
		return
	}
	r.forms[s] = true
	r.depth++
	r.pushState()
	gs := r.gs
	gs.ctm = t.Matrix.Mul(gm).Mul(gs.ctm)
	gs.text = textState{hscale: 1, tm: geom.Identity, tlm: geom.Identity}
	gs.type3Mask = false
	pushed := t.Resources != nil
	if pushed {
		r.res = append(r.res, t.Resources)
	}
	savedPath := r.path
	r.path = geom.Path{}
	r.exec(data)
	r.path = savedPath
	if pushed {
		r.res = r.res[:len(r.res)-1]
	}
	r.popState()
	r.depth--
	delete(r.forms, s)
}

func (r *Renderer) emitGlyph(f *font.Font, g *font.Glyph, gm geom.Matrix, mode int) {
	ts := &r.gs.text
	if r.opt.TextCompat && r.opt.NoPaint {
		r.glyphEv = GlyphEvent{
			Font:     f,
			Glyph:    g,
			Mode:     mode,
			TM:       ts.tm,
			CTM:      r.gs.ctm,
			FontSize: ts.size,
			HScale:   ts.hscale,
			Rise:     ts.rise,
		}
		r.opt.OnGlyph(&r.glyphEv)
		return
	}
	trm := gm.Mul(r.gs.ctm)
	var q [4]geom.Point
	var adv geom.Point
	if f.Vertical {
		w := g.Advance
		if w <= 0 {
			w = 1
		}
		x0 := g.VOrigin.X - w/2
		x1 := x0 + w
		y1 := g.VOrigin.Y
		y0 := y1 + g.VAdvance
		q = [4]geom.Point{{X: x0, Y: y0}, {X: x1, Y: y0}, {X: x1, Y: y1}, {X: x0, Y: y1}}
		adv = geom.Point{Y: g.VAdvance * ts.size}
	} else {
		w := g.Advance
		if g.HScale > 0 {
			w /= g.HScale
		}
		asc, desc := f.Ascent, f.Descent
		if asc-desc < 0.5 || asc-desc > 2 {
			asc, desc = 0.8, -0.2
		}
		q = [4]geom.Point{{X: 0, Y: desc}, {X: w, Y: desc}, {X: w, Y: asc}, {X: 0, Y: asc}}
		adv = geom.Point{X: (g.Advance*ts.size + ts.charSpace) * ts.hscale}
	}
	for i := range q {
		q[i] = trm.Apply(q[i])
	}
	sz := ts.size * math.Sqrt(math.Abs(ts.tm.Mul(r.gs.ctm).Mul(r.baseInv).Det()))
	r.glyphEv = GlyphEvent{
		Font:     f,
		Glyph:    g,
		Trm:      trm,
		Size:     sz,
		Quad:     q,
		Origin:   trm.Apply(geom.Point{}),
		Advance:  ts.tm.Mul(r.gs.ctm).ApplyVector(adv),
		Vertical: f.Vertical,
		Mode:     mode,
		Visible:  r.visible() && mode != 3 && mode != 7,
		Color:    r.gs.fill.rgba,
		TM:       ts.tm,
		CTM:      r.gs.ctm,
		FontSize: ts.size,
		HScale:   ts.hscale,
		Rise:     ts.rise,
	}
	r.opt.OnGlyph(&r.glyphEv)
}

func (r *Renderer) textBaseInverse() geom.Matrix {
	inv, ok := r.base.Invert()
	if !ok {
		return geom.Identity
	}
	return inv
}
