package jbig2

const (
	opOr = iota
	opAnd
	opXor
	opXnor
	opReplace
)

type bitmap struct {
	w, h, stride int
	data         []byte
}

var emptyBitmap = &bitmap{}

func newBitmap(w, h int) *bitmap {
	stride := (w + 7) >> 3
	return &bitmap{w: w, h: h, stride: stride, data: make([]byte, stride*h)}
}

func (b *bitmap) get(x, y int) int {
	if x < 0 || y < 0 || x >= b.w || y >= b.h {
		return 0
	}
	return int(b.data[y*b.stride+x>>3]>>(7-uint(x&7))) & 1
}

func (b *bitmap) set(x, y int) {
	b.data[y*b.stride+x>>3] |= 0x80 >> uint(x&7)
}

func (b *bitmap) fillOnes() {
	for i := range b.data {
		b.data[i] = 0xff
	}
}

func srcByte(row []byte, start int) byte {
	if start < 0 {
		if start <= -8 || len(row) == 0 {
			return 0
		}
		return row[0] >> uint(-start)
	}
	i := start >> 3
	sh := uint(start & 7)
	var hi, lo byte
	if i < len(row) {
		hi = row[i]
	}
	if sh == 0 {
		return hi
	}
	if i+1 < len(row) {
		lo = row[i+1]
	}
	return hi<<sh | lo>>(8-sh)
}

func (b *bitmap) compose(src *bitmap, x, y, op int) {
	sx0, sy0 := 0, 0
	if x < 0 {
		sx0 = -x
	}
	if y < 0 {
		sy0 = -y
	}
	sx1, sy1 := src.w, src.h
	if x+sx1 > b.w {
		sx1 = b.w - x
	}
	if y+sy1 > b.h {
		sy1 = b.h - y
	}
	if sx0 >= sx1 || sy0 >= sy1 {
		return
	}
	dx0, dx1 := x+sx0, x+sx1
	b0, b1 := dx0>>3, (dx1-1)>>3
	m0 := byte(0xff >> uint(dx0&7))
	m1 := byte(0xff << uint(7-(dx1-1)&7))
	for sy := sy0; sy < sy1; sy++ {
		srow := src.data[sy*src.stride : (sy+1)*src.stride]
		drow := b.data[(y+sy)*b.stride : (y+sy+1)*b.stride]
		for bi := b0; bi <= b1; bi++ {
			m := byte(0xff)
			if bi == b0 {
				m &= m0
			}
			if bi == b1 {
				m &= m1
			}
			s := srcByte(srow, bi*8-x)
			d := drow[bi]
			switch op {
			case opAnd:
				d &= s | ^m
			case opXor:
				d ^= s & m
			case opXnor:
				d = d&^m | ^(d^s)&m
			case opReplace:
				d = d&^m | s&m
			default:
				d |= s & m
			}
			drow[bi] = d
		}
	}
}

func (st *state) crop(b *bitmap, x, y, w, h int) *bitmap {
	nb := st.alloc(w, h)
	nb.compose(b, -x, -y, opOr)
	return nb
}
