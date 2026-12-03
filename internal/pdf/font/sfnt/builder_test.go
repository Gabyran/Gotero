package sfnt

import (
	"math"
	"testing"

	"gotero/internal/pdf/geom"
)

type wbuf struct{ b []byte }

func (w *wbuf) u8(v int)  { w.b = append(w.b, byte(v)) }
func (w *wbuf) u16(v int) { w.b = append(w.b, byte(v>>8), byte(v)) }
func (w *wbuf) u24(v int) { w.b = append(w.b, byte(v>>16), byte(v>>8), byte(v)) }
func (w *wbuf) u32(v int) { w.b = append(w.b, byte(v>>24), byte(v>>16), byte(v>>8), byte(v)) }
func (w *wbuf) bytes(p []byte) {
	w.b = append(w.b, p...)
}
func (w *wbuf) str(s string) { w.b = append(w.b, s...) }

type tbl struct {
	tag  string
	data []byte
}

func buildSFNT(version uint32, tables ...tbl) []byte {
	var w wbuf
	w.u32(int(version))
	w.u16(len(tables))
	w.u16(0)
	w.u16(0)
	w.u16(0)
	off := 12 + 16*len(tables)
	for i := len(tables) - 1; i >= 0; i-- {
		t := tables[i]
		w.str(t.tag)
		w.u32(0x12345678)
		w.u32(off + offsetOf(tables, i))
		w.u32(len(t.data))
	}
	for _, t := range tables {
		w.bytes(t.data)
		for len(w.b)%4 != 0 {
			w.u8(0)
		}
	}
	return w.b
}

func offsetOf(tables []tbl, i int) int {
	o := 0
	for _, t := range tables[:i] {
		o += (len(t.data) + 3) &^ 3
	}
	return o
}

func buildTTC(fonts ...[]byte) []byte {
	var w wbuf
	w.str("ttcf")
	w.u32(0x00010000)
	w.u32(len(fonts))
	hdr := 12 + 4*len(fonts)
	var body []byte
	offs := make([]int, len(fonts))
	for i, f := range fonts {
		offs[i] = hdr + len(body)
		n := int(f[4])<<8 | int(f[5])
		g := append([]byte(nil), f...)
		for j := 0; j < n; j++ {
			e := 12 + 16*j + 8
			o := int(g[e])<<24 | int(g[e+1])<<16 | int(g[e+2])<<8 | int(g[e+3])
			o += offs[i]
			g[e], g[e+1], g[e+2], g[e+3] = byte(o>>24), byte(o>>16), byte(o>>8), byte(o)
		}
		body = append(body, g...)
	}
	for _, o := range offs {
		w.u32(o)
	}
	w.bytes(body)
	return w.b
}

func headTable(upem, locFmt int, bbox [4]int) []byte {
	var w wbuf
	w.u32(0x00010000)
	w.u32(0x00010000)
	w.u32(0)
	w.u32(0x5F0F3CF5)
	w.u16(0)
	w.u16(upem)
	w.u32(0)
	w.u32(0)
	w.u32(0)
	w.u32(0)
	for _, v := range bbox {
		w.u16(v)
	}
	w.u16(0)
	w.u16(8)
	w.u16(2)
	w.u16(locFmt)
	w.u16(0)
	return w.b
}

func maxpTable(n int) []byte {
	var w wbuf
	w.u32(0x00005000)
	w.u16(n)
	return w.b
}

func hheaTable(asc, desc, nhm int) []byte {
	var w wbuf
	w.u32(0x00010000)
	w.u16(asc)
	w.u16(desc)
	for len(w.b) < 34 {
		w.u16(0)
	}
	w.u16(nhm)
	return w.b
}

func hmtxTable(advs []int, extraLSB int) []byte {
	var w wbuf
	for _, a := range advs {
		w.u16(a)
		w.u16(0)
	}
	for i := 0; i < extraLSB; i++ {
		w.u16(7)
	}
	return w.b
}

type os2Opts struct {
	version            int
	weight             int
	fsSelection        int
	typoAsc, typoDesc  int
	winAsc, winDesc    int
	capHeight          int
	panoseProportional int
	length             int
}

func os2Table(o os2Opts) []byte {
	b := make([]byte, 96)
	put := func(i, v int) { b[i], b[i+1] = byte(v>>8), byte(v) }
	put(0, o.version)
	put(4, o.weight)
	b[35] = byte(o.panoseProportional)
	put(62, o.fsSelection)
	put(68, o.typoAsc)
	put(70, o.typoDesc)
	put(74, o.winAsc)
	put(76, o.winDesc)
	put(88, o.capHeight)
	if o.length > 0 {
		b = b[:o.length]
	}
	return b
}

func locaGlyf(glyphs [][]byte, long bool) ([]byte, []byte) {
	var loca, glyf wbuf
	for _, g := range glyphs {
		if long {
			loca.u32(len(glyf.b))
		} else {
			loca.u16(len(glyf.b) / 2)
		}
		glyf.bytes(g)
		if len(glyf.b)%2 != 0 {
			glyf.u8(0)
		}
	}
	if long {
		loca.u32(len(glyf.b))
	} else {
		loca.u16(len(glyf.b) / 2)
	}
	return loca.b, glyf.b
}

type gp struct {
	x, y int
	on   bool
}

func on(x, y int) gp  { return gp{x, y, true} }
func off(x, y int) gp { return gp{x, y, false} }

func encodeSimple(contours ...[]gp) []byte {
	var pts []gp
	var ends []int
	for _, c := range contours {
		pts = append(pts, c...)
		ends = append(ends, len(pts)-1)
	}
	xmin, ymin, xmax, ymax := 0, 0, 0, 0
	for i, p := range pts {
		if i == 0 || p.x < xmin {
			xmin = p.x
		}
		if i == 0 || p.y < ymin {
			ymin = p.y
		}
		if i == 0 || p.x > xmax {
			xmax = p.x
		}
		if i == 0 || p.y > ymax {
			ymax = p.y
		}
	}
	var w wbuf
	w.u16(len(contours))
	w.u16(xmin)
	w.u16(ymin)
	w.u16(xmax)
	w.u16(ymax)
	for _, e := range ends {
		w.u16(e)
	}
	w.u16(2)
	w.u8(0xB0)
	w.u8(0x00)
	flags := make([]byte, len(pts))
	var xs, ys wbuf
	px, py := 0, 0
	for i, p := range pts {
		var fl byte
		if p.on {
			fl |= flagOnCurve
		}
		dx, dy := p.x-px, p.y-py
		px, py = p.x, p.y
		switch {
		case dx == 0:
			fl |= flagXSame
		case dx > -256 && dx < 256:
			fl |= flagXShort
			if dx > 0 {
				fl |= flagXSame
				xs.u8(dx)
			} else {
				xs.u8(-dx)
			}
		default:
			xs.u16(dx)
		}
		switch {
		case dy == 0:
			fl |= flagYSame
		case dy > -256 && dy < 256:
			fl |= flagYShort
			if dy > 0 {
				fl |= flagYSame
				ys.u8(dy)
			} else {
				ys.u8(-dy)
			}
		default:
			ys.u16(dy)
		}
		flags[i] = fl
	}
	for i := 0; i < len(flags); {
		j := i + 1
		for j < len(flags) && flags[j] == flags[i] && j-i <= 255 {
			j++
		}
		if j-i > 1 {
			w.u8(int(flags[i] | flagRepeat))
			w.u8(j - i - 1)
		} else {
			w.u8(int(flags[i]))
		}
		i = j
	}
	w.bytes(xs.b)
	w.bytes(ys.b)
	return w.b
}

type comp struct {
	gid    int
	a1, a2 int
	flags  int
	words  bool
	xform  []float64
}

func encodeComposite(comps ...comp) []byte {
	var w wbuf
	w.u16(0xFFFF)
	w.u16(0)
	w.u16(0)
	w.u16(0)
	w.u16(0)
	for i, c := range comps {
		fl := c.flags
		if c.words {
			fl |= argWords
		}
		switch len(c.xform) {
		case 1:
			fl |= haveScale
		case 2:
			fl |= haveXYScale
		case 4:
			fl |= have2x2
		}
		if i < len(comps)-1 {
			fl |= moreComps
		}
		w.u16(fl)
		w.u16(c.gid)
		if c.words {
			w.u16(c.a1)
			w.u16(c.a2)
		} else {
			w.u8(c.a1)
			w.u8(c.a2)
		}
		for _, v := range c.xform {
			w.u16(int(math.Round(v * 16384)))
		}
	}
	return w.b
}

type ttOpts struct {
	version  uint32
	upem     int
	long     bool
	locFmt   int
	noHead   bool
	noMaxp   bool
	numGlyph int
	extra    []tbl
}

func buildTT(glyphs [][]byte, o ttOpts) []byte {
	loca, glyf := locaGlyf(glyphs, o.long)
	var ts []tbl
	if !o.noHead {
		lf := o.locFmt
		if lf == 0 && o.long {
			lf = 1
		}
		upem := o.upem
		if upem == 0 {
			upem = 1000
		}
		ts = append(ts, tbl{"head", headTable(upem, lf, [4]int{0, 0, 0, 0})})
	}
	if !o.noMaxp {
		n := o.numGlyph
		if n == 0 {
			n = len(glyphs)
		}
		ts = append(ts, tbl{"maxp", maxpTable(n)})
	}
	ts = append(ts, tbl{"loca", loca}, tbl{"glyf", glyf})
	ts = append(ts, o.extra...)
	v := o.version
	if v == 0 {
		v = 0x00010000
	}
	return buildSFNT(v, ts...)
}

func mustParse(t testing.TB, data []byte) *Font {
	t.Helper()
	f, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return f
}

type seg struct {
	op  geom.Op
	pts []geom.Point
}

func segs(p *geom.Path) []seg {
	var out []seg
	p.Walk(func(op geom.Op, pts []geom.Point) {
		out = append(out, seg{op, append([]geom.Point(nil), pts...)})
	})
	return out
}

func M(x, y float64) seg         { return seg{geom.MoveTo, []geom.Point{{X: x, Y: y}}} }
func L(x, y float64) seg         { return seg{geom.LineTo, []geom.Point{{X: x, Y: y}}} }
func Q(cx, cy, x, y float64) seg { return seg{geom.QuadTo, []geom.Point{{X: cx, Y: cy}, {X: x, Y: y}}} }
func Z() seg                     { return seg{op: geom.Close} }

func checkPath(t *testing.T, name string, p *geom.Path, want ...seg) {
	t.Helper()
	checkSegs(t, name, segs(p), want...)
}

func checkSegs(t *testing.T, name string, got []seg, want ...seg) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %d segments %v, want %d %v", name, len(got), got, len(want), want)
	}
	for i := range got {
		if got[i].op != want[i].op || len(got[i].pts) != len(want[i].pts) {
			t.Fatalf("%s: segment %d: got %v, want %v", name, i, got[i], want[i])
		}
		for j := range got[i].pts {
			a, b := got[i].pts[j], want[i].pts[j]
			if math.Abs(a.X-b.X) > 1e-9 || math.Abs(a.Y-b.Y) > 1e-9 {
				t.Fatalf("%s: segment %d point %d: got %v, want %v (all %v)", name, i, j, a, b, got)
			}
		}
	}
}

func geomRect(x0, y0, x1, y1 float64) geom.Rect {
	return geom.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1}
}
