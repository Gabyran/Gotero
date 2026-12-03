package jbig2

const (
	maxNewSymbols = 1 << 24
	maxIDSymbols  = 1 << 22
	maxHeight     = 1 << 24
)

type symbolParams struct {
	huff, refagg bool
	template     int
	rtemplate    int
	at, rat      []point
	numEx        int
	numNew       int
	in           []*bitmap
	dh, dw       *huffTable
	bmsize, agg  *huffTable
}

func (st *state) symbolDict(s segment) {
	d := s.data
	flags := be16(d)
	d = d[2:]
	p := &symbolParams{
		huff:      flags&1 != 0,
		refagg:    flags&2 != 0,
		template:  (flags >> 10) & 3,
		rtemplate: (flags >> 12) & 1,
	}
	ctxUsed := flags&0x100 != 0
	ctxRetained := flags&0x200 != 0
	if !p.huff {
		n := 1
		if p.template == 0 {
			n = 4
		}
		p.at, d = readAT(d, n)
	}
	if p.refagg && p.rtemplate == 0 {
		p.rat, d = readAT(d, 2)
	}
	numEx := int64(be32(d))
	numNew := int64(be32(d[4:]))
	d = d[8:]
	if numNew > maxNewSymbols || numEx > maxNewSymbols {
		fail("too many symbols")
	}
	p.numEx, p.numNew = int(numEx), int(numNew)
	in, tables, dicts, _, _ := st.lookup(s.refs)
	p.in = in
	if p.huff {
		ti := 0
		custom := func() *huffTable {
			if ti >= len(tables) {
				fail("missing custom Huffman table")
			}
			ti++
			return tables[ti-1]
		}
		switch (flags >> 2) & 3 {
		case 0:
			p.dh = standardTables[4]
		case 1:
			p.dh = standardTables[5]
		case 3:
			p.dh = custom()
		default:
			fail("invalid Huffman table selection")
		}
		switch (flags >> 4) & 3 {
		case 0:
			p.dw = standardTables[2]
		case 1:
			p.dw = standardTables[3]
		case 3:
			p.dw = custom()
		default:
			fail("invalid Huffman table selection")
		}
		p.bmsize = standardTables[1]
		if flags&0x40 != 0 {
			p.bmsize = custom()
		}
		p.agg = standardTables[1]
		if flags&0x80 != 0 {
			p.agg = custom()
		}
	}
	var gbCx, grCx []byte
	if ctxUsed && len(dicts) > 0 {
		last := dicts[len(dicts)-1]
		if last.gbCx != nil {
			gbCx = append([]byte(nil), last.gbCx...)
		}
		if last.grCx != nil {
			grCx = append([]byte(nil), last.grCx...)
		}
	}
	if gbCx == nil {
		gbCx = newGenericContexts()
	}
	if grCx == nil {
		grCx = newRefineContexts()
	}
	dict := &symbolDict{}
	var newSyms []*bitmap
	var exported []*bitmap
	ok := st.try(func() {
		exported = st.decodeSymbols(p, d, gbCx, grCx, &newSyms)
	})
	if !ok {
		exported = append(append([]*bitmap(nil), in...), newSyms...)
		for i := len(exported) - 1; i >= 0; i-- {
			if exported[i] == nil {
				exported = append(exported[:i], exported[i+1:]...)
			}
		}
	}
	dict.syms = exported
	if ctxRetained {
		dict.gbCx = gbCx
		dict.grCx = grCx
	}
	st.results[s.number] = dict
}

func (st *state) decodeSymbols(p *symbolParams, d []byte, gbCx, grCx []byte, out *[]*bitmap) []*bitmap {
	var r *bitReader
	var mq *mqDecoder
	var iadh, iadw, iaex, iaai *intDecoder
	var ta *textArith
	total := len(p.in) + p.numNew
	codeLen := codeLength(total)
	if p.huff {
		r = &bitReader{data: d}
		if codeLen == 0 {
			codeLen = 1
		}
	} else {
		mq = newMQ(d)
		iadh = newIntDecoder(mq)
		iadw = newIntDecoder(mq)
		iaex = newIntDecoder(mq)
		iaai = newIntDecoder(mq)
		if p.refagg {
			if total > maxIDSymbols {
				fail("too many symbols")
			}
			ta = newTextArith(mq, codeLen)
		}
	}
	capHint := p.numNew
	if capHint > 4096 {
		capHint = 4096
	}
	nin := len(p.in)
	all := make([]*bitmap, nin, nin+capHint)
	copy(all, p.in)
	var widths []int
	height := 0
	for len(all)-nin < p.numNew {
		var dh int
		if p.huff {
			dh = p.dh.must(r)
		} else {
			dh = iadh.must()
		}
		height += dh
		if height < 0 || height > maxHeight {
			fail("invalid symbol height")
		}
		symWidth := 0
		totWidth := 0
		first := len(all)
		for {
			var dw int
			var ok bool
			if p.huff {
				dw, ok = p.dw.decode(r)
			} else {
				dw, ok = iadw.decode()
			}
			if !ok {
				break
			}
			if len(all)-nin >= p.numNew {
				break
			}
			symWidth += dw
			if symWidth < 0 || symWidth > maxWidth {
				fail("invalid symbol width")
			}
			totWidth += symWidth
			if totWidth > maxPixels {
				fail("symbol row too wide")
			}
			if p.huff && !p.refagg {
				widths = append(widths, symWidth)
				all = append(all, nil)
				*out = all[nin:]
				continue
			}
			var bm *bitmap
			if !p.refagg {
				bm = st.alloc(symWidth, height)
				decodeGenericArith(mq, gbCx, bm, genericParams{template: p.template, at: p.at}, st.checkCtx)
			} else {
				var ninst int
				if p.huff {
					ninst = p.agg.must(r)
				} else {
					ninst = iaai.must()
				}
				syms := all
				if ninst > 1 {
					bm = st.alloc(symWidth, height)
					tp := &textParams{
						refine:    true,
						numInst:   ninst,
						syms:      syms,
						op:        opOr,
						corner:    cornerTopLeft,
						rtemplate: p.rtemplate,
						rat:       p.rat,
					}
					var th *textHuff
					if p.huff {
						th = &textHuff{
							r:       r,
							fs:      standardTables[6],
							ds:      standardTables[8],
							dt:      standardTables[11],
							rdw:     standardTables[15],
							rdh:     standardTables[15],
							rdx:     standardTables[15],
							rdy:     standardTables[15],
							rsize:   standardTables[1],
							codeLen: codeLen,
						}
					}
					st.decodeText(tp, th, ta, grCx, bm)
				} else {
					bm = st.refineSymbol(p, r, ta, grCx, syms, codeLen, symWidth, height)
				}
			}
			all = append(all, bm)
			*out = all[nin:]
			if mq != nil {
			}
		}
		if p.huff && !p.refagg {
			st.collective(p, r, all[first:], widths, totWidth, height)
			widths = widths[:0]
		}
	}
	var exported []*bitmap
	cur := false
	zero := 0
	for i := 0; i < len(all); {
		var run int
		if p.huff {
			run = standardTables[1].must(r)
		} else {
			run = iaex.must()
		}
		if run < 0 || run > len(all)-i {
			run = len(all) - i
		}
		if run == 0 {
			zero++
			if zero > 1000 {
				fail("invalid export flags")
			}
		}
		if cur && len(exported)+run > p.numEx {
			run = p.numEx - len(exported)
			if run < 0 {
				run = 0
			}
		}
		if cur {
			for _, b := range all[i : i+run] {
				if b != nil {
					exported = append(exported, b)
				}
			}
		}
		i += run
		cur = !cur
	}
	return exported
}

func (st *state) refineSymbol(p *symbolParams, r *bitReader, ta *textArith, grCx []byte, syms []*bitmap, codeLen, w, h int) *bitmap {
	var id, rdx, rdy, size int
	if p.huff {
		id = int(r.readBits(codeLen))
		rdx = standardTables[15].must(r)
		rdy = standardTables[15].must(r)
		size = standardTables[1].must(r)
		r.align()
	} else {
		id = ta.iaid.decode()
		rdx = ta.iardx.must()
		rdy = ta.iardy.must()
	}
	if id < 0 || id >= len(syms) || syms[id] == nil {
		fail("invalid symbol id")
	}
	bm := st.alloc(w, h)
	rp := refineParams{template: p.rtemplate, ref: syms[id], dx: rdx, dy: rdy, at: p.rat}
	if p.huff {
		start := r.pos
		end := start + size
		if size < 0 || end > len(r.data) {
			end = len(r.data)
		}
		decodeRefine(newMQ(r.data[start:end]), grCx, bm, rp)
		r.pos = end
		r.bit = 0
	} else {
		decodeRefine(ta.mq, grCx, bm, rp)
	}
	return bm
}

func (st *state) collective(p *symbolParams, r *bitReader, syms []*bitmap, widths []int, totWidth, height int) {
	size := p.bmsize.must(r)
	r.align()
	coll := st.alloc(totWidth, height)
	start := r.pos
	if size == 0 {
		n := coll.stride * height
		need(r.data[start:], n)
		copy(coll.data, r.data[start:start+n])
		r.pos = start + n
	} else {
		end := start + size
		if size < 0 || end > len(r.data) {
			end = len(r.data)
		}
		decodeGenericMMR(r.data[start:end], coll, false)
		r.pos = end
	}
	x := 0
	for i := range syms {
		syms[i] = st.crop(coll, x, 0, widths[i], height)
		x += widths[i]
	}
}
