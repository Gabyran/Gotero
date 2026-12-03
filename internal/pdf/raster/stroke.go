package raster

import (
	"math"

	"gotero/internal/pdf/geom"
)

type Cap int

const (
	ButtCap Cap = iota
	RoundCap
	SquareCap
)

type Join int

const (
	MiterJoin Join = iota
	RoundJoin
	BevelJoin
)

type StrokeStyle struct {
	Width      float64
	Cap        Cap
	Join       Join
	MiterLimit float64
	Dash       []float64
	DashPhase  float64
	MinWidth   float64
}

type vertex struct {
	p     geom.Point
	curve bool
}

type polyline struct {
	pts    []vertex
	closed bool
}

type collector struct {
	subs []polyline
	cur  *polyline
	tol  float64
}

func (c *collector) MoveTo(x, y float64) {
	c.subs = append(c.subs, polyline{pts: []vertex{{p: geom.Point{X: x, Y: y}}}})
	c.cur = &c.subs[len(c.subs)-1]
}

func (c *collector) LineTo(x, y float64) {
	if c.cur == nil {
		c.MoveTo(x, y)
		return
	}
	c.cur.pts = append(c.cur.pts, vertex{p: geom.Point{X: x, Y: y}})
}

func (c *collector) ClosePath() {
	if c.cur != nil {
		c.cur.closed = true
	}
}

func flattenUser(p *geom.Path, tol float64) []polyline {
	c := &collector{tol: tol}
	var cur, start geom.Point
	have := false
	j := 0
	ensure := func() {
		if c.cur == nil || have == false {
			c.MoveTo(cur.X, cur.Y)
			start = cur
			have = true
		}
	}
	for _, op := range p.Ops {
		switch op {
		case geom.MoveTo:
			cur = p.Pts[j]
			start = cur
			c.MoveTo(cur.X, cur.Y)
			have = true
			j++
		case geom.LineTo:
			ensure()
			cur = p.Pts[j]
			c.LineTo(cur.X, cur.Y)
			j++
		case geom.QuadTo:
			ensure()
			n := len(c.cur.pts)
			flattenQuad(cur, p.Pts[j], p.Pts[j+1], tol, c)
			markCurve(c.cur, n)
			cur = p.Pts[j+1]
			j += 2
		case geom.CubeTo:
			ensure()
			n := len(c.cur.pts)
			flattenCubic(cur, p.Pts[j], p.Pts[j+1], p.Pts[j+2], tol, c)
			markCurve(c.cur, n)
			cur = p.Pts[j+2]
			j += 3
		case geom.Close:
			if have {
				c.ClosePath()
				cur = start
				have = false
			}
		}
	}
	return c.subs
}

func markCurve(pl *polyline, from int) {
	for i := from; i < len(pl.pts)-1; i++ {
		pl.pts[i].curve = true
	}
}

type polySink struct {
	m   geom.Matrix
	out LineSink
}

func (s *polySink) poly(pts ...geom.Point) {
	if len(pts) < 3 {
		return
	}
	area := 0.0
	for i := range pts {
		a, b := pts[i], pts[(i+1)%len(pts)]
		area += a.X*b.Y - b.X*a.Y
	}
	if s.m.Det() < 0 {
		area = -area
	}
	if area > 0 {
		for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
			pts[i], pts[j] = pts[j], pts[i]
		}
	}
	p := s.m.Apply(pts[0])
	s.out.MoveTo(p.X, p.Y)
	for _, q := range pts[1:] {
		p = s.m.Apply(q)
		s.out.LineTo(p.X, p.Y)
	}
	s.out.ClosePath()
}

func Stroke(p *geom.Path, m geom.Matrix, st StrokeStyle, tol float64, out LineSink) {
	if tol <= 0 {
		tol = 0.2
	}
	w := st.Width
	if w < 0 {
		w = -w
	}
	exp := math.Sqrt(math.Abs(m.Det()))
	if exp == 0 || math.IsNaN(exp) || math.IsInf(exp, 0) {
		return
	}
	minExp := minExpansion(m)
	if st.MinWidth > 0 && minExp > 0 && w*minExp < st.MinWidth {
		w = st.MinWidth / minExp
	}
	hw := w / 2
	utol := tol / math.Max(exp, 1e-9)
	subs := flattenUser(p, utol)
	if len(st.Dash) > 0 {
		subs = applyDash(subs, st.Dash, st.DashPhase)
	}
	sink := &polySink{m: m, out: out}
	ml := st.MiterLimit
	if ml < 1 {
		ml = 10
	}
	roundN := circleSegments(hw*exp, tol)
	for _, sp := range subs {
		strokeSub(sink, sp, hw, st.Cap, st.Join, ml, roundN)
	}
}

func minExpansion(m geom.Matrix) float64 {
	a, b, c, d := m[0], m[1], m[2], m[3]
	s1 := a*a + b*b + c*c + d*d
	det := math.Abs(a*d - b*c)
	disc := math.Sqrt(math.Max(s1*s1/4-det*det, 0))
	return math.Sqrt(math.Max(s1/2-disc, 0))
}

func circleSegments(r, tol float64) int {
	if r <= tol {
		return 4
	}
	n := int(math.Ceil(math.Pi / math.Acos(1-tol/r)))
	if n < 4 {
		n = 4
	}
	if n > 256 {
		n = 256
	}
	return n
}

func dedupe(sp polyline) polyline {
	if len(sp.pts) == 0 {
		return sp
	}
	out := sp.pts[:1:1]
	out = append([]vertex(nil), out...)
	for _, v := range sp.pts[1:] {
		l := out[len(out)-1].p
		if math.Abs(v.p.X-l.X) > 1e-9 || math.Abs(v.p.Y-l.Y) > 1e-9 {
			out = append(out, v)
		}
	}
	if sp.closed && len(out) > 2 {
		f, l := out[0].p, out[len(out)-1].p
		if math.Abs(f.X-l.X) <= 1e-9 && math.Abs(f.Y-l.Y) <= 1e-9 {
			out = out[:len(out)-1]
		}
	}
	return polyline{pts: out, closed: sp.closed}
}

func unit(a, b geom.Point) geom.Point {
	dx, dy := b.X-a.X, b.Y-a.Y
	l := math.Hypot(dx, dy)
	if l == 0 {
		return geom.Point{X: 1}
	}
	return geom.Point{X: dx / l, Y: dy / l}
}

func circle(s *polySink, c geom.Point, r float64, n int) {
	pts := make([]geom.Point, n)
	for i := range pts {
		a := 2 * math.Pi * float64(i) / float64(n)
		pts[i] = geom.Point{X: c.X + r*math.Cos(a), Y: c.Y + r*math.Sin(a)}
	}
	s.poly(pts...)
}

func strokeSub(s *polySink, sp polyline, hw float64, cp Cap, jn Join, ml float64, rn int) {
	sp = dedupe(sp)
	n := len(sp.pts)
	if n == 0 {
		return
	}
	if n == 1 {
		c := sp.pts[0].p
		switch cp {
		case RoundCap:
			circle(s, c, hw, rn)
		case SquareCap:
			s.poly(geom.Point{X: c.X - hw, Y: c.Y - hw}, geom.Point{X: c.X + hw, Y: c.Y - hw}, geom.Point{X: c.X + hw, Y: c.Y + hw}, geom.Point{X: c.X - hw, Y: c.Y + hw})
		}
		return
	}
	segs := n - 1
	if sp.closed && n > 2 {
		segs = n
	}
	for i := 0; i < segs; i++ {
		a, b := sp.pts[i].p, sp.pts[(i+1)%n].p
		d := unit(a, b)
		nx, ny := -d.Y*hw, d.X*hw
		s.poly(geom.Point{X: a.X + nx, Y: a.Y + ny}, geom.Point{X: b.X + nx, Y: b.Y + ny}, geom.Point{X: b.X - nx, Y: b.Y - ny}, geom.Point{X: a.X - nx, Y: a.Y - ny})
	}
	joinAt := func(i int) {
		prev := sp.pts[(i-1+n)%n].p
		cur := sp.pts[i]
		next := sp.pts[(i+1)%n].p
		j := jn
		if cur.curve && j == MiterJoin {
			j = BevelJoin
		}
		join(s, prev, cur.p, next, hw, j, ml, rn)
	}
	if sp.closed && n > 2 {
		for i := 0; i < n; i++ {
			joinAt(i)
		}
		return
	}
	for i := 1; i < n-1; i++ {
		joinAt(i)
	}
	capAt(s, sp.pts[0].p, unit(sp.pts[1].p, sp.pts[0].p), hw, cp, rn)
	capAt(s, sp.pts[n-1].p, unit(sp.pts[n-2].p, sp.pts[n-1].p), hw, cp, rn)
}

func capAt(s *polySink, p, d geom.Point, hw float64, cp Cap, rn int) {
	switch cp {
	case RoundCap:
		circle(s, p, hw, rn)
	case SquareCap:
		nx, ny := -d.Y*hw, d.X*hw
		e := geom.Point{X: p.X + d.X*hw, Y: p.Y + d.Y*hw}
		s.poly(geom.Point{X: p.X + nx, Y: p.Y + ny}, geom.Point{X: e.X + nx, Y: e.Y + ny}, geom.Point{X: e.X - nx, Y: e.Y - ny}, geom.Point{X: p.X - nx, Y: p.Y - ny})
	}
}

func join(s *polySink, prev, p, next geom.Point, hw float64, jn Join, ml float64, rn int) {
	d0 := unit(prev, p)
	d1 := unit(p, next)
	cross := d0.X*d1.Y - d0.Y*d1.X
	dot := d0.X*d1.X + d0.Y*d1.Y
	if math.Abs(cross) < 1e-12 && dot > 0 {
		return
	}
	if jn == RoundJoin {
		circle(s, p, hw, rn)
		return
	}
	sg := 1.0
	if cross > 0 {
		sg = -1
	}
	n0 := geom.Point{X: -d0.Y * hw * sg, Y: d0.X * hw * sg}
	n1 := geom.Point{X: -d1.Y * hw * sg, Y: d1.X * hw * sg}
	a := geom.Point{X: p.X + n0.X, Y: p.Y + n0.Y}
	b := geom.Point{X: p.X + n1.X, Y: p.Y + n1.Y}
	if jn == MiterJoin {
		c := math.Sqrt(math.Max((1+dot)/2, 0))
		if c > 1e-9 && 1/c <= ml {
			mx, my := n0.X+n1.X, n0.Y+n1.Y
			l := math.Hypot(mx, my)
			if l > 1e-12 {
				k := hw / c / l
				m := geom.Point{X: p.X + mx*k, Y: p.Y + my*k}
				s.poly(p, a, m, b)
				return
			}
		}
	}
	s.poly(p, a, b)
}

func applyDash(subs []polyline, dash []float64, phase float64) []polyline {
	total := 0.0
	for _, d := range dash {
		if d < 0 {
			return subs
		}
		total += d
	}
	if total <= 0 || math.IsNaN(total) || math.IsInf(total, 0) {
		return subs
	}
	if len(dash)%2 == 1 {
		dash = append(append([]float64(nil), dash...), dash...)
		total *= 2
	}
	var out []polyline
	for _, sp := range subs {
		sp = dedupe(sp)
		pts := sp.pts
		if len(pts) < 2 {
			if len(pts) == 1 {
				out = append(out, sp)
			}
			continue
		}
		if sp.closed {
			pts = append(append([]vertex(nil), pts...), pts[0])
		}
		var length float64
		for i := 1; i < len(pts); i++ {
			length += math.Hypot(pts[i].p.X-pts[i-1].p.X, pts[i].p.Y-pts[i-1].p.Y)
		}
		if length/total > 1e6 {
			out = append(out, sp)
			continue
		}
		ph := math.Mod(phase, total)
		if ph < 0 {
			ph += total
		}
		idx := 0
		for ph >= dash[idx] {
			ph -= dash[idx]
			idx = (idx + 1) % len(dash)
		}
		left := dash[idx] - ph
		on := idx%2 == 0
		var cur *polyline
		if on {
			out = append(out, polyline{pts: []vertex{pts[0]}})
			cur = &out[len(out)-1]
		}
		for i := 1; i < len(pts); i++ {
			a, b := pts[i-1].p, pts[i].p
			seg := math.Hypot(b.X-a.X, b.Y-a.Y)
			pos := 0.0
			for seg-pos > left {
				pos += left
				t := pos / seg
				q := geom.Point{X: a.X + (b.X-a.X)*t, Y: a.Y + (b.Y-a.Y)*t}
				if on {
					cur.pts = append(cur.pts, vertex{p: q})
					cur = nil
				} else {
					out = append(out, polyline{pts: []vertex{{p: q}}})
					cur = &out[len(out)-1]
				}
				on = !on
				idx = (idx + 1) % len(dash)
				left = dash[idx]
			}
			left -= seg - pos
			if on && cur != nil {
				cur.pts = append(cur.pts, pts[i])
			}
		}
	}
	return out
}
