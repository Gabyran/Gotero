package render

import (
	"image"
	"math"
	"slices"
	"sync"

	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/raster"
)

type Clip struct {
	Rect       image.Rectangle
	Mask       *raster.Mask
	OpaqueRect image.Rectangle
}

func (c *Clip) at(x, y int) uint8 {
	if c.Mask == nil {
		return 255
	}
	return c.Mask.At(x, y)
}

type Paint interface {
	Span(x0, y int, out []uint8)
}

type Draw struct {
	Color    [4]uint8
	Paint    Paint
	Alpha    float64
	Blend    BlendMode
	Clip     *Clip
	SoftMask *raster.Mask
}

type layer struct {
	img      *image.RGBA
	knockout bool
	initial  *image.RGBA
	isolated bool
	shape    *raster.Mask
}

type Canvas struct {
	Bounds image.Rectangle
	dst    *image.RGBA
	layers []*layer
	z      *raster.Rasterizer
	cov    *raster.Mask
	span   []uint8
	Tol    float64
	memo   clipMemo
}

type clipMemo struct {
	cur *Clip
	ops []geom.Op
	pts []geom.Point
	m   geom.Matrix
	eo  bool
	out *Clip
}

func NewCanvas(dst *image.RGBA, bounds image.Rectangle) *Canvas {
	bounds = bounds.Intersect(dst.Rect)
	c := &Canvas{Bounds: bounds, dst: dst, z: raster.AcquireRasterizer(), Tol: 0.2}
	c.layers = []*layer{{img: dst, isolated: true}}
	return c
}

func (c *Canvas) top() *layer { return c.layers[len(c.layers)-1] }

func (c *Canvas) Image() *image.RGBA { return c.top().img }

func (c *Canvas) Fill(r image.Rectangle, col [4]uint8) {
	img := c.top().img
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return
	}
	w := r.Dx()
	firstOff := img.PixOffset(r.Min.X, r.Min.Y)
	first := img.Pix[firstOff : firstOff+4*w]
	if col[0] == col[1] && col[1] == col[2] && col[2] == col[3] {
		if col[0] == 0 {
			for y := r.Min.Y; y < r.Max.Y; y++ {
				o := img.PixOffset(r.Min.X, y)
				clear(img.Pix[o : o+4*w])
			}
			return
		}
		for i := range first {
			first[i] = col[0]
		}
	} else {
		first[0], first[1], first[2], first[3] = col[0], col[1], col[2], col[3]
		for n := 4; n < len(first); n *= 2 {
			copy(first[n:], first[:n])
		}
	}
	for y := r.Min.Y + 1; y < r.Max.Y; y++ {
		o := img.PixOffset(r.Min.X, y)
		copy(img.Pix[o:o+4*w], first)
	}
}

var covPool sync.Pool

func (c *Canvas) Release() {
	if c.cov != nil {
		if cap(c.cov.Pix) <= 4<<20 {
			covPool.Put(c.cov)
		}
		c.cov = nil
	}
	if c.z != nil {
		c.z.Release()
		c.z = nil
	}
}

func (c *Canvas) scratch(r image.Rectangle) *raster.Mask {
	n := r.Dx() * r.Dy()
	if c.cov == nil {
		c.cov, _ = covPool.Get().(*raster.Mask)
	}
	if c.cov == nil || cap(c.cov.Pix) < n {
		c.cov = &raster.Mask{Pix: make([]uint8, n)}
	}
	c.cov.Rect = r
	c.cov.Stride = r.Dx()
	c.cov.Pix = c.cov.Pix[:n]
	clear(c.cov.Pix)
	return c.cov
}

func (c *Canvas) clipRect(d *Draw) image.Rectangle {
	r := c.Bounds
	if d.Clip != nil {
		r = r.Intersect(d.Clip.Rect)
	}
	return r
}

func (c *Canvas) rasterPath(p *geom.Path, m geom.Matrix, eo bool, lim image.Rectangle) (*raster.Mask, image.Rectangle) {
	b := raster.DeviceRect(m.TransformRect(p.Bounds()), lim)
	if b.Empty() {
		return nil, b
	}
	c.z.Reset(b)
	raster.Flatten(p, m, c.Tol, c.z)
	cov := c.scratch(b)
	u := c.z.Rasterize(eo, cov)
	return cov, u
}

func (c *Canvas) FillPath(p *geom.Path, m geom.Matrix, eo bool, d *Draw) {
	cov, u := c.rasterPath(p, m, eo, c.clipRect(d))
	if cov == nil || u.Empty() {
		return
	}
	c.composite(cov, u, d)
}

func (c *Canvas) StrokePath(p *geom.Path, m geom.Matrix, st raster.StrokeStyle, d *Draw) {
	lim := c.clipRect(d)
	w := st.Width
	if st.MinWidth > w*m.MaxExpansion() {
		w = st.MinWidth / math.Max(m.ExpansionFactor(), 1e-9)
	}
	ext := w/2*math.Max(st.MiterLimit, 1.5) + 1
	bb := p.Bounds()
	bb = geom.Rect{X0: bb.X0 - ext, Y0: bb.Y0 - ext, X1: bb.X1 + ext, Y1: bb.Y1 + ext}
	b := raster.DeviceRect(m.TransformRect(bb), lim)
	if b.Empty() {
		return
	}
	c.z.Reset(b)
	raster.Stroke(p, m, st, c.Tol, c.z)
	cov := c.scratch(b)
	u := c.z.Rasterize(false, cov)
	if u.Empty() {
		return
	}
	c.composite(cov, u, d)
}

func (c *Canvas) FillRect(r image.Rectangle, d *Draw) {
	r = r.Intersect(c.clipRect(d))
	if d.SoftMask != nil {
		r = r.Intersect(d.SoftMask.Rect)
	}
	if r.Empty() {
		return
	}
	L := c.top()
	img := L.img
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return
	}
	var clipMask *raster.Mask
	if d.Clip != nil && d.Clip.Mask != nil && !r.In(d.Clip.OpaqueRect) {
		clipMask = d.Clip.Mask
	}
	alpha := uint32(math.Round(math.Max(0, math.Min(1, d.Alpha)) * 255))
	if alpha == 0 {
		return
	}
	if d.Paint == nil && clipMask == nil && d.SoftMask == nil && L.shape == nil && !L.knockout && d.Blend == BlendNormal && alpha == 255 && d.Color[3] == 255 {
		w := r.Dx()
		sc := d.Color
		o0 := img.PixOffset(r.Min.X, r.Min.Y)
		first := img.Pix[o0 : o0+4*w]
		first[0], first[1], first[2], first[3] = sc[0], sc[1], sc[2], 255
		for filled := 4; filled < len(first); filled *= 2 {
			copy(first[filled:], first[:filled])
		}
		for y := r.Min.Y + 1; y < r.Max.Y; y++ {
			o := img.PixOffset(r.Min.X, y)
			copy(img.Pix[o:o+4*w], first)
		}
		return
	}
	cov := c.scratch(r)
	for i := range cov.Pix {
		cov.Pix[i] = 255
	}
	c.composite(cov, r, d)
}

func (c *Canvas) ClipPath(cur *Clip, p *geom.Path, m geom.Matrix, eo bool) *Clip {
	lim := c.Bounds
	if cur != nil {
		lim = lim.Intersect(cur.Rect)
	}
	if r, ok := p.IsRect(); ok && m[1] == 0 && m[2] == 0 {
		dr := m.TransformRect(r)
		if dr.X0 > dr.X1 {
			dr.X0, dr.X1 = dr.X1, dr.X0
		}
		if dr.Y0 > dr.Y1 {
			dr.Y0, dr.Y1 = dr.Y1, dr.Y0
		}
		if dr.X0 <= float64(lim.Min.X) && dr.X1 >= float64(lim.Max.X) &&
			dr.Y0 <= float64(lim.Min.Y) && dr.Y1 >= float64(lim.Max.Y) {
			nc := &Clip{Rect: lim}
			if cur != nil {
				nc.Mask = cur.Mask
			}
			return nc
		}
		if aligned(dr.X0) && aligned(dr.X1) && aligned(dr.Y0) && aligned(dr.Y1) {
			ir := image.Rect(int(math.Round(dr.X0)), int(math.Round(dr.Y0)), int(math.Round(dr.X1)), int(math.Round(dr.Y1))).Intersect(lim)
			nc := &Clip{Rect: ir}
			if cur != nil && cur.Mask != nil {
				nc.Mask = cur.Mask
				nc.OpaqueRect = cur.OpaqueRect.Intersect(ir)
			}
			return nc
		}
		if b := raster.DeviceRect(dr, lim); !b.Empty() {
			if mm := &c.memo; mm.out != nil && mm.cur == cur && mm.m == m && mm.eo == eo && slices.Equal(mm.ops, p.Ops) && slices.Equal(mm.pts, p.Pts) {
				return mm.out
			}
			mk := rectMask(b, dr)
			opaque := image.Rect(
				max(b.Min.X, int(math.Ceil(dr.X0))),
				max(b.Min.Y, int(math.Ceil(dr.Y0))),
				min(b.Max.X, int(math.Floor(dr.X1))),
				min(b.Max.Y, int(math.Floor(dr.Y1))),
			)
			if cur != nil && cur.Mask != nil {
				mk = mk.Intersect(cur.Mask)
				opaque = opaque.Intersect(cur.OpaqueRect)
			}
			out := &Clip{Rect: mk.Rect, Mask: mk, OpaqueRect: opaque}
			c.memo = clipMemo{cur: cur, m: m, eo: eo, out: out}
			c.memo.ops = append(c.memo.ops[:0], p.Ops...)
			c.memo.pts = append(c.memo.pts[:0], p.Pts...)
			return out
		}
	}
	b := raster.DeviceRect(m.TransformRect(p.Bounds()), lim)
	if b.Empty() {
		return &Clip{}
	}
	if mm := &c.memo; mm.out != nil && mm.cur == cur && mm.m == m && mm.eo == eo && slices.Equal(mm.ops, p.Ops) && slices.Equal(mm.pts, p.Pts) {
		return mm.out
	}
	c.z.Reset(b)
	raster.Flatten(p, m, c.Tol, c.z)
	mk := raster.NewMask(b)
	c.z.Rasterize(eo, mk)
	if cur != nil && cur.Mask != nil {
		mk = mk.Intersect(cur.Mask)
	}
	out := &Clip{Rect: mk.Rect, Mask: mk}
	c.memo = clipMemo{cur: cur, ops: append(c.memo.ops[:0], p.Ops...), pts: append(c.memo.pts[:0], p.Pts...), m: m, eo: eo, out: out}
	return out
}

func (c *Canvas) ClipMask(cur *Clip, mk *raster.Mask) *Clip {
	if cur != nil && cur.Mask != nil {
		mk = mk.Intersect(cur.Mask)
	} else if cur != nil {
		r := mk.Rect.Intersect(cur.Rect)
		full := raster.NewMask(r)
		full.Fill(255)
		mk = mk.Intersect(full)
	}
	return &Clip{Rect: mk.Rect, Mask: mk}
}

func aligned(v float64) bool { return math.Abs(v-math.Round(v)) < 1e-3 }

func (c *Canvas) composite(cov *raster.Mask, r image.Rectangle, d *Draw) {
	r = r.Intersect(c.clipRect(d)).Intersect(cov.Rect)
	if d.SoftMask != nil {
		r = r.Intersect(d.SoftMask.Rect)
	}
	if r.Empty() {
		return
	}
	L := c.top()
	img := L.img
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return
	}
	alpha := uint32(math.Round(math.Max(0, math.Min(1, d.Alpha)) * 255))
	if alpha == 0 {
		return
	}
	var clipMask *raster.Mask
	if d.Clip != nil && d.Clip.Mask != nil && !r.In(d.Clip.OpaqueRect) {
		clipMask = d.Clip.Mask
	}
	if d.Paint == nil && clipMask == nil && d.SoftMask == nil && L.shape == nil && !L.knockout && d.Blend == BlendNormal {
		w := r.Dx()
		sc := d.Color
		if alpha == 255 && sc[3] == 255 {
			if sc[0] == 0 && sc[1] == 0 && sc[2] == 0 {
				for y := r.Min.Y; y < r.Max.Y; y++ {
					covRow := cov.Pix[(y-cov.Rect.Min.Y)*cov.Stride+r.Min.X-cov.Rect.Min.X : (y-cov.Rect.Min.Y)*cov.Stride+r.Min.X-cov.Rect.Min.X+w]
					o := img.PixOffset(r.Min.X, y)
					dst := img.Pix[o : o+4*w]
					for x, k8 := range covRow {
						if k8 == 0 {
							continue
						}
						off := 4 * x
						if k8 == 255 {
							dst[off], dst[off+1], dst[off+2], dst[off+3] = 0, 0, 0, 255
							continue
						}
						k := uint32(k8)
						ia := 255 - k
						t0 := uint32(dst[off])*ia + 128
						dst[off] = uint8((t0 + t0>>8) >> 8)
						t1 := uint32(dst[off+1])*ia + 128
						dst[off+1] = uint8((t1 + t1>>8) >> 8)
						t2 := uint32(dst[off+2])*ia + 128
						dst[off+2] = uint8((t2 + t2>>8) >> 8)
						if dst[off+3] != 255 {
							t3 := uint32(dst[off+3])*ia + 128
							dst[off+3] = uint8(k + ((t3 + t3>>8) >> 8))
						}
					}
				}
				return
			}
			sr, sg, sb := uint32(sc[0]), uint32(sc[1]), uint32(sc[2])
			for y := r.Min.Y; y < r.Max.Y; y++ {
				covRow := cov.Pix[(y-cov.Rect.Min.Y)*cov.Stride+r.Min.X-cov.Rect.Min.X : (y-cov.Rect.Min.Y)*cov.Stride+r.Min.X-cov.Rect.Min.X+w]
				o := img.PixOffset(r.Min.X, y)
				dst := img.Pix[o : o+4*w]
				for x, k8 := range covRow {
					if k8 == 0 {
						continue
					}
					off := 4 * x
					if k8 == 255 {
						dst[off], dst[off+1], dst[off+2], dst[off+3] = sc[0], sc[1], sc[2], 255
						continue
					}
					k := uint32(k8)
					ia := 255 - k
					dst[off] = uint8(mul255(sr, k) + mul255(uint32(dst[off]), ia))
					dst[off+1] = uint8(mul255(sg, k) + mul255(uint32(dst[off+1]), ia))
					dst[off+2] = uint8(mul255(sb, k) + mul255(uint32(dst[off+2]), ia))
					if dst[off+3] != 255 {
						dst[off+3] = uint8(k + mul255(uint32(dst[off+3]), ia))
					}
				}
			}
			return
		}
		sr, sg, sb, sa0 := uint32(sc[0]), uint32(sc[1]), uint32(sc[2]), uint32(sc[3])
		for y := r.Min.Y; y < r.Max.Y; y++ {
			covRow := cov.Pix[(y-cov.Rect.Min.Y)*cov.Stride+r.Min.X-cov.Rect.Min.X : (y-cov.Rect.Min.Y)*cov.Stride+r.Min.X-cov.Rect.Min.X+w]
			o := img.PixOffset(r.Min.X, y)
			dst := img.Pix[o : o+4*w]
			for x, k8 := range covRow {
				if k8 == 0 {
					continue
				}
				k := mul255(uint32(k8), alpha)
				sa := mul255(sa0, k)
				off := 4 * x
				ia := 255 - sa
				dst[off] = uint8(mul255(sr, k) + mul255(uint32(dst[off]), ia))
				dst[off+1] = uint8(mul255(sg, k) + mul255(uint32(dst[off+1]), ia))
				dst[off+2] = uint8(mul255(sb, k) + mul255(uint32(dst[off+2]), ia))
				dst[off+3] = uint8(sa + mul255(uint32(dst[off+3]), ia))
			}
		}
		return
	}
	c.compositeGeneric(cov, r, d)
}

func (c *Canvas) compositeGeneric(cov *raster.Mask, r image.Rectangle, d *Draw) {
	r = r.Intersect(c.clipRect(d)).Intersect(cov.Rect)
	if d.SoftMask != nil {
		r = r.Intersect(d.SoftMask.Rect)
	}
	if r.Empty() {
		return
	}
	L := c.top()
	img := L.img
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return
	}
	alpha := uint32(math.Round(math.Max(0, math.Min(1, d.Alpha)) * 255))
	if alpha == 0 {
		return
	}
	w := r.Dx()
	var src []uint8
	if d.Paint != nil {
		if cap(c.span) < 4*w {
			c.span = make([]uint8, 4*w)
		}
		src = c.span[:4*w]
	}
	var clipMask *raster.Mask
	if d.Clip != nil {
		clipMask = d.Clip.Mask
	}
	sc := d.Color
	for y := r.Min.Y; y < r.Max.Y; y++ {
		covRow := cov.Pix[(y-cov.Rect.Min.Y)*cov.Stride+r.Min.X-cov.Rect.Min.X:]
		var clipRow, smRow []uint8
		if clipMask != nil {
			clipRow = clipMask.Pix[(y-clipMask.Rect.Min.Y)*clipMask.Stride+r.Min.X-clipMask.Rect.Min.X:]
		}
		if d.SoftMask != nil {
			sm := d.SoftMask
			smRow = sm.Pix[(y-sm.Rect.Min.Y)*sm.Stride+r.Min.X-sm.Rect.Min.X:]
		}
		if src != nil {
			d.Paint.Span(r.Min.X, y, src)
		}
		o := img.PixOffset(r.Min.X, y)
		dst := img.Pix[o : o+4*w]
		var shapeRow []uint8
		if L.shape != nil {
			shapeRow = L.shape.Pix[(y-L.shape.Rect.Min.Y)*L.shape.Stride+r.Min.X-L.shape.Rect.Min.X:]
		}
		var initRow []uint8
		if L.knockout && L.initial != nil {
			io := L.initial.PixOffset(r.Min.X, y)
			initRow = L.initial.Pix[io : io+4*w]
		}
		for x := 0; x < w; x++ {
			k := uint32(covRow[x])
			if k == 0 {
				continue
			}
			if clipRow != nil {
				k = mul255(k, uint32(clipRow[x]))
			}
			if smRow != nil {
				k = mul255(k, uint32(smRow[x]))
			}
			if k == 0 {
				continue
			}
			if src != nil {
				copy(sc[:], src[4*x:4*x+4])
			}
			if shapeRow != nil {
				s := uint32(shapeRow[x])
				shapeRow[x] = uint8(s + mul255(k, 255-s))
			}
			px := dst[4*x : 4*x+4]
			if L.knockout {
				var ini [4]uint32
				if initRow != nil {
					for c := 0; c < 4; c++ {
						ini[c] = uint32(initRow[4*x+c])
					}
				}
				sa := mul255(uint32(sc[3]), alpha)
				for c := 0; c < 4; c++ {
					v := mul255(uint32(sc[c]), alpha) + mul255(ini[c], 255-sa)
					px[c] = uint8(mul255(v, k) + mul255(uint32(px[c]), 255-k))
				}
				continue
			}
			k = mul255(k, alpha)
			if d.Blend == BlendNormal {
				sa := mul255(uint32(sc[3]), k)
				if sa == 255 && k == 255 {
					px[0], px[1], px[2], px[3] = sc[0], sc[1], sc[2], 255
					continue
				}
				ia := 255 - sa
				px[0] = uint8(mul255(uint32(sc[0]), k) + mul255(uint32(px[0]), ia))
				px[1] = uint8(mul255(uint32(sc[1]), k) + mul255(uint32(px[1]), ia))
				px[2] = uint8(mul255(uint32(sc[2]), k) + mul255(uint32(px[2]), ia))
				px[3] = uint8(sa + mul255(uint32(px[3]), ia))
				continue
			}
			f := float32(k) / 255 / 255
			blendPixel(d.Blend, px, float32(sc[0])*f, float32(sc[1])*f, float32(sc[2])*f, float32(sc[3])*f)
		}
	}
}

func mul255(a, b uint32) uint32 {
	t := a*b + 128
	return (t + t>>8) >> 8
}
