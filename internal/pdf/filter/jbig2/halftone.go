package jbig2

const maxGrid = 1 << 24

func (st *state) patternDict(s segment) {
	d := s.data
	need(d, 7)
	flags := d[0]
	mmr := flags&1 != 0
	template := int(flags>>1) & 3
	pw, ph := int(d[1]), int(d[2])
	grayMax := int64(be32(d[3:]))
	d = d[7:]
	n := grayMax + 1
	if pw == 0 || ph == 0 || n*int64(pw) > maxWidth {
		fail("invalid pattern dictionary")
	}
	coll := st.alloc(int(n)*pw, ph)
	st.try(func() {
		if mmr {
			decodeGenericMMR(d, coll, false)
			return
		}
		at := []point{{-pw, 0}, {-3, -1}, {2, -2}, {-2, -2}}
		if template != 0 {
			at = at[:1]
		}
		decodeGenericArith(newMQ(d), newGenericContexts(), coll, genericParams{template: template, at: at}, st.checkCtx)
	})
	pd := &patternDict{pats: make([]*bitmap, n)}
	for i := range pd.pats {
		pd.pats[i] = st.crop(coll, i*pw, 0, pw, ph)
	}
	st.results[s.number] = pd
}

func (st *state) halftoneRegion(s segment) {
	ri := parseRegionInfo(s.data)
	d := s.data[17:]
	need(d, 21)
	flags := d[0]
	mmr := flags&1 != 0
	template := int(flags>>1) & 3
	enableSkip := flags&8 != 0
	op := int(flags>>4) & 7
	if op > opReplace {
		op = opOr
	}
	defPixel := flags&0x80 != 0
	gw := int64(be32(d[1:]))
	gh := int64(be32(d[5:]))
	gx := int64(int32(be32(d[9:])))
	gy := int64(int32(be32(d[13:])))
	rx := int64(be16(d[17:]))
	ry := int64(be16(d[19:]))
	d = d[21:]
	_, _, _, pd, _ := st.lookup(s.refs)
	if pd == nil || len(pd.pats) == 0 {
		fail("missing pattern dictionary")
	}
	bm := st.alloc(ri.w, ri.h)
	if defPixel {
		bm.fillOnes()
	}
	st.try(func() {
		if gw > maxGrid || gh > maxGrid || gw*gh > maxGrid {
			fail("halftone grid too large")
		}
		w, h := int(gw), int(gh)
		pw, ph := int64(pd.pats[0].w), int64(pd.pats[0].h)
		var skip *bitmap
		if enableSkip {
			skip = st.alloc(w, h)
			for mg := int64(0); mg < gh; mg++ {
				for ng := int64(0); ng < gw; ng++ {
					x := (gx + mg*ry + ng*rx) >> 8
					y := (gy + mg*rx - ng*ry) >> 8
					if x+pw <= 0 || x >= int64(ri.w) || y+ph <= 0 || y >= int64(ri.h) {
						skip.set(int(ng), int(mg))
					}
				}
			}
		}
		bpp := codeLength(len(pd.pats))
		st.charge(w * h * 4)
		gray := make([]uint32, w*h)
		st.try(func() {
			st.decodeGray(d, mmr, w, h, bpp, template, skip, gray)
		})
		last := uint32(len(pd.pats) - 1)
		for mg := int64(0); mg < gh; mg++ {
			for ng := int64(0); ng < gw; ng++ {
				if skip != nil && skip.get(int(ng), int(mg)) == 1 {
					continue
				}
				x := (gx + mg*ry + ng*rx) >> 8
				y := (gy + mg*rx - ng*ry) >> 8
				if x+pw <= 0 || x >= int64(ri.w) || y+ph <= 0 || y >= int64(ri.h) {
					continue
				}
				v := gray[mg*gw+ng]
				if v > last {
					v = last
				}
				st.work(pd.pats[v])
				bm.compose(pd.pats[v], int(x), int(y), op)
			}
		}
	})
	st.store(s, ri, bm)
}

func (st *state) decodeGray(d []byte, mmr bool, w, h, bpp, template int, skip *bitmap, gray []uint32) {
	if bpp == 0 || w == 0 || h == 0 {
		return
	}
	var mq *mqDecoder
	var cx []byte
	if !mmr {
		mq = newMQ(d)
		cx = newGenericContexts()
	}
	ax := 2
	if template <= 1 {
		ax = 3
	}
	at := []point{{ax, -1}, {-3, -1}, {2, -2}, {-2, -2}}
	if template != 0 {
		at = at[:1]
	}
	off := 0
	var prev *bitmap
	for j := bpp - 1; j >= 0; j-- {
		pl := st.alloc(w, h)
		if mmr {
			if off < len(d) {
				off += decodeGenericMMR(d[off:], pl, true)
			}
		} else {
			decodeGenericArith(mq, cx, pl, genericParams{template: template, at: at, skip: skip}, st.checkCtx)
		}
		if prev != nil {
			for i := range pl.data {
				pl.data[i] ^= prev.data[i]
			}
		}
		bit := uint32(1) << uint(j)
		for y := 0; y < h; y++ {
			row := pl.data[y*pl.stride : (y+1)*pl.stride]
			for x := 0; x < w; x++ {
				if row[x>>3]&(0x80>>uint(x&7)) != 0 {
					gray[y*w+x] |= bit
				}
			}
		}
		prev = pl
	}
}
