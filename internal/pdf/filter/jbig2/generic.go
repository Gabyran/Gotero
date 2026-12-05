package jbig2

import "gotero/internal/pdf/filter/ccitt"

type point struct{ x, y int }

var nominalAT = [4][]point{
	{{3, -1}, {-3, -1}, {2, -2}, {-2, -2}},
	{{3, -1}},
	{{2, -1}},
	{{2, -1}},
}

var tpgdonContext = [4]int{0x9b25, 0x0795, 0x00e5, 0x0195}

func templatePoints(template int, at []point) []point {
	a := func(i int) point {
		if i < len(at) {
			return at[i]
		}
		return nominalAT[template][i]
	}
	switch template {
	case 0:
		return []point{a(3), {-1, -2}, {0, -2}, {1, -2}, a(2), a(1), {-2, -1}, {-1, -1}, {0, -1}, {1, -1}, {2, -1}, a(0), {-4, 0}, {-3, 0}, {-2, 0}, {-1, 0}}
	case 1:
		return []point{{-1, -2}, {0, -2}, {1, -2}, {2, -2}, {-2, -1}, {-1, -1}, {0, -1}, {1, -1}, {2, -1}, a(0), {-3, 0}, {-2, 0}, {-1, 0}}
	case 2:
		return []point{{-1, -2}, {0, -2}, {1, -2}, {-2, -1}, {-1, -1}, {0, -1}, {1, -1}, a(0), {-2, 0}, {-1, 0}}
	default:
		return []point{{-3, -1}, {-2, -1}, {-1, -1}, {0, -1}, {1, -1}, a(0), {-4, 0}, {-3, 0}, {-2, 0}, {-1, 0}}
	}
}

func newGenericContexts() []byte {
	return make([]byte, 1<<16)
}

type genericParams struct {
	template int
	tpgdon   bool
	at       []point
	skip     *bitmap
}

func isNominalAT(template int, at []point) bool {
	nom := nominalAT[template&3]
	for i := 0; i < len(at) && i < len(nom); i++ {
		if at[i] != nom[i] {
			return false
		}
	}
	return true
}

func decodeGenericArith(mq *mqDecoder, cx []byte, b *bitmap, p genericParams, check func()) {
	if p.skip == nil && isNominalAT(p.template, p.at) {
		switch p.template {
		case 0:
			decodeGenericT0Nominal(mq, cx, b, p.tpgdon, check)
			return
		case 1:
			decodeGenericT1Nominal(mq, cx, b, p.tpgdon, check)
			return
		case 2:
			decodeGenericT2Nominal(mq, cx, b, p.tpgdon, check)
			return
		case 3:
			decodeGenericT3Nominal(mq, cx, b, p.tpgdon, check)
			return
		}
	}
	pts := templatePoints(p.template, p.at)
	n := len(pts)
	var reuse uint32
	var fresh []int
	for i, pt := range pts {
		next := point{0, 0}
		if i+1 < n {
			next = pts[i+1]
		}
		if next.x == pt.x+1 && next.y == pt.y {
			reuse |= 1 << uint(n-1-i)
		} else {
			fresh = append(fresh, i)
		}
	}
	full := func(x, y int) uint32 {
		var c uint32
		for _, pt := range pts {
			c = c<<1 | uint32(b.get(x+pt.x, y+pt.y))
		}
		return c
	}
	ltp := 0
	sltp := tpgdonContext[p.template&3]
	for y := 0; y < b.h; y++ {
		if check != nil && y&15 == 0 {
			check()
		}
		mq.spend(b.w + 1)
		if p.tpgdon {
			ltp ^= mq.decode(cx, sltp)
			if ltp == 1 {
				if y > 0 {
					copy(b.data[y*b.stride:(y+1)*b.stride], b.data[(y-1)*b.stride:y*b.stride])
				}
				continue
			}
		}
		valid := false
		var c uint32
		for x := 0; x < b.w; x++ {
			if p.skip != nil && p.skip.get(x, y) == 1 {
				valid = false
				continue
			}
			if !valid {
				c = full(x, y)
				valid = true
			}
			bit := mq.decode(cx, int(c))
			if bit == 1 {
				b.set(x, y)
			}
			c = (c<<1 | uint32(bit)) & reuse
			for _, i := range fresh {
				pt := pts[i]
				c |= uint32(b.get(x+1+pt.x, y+pt.y)) << uint(n-1-i)
			}
		}
	}
}

func decodeGenericMMR(data []byte, b *bitmap, endOfBlock bool) int {
	if b.w == 0 || b.h == 0 {
		return 0
	}
	out, n, err := ccitt.DecodeMMR(data, b.w, b.h, endOfBlock)
	if err != nil {
		fail("invalid MMR parameters")
	}
	copy(b.data, out)
	return n
}

type refineParams struct {
	template int
	ref      *bitmap
	dx, dy   int
	tpgron   bool
	at       []point
}

func newRefineContexts() []byte {
	return make([]byte, 1<<13)
}

func decodeRefine(mq *mqDecoder, cx []byte, b *bitmap, p refineParams) {
	ref := p.ref
	at := p.at
	a1 := point{-1, -1}
	a2 := point{-1, -1}
	if len(at) > 0 {
		a1 = at[0]
	}
	if len(at) > 1 {
		a2 = at[1]
	}
	ctxAt := func(x, y int) int {
		rx, ry := x-p.dx, y-p.dy
		if p.template == 0 {
			return b.get(x-1, y) |
				b.get(x+1, y-1)<<1 |
				b.get(x, y-1)<<2 |
				b.get(x+a1.x, y+a1.y)<<3 |
				ref.get(rx+1, ry+1)<<4 |
				ref.get(rx, ry+1)<<5 |
				ref.get(rx-1, ry+1)<<6 |
				ref.get(rx+1, ry)<<7 |
				ref.get(rx, ry)<<8 |
				ref.get(rx-1, ry)<<9 |
				ref.get(rx+1, ry-1)<<10 |
				ref.get(rx, ry-1)<<11 |
				ref.get(rx+a2.x, ry+a2.y)<<12
		}
		return b.get(x-1, y) |
			b.get(x+1, y-1)<<1 |
			b.get(x, y-1)<<2 |
			b.get(x-1, y-1)<<3 |
			ref.get(rx+1, ry+1)<<4 |
			ref.get(rx, ry+1)<<5 |
			ref.get(rx+1, ry)<<6 |
			ref.get(rx, ry)<<7 |
			ref.get(rx-1, ry)<<8 |
			ref.get(rx, ry-1)<<9
	}
	sltp := 0x100
	if p.template != 0 {
		sltp = 0x80
	}
	ltp := 0
	for y := 0; y < b.h; y++ {
		mq.spend(b.w + 1)
		if p.tpgron {
			ltp ^= mq.decode(cx, sltp)
		}
		for x := 0; x < b.w; x++ {
			if ltp == 1 {
				rx, ry := x-p.dx, y-p.dy
				v := ref.get(rx, ry)
				same := true
				for j := -1; j <= 1 && same; j++ {
					for i := -1; i <= 1; i++ {
						if ref.get(rx+i, ry+j) != v {
							same = false
							break
						}
					}
				}
				if same {
					if v == 1 {
						b.set(x, y)
					}
					continue
				}
			}
			if mq.decode(cx, ctxAt(x, y)) == 1 {
				b.set(x, y)
			}
		}
	}
}
