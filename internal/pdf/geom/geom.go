package geom

import "math"

type Point struct {
	X, Y float64
}

type Rect struct {
	X0, Y0, X1, Y1 float64
}

func (r Rect) Normalize() Rect {
	if r.X0 > r.X1 {
		r.X0, r.X1 = r.X1, r.X0
	}
	if r.Y0 > r.Y1 {
		r.Y0, r.Y1 = r.Y1, r.Y0
	}
	return r
}

func (r Rect) Width() float64  { return r.X1 - r.X0 }
func (r Rect) Height() float64 { return r.Y1 - r.Y0 }

func (r Rect) Empty() bool { return !(r.X1 > r.X0 && r.Y1 > r.Y0) }

func (r Rect) Intersect(s Rect) Rect {
	out := Rect{math.Max(r.X0, s.X0), math.Max(r.Y0, s.Y0), math.Min(r.X1, s.X1), math.Min(r.Y1, s.Y1)}
	if out.Empty() {
		return Rect{}
	}
	return out
}

func (r Rect) Union(s Rect) Rect {
	if r.Empty() {
		return s
	}
	if s.Empty() {
		return r
	}
	return Rect{math.Min(r.X0, s.X0), math.Min(r.Y0, s.Y0), math.Max(r.X1, s.X1), math.Max(r.Y1, s.Y1)}
}

func (r Rect) Contains(p Point) bool {
	return p.X >= r.X0 && p.X <= r.X1 && p.Y >= r.Y0 && p.Y <= r.Y1
}

func (r Rect) Overlaps(s Rect) bool {
	return r.X0 < s.X1 && s.X0 < r.X1 && r.Y0 < s.Y1 && s.Y0 < r.Y1
}

type Matrix [6]float64

var Identity = Matrix{1, 0, 0, 1, 0, 0}

func Translate(x, y float64) Matrix { return Matrix{1, 0, 0, 1, x, y} }
func Scale(x, y float64) Matrix     { return Matrix{x, 0, 0, y, 0, 0} }

func Rotate(deg float64) Matrix {
	s, c := math.Sincos(deg * math.Pi / 180)
	return Matrix{c, s, -s, c, 0, 0}
}

func (m Matrix) Mul(n Matrix) Matrix {
	return Matrix{
		m[0]*n[0] + m[1]*n[2],
		m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2],
		m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4],
		m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

func (m Matrix) Det() float64 { return m[0]*m[3] - m[1]*m[2] }

func (m Matrix) Invert() (Matrix, bool) {
	d := m.Det()
	if d == 0 || math.IsNaN(d) || math.IsInf(d, 0) {
		return Identity, false
	}
	return Matrix{
		m[3] / d,
		-m[1] / d,
		-m[2] / d,
		m[0] / d,
		(m[2]*m[5] - m[3]*m[4]) / d,
		(m[1]*m[4] - m[0]*m[5]) / d,
	}, true
}

func (m Matrix) Apply(p Point) Point {
	return Point{m[0]*p.X + m[2]*p.Y + m[4], m[1]*p.X + m[3]*p.Y + m[5]}
}

func (m Matrix) ApplyVector(p Point) Point {
	return Point{m[0]*p.X + m[2]*p.Y, m[1]*p.X + m[3]*p.Y}
}

func (m Matrix) TransformRect(r Rect) Rect {
	p := [4]Point{m.Apply(Point{r.X0, r.Y0}), m.Apply(Point{r.X1, r.Y0}), m.Apply(Point{r.X0, r.Y1}), m.Apply(Point{r.X1, r.Y1})}
	out := Rect{p[0].X, p[0].Y, p[0].X, p[0].Y}
	for _, q := range p[1:] {
		out.X0 = math.Min(out.X0, q.X)
		out.Y0 = math.Min(out.Y0, q.Y)
		out.X1 = math.Max(out.X1, q.X)
		out.Y1 = math.Max(out.Y1, q.Y)
	}
	return out
}

func (m Matrix) ExpansionFactor() float64 {
	return math.Sqrt(math.Abs(m.Det()))
}

func (m Matrix) MaxExpansion() float64 {
	a := math.Hypot(m[0], m[1])
	b := math.Hypot(m[2], m[3])
	return math.Max(a, b)
}

type Op uint8

const (
	MoveTo Op = iota
	LineTo
	QuadTo
	CubeTo
	Close
)

func (o Op) NumPoints() int {
	switch o {
	case MoveTo, LineTo:
		return 1
	case QuadTo:
		return 2
	case CubeTo:
		return 3
	}
	return 0
}

type Path struct {
	Ops []Op
	Pts []Point
}

func (p *Path) MoveTo(x, y float64) {
	p.Ops = append(p.Ops, MoveTo)
	p.Pts = append(p.Pts, Point{x, y})
}

func (p *Path) LineTo(x, y float64) {
	p.Ops = append(p.Ops, LineTo)
	p.Pts = append(p.Pts, Point{x, y})
}

func (p *Path) QuadTo(x1, y1, x, y float64) {
	p.Ops = append(p.Ops, QuadTo)
	p.Pts = append(p.Pts, Point{x1, y1}, Point{x, y})
}

func (p *Path) CubeTo(x1, y1, x2, y2, x, y float64) {
	p.Ops = append(p.Ops, CubeTo)
	p.Pts = append(p.Pts, Point{x1, y1}, Point{x2, y2}, Point{x, y})
}

func (p *Path) Close() {
	p.Ops = append(p.Ops, Close)
}

func (p *Path) Reset() {
	p.Ops = p.Ops[:0]
	p.Pts = p.Pts[:0]
}

func (p *Path) Empty() bool { return len(p.Ops) == 0 }

func (p *Path) Clone() *Path {
	return &Path{Ops: append([]Op(nil), p.Ops...), Pts: append([]Point(nil), p.Pts...)}
}

func (p *Path) Append(q *Path, m Matrix) {
	p.Ops = append(p.Ops, q.Ops...)
	for _, pt := range q.Pts {
		p.Pts = append(p.Pts, m.Apply(pt))
	}
}

func (p *Path) Transform(m Matrix) {
	for i, pt := range p.Pts {
		p.Pts[i] = m.Apply(pt)
	}
}

func (p *Path) Bounds() Rect {
	if len(p.Pts) == 0 {
		return Rect{}
	}
	r := Rect{p.Pts[0].X, p.Pts[0].Y, p.Pts[0].X, p.Pts[0].Y}
	for _, q := range p.Pts[1:] {
		r.X0 = math.Min(r.X0, q.X)
		r.Y0 = math.Min(r.Y0, q.Y)
		r.X1 = math.Max(r.X1, q.X)
		r.Y1 = math.Max(r.Y1, q.Y)
	}
	return r
}

func (p *Path) Walk(fn func(op Op, pts []Point)) {
	i := 0
	for _, op := range p.Ops {
		n := op.NumPoints()
		fn(op, p.Pts[i:i+n])
		i += n
	}
}

func (p *Path) IsRect() (Rect, bool) {
	if len(p.Ops) < 4 || len(p.Ops) > 6 || p.Ops[0] != MoveTo {
		return Rect{}, false
	}
	var pts []Point
	for i, op := range p.Ops {
		switch op {
		case MoveTo:
			if i != 0 {
				return Rect{}, false
			}
		case LineTo:
		case Close:
			if i != len(p.Ops)-1 {
				return Rect{}, false
			}
			continue
		default:
			return Rect{}, false
		}
		pts = append(pts, p.Pts[len(pts)])
	}
	if len(pts) == 5 {
		if pts[4] != pts[0] {
			return Rect{}, false
		}
		pts = pts[:4]
	}
	if len(pts) != 4 {
		return Rect{}, false
	}
	h := pts[0].Y == pts[1].Y && pts[1].X == pts[2].X && pts[2].Y == pts[3].Y && pts[3].X == pts[0].X
	v := pts[0].X == pts[1].X && pts[1].Y == pts[2].Y && pts[2].X == pts[3].X && pts[3].Y == pts[0].Y
	if !h && !v {
		return Rect{}, false
	}
	return Rect{pts[0].X, pts[0].Y, pts[2].X, pts[2].Y}.Normalize(), true
}
