package cff

import "gotero/internal/pdf/geom"

func (t *interp) run1(code []byte) {
	var calls [maxDepth]frame
	depth := 0
	b, pc := code, 0
	sbx := 0.0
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
			v, npc, ok := t.number(b, pc, true)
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
		case 4:
			if len(a) >= 1 {
				t.move1(0, a[0])
			}
		case 5:
			if len(a) >= 2 {
				t.lineTo(a[0], a[1])
			}
		case 6:
			if len(a) >= 1 {
				t.lineTo(a[0], 0)
			}
		case 7:
			if len(a) >= 1 {
				t.lineTo(0, a[0])
			}
		case 8:
			if len(a) >= 6 {
				t.curveTo(a[0], a[1], a[2], a[3], a[4], a[5])
			}
		case 9:
			t.closePath()
		case 10:
			if t.sp == 0 {
				continue
			}
			sub := t.priv.subrs.get(toInt(t.pop()))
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
		case 13:
			if len(a) >= 2 {
				sbx = a[0]
				t.x, t.y = a[0], 0
				if t.setWidth(a[1]) {
					return
				}
			}
		case 14:
			return
		case 21:
			if len(a) >= 2 {
				t.move1(a[0], a[1])
			}
		case 22:
			if len(a) >= 1 {
				t.move1(a[0], 0)
			}
		case 30:
			if len(a) >= 4 {
				t.curveTo(0, a[0], a[1], a[2], a[3], 0)
			}
		case 31:
			if len(a) >= 4 {
				t.curveTo(a[0], 0, a[1], a[2], 0, a[3])
			}
		case 12:
			if pc >= len(b) {
				return
			}
			e := b[pc]
			pc++
			switch e {
			case 6:
				if len(a) >= 5 {
					t.seacArgs = [4]float64{a[1] - a[0] + sbx, a[2], a[3], a[4]}
					t.seac = true
				}
				return
			case 7:
				if len(a) >= 4 {
					sbx = a[0]
					t.x, t.y = a[0], a[1]
					if t.setWidth(a[2]) {
						return
					}
				}
			case 12:
				if len(a) >= 2 {
					r := 0.0
					if a[len(a)-1] != 0 {
						r = a[len(a)-2] / a[len(a)-1]
					}
					a[len(a)-2] = clampValue(r)
					t.sp--
				}
				continue
			case 16:
				t.otherSubr()
				continue
			case 17:
				if t.psp > 0 {
					t.psp--
					t.push(t.ps[t.psp])
				}
				continue
			case 33:
				if len(a) >= 2 {
					t.x, t.y = a[0], a[1]
				}
			}
		}
		t.sp = 0
	}
}

func (t *interp) setWidth(w float64) bool {
	if !t.gotWidth {
		t.gotWidth, t.hasWidth, t.width = true, true, w
	}
	return t.widthOnly
}

func (t *interp) move1(dx, dy float64) {
	if t.flex {
		t.x += dx
		t.y += dy
		return
	}
	t.moveTo(dx, dy)
}

func (t *interp) psPush(v float64) {
	if t.psp < len(t.ps) {
		t.ps[t.psp] = v
		t.psp++
	}
}

func (t *interp) otherSubr() {
	if t.sp < 2 {
		t.sp = 0
		return
	}
	idx := toInt(t.pop())
	n := toInt(t.pop())
	if n < 0 || n > t.sp {
		n = t.sp
	}
	args := t.stack[t.sp-n : t.sp]
	t.sp -= n
	t.psp = 0
	switch idx {
	case 0:
		if t.flex && t.nflex >= 7 {
			t.x, t.y = t.flexS.X, t.flexS.Y
			p := &t.flexP
			t.curveAbs(p[1], p[2], p[3])
			t.curveAbs(p[4], p[5], p[6])
		}
		t.flex = false
		if n >= 3 {
			t.psPush(args[2])
			t.psPush(args[1])
		} else {
			t.psPush(t.y)
			t.psPush(t.x)
		}
	case 1:
		t.flex = true
		t.nflex = 0
		t.flexS = geom.Point{X: t.x, Y: t.y}
	case 2:
		if t.flex && t.nflex < len(t.flexP) {
			t.flexP[t.nflex] = geom.Point{X: t.x, Y: t.y}
			t.nflex++
		}
	case 3:
		t.psPush(3)
	default:
		for i := len(args) - 1; i >= 0; i-- {
			t.psPush(args[i])
		}
	}
}
