package render

import (
	"image"
	"math"

	"gotero/internal/pdf/color"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

type tileKey struct {
	s     *cos.Stream
	m     [4]int32
	color [4]uint8
}

type tileImage struct {
	img          *image.RGBA
	x0, y0       float64
	xstep, ystep float64
	cw, ch       float64
}

func (r *Renderer) sub(dst *image.RGBA, base geom.Matrix) *Renderer {
	c := NewCanvas(dst, dst.Rect)
	c.Tol = r.c.Tol
	opt := r.opt
	opt.OnGlyph = nil
	opt.Cache = r.cache
	s := New(r.doc, c, base, opt)
	s.ctx = r.ctx
	s.res = append([]cos.Dict(nil), r.res...)
	s.depth = r.depth + 1
	s.forms = r.forms
	s.rootClip = s.gs.clip
	s.fallbackFont = r.fallbackFont
	s.meshes = r.meshes
	s.tiles = r.tiles
	s.inFormCache = r.inFormCache
	s.resLow = r.resLow
	return s
}

func (r *Renderer) patternDraw(pc *paintColor, d *Draw) bool {
	if r.opt.NoPaint {
		return false
	}
	switch p := pc.pattern.(type) {
	case *cos.Stream:
		t, _ := cos.AsInt(r.resolve(p.Dict["PatternType"]))
		if t != 1 {
			return false
		}
		tp := r.tilingPaint(p, pc)
		if tp == nil {
			return false
		}
		d.Paint = tp
		return true
	case cos.Dict:
		t, _ := cos.AsInt(r.resolve(p["PatternType"]))
		if t != 2 {
			return false
		}
		sh := r.loadShading(p["Shading"])
		if sh == nil {
			return false
		}
		m := r.patBase
		if mm := r.floats(p["Matrix"]); len(mm) == 6 {
			var pm geom.Matrix
			copy(pm[:], mm)
			m = pm.Mul(r.patBase)
		}
		area := r.c.Bounds
		if r.gs.clip != nil {
			area = area.Intersect(r.gs.clip.Rect)
		}
		sp := r.shadingPaint(sh, m, true, area)
		if sp == nil {
			return false
		}
		d.Paint = sp
		return true
	}
	return false
}

func (r *Renderer) tilingPaint(s *cos.Stream, pc *paintColor) Paint {
	if r.depth > 12 {
		return nil
	}
	d := s.Dict
	bbox, ok := r.rectOf(d["BBox"])
	if !ok || bbox.Empty() {
		return nil
	}
	xstep := math.Abs(num(r.resolve(d["XStep"])))
	ystep := math.Abs(num(r.resolve(d["YStep"])))
	if xstep == 0 || xstep > 1e7 {
		xstep = bbox.Width()
	}
	if ystep == 0 || ystep > 1e7 {
		ystep = bbox.Height()
	}
	pm := geom.Identity
	if mm := r.floats(d["Matrix"]); len(mm) == 6 {
		copy(pm[:], mm)
	}
	m := pm.Mul(r.patBase)
	inv, ok := m.Invert()
	if !ok {
		return nil
	}
	ptype, _ := cos.AsInt(r.resolve(d["PaintType"]))
	key := tileKey{s: s, m: [4]int32{q64(m[0]), q64(m[1]), q64(m[2]), q64(m[3])}}
	if ptype == 2 {
		key.color = pc.rgba
	}
	t := r.tiles[key]
	if t == nil {
		t = r.renderTile(s, bbox, xstep, ystep, m, ptype == 2, pc)
		if t == nil {
			return nil
		}
		if len(r.tiles) > 64 {
			clear(r.tiles)
		}
		r.tiles[key] = t
	}
	return &tilePaint{t: t, inv: inv}
}

func (r *Renderer) renderTile(s *cos.Stream, bbox geom.Rect, xstep, ystep float64, m geom.Matrix, uncolored bool, pc *paintColor) *tileImage {
	sx := math.Hypot(m[0], m[1])
	sy := math.Hypot(m[2], m[3])
	cw := math.Ceil(xstep * sx)
	ch := math.Ceil(ystep * sy)
	if cw < 1 {
		cw = 1
	}
	if ch < 1 {
		ch = 1
	}
	const maxDim = 3000
	if cw > maxDim {
		cw = maxDim
	}
	if ch > maxDim {
		ch = maxDim
	}
	for cw*ch > 1<<22 {
		cw = math.Ceil(cw / 2)
		ch = math.Ceil(ch / 2)
	}
	data, err := r.doc.StreamData(s)
	if err != nil && len(data) == 0 {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, int(cw), int(ch)))
	cell := geom.Matrix{cw / xstep, 0, 0, -ch / ystep, -bbox.X0 * cw / xstep, (bbox.Y0 + ystep) * ch / ystep}
	res := r.dict(s.Dict["Resources"])
	ni := int(math.Ceil(bbox.Width()/xstep-1e-9)) - 1
	nj := int(math.Ceil(bbox.Height()/ystep-1e-9)) - 1
	ni = max(0, min(ni, 2))
	nj = max(0, min(nj, 2))
	for i := -ni; i <= 0; i++ {
		for j := -nj; j <= 0; j++ {
			sub := r.sub(img, geom.Translate(float64(i)*xstep, float64(j)*ystep).Mul(cell))
			if uncolored {
				c := []float64{float64(pc.rgba[0]) / 255, float64(pc.rgba[1]) / 255, float64(pc.rgba[2]) / 255}
				sub.gs.fill.set(color.DeviceRGB, c)
				sub.gs.stroke.set(color.DeviceRGB, c)
				sub.gs.type3Mask = true
			}
			sub.ClipRect(bbox)
			sub.forms[s] = true
			sub.Run(r.ctx, data, res)
			delete(sub.forms, s)
			if sub.err != nil {
				r.err = sub.err
				return nil
			}
		}
	}
	return &tileImage{img: img, x0: bbox.X0, y0: bbox.Y0, xstep: xstep, ystep: ystep, cw: cw, ch: ch}
}

type tilePaint struct {
	t   *tileImage
	inv geom.Matrix
}

func (p *tilePaint) Span(x0, y int, out []uint8) {
	t := p.t
	m := p.inv
	py := float64(y) + 0.5
	w, h := t.img.Rect.Dx(), t.img.Rect.Dy()
	for i := 0; i < len(out)/4; i++ {
		px := float64(x0+i) + 0.5
		u := m[0]*px + m[2]*py + m[4]
		v := m[1]*px + m[3]*py + m[5]
		fu := (u - t.x0) / t.xstep
		fv := (t.y0 + t.ystep - v) / t.ystep
		fu -= math.Floor(fu)
		fv -= math.Floor(fv)
		ix := int(fu * t.cw)
		iy := int(fv * t.ch)
		if ix >= w {
			ix = w - 1
		}
		if iy >= h {
			iy = h - 1
		}
		k := iy*t.img.Stride + 4*ix
		copy(out[4*i:4*i+4], t.img.Pix[k:k+4])
	}
}
