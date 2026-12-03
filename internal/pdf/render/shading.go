package render

import (
	"image"
	"math"

	"gotero/internal/pdf/color"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/filter"
	"gotero/internal/pdf/function"
	"gotero/internal/pdf/geom"
)

const shadeLUT = 1024

type meshVert struct {
	x, y float64
	c    [3]float64
}

type shading struct {
	typ     int
	cs      color.Space
	fn      function.Func
	domain  []float64
	coords  []float64
	extend  [2]bool
	matrix  geom.Matrix
	bbox    *geom.Rect
	bg      [4]uint8
	hasBg   bool
	lut     [][3]uint8
	tris    []meshVert
	patches []patch
}

func (r *Renderer) loadShading(o cos.Object) *shading {
	var d cos.Dict
	var st *cos.Stream
	switch v := r.resolve(o).(type) {
	case cos.Dict:
		d = v
	case *cos.Stream:
		st = v
		d = v.Dict
	default:
		return nil
	}
	if st != nil {
		if sh, ok := r.meshes[st]; ok {
			return sh
		}
	}
	sh := &shading{matrix: geom.Identity}
	sh.typ, _ = cos.AsInt(r.resolve(d["ShadingType"]))
	cs, err := color.Load(r.doc, r.colorSpaceObj(r.resolve(d["ColorSpace"])))
	if err != nil || cs == nil {
		return nil
	}
	sh.cs = cs
	if fo := d["Function"]; fo != nil {
		if f, err := function.LoadArray(r.doc, fo); err == nil {
			sh.fn = f
		}
	}
	sh.domain = r.floats(d["Domain"])
	sh.coords = r.floats(d["Coords"])
	if e, ok := cos.AsArray(r.resolve(d["Extend"])); ok && len(e) == 2 {
		sh.extend[0], _ = cos.AsBool(r.resolve(e[0]))
		sh.extend[1], _ = cos.AsBool(r.resolve(e[1]))
	}
	if m := r.floats(d["Matrix"]); len(m) == 6 {
		copy(sh.matrix[:], m)
	}
	if b, ok := r.rectOf(d["BBox"]); ok {
		sh.bbox = &b
	}
	if bg := r.floats(d["Background"]); len(bg) >= cs.N() {
		sh.bg = rgba8(cs, bg)
		sh.hasBg = true
	}
	switch sh.typ {
	case 1:
		if sh.fn == nil {
			return nil
		}
		if len(sh.domain) < 4 {
			sh.domain = []float64{0, 1, 0, 1}
		}
	case 2, 3:
		if sh.fn == nil || len(sh.coords) < 2*(sh.typ) {
			return nil
		}
		if len(sh.domain) < 2 {
			sh.domain = []float64{0, 1}
		}
		sh.buildLUT(sh.domain[0], sh.domain[1])
	case 4, 5, 6, 7:
		if st == nil {
			return nil
		}
		if !r.loadMesh(sh, st) {
			return nil
		}
		r.meshes[st] = sh
	default:
		return nil
	}
	return sh
}

func (r *Renderer) floats(o cos.Object) []float64 {
	arr, ok := cos.AsArray(r.resolve(o))
	if !ok {
		return nil
	}
	out := make([]float64, len(arr))
	for i, v := range arr {
		out[i] = num(r.resolve(v))
	}
	return out
}

func rgba8(cs color.Space, comps []float64) [4]uint8 {
	rr, g, b := cs.RGB(comps)
	return [4]uint8{to8(float32(rr)), to8(float32(g)), to8(float32(b)), 255}
}

func (sh *shading) buildLUT(t0, t1 float64) {
	sh.lut = make([][3]uint8, shadeLUT)
	out := make([]float64, max(sh.fn.Out(), sh.cs.N()))
	in := []float64{0}
	for i := range sh.lut {
		in[0] = t0 + (t1-t0)*float64(i)/float64(shadeLUT-1)
		sh.fn.Eval(in, out)
		c := rgba8(sh.cs, out[:sh.cs.N()])
		sh.lut[i] = [3]uint8{c[0], c[1], c[2]}
	}
}

type shadePaint struct {
	sh   *shading
	inv  geom.Matrix
	bg   bool
	mesh *image.RGBA
	in   []float64
	out  []float64
}

func (r *Renderer) shadingPaint(sh *shading, m geom.Matrix, bg bool, area image.Rectangle) Paint {
	if sh.typ == 1 {
		m = sh.matrix.Mul(m)
	}
	inv, ok := m.Invert()
	if !ok {
		return nil
	}
	p := &shadePaint{sh: sh, inv: inv, bg: bg && sh.hasBg}
	if sh.typ >= 4 {
		area = area.Intersect(r.c.Bounds)
		if area.Empty() {
			return nil
		}
		p.mesh = image.NewRGBA(area)
		sh.rasterMesh(p.mesh, m)
	}
	if sh.typ == 1 {
		p.in = make([]float64, 2)
		p.out = make([]float64, max(sh.fn.Out(), sh.cs.N()))
	}
	return p
}

func (p *shadePaint) Span(x0, y int, out []uint8) {
	n := len(out) / 4
	sh := p.sh
	py := float64(y) + 0.5
	m := p.inv
	for i := 0; i < n; i++ {
		o := out[4*i : 4*i+4]
		if p.mesh != nil {
			x := x0 + i
			if (image.Point{x, y}).In(p.mesh.Rect) {
				k := p.mesh.PixOffset(x, y)
				copy(o, p.mesh.Pix[k:k+4])
			} else {
				o[0], o[1], o[2], o[3] = 0, 0, 0, 0
			}
			if o[3] == 0 && p.bg {
				copy(o, sh.bg[:])
			}
			continue
		}
		px := float64(x0+i) + 0.5
		x := m[0]*px + m[2]*py + m[4]
		yy := m[1]*px + m[3]*py + m[5]
		var c [3]uint8
		ok := false
		switch sh.typ {
		case 1:
			c, ok = p.function(x, yy)
		case 2:
			c, ok = sh.axial(x, yy)
		case 3:
			c, ok = sh.radial(x, yy)
		}
		if !ok {
			if p.bg {
				copy(o, sh.bg[:])
			} else {
				o[0], o[1], o[2], o[3] = 0, 0, 0, 0
			}
			continue
		}
		o[0], o[1], o[2], o[3] = c[0], c[1], c[2], 255
	}
}

func (p *shadePaint) function(x, y float64) ([3]uint8, bool) {
	d := p.sh.domain
	if x < math.Min(d[0], d[1]) || x > math.Max(d[0], d[1]) || y < math.Min(d[2], d[3]) || y > math.Max(d[2], d[3]) {
		return [3]uint8{}, false
	}
	p.in[0], p.in[1] = x, y
	p.sh.fn.Eval(p.in, p.out)
	c := rgba8(p.sh.cs, p.out[:p.sh.cs.N()])
	return [3]uint8{c[0], c[1], c[2]}, true
}

func (sh *shading) lookup(s float64) [3]uint8 {
	i := int(s*float64(shadeLUT-1) + 0.5)
	if i < 0 {
		i = 0
	}
	if i >= shadeLUT {
		i = shadeLUT - 1
	}
	return sh.lut[i]
}

func (sh *shading) axial(x, y float64) ([3]uint8, bool) {
	c := sh.coords
	dx, dy := c[2]-c[0], c[3]-c[1]
	den := dx*dx + dy*dy
	var s float64
	if den > 0 {
		s = ((x-c[0])*dx + (y-c[1])*dy) / den
	}
	if s < 0 {
		if !sh.extend[0] {
			return [3]uint8{}, false
		}
		s = 0
	} else if s > 1 {
		if !sh.extend[1] {
			return [3]uint8{}, false
		}
		s = 1
	}
	return sh.lookup(s), true
}

func (sh *shading) radial(x, y float64) ([3]uint8, bool) {
	c := sh.coords
	x0, y0, r0, x1, y1, r1 := c[0], c[1], c[2], c[3], c[4], c[5]
	cdx, cdy, dr := x1-x0, y1-y0, r1-r0
	pdx, pdy := x-x0, y-y0
	a := cdx*cdx + cdy*cdy - dr*dr
	b := pdx*cdx + pdy*cdy + r0*dr
	cc := pdx*pdx + pdy*pdy - r0*r0
	try := func(s float64) (float64, bool) {
		if r0+s*dr < 0 {
			return 0, false
		}
		if s >= 0 && s <= 1 {
			return s, true
		}
		if s > 1 && sh.extend[1] {
			return 1, true
		}
		if s < 0 && sh.extend[0] {
			return 0, true
		}
		return 0, false
	}
	if math.Abs(a) < 1e-12 {
		if math.Abs(b) < 1e-12 {
			return [3]uint8{}, false
		}
		if s, ok := try(cc / (2 * b)); ok {
			return sh.lookup(s), true
		}
		return [3]uint8{}, false
	}
	disc := b*b - a*cc
	if disc < 0 {
		return [3]uint8{}, false
	}
	sq := math.Sqrt(disc)
	s1, s2 := (b+sq)/a, (b-sq)/a
	if s1 < s2 {
		s1, s2 = s2, s1
	}
	if s, ok := try(s1); ok {
		return sh.lookup(s), true
	}
	if s, ok := try(s2); ok {
		return sh.lookup(s), true
	}
	return [3]uint8{}, false
}

type bitReader struct {
	b    []byte
	pos  int
	bits int
}

func (br *bitReader) left() int { return (len(br.b)-br.pos)*8 - br.bits }

func (br *bitReader) read(n int) uint64 {
	var v uint64
	for n > 0 {
		if br.pos >= len(br.b) {
			return v << uint(n)
		}
		avail := 8 - br.bits
		take := min(avail, n)
		cur := uint64(br.b[br.pos]>>(uint(avail-take))) & (1<<uint(take) - 1)
		v = v<<uint(take) | cur
		br.bits += take
		n -= take
		if br.bits == 8 {
			br.bits = 0
			br.pos++
		}
	}
	return v
}

func (br *bitReader) align() {
	if br.bits != 0 {
		br.bits = 0
		br.pos++
	}
}

type meshReader struct {
	br         *bitReader
	bpc, bpcmp int
	bpf        int
	dec        []float64
	ncomp      int
	cs         color.Space
	fn         bool
}

func (m *meshReader) sample(bits int, lo, hi float64) float64 {
	v := m.br.read(bits)
	maxv := math.Exp2(float64(bits)) - 1
	return lo + float64(v)*(hi-lo)/maxv
}

func (m *meshReader) vertex() meshVert {
	var v meshVert
	v.x = m.sample(m.bpc, m.dec[0], m.dec[1])
	v.y = m.sample(m.bpc, m.dec[2], m.dec[3])
	comps := make([]float64, m.ncomp)
	for i := 0; i < m.ncomp; i++ {
		lo, hi := 0.0, 1.0
		if 5+2*i < len(m.dec) {
			lo, hi = m.dec[4+2*i], m.dec[5+2*i]
		}
		comps[i] = m.sample(m.bpcmp, lo, hi)
	}
	m.setColor(&v, comps)
	return v
}

func (m *meshReader) color() [3]float64 {
	var v meshVert
	comps := make([]float64, m.ncomp)
	for i := 0; i < m.ncomp; i++ {
		lo, hi := 0.0, 1.0
		if 5+2*i < len(m.dec) {
			lo, hi = m.dec[4+2*i], m.dec[5+2*i]
		}
		comps[i] = m.sample(m.bpcmp, lo, hi)
	}
	m.setColor(&v, comps)
	return v.c
}

func (m *meshReader) setColor(v *meshVert, comps []float64) {
	if m.fn {
		v.c[0] = comps[0]
		return
	}
	rr, g, b := m.cs.RGB(comps)
	v.c = [3]float64{rr, g, b}
}

func (m *meshReader) point() geom.Point {
	x := m.sample(m.bpc, m.dec[0], m.dec[1])
	y := m.sample(m.bpc, m.dec[2], m.dec[3])
	return geom.Point{X: x, Y: y}
}

func (r *Renderer) loadMesh(sh *shading, st *cos.Stream) bool {
	d := st.Dict
	data, err := r.doc.StreamDataLimit(st, filter.DefaultLimit)
	if err != nil && len(data) == 0 {
		return false
	}
	mr := &meshReader{br: &bitReader{b: data}, cs: sh.cs, fn: sh.fn != nil}
	mr.bpc, _ = cos.AsInt(r.resolve(d["BitsPerCoordinate"]))
	mr.bpcmp, _ = cos.AsInt(r.resolve(d["BitsPerComponent"]))
	mr.bpf, _ = cos.AsInt(r.resolve(d["BitsPerFlag"]))
	mr.dec = r.floats(d["Decode"])
	if mr.bpc <= 0 || mr.bpc > 32 || mr.bpcmp <= 0 || mr.bpcmp > 16 || len(mr.dec) < 6 {
		return false
	}
	mr.ncomp = sh.cs.N()
	if sh.fn != nil {
		mr.ncomp = 1
		lo, hi := mr.dec[4], mr.dec[5]
		sh.buildLUT(lo, hi)
		sh.domain = []float64{lo, hi}
	}
	vbits := 2*mr.bpc + mr.ncomp*mr.bpcmp
	const maxTris = 1 << 21
	switch sh.typ {
	case 4:
		var va, vb, vc meshVert
		have := 0
		for mr.br.left() >= vbits+mr.bpf && len(sh.tris) < 3*maxTris {
			f := mr.br.read(mr.bpf)
			v := mr.vertex()
			mr.br.align()
			switch {
			case have < 3 || f == 0:
				if f == 0 && have >= 3 {
					have = 0
				}
				switch have {
				case 0:
					va = v
				case 1:
					vb = v
				case 2:
					vc = v
					sh.tris = append(sh.tris, va, vb, vc)
				}
				have++
			case f == 1:
				va, vb, vc = vb, vc, v
				sh.tris = append(sh.tris, va, vb, vc)
			case f == 2:
				vb, vc = vc, v
				sh.tris = append(sh.tris, va, vb, vc)
			}
		}
	case 5:
		per, _ := cos.AsInt(r.resolve(d["VerticesPerRow"]))
		if per < 2 {
			return false
		}
		var prev, cur []meshVert
		for mr.br.left() >= vbits {
			cur = append(cur, mr.vertex())
			if len(cur) == per {
				if prev != nil {
					for i := 0; i+1 < per; i++ {
						sh.tris = append(sh.tris, prev[i], prev[i+1], cur[i], prev[i+1], cur[i+1], cur[i])
					}
				}
				prev, cur = cur, nil
				if len(sh.tris) > 3*maxTris {
					break
				}
			}
		}
	case 6, 7:
		var prevP [4][4]geom.Point
		var prevC [4][3]float64
		havePrev := false
		cbits := mr.ncomp * mr.bpcmp
		for mr.br.left() >= mr.bpf+8*2*mr.bpc+2*cbits && len(sh.tris) < 3*maxTris {
			f := mr.br.read(mr.bpf)
			var p [4][4]geom.Point
			var c [4][3]float64
			if f != 0 && !havePrev {
				f = 0
			}
			switch f {
			case 0:
				for _, ij := range [][2]int{{0, 0}, {0, 1}, {0, 2}, {0, 3}} {
					p[ij[0]][ij[1]] = mr.point()
				}
			case 1:
				p[0] = [4]geom.Point{prevP[0][3], prevP[1][3], prevP[2][3], prevP[3][3]}
				c[0], c[1] = prevC[1], prevC[2]
			case 2:
				p[0] = [4]geom.Point{prevP[3][3], prevP[3][2], prevP[3][1], prevP[3][0]}
				c[0], c[1] = prevC[2], prevC[3]
			default:
				p[0] = [4]geom.Point{prevP[3][0], prevP[2][0], prevP[1][0], prevP[0][0]}
				c[0], c[1] = prevC[3], prevC[0]
			}
			for _, ij := range [][2]int{{1, 3}, {2, 3}, {3, 3}, {3, 2}, {3, 1}, {3, 0}, {2, 0}, {1, 0}} {
				p[ij[0]][ij[1]] = mr.point()
			}
			if sh.typ == 7 {
				for _, ij := range [][2]int{{1, 1}, {1, 2}, {2, 2}, {2, 1}} {
					p[ij[0]][ij[1]] = mr.point()
				}
			} else {
				coonsInterior(&p)
			}
			if f == 0 {
				c[0] = mr.color()
				c[1] = mr.color()
			}
			c[2] = mr.color()
			c[3] = mr.color()
			sh.patches = append(sh.patches, patch{p: p, c: c})
			prevP, prevC, havePrev = p, c, true
		}
	}
	return len(sh.tris) > 0 || len(sh.patches) > 0
}

type patch struct {
	p [4][4]geom.Point
	c [4][3]float64
}

func coonsInterior(p *[4][4]geom.Point) {
	f := func(a, b, c, d, e, g, h, i geom.Point) geom.Point {
		return geom.Point{
			X: (-4*a.X + 6*(b.X+c.X) - 2*(d.X+e.X) + 3*(g.X+h.X) - i.X) / 9,
			Y: (-4*a.Y + 6*(b.Y+c.Y) - 2*(d.Y+e.Y) + 3*(g.Y+h.Y) - i.Y) / 9,
		}
	}
	p[1][1] = f(p[0][0], p[0][1], p[1][0], p[0][3], p[3][0], p[3][1], p[1][3], p[3][3])
	p[1][2] = f(p[0][3], p[0][2], p[1][3], p[0][0], p[3][3], p[3][2], p[1][0], p[3][0])
	p[2][1] = f(p[3][0], p[3][1], p[2][0], p[3][3], p[0][0], p[0][1], p[2][3], p[0][3])
	p[2][2] = f(p[3][3], p[3][2], p[2][3], p[3][0], p[0][3], p[0][2], p[2][0], p[0][0])
}

func bern(t float64) [4]float64 {
	u := 1 - t
	return [4]float64{u * u * u, 3 * t * u * u, 3 * t * t * u, t * t * t}
}

func (pt *patch) eval(s, t float64) geom.Point {
	bs, bt := bern(s), bern(t)
	var x, y float64
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			w := bs[i] * bt[j]
			x += w * pt.p[i][j].X
			y += w * pt.p[i][j].Y
		}
	}
	return geom.Point{X: x, Y: y}
}

func (pt *patch) color(s, t float64) [3]float64 {
	var out [3]float64
	for k := 0; k < 3; k++ {
		out[k] = (1-s)*(1-t)*pt.c[0][k] + (1-s)*t*pt.c[1][k] + s*t*pt.c[2][k] + s*(1-t)*pt.c[3][k]
	}
	return out
}

func (sh *shading) rasterMesh(dst *image.RGBA, m geom.Matrix) {
	tv := func(v meshVert) meshVert {
		p := m.Apply(geom.Point{X: v.x, Y: v.y})
		v.x, v.y = p.X, p.Y
		return v
	}
	for i := 0; i+2 < len(sh.tris); i += 3 {
		sh.fillTri(dst, tv(sh.tris[i]), tv(sh.tris[i+1]), tv(sh.tris[i+2]))
	}
	for k := range sh.patches {
		pt := &sh.patches[k]
		b := geom.Rect{X0: math.Inf(1), Y0: math.Inf(1), X1: math.Inf(-1), Y1: math.Inf(-1)}
		for i := 0; i < 4; i++ {
			for j := 0; j < 4; j++ {
				q := m.Apply(pt.p[i][j])
				b.X0, b.Y0 = math.Min(b.X0, q.X), math.Min(b.Y0, q.Y)
				b.X1, b.Y1 = math.Max(b.X1, q.X), math.Max(b.Y1, q.Y)
			}
		}
		if !b.Overlaps(geom.Rect{X0: float64(dst.Rect.Min.X), Y0: float64(dst.Rect.Min.Y), X1: float64(dst.Rect.Max.X), Y1: float64(dst.Rect.Max.Y)}) {
			continue
		}
		n := int(math.Ceil(math.Max(b.Width(), b.Height()) / 3))
		n = max(2, min(n, 40))
		grid := make([]meshVert, (n+1)*(n+1))
		for i := 0; i <= n; i++ {
			for j := 0; j <= n; j++ {
				s, t := float64(i)/float64(n), float64(j)/float64(n)
				q := m.Apply(pt.eval(s, t))
				grid[i*(n+1)+j] = meshVert{x: q.X, y: q.Y, c: pt.color(s, t)}
			}
		}
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				a := grid[i*(n+1)+j]
				b := grid[i*(n+1)+j+1]
				c := grid[(i+1)*(n+1)+j]
				d := grid[(i+1)*(n+1)+j+1]
				sh.fillTri(dst, a, b, c)
				sh.fillTri(dst, b, d, c)
			}
		}
	}
}

func (sh *shading) fillTri(dst *image.RGBA, a, b, c meshVert) {
	minX := math.Floor(math.Min(a.x, math.Min(b.x, c.x)))
	maxX := math.Ceil(math.Max(a.x, math.Max(b.x, c.x)))
	minY := math.Floor(math.Min(a.y, math.Min(b.y, c.y)))
	maxY := math.Ceil(math.Max(a.y, math.Max(b.y, c.y)))
	r := image.Rect(int(minX), int(minY), int(maxX)+1, int(maxY)+1).Intersect(dst.Rect)
	if r.Empty() {
		return
	}
	area := (b.x-a.x)*(c.y-a.y) - (c.x-a.x)*(b.y-a.y)
	if math.Abs(area) < 1e-12 {
		return
	}
	inv := 1 / area
	const eps = 1e-9
	for y := r.Min.Y; y < r.Max.Y; y++ {
		py := float64(y) + 0.5
		for x := r.Min.X; x < r.Max.X; x++ {
			px := float64(x) + 0.5
			w0 := ((b.x-px)*(c.y-py) - (c.x-px)*(b.y-py)) * inv
			w1 := ((c.x-px)*(a.y-py) - (a.x-px)*(c.y-py)) * inv
			w2 := 1 - w0 - w1
			if w0 < -eps || w1 < -eps || w2 < -eps {
				continue
			}
			o := dst.PixOffset(x, y)
			if sh.lut != nil {
				t := w0*a.c[0] + w1*b.c[0] + w2*c.c[0]
				d := sh.domain
				s := 0.0
				if d[1] != d[0] {
					s = (t - d[0]) / (d[1] - d[0])
				}
				col := sh.lookup(s)
				dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = col[0], col[1], col[2], 255
				continue
			}
			dst.Pix[o] = to8(float32(w0*a.c[0] + w1*b.c[0] + w2*c.c[0]))
			dst.Pix[o+1] = to8(float32(w0*a.c[1] + w1*b.c[1] + w2*c.c[1]))
			dst.Pix[o+2] = to8(float32(w0*a.c[2] + w1*b.c[2] + w2*c.c[2]))
			dst.Pix[o+3] = 255
		}
	}
}

func (r *Renderer) shade(o cos.Object) {
	if r.opt.NoPaint {
		return
	}
	sh := r.loadShading(o)
	if sh == nil {
		return
	}
	r.pushState()
	defer r.popState()
	if sh.bbox != nil {
		r.ClipRect(*sh.bbox)
	}
	gs := r.gs
	area := r.c.Bounds
	if gs.clip != nil {
		area = area.Intersect(gs.clip.Rect)
	}
	if area.Empty() {
		return
	}
	p := r.shadingPaint(sh, gs.ctm, false, area)
	if p == nil {
		return
	}
	d := r.drawFor(&gs.fill, gs.fillAlpha)
	d.Paint = p
	r.c.FillRect(area, d)
}
