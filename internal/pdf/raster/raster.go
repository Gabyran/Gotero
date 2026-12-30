package raster

import (
	"image"
	"math"
	"sync"

	"gotero/internal/pdf/geom"
)

type Mask struct {
	Rect   image.Rectangle
	Stride int
	Pix    []uint8
}

func NewMask(r image.Rectangle) *Mask {
	return &Mask{Rect: r, Stride: r.Dx(), Pix: make([]uint8, r.Dx()*r.Dy())}
}

func (m *Mask) At(x, y int) uint8 {
	if !(image.Point{x, y}.In(m.Rect)) {
		return 0
	}
	return m.Pix[(y-m.Rect.Min.Y)*m.Stride+x-m.Rect.Min.X]
}

func (m *Mask) Row(y int) []uint8 {
	o := (y - m.Rect.Min.Y) * m.Stride
	return m.Pix[o : o+m.Rect.Dx()]
}

func (m *Mask) Clone() *Mask {
	c := &Mask{Rect: m.Rect, Stride: m.Rect.Dx(), Pix: make([]uint8, m.Rect.Dx()*m.Rect.Dy())}
	for y := m.Rect.Min.Y; y < m.Rect.Max.Y; y++ {
		copy(c.Row(y), m.Row(y))
	}
	return c
}

func (m *Mask) Fill(v uint8) {
	for i := range m.Pix {
		m.Pix[i] = v
	}
}

func (m *Mask) Intersect(o *Mask) *Mask {
	r := m.Rect.Intersect(o.Rect)
	out := NewMask(r)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		a := m.Row(y)[r.Min.X-m.Rect.Min.X:]
		b := o.Row(y)[r.Min.X-o.Rect.Min.X:]
		d := out.Row(y)
		for i := range d {
			d[i] = mul8(a[i], b[i])
		}
	}
	return out
}

func mul8(a, b uint8) uint8 {
	t := uint32(a)*uint32(b) + 128
	return uint8((t + t>>8) >> 8)
}

type Rasterizer struct {
	bounds   image.Rectangle
	w, h     int
	acc      []float32
	pen      [2]float32
	start    [2]float32
	minX     float64
	minY     float64
	maxX     float64
	maxY     float64
	touched  bool
	dirty    bool
	dirtyLen int
}

var accPool = sync.Pool{New: func() any { return new([]float32) }}

var rasterPool = sync.Pool{New: func() any { return &Rasterizer{} }}

const maxIdleAcc = 8 << 20

func NewRasterizer() *Rasterizer { return &Rasterizer{} }

func AcquireRasterizer() *Rasterizer {
	z, _ := rasterPool.Get().(*Rasterizer)
	if z == nil {
		return NewRasterizer()
	}
	return z
}

func (z *Rasterizer) Release() {
	if z == nil {
		return
	}
	if cap(z.acc) > maxIdleAcc {
		z.acc = nil
		z.dirty = false
		z.dirtyLen = 0
	} else if z.dirty {
		n := min(z.dirtyLen, cap(z.acc))
		clear(z.acc[:n])
		z.dirty = false
		z.dirtyLen = 0
	}
	z.bounds = image.Rectangle{}
	z.w, z.h = 0, 0
	z.pen, z.start = [2]float32{}, [2]float32{}
	z.touched = false
	rasterPool.Put(z)
}

func (z *Rasterizer) Reset(bounds image.Rectangle) {
	z.bounds = bounds
	z.w, z.h = bounds.Dx(), bounds.Dy()
	if z.w < 0 {
		z.w = 0
	}
	if z.h < 0 {
		z.h = 0
	}
	n := z.w*z.h + 1
	if cap(z.acc) < n {
		z.acc = make([]float32, n)
		z.dirty = false
		z.dirtyLen = 0
	} else {
		if z.dirty {
			dn := min(z.dirtyLen, cap(z.acc))
			clear(z.acc[:dn])
			z.dirty = false
			z.dirtyLen = 0
		}
		z.acc = z.acc[:n]
	}
	z.pen, z.start = [2]float32{}, [2]float32{}
	z.minX, z.minY = math.Inf(1), math.Inf(1)
	z.maxX, z.maxY = math.Inf(-1), math.Inf(-1)
	z.touched = false
}

func (z *Rasterizer) Bounds() image.Rectangle { return z.bounds }

func (z *Rasterizer) MoveTo(x, y float64) {
	z.closeSub()
	p := [2]float32{float32(x - float64(z.bounds.Min.X)), float32(y - float64(z.bounds.Min.Y))}
	z.pen, z.start = p, p
}

func (z *Rasterizer) closeSub() {
	if z.pen != z.start {
		z.line(z.start[0], z.start[1])
	}
}

func (z *Rasterizer) LineTo(x, y float64) {
	z.line(float32(x-float64(z.bounds.Min.X)), float32(y-float64(z.bounds.Min.Y)))
}

func (z *Rasterizer) ClosePath() {
	z.closeSub()
	z.pen = z.start
}

func (z *Rasterizer) clamp(i int) int {
	if i < 0 {
		return 0
	}
	if i > z.w {
		return z.w
	}
	return i
}

func (z *Rasterizer) add(row []float32, i int, v float32) {
	i = z.clamp(i)
	if i < z.w {
		row[i] += v
	}
}

func (z *Rasterizer) line(bx, by float32) {
	ax, ay := z.pen[0], z.pen[1]
	z.pen = [2]float32{bx, by}
	if bx != bx || by != by || ax != ax || ay != ay {
		return
	}
	dir := float32(1)
	if ay > by {
		dir = -1
		ax, ay, bx, by = bx, by, ax, ay
	}
	if by-ay <= 1e-9 {
		return
	}
	h := float32(z.h)
	if by <= 0 || ay >= h {
		return
	}
	z.touched = true
	z.dirty = true
	if n := z.w * z.h; n > z.dirtyLen {
		z.dirtyLen = n
	}
	z.minX = min(z.minX, float64(min(ax, bx)))
	z.maxX = max(z.maxX, float64(max(ax, bx)))
	z.minY = min(z.minY, float64(ay))
	z.maxY = max(z.maxY, float64(by))
	dxdy := (bx - ax) / (by - ay)
	x := ax
	if ay < 0 {
		x -= ay * dxdy
		ay = 0
	}
	if by > h {
		by = h
	}
	y0 := int(ay)
	y1 := int(math.Ceil(float64(by)))
	if y1 > z.h {
		y1 = z.h
	}
	w := z.w
	for y := y0; y < y1; y++ {
		row := z.acc[y*w : y*w+w]
		fy := float32(y)
		dy := min(fy+1, by) - max(fy, ay)
		if dy <= 0 {
			continue
		}
		xn := x + dxdy*dy
		d := dy * dir
		x0, x1 := x, xn
		if x0 > x1 {
			x0, x1 = x1, x0
		}
		x0f := float32(math.Floor(float64(x0)))
		x0i := int(x0f)
		x1c := float32(math.Ceil(float64(x1)))
		x1i := int(x1c)
		if x1i <= x0i+1 {
			xm := 0.5*(x+xn) - x0f
			z.add(row, x0i, d-d*xm)
			z.add(row, x0i+1, d*xm)
		} else {
			s := 1 / (x1 - x0)
			fx0 := x0 - x0f
			om := 1 - fx0
			a0 := 0.5 * s * om * om
			fx1 := x1 - x1c + 1
			am := 0.5 * s * fx1 * fx1
			z.add(row, x0i, d*a0)
			if x1i == x0i+2 {
				z.add(row, x0i+1, d*(1-a0-am))
			} else {
				a1 := s * (1.5 - fx0)
				z.add(row, x0i+1, d*(a1-a0))
				lo := max(x0i+2, 0)
				hi := min(x1i-1, w)
				if x0i+2 < 0 {
					z.add(row, 0, d*s*float32(min(x1i-1, 0)-(x0i+2)))
				}
				for xi := lo; xi < hi; xi++ {
					row[xi] += d * s
				}
				a2 := a1 + s*float32(x1i-x0i-3)
				z.add(row, x1i-1, d*(1-a2-am))
			}
			z.add(row, x1i, d*am)
		}
		x = xn
	}
}

func (z *Rasterizer) Empty() bool { return !z.touched }

func (z *Rasterizer) Rasterize(evenOdd bool, dst *Mask) image.Rectangle {
	z.closeSub()
	if !z.touched || z.w == 0 || z.h == 0 {
		return image.Rectangle{}
	}
	y0 := max(int(math.Floor(z.minY)), 0)
	y1 := min(int(math.Ceil(z.maxY))+1, z.h)
	x1 := min(int(math.Ceil(z.maxX))+2, z.w)
	used := image.Rect(0, y0, x1, y1).Add(z.bounds.Min).Intersect(dst.Rect)
	w := z.w
	if !evenOdd && z.bounds == dst.Rect && dst.Stride == w {
		for y := y0; y < y1; y++ {
			off := y * w
			row := z.acc[off : off+w]
			out := dst.Pix[off : off+w]
			var s float32
			for x := 0; x < w; x++ {
				s += row[x]
				row[x] = 0
				a := s
				if a < 0 {
					a = -a
				}
				if a > 1 {
					a = 1
				}
				out[x] = uint8(a*255 + 0.5)
			}
		}
		z.touched = false
		z.dirty = false
		z.dirtyLen = 0
		return used
	}
	for y := y0; y < y1; y++ {
		row := z.acc[y*w : y*w+w]
		dy := y + z.bounds.Min.Y
		if dy < dst.Rect.Min.Y || dy >= dst.Rect.Max.Y {
			clear(row)
			continue
		}
		out := dst.Pix[(dy-dst.Rect.Min.Y)*dst.Stride:]
		ox := z.bounds.Min.X - dst.Rect.Min.X
		var s float32
		for x := 0; x < w; x++ {
			s += row[x]
			row[x] = 0
			a := s
			if a < 0 {
				a = -a
			}
			if evenOdd {
				if a > 1 {
					a -= 2 * float32(int(a*0.5))
					if a > 1 {
						a = 2 - a
					}
				}
			} else if a > 1 {
				a = 1
			}
			dx := x + ox
			if dx >= 0 && dx < dst.Rect.Dx() {
				out[dx] = uint8(a*255 + 0.5)
			}
		}
	}
	z.touched = false
	z.dirty = false
	z.dirtyLen = 0
	return used
}

func (z *Rasterizer) AddPath(p *geom.Path, m geom.Matrix, tol float64) {
	Flatten(p, m, tol, z)
}

type LineSink interface {
	MoveTo(x, y float64)
	LineTo(x, y float64)
	ClosePath()
}

func Flatten(p *geom.Path, m geom.Matrix, tol float64, s LineSink) {
	if tol <= 0 {
		tol = 0.2
	}
	var cur, start geom.Point
	open := false
	j := 0
	for _, op := range p.Ops {
		switch op {
		case geom.MoveTo:
			if open {
				s.ClosePath()
			}
			cur = m.Apply(p.Pts[j])
			start = cur
			s.MoveTo(cur.X, cur.Y)
			open = true
			j++
		case geom.LineTo:
			if !open {
				s.MoveTo(cur.X, cur.Y)
				start = cur
				open = true
			}
			cur = m.Apply(p.Pts[j])
			s.LineTo(cur.X, cur.Y)
			j++
		case geom.QuadTo:
			if !open {
				s.MoveTo(cur.X, cur.Y)
				start = cur
				open = true
			}
			c, e := m.Apply(p.Pts[j]), m.Apply(p.Pts[j+1])
			flattenQuad(cur, c, e, tol, s)
			cur = e
			j += 2
		case geom.CubeTo:
			if !open {
				s.MoveTo(cur.X, cur.Y)
				start = cur
				open = true
			}
			c1, c2, e := m.Apply(p.Pts[j]), m.Apply(p.Pts[j+1]), m.Apply(p.Pts[j+2])
			flattenCubic(cur, c1, c2, e, tol, s)
			cur = e
			j += 3
		case geom.Close:
			if open {
				s.ClosePath()
				cur = start
				open = false
			}
		}
	}
	if open {
		s.ClosePath()
	}
}

func segCount(dev float64, tol float64) int {
	n := int(math.Ceil(math.Sqrt(dev / tol)))
	if n < 1 {
		n = 1
	}
	if n > 1000 || math.IsNaN(dev) {
		n = 1000
	}
	return n
}

func flattenQuad(a, b, c geom.Point, tol float64, s LineSink) {
	dx := a.X - 2*b.X + c.X
	dy := a.Y - 2*b.Y + c.Y
	n := segCount(math.Hypot(dx, dy)/4, tol)
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		s.LineTo(u*u*a.X+2*u*t*b.X+t*t*c.X, u*u*a.Y+2*u*t*b.Y+t*t*c.Y)
	}
}

func flattenCubic(a, b, c, d geom.Point, tol float64, s LineSink) {
	d1 := math.Hypot(a.X-2*b.X+c.X, a.Y-2*b.Y+c.Y)
	d2 := math.Hypot(b.X-2*c.X+d.X, b.Y-2*c.Y+d.Y)
	n := segCount(0.75*math.Max(d1, d2), tol)
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		w0, w1, w2, w3 := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
		s.LineTo(w0*a.X+w1*b.X+w2*c.X+w3*d.X, w0*a.Y+w1*b.Y+w2*c.Y+w3*d.Y)
	}
}

func PathBounds(p *geom.Path, m geom.Matrix) geom.Rect {
	b := p.Bounds()
	return m.TransformRect(b)
}

func DeviceRect(r geom.Rect, clip image.Rectangle) image.Rectangle {
	if r.X1 < r.X0 || r.Y1 < r.Y0 || math.IsNaN(r.X0+r.Y0+r.X1+r.Y1) {
		return image.Rectangle{}
	}
	x0 := math.Floor(r.X0) - 1
	y0 := math.Floor(r.Y0) - 1
	x1 := math.Ceil(r.X1) + 1
	y1 := math.Ceil(r.Y1) + 1
	lim := float64(1 << 28)
	x0 = math.Max(math.Min(x0, lim), -lim)
	y0 = math.Max(math.Min(y0, lim), -lim)
	x1 = math.Max(math.Min(x1, lim), -lim)
	y1 = math.Max(math.Min(y1, lim), -lim)
	return image.Rect(int(x0), int(y0), int(x1), int(y1)).Intersect(clip)
}
