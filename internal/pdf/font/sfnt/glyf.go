package sfnt

import (
	"math"
	"sync"

	"gotero/internal/pdf/geom"
)

const (
	maxDepth      = 16
	maxComponents = 4096
	maxPoints     = 1 << 17
	maxPooled     = 1 << 14
)

const (
	flagOnCurve  = 0x01
	flagXShort   = 0x02
	flagYShort   = 0x04
	flagRepeat   = 0x08
	flagXSame    = 0x10
	flagYSame    = 0x20
	argWords     = 0x0001
	argsXY       = 0x0002
	haveScale    = 0x0008
	moreComps    = 0x0020
	haveXYScale  = 0x0040
	have2x2      = 0x0080
	scaledOffset = 0x0800
	unscaledOff  = 0x1000
)

type gpoint struct {
	x, y float64
	on   bool
}

type glyphBuf struct {
	pts   []gpoint
	ends  []int
	flags []byte
	path  geom.Path
	comps int
	stack [maxDepth + 1]int
}

var bufPool = sync.Pool{New: func() any { return new(glyphBuf) }}

func (f *Font) glyphData(gid int) ([]byte, bool) {
	if gid < 0 || gid >= f.locaCount {
		return nil, false
	}
	start := f.locaOffset(gid)
	end := len(f.glyf)
	if gid+1 < f.locaCount {
		end = f.locaOffset(gid + 1)
	}
	if start < 0 || start >= len(f.glyf) {
		return nil, true
	}
	if end < start || end > len(f.glyf) {
		end = len(f.glyf)
	}
	return f.glyf[start:end:end], true
}

func (f *Font) GlyphPath(gid int) (*geom.Path, error) {
	if f.IsCFF() {
		return nil, ErrCFF
	}
	if f.glyf == nil {
		return nil, ErrNoGlyf
	}
	if gid < 0 || (gid >= f.numGlyphs && gid >= f.locaCount-1) {
		return nil, ErrGlyphRange
	}
	d, _ := f.glyphData(gid)
	if len(d) == 0 {
		return &geom.Path{}, nil
	}
	b := bufPool.Get().(*glyphBuf)
	b.pts, b.ends, b.comps = b.pts[:0], b.ends[:0], 0
	b.stack[0] = gid
	err := f.loadGlyph(b, d, 0)
	var p *geom.Path
	if err == nil || len(b.ends) > 0 {
		err = nil
		b.path.Reset()
		emitPath(&b.path, b.pts, b.ends)
		if b.path.Empty() {
			p = &geom.Path{}
		} else {
			p = b.path.Clone()
		}
	}
	if cap(b.pts) <= maxPooled {
		bufPool.Put(b)
	}
	return p, err
}

func (f *Font) GlyphPathScaled(gid int) (*geom.Path, error) {
	p, err := f.GlyphPath(gid)
	if err != nil {
		return p, err
	}
	s := 1 / float64(f.upem)
	for i := range p.Pts {
		p.Pts[i].X *= s
		p.Pts[i].Y *= s
	}
	return p, nil
}

func (f *Font) loadGlyph(b *glyphBuf, d []byte, depth int) error {
	if len(d) < 10 {
		return ErrMalformed
	}
	nc := i16(d, 0)
	if nc >= 0 {
		return f.loadSimple(b, d, nc)
	}
	return f.loadCompound(b, d, depth)
}

func (f *Font) loadSimple(b *glyphBuf, d []byte, nc int) error {
	if nc == 0 {
		return nil
	}
	p := 10 + 2*nc
	if p+2 > len(d) {
		return ErrMalformed
	}
	last := -1
	for i := 0; i < nc; i++ {
		last = max(last, u16(d, 10+2*i))
	}
	np := last + 1
	base := len(b.pts)
	if base+np > maxPoints {
		return ErrMalformed
	}
	p += 2 + u16(d, p)
	if p >= len(d) {
		return ErrMalformed
	}

	flags := b.flags[:0]
	for len(flags) < np && p < len(d) {
		fl := d[p]
		p++
		flags = append(flags, fl)
		if fl&flagRepeat != 0 && p < len(d) {
			r := min(int(d[p]), np-len(flags))
			p++
			for ; r > 0; r-- {
				flags = append(flags, fl)
			}
		}
	}
	b.flags = flags

	n := len(flags)
	b.pts = growPoints(b.pts, base+n)
	pts := b.pts[base:]
	x := 0
	for i, fl := range flags {
		if fl&flagXShort != 0 {
			if p >= len(d) {
				n = i
				break
			}
			if fl&flagXSame != 0 {
				x += int(d[p])
			} else {
				x -= int(d[p])
			}
			p++
		} else if fl&flagXSame == 0 {
			if p+2 > len(d) {
				n = i
				break
			}
			x += int(int16(uint16(d[p])<<8 | uint16(d[p+1])))
			p += 2
		}
		pts[i] = gpoint{x: float64(x), on: fl&flagOnCurve != 0}
	}
	y := 0
	for i, fl := range flags[:n] {
		if fl&flagYShort != 0 {
			if p >= len(d) {
				n = i
				break
			}
			if fl&flagYSame != 0 {
				y += int(d[p])
			} else {
				y -= int(d[p])
			}
			p++
		} else if fl&flagYSame == 0 {
			if p+2 > len(d) {
				n = i
				break
			}
			y += int(int16(uint16(d[p])<<8 | uint16(d[p+1])))
			p += 2
		}
		pts[i].y = float64(y)
	}

	kept := 0
	prev := -1
	for i := 0; i < nc; i++ {
		e := max(u16(d, 10+2*i), prev)
		if e >= n {
			break
		}
		b.ends = append(b.ends, base+e)
		prev = e
		kept = e + 1
	}
	b.pts = b.pts[:base+kept]
	if kept < np && len(b.ends) == 0 {
		return ErrMalformed
	}
	return nil
}

func growPoints(s []gpoint, n int) []gpoint {
	if n <= cap(s) {
		return s[:n]
	}
	t := make([]gpoint, n, max(n, 2*cap(s)))
	copy(t, s)
	return t
}

func f2dot14(v int) float64 { return float64(int16(v)) / 16384 }

func (f *Font) loadCompound(b *glyphBuf, d []byte, depth int) error {
	base := len(b.pts)
	p := 10
	for {
		if p+4 > len(d) {
			return nil
		}
		flags := u16(d, p)
		cg := u16(d, p+2)
		p += 4
		var a1, a2 int
		if flags&argWords != 0 {
			if p+4 > len(d) {
				return nil
			}
			if flags&argsXY != 0 {
				a1, a2 = i16(d, p), i16(d, p+2)
			} else {
				a1, a2 = u16(d, p), u16(d, p+2)
			}
			p += 4
		} else {
			if p+2 > len(d) {
				return nil
			}
			if flags&argsXY != 0 {
				a1, a2 = int(int8(d[p])), int(int8(d[p+1]))
			} else {
				a1, a2 = int(d[p]), int(d[p+1])
			}
			p += 2
		}
		xx, yx, xy, yy := 1.0, 0.0, 0.0, 1.0
		switch {
		case flags&haveScale != 0:
			if p+2 > len(d) {
				return nil
			}
			xx = f2dot14(u16(d, p))
			yy = xx
			p += 2
		case flags&haveXYScale != 0:
			if p+4 > len(d) {
				return nil
			}
			xx, yy = f2dot14(u16(d, p)), f2dot14(u16(d, p+2))
			p += 4
		case flags&have2x2 != 0:
			if p+8 > len(d) {
				return nil
			}
			xx, yx, xy, yy = f2dot14(u16(d, p)), f2dot14(u16(d, p+2)), f2dot14(u16(d, p+4)), f2dot14(u16(d, p+6))
			p += 8
		}

		b.comps++
		if b.comps > maxComponents {
			return nil
		}
		start, startEnds := len(b.pts), len(b.ends)
		if !f.loadComponent(b, cg, depth) {
			b.pts, b.ends = b.pts[:start], b.ends[:startEnds]
		} else {
			comp := b.pts[start:]
			if xx != 1 || yx != 0 || xy != 0 || yy != 1 {
				for i := range comp {
					x, y := comp[i].x, comp[i].y
					comp[i].x = xx*x + xy*y
					comp[i].y = yx*x + yy*y
				}
			}
			var dx, dy float64
			if flags&argsXY != 0 {
				dx, dy = float64(a1), float64(a2)
				if flags&scaledOffset != 0 && flags&unscaledOff == 0 {
					dx *= math.Hypot(xx, xy)
					dy *= math.Hypot(yy, yx)
				}
			} else if pi, ci := base+a1, start+a2; pi < start && ci < len(b.pts) {
				dx, dy = b.pts[pi].x-b.pts[ci].x, b.pts[pi].y-b.pts[ci].y
			}
			if dx != 0 || dy != 0 {
				for i := range comp {
					comp[i].x += dx
					comp[i].y += dy
				}
			}
		}
		if flags&moreComps == 0 {
			return nil
		}
	}
}

func (f *Font) loadComponent(b *glyphBuf, gid, depth int) bool {
	if depth >= maxDepth {
		return false
	}
	for _, g := range b.stack[:depth+1] {
		if g == gid {
			return false
		}
	}
	d, ok := f.glyphData(gid)
	if !ok {
		return false
	}
	if len(d) == 0 {
		return true
	}
	b.stack[depth+1] = gid
	return f.loadGlyph(b, d, depth+1) == nil
}

func emitPath(p *geom.Path, pts []gpoint, ends []int) {
	s := 0
	for _, e := range ends {
		if e < s {
			continue
		}
		c := pts[s : e+1]
		s = e + 1
		if len(c) < 2 {
			continue
		}
		emitContour(p, c)
	}
}

func emitContour(p *geom.Path, c []gpoint) {
	first, last := c[0], c[len(c)-1]
	var sx, sy float64
	rest := c
	switch {
	case first.on:
		sx, sy, rest = first.x, first.y, c[1:]
	case last.on:
		sx, sy, rest = last.x, last.y, c[:len(c)-1]
	default:
		sx, sy = (first.x+last.x)/2, (first.y+last.y)/2
	}
	p.MoveTo(sx, sy)
	var cx, cy float64
	pending := false
	for _, q := range rest {
		switch {
		case q.on && pending:
			p.QuadTo(cx, cy, q.x, q.y)
			pending = false
		case q.on:
			p.LineTo(q.x, q.y)
		case pending:
			p.QuadTo(cx, cy, (cx+q.x)/2, (cy+q.y)/2)
			cx, cy = q.x, q.y
		default:
			cx, cy, pending = q.x, q.y, true
		}
	}
	if pending {
		p.QuadTo(cx, cy, sx, sy)
	}
	p.Close()
}
