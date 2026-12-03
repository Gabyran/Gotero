package jbig2

const (
	cornerBottomLeft = iota
	cornerTopLeft
	cornerBottomRight
	cornerTopRight
)

const maxInstances = 1 << 22

type textArith struct {
	mq                                                       *mqDecoder
	iadt, iafs, iads, iait, iari, iardw, iardh, iardx, iardy *intDecoder
	iaid                                                     *idDecoder
}

func newTextArith(mq *mqDecoder, codeLen int) *textArith {
	return &textArith{
		mq:    mq,
		iadt:  newIntDecoder(mq),
		iafs:  newIntDecoder(mq),
		iads:  newIntDecoder(mq),
		iait:  newIntDecoder(mq),
		iari:  newIntDecoder(mq),
		iardw: newIntDecoder(mq),
		iardh: newIntDecoder(mq),
		iardx: newIntDecoder(mq),
		iardy: newIntDecoder(mq),
		iaid:  newIDDecoder(mq, codeLen),
	}
}

type textHuff struct {
	r                                     *bitReader
	fs, ds, dt, rdw, rdh, rdx, rdy, rsize *huffTable
	ids                                   *huffTable
	codeLen                               int
}

type textParams struct {
	refine     bool
	numInst    int
	logStrips  int
	syms       []*bitmap
	defPixel   int
	op         int
	transposed bool
	corner     int
	dsOffset   int
	rtemplate  int
	rat        []point
}

type textCoder struct {
	h *textHuff
	a *textArith
}

func (c textCoder) dt() int {
	if c.h != nil {
		return c.h.dt.must(c.h.r)
	}
	return c.a.iadt.must()
}

func (c textCoder) fs() int {
	if c.h != nil {
		return c.h.fs.must(c.h.r)
	}
	return c.a.iafs.must()
}

func (c textCoder) ds() (int, bool) {
	if c.h != nil {
		return c.h.ds.decode(c.h.r)
	}
	return c.a.iads.decode()
}

func (c textCoder) it(logStrips int) int {
	if c.h != nil {
		return int(c.h.r.readBits(logStrips))
	}
	return c.a.iait.must()
}

func (c textCoder) id() int {
	if c.h == nil {
		return c.a.iaid.decode()
	}
	if c.h.ids != nil {
		return c.h.ids.must(c.h.r)
	}
	return int(c.h.r.readBits(c.h.codeLen))
}

func (c textCoder) ri() int {
	if c.h != nil {
		return c.h.r.readBit()
	}
	return c.a.iari.must()
}

func (st *state) decodeText(p *textParams, h *textHuff, a *textArith, grCx []byte, bm *bitmap) {
	if p.defPixel == 1 {
		bm.fillOnes()
	}
	c := textCoder{h: h, a: a}
	strips := 1 << uint(p.logStrips)
	stripT := -c.dt() * strips
	firstS := 0
	n := 0
	for n < p.numInst {
		stripT += c.dt() * strips
		firstS += c.fs()
		curS := firstS
		for {
			curT := 0
			if strips > 1 {
				curT = c.it(p.logStrips)
			}
			t := stripT + curT
			id := c.id()
			if id < 0 || id >= len(p.syms) || p.syms[id] == nil {
				fail("invalid symbol id")
			}
			ib := p.syms[id]
			if p.refine && c.ri() != 0 {
				ib = st.refineInstance(p, h, a, grCx, ib)
			}
			if !p.transposed && p.corner >= cornerBottomRight {
				curS += ib.w - 1
			} else if p.transposed && p.corner&1 == 0 {
				curS += ib.h - 1
			}
			s := curS
			var x, y int
			if !p.transposed {
				x, y = s, t
				if p.corner == cornerTopRight || p.corner == cornerBottomRight {
					x = s - ib.w + 1
				}
				if p.corner == cornerBottomLeft || p.corner == cornerBottomRight {
					y = t - ib.h + 1
				}
			} else {
				x, y = t, s
				if p.corner == cornerTopRight || p.corner == cornerBottomRight {
					x = t - ib.w + 1
				}
				if p.corner == cornerBottomLeft || p.corner == cornerBottomRight {
					y = s - ib.h + 1
				}
			}
			st.work(ib)
			bm.compose(ib, x, y, p.op)
			if !p.transposed && p.corner < cornerBottomRight {
				curS += ib.w - 1
			} else if p.transposed && p.corner&1 == 1 {
				curS += ib.h - 1
			}
			n++
			ds, ok := c.ds()
			if !ok {
				break
			}
			if n >= p.numInst {
				return
			}
			curS += ds + p.dsOffset
		}
	}
}

func (st *state) refineInstance(p *textParams, h *textHuff, a *textArith, grCx []byte, ib *bitmap) *bitmap {
	var rdw, rdh, rdx, rdy, size int
	if h != nil {
		rdw = h.rdw.must(h.r)
		rdh = h.rdh.must(h.r)
		rdx = h.rdx.must(h.r)
		rdy = h.rdy.must(h.r)
		size = h.rsize.must(h.r)
		h.r.align()
	} else {
		rdw = a.iardw.must()
		rdh = a.iardh.must()
		rdx = a.iardx.must()
		rdy = a.iardy.must()
	}
	w, ht := ib.w+rdw, ib.h+rdh
	if w < 0 || ht < 0 {
		fail("invalid refinement size")
	}
	nb := st.alloc(w, ht)
	rp := refineParams{template: p.rtemplate, ref: ib, dx: rdw>>1 + rdx, dy: rdh>>1 + rdy, at: p.rat}
	if h != nil {
		start := h.r.pos
		end := start + size
		if size < 0 || end > len(h.r.data) {
			end = len(h.r.data)
		}
		decodeRefine(newMQ(h.r.data[start:end]), grCx, nb, rp)
		h.r.pos = end
		h.r.bit = 0
	} else {
		decodeRefine(a.mq, grCx, nb, rp)
	}
	return nb
}

func codeLength(n int) int {
	l := 0
	for 1<<uint(l) < n {
		l++
	}
	return l
}

func readSymbolIDTable(r *bitReader, numSyms int) *huffTable {
	runs := make([]huffLine, 35)
	for i := range runs {
		runs[i] = huffLine{low: i, prefLen: int(r.readBits(4)), kind: lineNormal}
	}
	rt := buildTable(runs, true)
	lens := make([]huffLine, 0, numSyms)
	for len(lens) < numSyms {
		rc := rt.must(r)
		var rep, l int
		switch {
		case rc < 32:
			lens = append(lens, huffLine{low: len(lens), prefLen: rc, kind: lineNormal})
			continue
		case rc == 32:
			if len(lens) == 0 {
				fail("invalid symbol ID table")
			}
			rep = int(r.readBits(2)) + 3
			l = lens[len(lens)-1].prefLen
		case rc == 33:
			rep = int(r.readBits(3)) + 3
		case rc == 34:
			rep = int(r.readBits(7)) + 11
		default:
			fail("invalid symbol ID table")
		}
		for j := 0; j < rep && len(lens) < numSyms; j++ {
			lens = append(lens, huffLine{low: len(lens), prefLen: l, kind: lineNormal})
		}
	}
	r.align()
	return buildTable(lens, true)
}

func (st *state) textRegion(s segment) {
	ri := parseRegionInfo(s.data)
	d := s.data[17:]
	flags := be16(d)
	d = d[2:]
	huff := flags&1 != 0
	p := &textParams{
		refine:     flags&2 != 0,
		logStrips:  (flags >> 2) & 3,
		corner:     (flags >> 4) & 3,
		transposed: flags&0x40 != 0,
		op:         (flags >> 7) & 3,
		defPixel:   (flags >> 9) & 1,
		dsOffset:   int(int16(uint16(flags)<<1) >> 11),
		rtemplate:  (flags >> 15) & 1,
	}
	hflags := 0
	if huff {
		hflags = be16(d)
		d = d[2:]
	}
	if p.refine && p.rtemplate == 0 {
		p.rat, d = readAT(d, 2)
	}
	num := be32(d)
	d = d[4:]
	if num > maxInstances {
		num = maxInstances
	}
	p.numInst = int(num)
	syms, tables, _, _, _ := st.lookup(s.refs)
	p.syms = syms
	bm := st.alloc(ri.w, ri.h)
	st.try(func() {
		var h *textHuff
		var a *textArith
		grCx := newRefineContexts()
		if huff {
			h = &textHuff{r: &bitReader{data: d}}
			ti := 0
			custom := func() *huffTable {
				if ti >= len(tables) {
					fail("missing custom Huffman table")
				}
				ti++
				return tables[ti-1]
			}
			pick := func(sel int, opts ...int) *huffTable {
				if sel == 3 {
					return custom()
				}
				if sel >= len(opts) {
					fail("invalid Huffman table selection")
				}
				return standardTables[opts[sel]]
			}
			h.fs = pick(hflags&3, 6, 7)
			h.ds = pick((hflags>>2)&3, 8, 9, 10)
			h.dt = pick((hflags>>4)&3, 11, 12, 13)
			h.rdw = pick((hflags>>6)&3, 14, 15)
			h.rdh = pick((hflags>>8)&3, 14, 15)
			h.rdx = pick((hflags>>10)&3, 14, 15)
			h.rdy = pick((hflags>>12)&3, 14, 15)
			if hflags&0x4000 != 0 {
				h.rsize = custom()
			} else {
				h.rsize = standardTables[1]
			}
			h.ids = readSymbolIDTable(h.r, len(syms))
		} else {
			a = newTextArith(newMQ(d), codeLength(len(syms)))
		}
		st.decodeText(p, h, a, grCx, bm)
	})
	st.store(s, ri, bm)
}
