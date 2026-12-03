package cff

import (
	"math"

	"gotero/internal/pdf/geom"
)

const maxValue = 1 << 24

type frame struct {
	b  []byte
	pc int
}

type interp struct {
	f         *Font
	priv      *private
	p         *geom.Path
	ptLimit   int
	widthOnly bool
	ops       int
	seed      uint32

	stack [maxStack]float64
	sp    int
	trans [32]float64

	x, y     float64
	ox, oy   float64
	open     bool
	drawn    bool
	nStems   int
	gotWidth bool
	hasWidth bool
	width    float64
	err      error

	seac     bool
	seacArgs [4]float64

	ps    [maxStack]float64
	psp   int
	flex  bool
	nflex int
	flexP [7]geom.Point
	flexS geom.Point
}

func (t *interp) glyph(gid int, ox, oy float64, level int) error {
	t.priv = &t.f.fd(gid).priv
	t.sp, t.psp = 0, 0
	t.x, t.y = 0, 0
	t.ox, t.oy = ox, oy
	t.open, t.drawn = false, false
	t.nStems = 0
	t.gotWidth, t.hasWidth, t.width = false, false, 0
	t.seac = false
	t.flex, t.nflex = false, 0
	code := t.f.charStrings.get(gid)
	if t.f.csType == 1 {
		t.run1(code)
	} else {
		t.run2(code)
	}
	t.closePath()
	if t.err != nil || !t.seac || level > 0 {
		return t.err
	}
	s := t.seacArgs
	base, okb := t.f.stdGID(s[2])
	accent, oka := t.f.stdGID(s[3])
	if okb {
		if err := t.glyph(base, 0, 0, 1); err != nil {
			return err
		}
	}
	if oka {
		return t.glyph(accent, s[0], s[1], 1)
	}
	return nil
}

func (t *interp) push(v float64) {
	if t.sp < maxStack {
		t.stack[t.sp] = v
		t.sp++
	}
}

func (t *interp) pop() float64 {
	if t.sp == 0 {
		return 0
	}
	t.sp--
	return t.stack[t.sp]
}

func clampValue(v float64) float64 {
	switch {
	case v != v:
		return 0
	case v > maxValue:
		return maxValue
	case v < -maxValue:
		return -maxValue
	}
	return v
}

func (t *interp) takeWidth(extra bool) bool {
	if t.gotWidth {
		return false
	}
	t.gotWidth = true
	if extra && t.sp > 0 {
		t.hasWidth = true
		t.width = t.stack[0]
		copy(t.stack[:], t.stack[1:t.sp])
		t.sp--
	}
	return t.widthOnly
}

func (t *interp) room(n int) bool {
	if t.p == nil {
		return false
	}
	if len(t.p.Pts)+n > t.ptLimit {
		t.err = ErrLimit
		return false
	}
	return true
}

func (t *interp) closePath() {
	if !t.open {
		return
	}
	t.open = false
	if t.drawn {
		t.p.Close()
		return
	}
	t.p.Ops = t.p.Ops[:len(t.p.Ops)-1]
	t.p.Pts = t.p.Pts[:len(t.p.Pts)-1]
}

func (t *interp) moveTo(dx, dy float64) {
	t.x += dx
	t.y += dy
	if t.p == nil {
		return
	}
	t.closePath()
	if !t.room(1) {
		return
	}
	t.p.MoveTo(t.x+t.ox, t.y+t.oy)
	t.open, t.drawn = true, false
}

func (t *interp) begin(n int) bool {
	if !t.room(n + 1) {
		return false
	}
	if !t.open {
		t.p.MoveTo(t.x+t.ox, t.y+t.oy)
		t.open, t.drawn = true, false
	}
	t.drawn = true
	return true
}

func (t *interp) lineTo(dx, dy float64) {
	t.x += dx
	t.y += dy
	if t.p == nil {
		return
	}
	x0, y0 := t.x-dx, t.y-dy
	if !t.open {
		if !t.room(2) {
			return
		}
		t.p.MoveTo(x0+t.ox, y0+t.oy)
		t.open = true
	} else if !t.room(1) {
		return
	}
	t.drawn = true
	t.p.LineTo(t.x+t.ox, t.y+t.oy)
}

func (t *interp) curveTo(dxa, dya, dxb, dyb, dxc, dyc float64) {
	if t.p == nil {
		t.x += dxa + dxb + dxc
		t.y += dya + dyb + dyc
		return
	}
	if !t.begin(3) {
		return
	}
	x1, y1 := t.x+dxa, t.y+dya
	x2, y2 := x1+dxb, y1+dyb
	t.x, t.y = x2+dxc, y2+dyc
	t.p.CubeTo(x1+t.ox, y1+t.oy, x2+t.ox, y2+t.oy, t.x+t.ox, t.y+t.oy)
}

func (t *interp) curveAbs(a, b, c geom.Point) {
	t.x, t.y = c.X, c.Y
	if t.p == nil || !t.begin(3) {
		return
	}
	t.p.CubeTo(a.X+t.ox, a.Y+t.oy, b.X+t.ox, b.Y+t.oy, c.X+t.ox, c.Y+t.oy)
}

func (t *interp) number(b []byte, pc int, type1 bool) (float64, int, bool) {
	c := b[pc]
	switch {
	case c >= 32 && c <= 246:
		return float64(int(c) - 139), pc + 1, true
	case c >= 247 && c <= 250:
		if pc+2 > len(b) {
			return 0, len(b), false
		}
		return float64((int(c)-247)*256 + int(b[pc+1]) + 108), pc + 2, true
	case c >= 251 && c <= 254:
		if pc+2 > len(b) {
			return 0, len(b), false
		}
		return float64(-(int(c)-251)*256 - int(b[pc+1]) - 108), pc + 2, true
	case c == 28:
		if pc+3 > len(b) {
			return 0, len(b), false
		}
		return float64(int16(uint16(b[pc+1])<<8 | uint16(b[pc+2]))), pc + 3, true
	case c == 255:
		if pc+5 > len(b) {
			return 0, len(b), false
		}
		v := int32(uint32(b[pc+1])<<24 | uint32(b[pc+2])<<16 | uint32(b[pc+3])<<8 | uint32(b[pc+4]))
		if type1 {
			return float64(v), pc + 5, true
		}
		return float64(v) / 65536, pc + 5, true
	}
	return 0, pc, false
}

func (t *interp) random() float64 {
	t.seed = t.seed*1103515245 + 12345
	return float64((t.seed>>16)&0x7fff+1) / 32768
}

func (t *interp) run2(code []byte) {
	var calls [maxDepth]frame
	depth := 0
	b, pc := code, 0
	for {
		if t.err != nil {
			return
		}
		if pc >= len(b) {
			if depth == 0 {
				return
			}
			depth--
			b, pc = calls[depth].b, calls[depth].pc
			continue
		}
		t.ops++
		if t.ops > maxOps {
			t.err = ErrLimit
			return
		}
		c := b[pc]
		if c >= 32 || c == 28 {
			v, npc, ok := t.number(b, pc, false)
			if !ok {
				return
			}
			t.push(v)
			pc = npc
			continue
		}
		pc++
		a := t.stack[:t.sp]
		switch c {
		case 1, 3, 18, 23:
			if t.takeWidth(t.sp%2 == 1) {
				return
			}
			t.nStems += t.sp / 2
		case 19, 20:
			if t.takeWidth(t.sp%2 == 1) {
				return
			}
			t.nStems += t.sp / 2
			pc += (t.nStems + 7) / 8
		case 21:
			if t.takeWidth(t.sp > 2) {
				return
			}
			a = t.stack[:t.sp]
			if len(a) >= 2 {
				t.moveTo(a[0], a[1])
			}
		case 22:
			if t.takeWidth(t.sp > 1) {
				return
			}
			if t.sp >= 1 {
				t.moveTo(t.stack[0], 0)
			}
		case 4:
			if t.takeWidth(t.sp > 1) {
				return
			}
			if t.sp >= 1 {
				t.moveTo(0, t.stack[0])
			}
		case 5:
			for i := 0; i+1 < len(a); i += 2 {
				t.lineTo(a[i], a[i+1])
			}
		case 6, 7:
			h := c == 6
			for _, v := range a {
				if h {
					t.lineTo(v, 0)
				} else {
					t.lineTo(0, v)
				}
				h = !h
			}
		case 8:
			for i := 0; i+5 < len(a); i += 6 {
				t.curveTo(a[i], a[i+1], a[i+2], a[i+3], a[i+4], a[i+5])
			}
		case 24:
			i := 0
			for ; len(a)-i >= 8; i += 6 {
				t.curveTo(a[i], a[i+1], a[i+2], a[i+3], a[i+4], a[i+5])
			}
			if len(a)-i >= 2 {
				t.lineTo(a[i], a[i+1])
			}
		case 25:
			i := 0
			for ; len(a)-i >= 8; i += 2 {
				t.lineTo(a[i], a[i+1])
			}
			if len(a)-i >= 6 {
				t.curveTo(a[i], a[i+1], a[i+2], a[i+3], a[i+4], a[i+5])
			}
		case 26:
			i, d := 0, 0.0
			if len(a)%2 == 1 {
				d, i = a[0], 1
			}
			for ; i+3 < len(a); i += 4 {
				t.curveTo(d, a[i], a[i+1], a[i+2], 0, a[i+3])
				d = 0
			}
		case 27:
			i, d := 0, 0.0
			if len(a)%2 == 1 {
				d, i = a[0], 1
			}
			for ; i+3 < len(a); i += 4 {
				t.curveTo(a[i], d, a[i+1], a[i+2], a[i+3], 0)
				d = 0
			}
		case 30, 31:
			h := c == 31
			for i := 0; i+3 < len(a); i += 4 {
				var e float64
				if len(a)-i == 5 {
					e = a[i+4]
				}
				if h {
					t.curveTo(a[i], 0, a[i+1], a[i+2], e, a[i+3])
				} else {
					t.curveTo(0, a[i], a[i+1], a[i+2], a[i+3], e)
				}
				h = !h
			}
		case 10, 29:
			if t.sp == 0 {
				continue
			}
			t.sp--
			n := toInt(t.stack[t.sp])
			var sub []byte
			if c == 10 {
				sub = t.priv.subrs.get(n + t.priv.bias)
			} else {
				sub = t.f.gsubrs.get(n + t.f.gbias)
			}
			if sub == nil {
				continue
			}
			if depth >= maxDepth {
				t.err = ErrLimit
				return
			}
			calls[depth] = frame{b, pc}
			depth++
			b, pc = sub, 0
			continue
		case 11:
			if depth > 0 {
				depth--
				b, pc = calls[depth].b, calls[depth].pc
			}
			continue
		case 14:
			if t.takeWidth(t.sp == 1 || t.sp == 5) {
				return
			}
			if t.sp >= 4 {
				copy(t.seacArgs[:], t.stack[t.sp-4:t.sp])
				t.seac = true
			}
			return
		case 12:
			if pc >= len(b) {
				return
			}
			e := b[pc]
			pc++
			if t.escape2(e) {
				continue
			}
		}
		t.sp = 0
	}
}

func (t *interp) escape2(e byte) bool {
	a := t.stack[:t.sp]
	n := len(a)
	switch e {
	case 3, 4, 10, 11, 12, 15, 24:
		if n < 2 {
			t.sp = 0
			return true
		}
		x, y := a[n-2], a[n-1]
		var r float64
		switch e {
		case 3:
			r = b2f(x != 0 && y != 0)
		case 4:
			r = b2f(x != 0 || y != 0)
		case 10:
			r = x + y
		case 11:
			r = x - y
		case 12:
			if y != 0 {
				r = x / y
			}
		case 15:
			r = b2f(x == y)
		case 24:
			r = x * y
		}
		a[n-2] = clampValue(r)
		t.sp--
		return true
	case 5, 9, 14, 26:
		if n < 1 {
			return true
		}
		x := a[n-1]
		switch e {
		case 5:
			x = b2f(x == 0)
		case 9:
			x = math.Abs(x)
		case 14:
			x = -x
		case 26:
			if x > 0 {
				x = math.Sqrt(x)
			} else {
				x = 0
			}
		}
		a[n-1] = x
		return true
	case 18:
		t.pop()
		return true
	case 20:
		if n < 2 {
			t.sp = 0
			return true
		}
		if i := toInt(a[n-1]); i >= 0 && i < len(t.trans) {
			t.trans[i] = a[n-2]
		}
		t.sp -= 2
		return true
	case 21:
		if n < 1 {
			return true
		}
		v := 0.0
		if i := toInt(a[n-1]); i >= 0 && i < len(t.trans) {
			v = t.trans[i]
		}
		a[n-1] = v
		return true
	case 22:
		if n < 4 {
			t.sp = 0
			return true
		}
		if a[n-2] > a[n-1] {
			a[n-4] = a[n-3]
		}
		t.sp -= 3
		return true
	case 23:
		t.push(t.random())
		return true
	case 27:
		if n >= 1 {
			t.push(a[n-1])
		}
		return true
	case 28:
		if n >= 2 {
			a[n-2], a[n-1] = a[n-1], a[n-2]
		}
		return true
	case 29:
		if n < 1 {
			return true
		}
		i := toInt(a[n-1])
		if i < 0 {
			i = 0
		}
		v := 0.0
		if j := n - 2 - i; j >= 0 {
			v = a[j]
		}
		a[n-1] = v
		return true
	case 30:
		if n < 2 {
			t.sp = 0
			return true
		}
		cnt, j := toInt(a[n-2]), toInt(a[n-1])
		t.sp -= 2
		if cnt <= 0 || cnt > t.sp {
			return true
		}
		roll(t.stack[t.sp-cnt:t.sp], j)
		return true
	case 34:
		if n >= 7 {
			t.curveTo(a[0], 0, a[1], a[2], a[3], 0)
			t.curveTo(a[4], 0, a[5], -a[2], a[6], 0)
		}
	case 35:
		if n >= 12 {
			t.curveTo(a[0], a[1], a[2], a[3], a[4], a[5])
			t.curveTo(a[6], a[7], a[8], a[9], a[10], a[11])
		}
	case 36:
		if n >= 9 {
			t.curveTo(a[0], a[1], a[2], a[3], a[4], 0)
			t.curveTo(a[5], 0, a[6], a[7], a[8], -(a[1] + a[3] + a[7]))
		}
	case 37:
		if n >= 11 {
			dx := a[0] + a[2] + a[4] + a[6] + a[8]
			dy := a[1] + a[3] + a[5] + a[7] + a[9]
			t.curveTo(a[0], a[1], a[2], a[3], a[4], a[5])
			if math.Abs(dx) > math.Abs(dy) {
				t.curveTo(a[6], a[7], a[8], a[9], a[10], -dy)
			} else {
				t.curveTo(a[6], a[7], a[8], a[9], -dx, a[10])
			}
		}
	}
	return false
}

func roll(s []float64, j int) {
	n := len(s)
	j %= n
	if j < 0 {
		j += n
	}
	if j == 0 {
		return
	}
	reverse(s)
	reverse(s[:j])
	reverse(s[j:])
}

func reverse(s []float64) {
	for i, k := 0, len(s)-1; i < k; i, k = i+1, k-1 {
		s[i], s[k] = s[k], s[i]
	}
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
