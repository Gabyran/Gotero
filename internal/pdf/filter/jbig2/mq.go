package jbig2

type qeEntry struct {
	qe         uint32
	nmps, nlps uint8
	sw         uint8
}

var qeTable = [47]qeEntry{
	{0x5601, 1, 1, 1}, {0x3401, 2, 6, 0}, {0x1801, 3, 9, 0}, {0x0ac1, 4, 12, 0},
	{0x0521, 5, 29, 0}, {0x0221, 38, 33, 0}, {0x5601, 7, 6, 1}, {0x5401, 8, 14, 0},
	{0x4801, 9, 14, 0}, {0x3801, 10, 14, 0}, {0x3001, 11, 17, 0}, {0x2401, 12, 18, 0},
	{0x1c01, 13, 20, 0}, {0x1601, 29, 21, 0}, {0x5601, 15, 14, 1}, {0x5401, 16, 14, 0},
	{0x5101, 17, 15, 0}, {0x4801, 18, 16, 0}, {0x3801, 19, 17, 0}, {0x3401, 20, 18, 0},
	{0x3001, 21, 19, 0}, {0x2801, 22, 19, 0}, {0x2401, 23, 20, 0}, {0x2201, 24, 21, 0},
	{0x1c01, 25, 22, 0}, {0x1801, 26, 23, 0}, {0x1601, 27, 24, 0}, {0x1401, 28, 25, 0},
	{0x1201, 29, 26, 0}, {0x1101, 30, 27, 0}, {0x0ac1, 31, 28, 0}, {0x09c1, 32, 29, 0},
	{0x08a1, 33, 30, 0}, {0x0521, 34, 31, 0}, {0x0441, 35, 32, 0}, {0x02a1, 36, 33, 0},
	{0x0221, 37, 34, 0}, {0x0141, 38, 35, 0}, {0x0111, 39, 36, 0}, {0x0085, 40, 37, 0},
	{0x0049, 41, 38, 0}, {0x0025, 42, 39, 0}, {0x0015, 43, 40, 0}, {0x0009, 44, 41, 0},
	{0x0005, 45, 42, 0}, {0x0001, 45, 43, 0}, {0x5601, 46, 46, 0},
}

const (
	maxOverrun  = 1 << 16
	maxPastWork = 1 << 25
)

type mqDecoder struct {
	data []byte
	bp   int
	c    uint32
	a    uint32
	ct   int
	over int
	past int
}

func newMQ(data []byte) *mqDecoder {
	d := &mqDecoder{data: data}
	d.c = uint32(d.byteAt(0)) << 16
	d.byteIn()
	d.c <<= 7
	d.ct -= 7
	d.a = 0x8000
	return d
}

func (d *mqDecoder) byteAt(i int) byte {
	if i < len(d.data) {
		return d.data[i]
	}
	return 0xff
}

func (d *mqDecoder) byteIn() {
	b := d.byteAt(d.bp)
	if b == 0xff {
		b1 := d.byteAt(d.bp + 1)
		if b1 > 0x8f {
			d.c += 0xff00
			d.ct = 8
			d.over++
			if d.over > maxOverrun {
				fail("arithmetic data exhausted")
			}
		} else {
			d.bp++
			d.c += uint32(b1) << 9
			d.ct = 7
		}
	} else {
		d.bp++
		if d.bp >= len(d.data) {
			d.over++
		}
		d.c += uint32(d.byteAt(d.bp)) << 8
		d.ct = 8
	}
}

func (d *mqDecoder) spend(n int) {
	if d.over > 0 {
		d.past += n
		if d.past > maxPastWork {
			fail("arithmetic data exhausted")
		}
	}
}

func (d *mqDecoder) decode(cx []byte, i int) int {
	s := cx[i]
	idx := s >> 1
	mps := int(s & 1)
	e := &qeTable[idx]
	qe := e.qe
	a := d.a - qe
	var bit int
	if d.c>>16 < qe {
		if a < qe {
			bit = mps
			idx = e.nmps
		} else {
			bit = 1 ^ mps
			if e.sw == 1 {
				mps = bit
			}
			idx = e.nlps
		}
		a = qe
	} else {
		d.c -= qe << 16
		if a&0x8000 != 0 {
			d.a = a
			return mps
		}
		if a < qe {
			bit = 1 ^ mps
			if e.sw == 1 {
				mps = bit
			}
			idx = e.nlps
		} else {
			bit = mps
			idx = e.nmps
		}
	}
	for {
		if d.ct == 0 {
			d.byteIn()
		}
		a <<= 1
		d.c <<= 1
		d.ct--
		if a&0x8000 != 0 {
			break
		}
	}
	d.a = a
	cx[i] = idx<<1 | byte(mps)
	return bit
}

type intDecoder struct {
	mq *mqDecoder
	cx []byte
}

func newIntDecoder(mq *mqDecoder) *intDecoder {
	return &intDecoder{mq: mq, cx: make([]byte, 512)}
}

func (n *intDecoder) bits(prev *int, count int) int64 {
	var v int64
	for i := 0; i < count; i++ {
		b := n.mq.decode(n.cx, *prev)
		if *prev < 256 {
			*prev = *prev<<1 | b
		} else {
			*prev = (*prev<<1|b)&511 | 256
		}
		v = v<<1 | int64(b)
	}
	return v
}

func (n *intDecoder) decode() (int, bool) {
	prev := 1
	sign := n.bits(&prev, 1)
	var v int64
	switch {
	case n.bits(&prev, 1) == 0:
		v = n.bits(&prev, 2)
	case n.bits(&prev, 1) == 0:
		v = n.bits(&prev, 4) + 4
	case n.bits(&prev, 1) == 0:
		v = n.bits(&prev, 6) + 20
	case n.bits(&prev, 1) == 0:
		v = n.bits(&prev, 8) + 84
	case n.bits(&prev, 1) == 0:
		v = n.bits(&prev, 12) + 340
	default:
		v = n.bits(&prev, 32) + 4436
	}
	if sign == 1 {
		if v == 0 {
			return 0, false
		}
		v = -v
	}
	if v > 1<<31-1 || v < -1<<31 {
		fail("integer out of range")
	}
	return int(v), true
}

func (n *intDecoder) must() int {
	v, ok := n.decode()
	if !ok {
		fail("unexpected OOB")
	}
	return v
}

type idDecoder struct {
	mq     *mqDecoder
	cx     []byte
	length int
}

func newIDDecoder(mq *mqDecoder, length int) *idDecoder {
	if length > 24 {
		fail("symbol code length too large")
	}
	return &idDecoder{mq: mq, cx: make([]byte, 1<<uint(length+1)), length: length}
}

func (n *idDecoder) decode() int {
	prev := 1
	for i := 0; i < n.length; i++ {
		prev = prev<<1 | n.mq.decode(n.cx, prev)
	}
	return prev - 1<<uint(n.length)
}
