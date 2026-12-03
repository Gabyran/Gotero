package jbig2

import (
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

type mqEncoder struct {
	a, c uint32
	ct   int
	b    int
	out  []byte
}

func newMQEncoder() *mqEncoder {
	return &mqEncoder{a: 0x8000, ct: 12, b: -1}
}

func (e *mqEncoder) emit(v int) {
	if e.b >= 0 {
		e.out = append(e.out, byte(e.b))
	}
	e.b = v
}

func (e *mqEncoder) byteOut() {
	cur := e.b
	if cur < 0 {
		cur = 0
	}
	if cur == 0xff {
		e.emit(int(e.c >> 20))
		e.c &= 0xfffff
		e.ct = 7
		return
	}
	if e.c < 0x8000000 {
		e.emit(int(e.c >> 19))
		e.c &= 0x7ffff
		e.ct = 8
		return
	}
	cur++
	if e.b >= 0 {
		e.b = cur
	}
	if cur == 0xff {
		e.c &= 0x7ffffff
		e.emit(int(e.c >> 20))
		e.c &= 0xfffff
		e.ct = 7
		return
	}
	e.emit(int(e.c >> 19))
	e.c &= 0x7ffff
	e.ct = 8
}

func (e *mqEncoder) renorm() {
	for {
		e.a <<= 1
		e.c <<= 1
		e.ct--
		if e.ct == 0 {
			e.byteOut()
		}
		if e.a&0x8000 != 0 {
			break
		}
	}
}

func (e *mqEncoder) encode(cx []byte, i int, bit int) {
	s := cx[i]
	idx := s >> 1
	mps := int(s & 1)
	q := &qeTable[idx]
	e.a -= q.qe
	if bit == mps {
		if e.a&0x8000 == 0 {
			if e.a < q.qe {
				e.a = q.qe
			} else {
				e.c += q.qe
			}
			cx[i] = q.nmps<<1 | byte(mps)
			e.renorm()
		} else {
			e.c += q.qe
		}
		return
	}
	if e.a < q.qe {
		e.c += q.qe
	} else {
		e.a = q.qe
	}
	if q.sw == 1 {
		mps = 1 - mps
	}
	cx[i] = q.nlps<<1 | byte(mps)
	e.renorm()
}

func (e *mqEncoder) flush() []byte {
	t := e.c + e.a
	e.c |= 0xffff
	if e.c >= t {
		e.c -= 0x8000
	}
	e.c <<= uint(e.ct)
	e.byteOut()
	e.c <<= uint(e.ct)
	e.byteOut()
	if e.b != 0xff {
		e.emit(0xff)
	}
	e.emit(0xac)
	e.emit(-1)
	return e.out
}

func encodeInt(e *mqEncoder, cx []byte, v int, oob bool) {
	prev := 1
	put := func(b int) {
		e.encode(cx, prev, b)
		if prev < 256 {
			prev = prev<<1 | b
		} else {
			prev = (prev<<1|b)&511 | 256
		}
	}
	putBits := func(v int64, n int) {
		for i := n - 1; i >= 0; i-- {
			put(int(v>>uint(i)) & 1)
		}
	}
	if oob {
		put(1)
		put(0)
		putBits(0, 2)
		return
	}
	m := int64(v)
	if m < 0 {
		put(1)
		m = -m
	} else {
		put(0)
	}
	switch {
	case m < 4:
		put(0)
		putBits(m, 2)
	case m < 20:
		putBits(2, 2)
		putBits(m-4, 4)
	case m < 84:
		putBits(6, 3)
		putBits(m-20, 6)
	case m < 340:
		putBits(14, 4)
		putBits(m-84, 8)
	case m < 4436:
		putBits(30, 5)
		putBits(m-340, 12)
	default:
		putBits(31, 5)
		putBits(m-4436, 32)
	}
}

type testImage struct {
	w, h int
	px   []byte
}

func (m *testImage) at(x, y int) int {
	if x < 0 || y < 0 || x >= m.w || y >= m.h {
		return 0
	}
	return int(m.px[y*m.w+x])
}

func genericContext(m *testImage, x, y, template int, at []point) int {
	p := m.at
	switch template {
	case 0:
		return p(x-1, y) | p(x-2, y)<<1 | p(x-3, y)<<2 | p(x-4, y)<<3 |
			p(x+at[0].x, y+at[0].y)<<4 | p(x+2, y-1)<<5 | p(x+1, y-1)<<6 | p(x, y-1)<<7 |
			p(x-1, y-1)<<8 | p(x-2, y-1)<<9 | p(x+at[1].x, y+at[1].y)<<10 | p(x+at[2].x, y+at[2].y)<<11 |
			p(x+1, y-2)<<12 | p(x, y-2)<<13 | p(x-1, y-2)<<14 | p(x+at[3].x, y+at[3].y)<<15
	case 1:
		return p(x-1, y) | p(x-2, y)<<1 | p(x-3, y)<<2 | p(x+at[0].x, y+at[0].y)<<3 |
			p(x+2, y-1)<<4 | p(x+1, y-1)<<5 | p(x, y-1)<<6 | p(x-1, y-1)<<7 | p(x-2, y-1)<<8 |
			p(x+2, y-2)<<9 | p(x+1, y-2)<<10 | p(x, y-2)<<11 | p(x-1, y-2)<<12
	case 2:
		return p(x-1, y) | p(x-2, y)<<1 | p(x+at[0].x, y+at[0].y)<<2 | p(x+1, y-1)<<3 |
			p(x, y-1)<<4 | p(x-1, y-1)<<5 | p(x-2, y-1)<<6 | p(x+1, y-2)<<7 | p(x, y-2)<<8 | p(x-1, y-2)<<9
	default:
		return p(x-1, y) | p(x-2, y)<<1 | p(x-3, y)<<2 | p(x-4, y)<<3 | p(x+at[0].x, y+at[0].y)<<4 |
			p(x+1, y-1)<<5 | p(x, y-1)<<6 | p(x-1, y-1)<<7 | p(x-2, y-1)<<8 | p(x-3, y-1)<<9
	}
}

func encodeGeneric(m *testImage, template int, at []point, tpgdon bool) []byte {
	e := newMQEncoder()
	cx := make([]byte, 1<<16)
	sltp := []int{0x9b25, 0x0795, 0x00e5, 0x0195}[template]
	ltp := 0
	for y := 0; y < m.h; y++ {
		if tpgdon {
			same := 1
			for x := 0; x < m.w; x++ {
				if m.at(x, y) != m.at(x, y-1) {
					same = 0
					break
				}
			}
			e.encode(cx, sltp, same^ltp)
			ltp = same
			if same == 1 {
				continue
			}
		}
		for x := 0; x < m.w; x++ {
			e.encode(cx, genericContext(m, x, y, template, at), m.at(x, y))
		}
	}
	return e.flush()
}

func loadPBM(t *testing.T, name string) *testImage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return parsePBM(t, b)
}

func parsePBM(t *testing.T, b []byte) *testImage {
	t.Helper()
	var fields []string
	i := 0
	for len(fields) < 3 {
		for i < len(b) && (b[i] == ' ' || b[i] == '\n' || b[i] == '\r' || b[i] == '\t') {
			i++
		}
		if i < len(b) && b[i] == '#' {
			for i < len(b) && b[i] != '\n' {
				i++
			}
			continue
		}
		j := i
		for j < len(b) && !(b[j] == ' ' || b[j] == '\n' || b[j] == '\r' || b[j] == '\t') {
			j++
		}
		fields = append(fields, string(b[i:j]))
		i = j
	}
	i++
	if fields[0] != "P4" {
		t.Fatalf("not a P4 file: %q", fields[0])
	}
	w, _ := strconv.Atoi(fields[1])
	h, _ := strconv.Atoi(fields[2])
	m := &testImage{w: w, h: h, px: make([]byte, w*h)}
	stride := (w + 7) / 8
	data := b[i:]
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if data[y*stride+x/8]&(0x80>>uint(x%8)) != 0 {
				m.px[y*w+x] = 1
			}
		}
	}
	return m
}

func syntheticImage(w, h int, seed int64) *testImage {
	rng := rand.New(rand.NewSource(seed))
	m := &testImage{w: w, h: h, px: make([]byte, w*h)}
	for k := 0; k < 40; k++ {
		x0, y0 := rng.Intn(w), rng.Intn(h)
		x1, y1 := x0+rng.Intn(w/3+1), y0+rng.Intn(h/3+1)
		for y := y0; y < y1 && y < h; y++ {
			for x := x0; x < x1 && x < w; x++ {
				m.px[y*w+x] ^= 1
			}
		}
	}
	for k := 0; k < w*h/50; k++ {
		m.px[rng.Intn(w*h)] ^= 1
	}
	return m
}

func checkImage(t *testing.T, img []byte, w, h int, m *testImage, ox, oy int) {
	t.Helper()
	stride := (w + 7) / 8
	if len(img) != stride*h {
		t.Fatalf("image length %d, want %d", len(img), stride*h)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			black := img[y*stride+x/8]&(0x80>>uint(x%8)) == 0
			want := m.at(x-ox, y-oy) == 1
			if black != want {
				t.Fatalf("pixel (%d,%d): black=%v want %v", x, y, black, want)
			}
		}
	}
}

func be32b(v uint32) []byte {
	return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}

func makeSegment(num uint32, typ byte, refs []byte, data []byte) []byte {
	var b []byte
	b = append(b, be32b(num)...)
	b = append(b, typ, byte(len(refs)<<5))
	b = append(b, refs...)
	b = append(b, 1)
	b = append(b, be32b(uint32(len(data)))...)
	return append(b, data...)
}

func pageInfo(w, h uint32, flags byte, striping uint16) []byte {
	var b []byte
	b = append(b, be32b(w)...)
	b = append(b, be32b(h)...)
	b = append(b, be32b(0)...)
	b = append(b, be32b(0)...)
	return append(b, flags, byte(striping>>8), byte(striping))
}

func regionInfo32(w, h, x, y uint32, op byte) []byte {
	var b []byte
	for _, v := range []uint32{w, h, x, y} {
		b = append(b, be32b(v)...)
	}
	return append(b, op)
}

func atBytes(at []point) []byte {
	var b []byte
	for _, p := range at {
		b = append(b, byte(int8(p.x)), byte(int8(p.y)))
	}
	return b
}
