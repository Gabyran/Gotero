package raster

import (
	"math"
	"sync"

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

type subRange struct {
	start  int
	end    int
	closed bool
}

type strokeScratch struct {
	subs       []subRange
	verts      []vertex
	dashSubs   []subRange
	dashVerts  []vertex
	dashBuf    []float64
	polyBuf    []geom.Point
	unitCircle []geom.Point
	unitN      int
	unitR      float64
	fc         flatCollector
}

const maxIdleStrokeVerts = 65536

var strokePool = sync.Pool{New: func() any { return &strokeScratch{} }}

func acquireStrokeScratch() *strokeScratch {
	sc, _ := strokePool.Get().(*strokeScratch)
	if sc == nil {
		return &strokeScratch{}
	}
	sc.subs = sc.subs[:0]
	sc.verts = sc.verts[:0]
	sc.dashSubs = sc.dashSubs[:0]
	sc.dashVerts = sc.dashVerts[:0]
	sc.dashBuf = sc.dashBuf[:0]
	sc.polyBuf = sc.polyBuf[:0]
	return sc
}

func releaseStrokeScratch(sc *strokeScratch) {
	if cap(sc.verts) > maxIdleStrokeVerts {
		sc.verts = nil
	}
	if cap(sc.dashVerts) > maxIdleStrokeVerts {
		sc.dashVerts = nil
	}
	if cap(sc.subs) > 4096 {
		sc.subs = nil
	}
	if cap(sc.dashSubs) > 4096 {
		sc.dashSubs = nil
	}
	strokePool.Put(sc)
}

type flatCollector struct {
	sc     *strokeScratch
	hasSub bool
}

func (c *flatCollector) MoveTo(x, y float64) {
	start := len(c.sc.verts)
	c.sc.verts = append(c.sc.verts, vertex{p: geom.Point{X: x, Y: y}})
	c.sc.subs = append(c.sc.subs, subRange{start: start, end: start + 1})
	c.hasSub = true
}

func (c *flatCollector) LineTo(x, y float64) {
	if !c.hasSub {
		c.MoveTo(x, y)
		return
	}
	c.sc.verts = append(c.sc.verts, vertex{p: geom.Point{X: x, Y: y}})
	c.sc.subs[len(c.sc.subs)-1].end = len(c.sc.verts)
}

func (c *flatCollector) ClosePath() {
	if c.hasSub {
		c.sc.subs[len(c.sc.subs)-1].closed = true
	}
}

func flattenUserInto(sc *strokeScratch, p *geom.Path, tol float64) {
	c := &sc.fc
	c.sc = sc
	c.hasSub = false
	var cur, start geom.Point
	have := false
	j := 0
	ensure := func() {
		if !c.hasSub || !have {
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
			n := len(sc.verts)
			flattenQuad(cur, p.Pts[j], p.Pts[j+1], tol, c)
			markCurveRange(sc.verts, n)
			cur = p.Pts[j+1]
			j += 2
		case geom.CubeTo:
			ensure()
			n := len(sc.verts)
			flattenCubic(cur, p.Pts[j], p.Pts[j+1], p.Pts[j+2], tol, c)
			markCurveRange(sc.verts, n)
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
}

func markCurveRange(verts []vertex, from int) {
	for i := from; i < len(verts)-1; i++ {
		verts[i].curve = true
	}
}

type polySink struct {
	m      geom.Matrix
	negDet bool
	out    LineSink
	sc     *strokeScratch
}

func (s *polySink) polySlice(pts []geom.Point) {
	n := len(pts)
	if n < 3 {
		return
	}
	area := 0.0
	for i := 0; i < n-1; i++ {
		area += pts[i].X*pts[i+1].Y - pts[i+1].X*pts[i].Y
	}
	area += pts[n-1].X*pts[0].Y - pts[0].X*pts[n-1].Y
	if s.negDet {
		area = -area
	}
	if area > 0 {
		p := s.m.Apply(pts[n-1])
		s.out.MoveTo(p.X, p.Y)
		for i := n - 2; i >= 0; i-- {
			p = s.m.Apply(pts[i])
			s.out.LineTo(p.X, p.Y)
		}
		s.out.ClosePath()
		return
	}
	p := s.m.Apply(pts[0])
	s.out.MoveTo(p.X, p.Y)
	for i := 1; i < n; i++ {
		p = s.m.Apply(pts[i])
		s.out.LineTo(p.X, p.Y)
	}
	s.out.ClosePath()
}

func (s *polySink) poly3(a, b, c geom.Point) {
	area := (a.X*b.Y - b.X*a.Y) + (b.X*c.Y - c.X*b.Y) + (c.X*a.Y - a.X*c.Y)
	if s.negDet {
		area = -area
	}
	if area > 0 {
		a, c = c, a
	}
	p := s.m.Apply(a)
	s.out.MoveTo(p.X, p.Y)
	p = s.m.Apply(b)
	s.out.LineTo(p.X, p.Y)
	p = s.m.Apply(c)
	s.out.LineTo(p.X, p.Y)
	s.out.ClosePath()
}

func (s *polySink) poly4(a, b, c, d geom.Point) {
	area := (a.X*b.Y - b.X*a.Y) + (b.X*c.Y - c.X*b.Y) + (c.X*d.Y - d.X*c.Y) + (d.X*a.Y - a.X*d.Y)
	if s.negDet {
		area = -area
	}
	if area > 0 {
		a, d = d, a
		b, c = c, b
	}
	p := s.m.Apply(a)
	s.out.MoveTo(p.X, p.Y)
	p = s.m.Apply(b)
	s.out.LineTo(p.X, p.Y)
	p = s.m.Apply(c)
	s.out.LineTo(p.X, p.Y)
	p = s.m.Apply(d)
	s.out.LineTo(p.X, p.Y)
	s.out.ClosePath()
}

func StrokeBoundsExpand(m geom.Matrix, st StrokeStyle) float64 {
	w := math.Abs(st.Width)
	minExp := minExpansion(m)
	if st.MinWidth > 0 && minExp > 0 && w*minExp < st.MinWidth {
		w = st.MinWidth / minExp
	}
	mult := 1.5
	if st.Join == MiterJoin {
		ml := st.MiterLimit
		if ml < 1 {
			ml = 10
		}
		if ml > mult {
			mult = ml
		}
	}
	return w/2*mult + 1
}

func Stroke(p *geom.Path, m geom.Matrix, st StrokeStyle, tol float64, out LineSink) {
	if tol <= 0 {
		tol = 0.2
	}
	w := st.Width
	if w < 0 {
		w = -w
	}
	det := m.Det()
	exp := math.Sqrt(math.Abs(det))
	if exp == 0 || math.IsNaN(exp) || math.IsInf(exp, 0) {
		return
	}
	minExp := minExpansion(m)
	if st.MinWidth > 0 && minExp > 0 && w*minExp < st.MinWidth {
		w = st.MinWidth / minExp
	}
	hw := w / 2
	utol := tol / math.Max(exp, 1e-9)

	sc := acquireStrokeScratch()
	defer releaseStrokeScratch(sc)

	flattenUserInto(sc, p, utol)
	subs := sc.subs
	verts := sc.verts
	if len(st.Dash) > 0 {
		if applyDashInto(sc, st.Dash, st.DashPhase) {
			subs = sc.dashSubs
			verts = sc.dashVerts
		}
	}
	sink := polySink{m: m, negDet: det < 0, out: out, sc: sc}
	ml := st.MiterLimit
	if ml < 1 {
		ml = 10
	}
	roundN := circleSegments(hw*exp, tol)
	if st.Cap == RoundCap || st.Join == RoundJoin {
		prepareCircle(sc, hw, roundN)
	}
	for _, sr := range subs {
		strokeSub(&sink, verts[sr.start:sr.end], sr.closed, hw, st.Cap, st.Join, ml, roundN)
	}
}

func minExpansion(m geom.Matrix) float64 {
	if m[1] == 0 && m[2] == 0 {
		return min(math.Abs(m[0]), math.Abs(m[3]))
	}
	a, b, c, d := m[0], m[1], m[2], m[3]
	s1 := a*a + b*b + c*c + d*d
	det := math.Abs(a*d - b*c)
	disc := math.Sqrt(max(s1*s1/4-det*det, 0))
	return math.Sqrt(max(s1/2-disc, 0))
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

func prepareCircle(sc *strokeScratch, r float64, n int) {
	if sc.unitN == n && sc.unitR == r && len(sc.unitCircle) == n {
		return
	}
	if cap(sc.unitCircle) < n {
		sc.unitCircle = make([]geom.Point, n)
	} else {
		sc.unitCircle = sc.unitCircle[:n]
	}
	step := 2 * math.Pi / float64(n)
	for i := 0; i < n; i++ {
		sn, cs := math.Sincos(step * float64(i))
		sc.unitCircle[i] = geom.Point{X: r * cs, Y: r * sn}
	}
	sc.unitN = n
	sc.unitR = r
}

func dedupeInPlace(pts []vertex, closed bool) []vertex {
	if len(pts) == 0 {
		return pts
	}
	n := 1
	for i := 1; i < len(pts); i++ {
		l := pts[n-1].p
		v := pts[i]
		if math.Abs(v.p.X-l.X) > 1e-9 || math.Abs(v.p.Y-l.Y) > 1e-9 {
			pts[n] = v
			n++
		}
	}
	if closed && n > 2 {
		f, l := pts[0].p, pts[n-1].p
		if math.Abs(f.X-l.X) <= 1e-9 && math.Abs(f.Y-l.Y) <= 1e-9 {
			n--
		}
	}
	return pts[:n]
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
	sc := s.sc
	if cap(sc.polyBuf) < n {
		sc.polyBuf = make([]geom.Point, n)
	} else {
		sc.polyBuf = sc.polyBuf[:n]
	}
	pts := sc.polyBuf
	uc := sc.unitCircle
	for i := 0; i < n; i++ {
		pts[i] = geom.Point{X: c.X + uc[i].X, Y: c.Y + uc[i].Y}
	}
	s.polySlice(pts)
}

func strokeSub(s *polySink, raw []vertex, closed bool, hw float64, cp Cap, jn Join, ml float64, rn int) {
	pts := dedupeInPlace(raw, closed)
	n := len(pts)
	if n == 0 {
		return
	}
	if n == 1 {
		c := pts[0].p
		switch cp {
		case RoundCap:
			circle(s, c, hw, rn)
		case SquareCap:
			s.poly4(
				geom.Point{X: c.X - hw, Y: c.Y - hw},
				geom.Point{X: c.X + hw, Y: c.Y - hw},
				geom.Point{X: c.X + hw, Y: c.Y + hw},
				geom.Point{X: c.X - hw, Y: c.Y + hw},
			)
		}
		return
	}
	segs := n - 1
	if closed && n > 2 {
		segs = n
	}
	for i := 0; i < segs; i++ {
		a, b := pts[i].p, pts[(i+1)%n].p
		d := unit(a, b)
		nx, ny := -d.Y*hw, d.X*hw
		s.poly4(
			geom.Point{X: a.X + nx, Y: a.Y + ny},
			geom.Point{X: b.X + nx, Y: b.Y + ny},
			geom.Point{X: b.X - nx, Y: b.Y - ny},
			geom.Point{X: a.X - nx, Y: a.Y - ny},
		)
	}
	if closed && n > 2 {
		for i := 0; i < n; i++ {
			prev := pts[(i-1+n)%n].p
			cur := pts[i]
			next := pts[(i+1)%n].p
			j := jn
			if cur.curve && j == MiterJoin {
				j = BevelJoin
			}
			join(s, prev, cur.p, next, hw, j, ml, rn)
		}
		return
	}
	for i := 1; i < n-1; i++ {
		prev := pts[i-1].p
		cur := pts[i]
		next := pts[i+1].p
		j := jn
		if cur.curve && j == MiterJoin {
			j = BevelJoin
		}
		join(s, prev, cur.p, next, hw, j, ml, rn)
	}
	capAt(s, pts[0].p, unit(pts[1].p, pts[0].p), hw, cp, rn)
	capAt(s, pts[n-1].p, unit(pts[n-2].p, pts[n-1].p), hw, cp, rn)
}

func capAt(s *polySink, p, d geom.Point, hw float64, cp Cap, rn int) {
	switch cp {
	case RoundCap:
		circle(s, p, hw, rn)
	case SquareCap:
		nx, ny := -d.Y*hw, d.X*hw
		e := geom.Point{X: p.X + d.X*hw, Y: p.Y + d.Y*hw}
		s.poly4(
			geom.Point{X: p.X + nx, Y: p.Y + ny},
			geom.Point{X: e.X + nx, Y: e.Y + ny},
			geom.Point{X: e.X - nx, Y: e.Y - ny},
			geom.Point{X: p.X - nx, Y: p.Y - ny},
		)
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
		c := math.Sqrt(max((1+dot)/2, 0))
		if c > 1e-9 && 1/c <= ml {
			mx, my := n0.X+n1.X, n0.Y+n1.Y
			l := math.Hypot(mx, my)
			if l > 1e-12 {
				k := hw / c / l
				m := geom.Point{X: p.X + mx*k, Y: p.Y + my*k}
				s.poly4(p, a, m, b)
				return
			}
		}
	}
	s.poly3(p, a, b)
}

func applyDashInto(sc *strokeScratch, dash []float64, phase float64) bool {
	total := 0.0
	for _, d := range dash {
		if d < 0 {
			return false
		}
		total += d
	}
	if total <= 0 || math.IsNaN(total) || math.IsInf(total, 0) {
		return false
	}
	if len(dash)%2 == 1 {
		sc.dashBuf = append(sc.dashBuf[:0], dash...)
		sc.dashBuf = append(sc.dashBuf, dash...)
		dash = sc.dashBuf
		total *= 2
	}
	for _, sr := range sc.subs {
		pts := dedupeInPlace(sc.verts[sr.start:sr.end], sr.closed)
		if len(pts) < 2 {
			if len(pts) == 1 {
				st := len(sc.dashVerts)
				sc.dashVerts = append(sc.dashVerts, pts[0])
				sc.dashSubs = append(sc.dashSubs, subRange{start: st, end: st + 1, closed: sr.closed})
			}
			continue
		}
		segCount := len(pts) - 1
		if sr.closed {
			segCount = len(pts)
		}
		var length float64
		for i := 0; i < segCount; i++ {
			a, b := pts[i].p, pts[(i+1)%len(pts)].p
			length += math.Hypot(b.X-a.X, b.Y-a.Y)
		}
		if length/total > 1e6 {
			st := len(sc.dashVerts)
			sc.dashVerts = append(sc.dashVerts, pts...)
			sc.dashSubs = append(sc.dashSubs, subRange{start: st, end: len(sc.dashVerts), closed: sr.closed})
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
		hasCur := false
		if on {
			st := len(sc.dashVerts)
			sc.dashVerts = append(sc.dashVerts, pts[0])
			sc.dashSubs = append(sc.dashSubs, subRange{start: st, end: st + 1})
			hasCur = true
		}
		for i := 0; i < segCount; i++ {
			a := pts[i].p
			nextV := pts[(i+1)%len(pts)]
			b := nextV.p
			seg := math.Hypot(b.X-a.X, b.Y-a.Y)
			pos := 0.0
			for seg-pos > left {
				pos += left
				t := pos / seg
				q := geom.Point{X: a.X + (b.X-a.X)*t, Y: a.Y + (b.Y-a.Y)*t}
				if on {
					sc.dashVerts = append(sc.dashVerts, vertex{p: q})
					sc.dashSubs[len(sc.dashSubs)-1].end = len(sc.dashVerts)
					hasCur = false
				} else {
					st := len(sc.dashVerts)
					sc.dashVerts = append(sc.dashVerts, vertex{p: q})
					sc.dashSubs = append(sc.dashSubs, subRange{start: st, end: st + 1})
					hasCur = true
				}
				on = !on
				idx = (idx + 1) % len(dash)
				left = dash[idx]
			}
			left -= seg - pos
			if on && hasCur {
				sc.dashVerts = append(sc.dashVerts, nextV)
				sc.dashSubs[len(sc.dashSubs)-1].end = len(sc.dashVerts)
			}
		}
	}
	return true
}
