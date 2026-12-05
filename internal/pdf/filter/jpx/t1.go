package jpx

import "math/bits"

var mqTable = [47][4]uint32{
	{0x5601, 1, 1, 1}, {0x3401, 2, 6, 0}, {0x1801, 3, 9, 0}, {0x0AC1, 4, 12, 0},
	{0x0521, 5, 29, 0}, {0x0221, 38, 33, 0}, {0x5601, 7, 6, 1}, {0x5401, 8, 14, 0},
	{0x4801, 9, 14, 0}, {0x3801, 10, 14, 0}, {0x3001, 11, 17, 0}, {0x2401, 12, 18, 0},
	{0x1C01, 13, 20, 0}, {0x1601, 29, 21, 0}, {0x5601, 15, 14, 1}, {0x5401, 16, 14, 0},
	{0x5101, 17, 15, 0}, {0x4801, 18, 16, 0}, {0x3801, 19, 17, 0}, {0x3401, 20, 18, 0},
	{0x3001, 21, 19, 0}, {0x2801, 22, 19, 0}, {0x2401, 23, 20, 0}, {0x2201, 24, 21, 0},
	{0x1C01, 25, 22, 0}, {0x1801, 26, 23, 0}, {0x1601, 27, 24, 0}, {0x1401, 28, 25, 0},
	{0x1201, 29, 26, 0}, {0x1101, 30, 27, 0}, {0x0AC1, 31, 28, 0}, {0x09C1, 32, 29, 0},
	{0x08A1, 33, 30, 0}, {0x0521, 34, 31, 0}, {0x0441, 35, 32, 0}, {0x02A1, 36, 33, 0},
	{0x0221, 37, 34, 0}, {0x0141, 38, 35, 0}, {0x0111, 39, 36, 0}, {0x0085, 40, 37, 0},
	{0x0049, 41, 38, 0}, {0x0025, 42, 39, 0}, {0x0015, 43, 40, 0}, {0x0009, 44, 41, 0},
	{0x0005, 45, 42, 0}, {0x0001, 45, 43, 0}, {0x5601, 46, 46, 0},
}

var (
	mqQe   [94]uint32
	mqNMPS [94]uint8
	mqNLPS [94]uint8
	zcLUT  [3][256]uint8
	scLUT  [256]uint8
)

const (
	fNW     = 1 << 0
	fN      = 1 << 1
	fNE     = 1 << 2
	fW      = 1 << 3
	fE      = 1 << 4
	fSW     = 1 << 5
	fS      = 1 << 6
	fSE     = 1 << 7
	fNNeg   = 1 << 8
	fSNeg   = 1 << 9
	fWNeg   = 1 << 10
	fENeg   = 1 << 11
	fSig    = 1 << 12
	fVisit  = 1 << 13
	fRefine = 1 << 14
	fNeg    = 1 << 15
	fNb     = 0xFF
	vscMask = fSW | fS | fSE | fSNeg

	ctxRL  = 17
	ctxUNI = 18
)

var orientOf = [4]int{0, 1, 0, 2}

func init() {
	for s := 0; s < 47; s++ {
		for mps := uint32(0); mps < 2; mps++ {
			i := s*2 + int(mps)
			mqQe[i] = mqTable[s][0]
			mqNMPS[i] = uint8(mqTable[s][1]*2 + mps)
			sw := mps
			if mqTable[s][3] == 1 {
				sw = 1 - mps
			}
			mqNLPS[i] = uint8(mqTable[s][2]*2 + sw)
		}
	}
	for f := 0; f < 256; f++ {
		h := (f>>3)&1 + (f>>4)&1
		v := (f>>1)&1 + (f>>6)&1
		d := f&1 + (f>>2)&1 + (f>>5)&1 + (f>>7)&1
		zcLUT[0][f] = zcHV(h, v, d)
		zcLUT[1][f] = zcHV(v, h, d)
		zcLUT[2][f] = zcDiag(h+v, d)
	}
	for i := 0; i < 256; i++ {
		contrib := func(sig, neg int) int {
			if sig == 0 {
				return 0
			}
			if neg != 0 {
				return -1
			}
			return 1
		}
		vc := contrib(i&1, (i>>4)&1) + contrib((i>>1)&1, (i>>5)&1)
		hc := contrib((i>>2)&1, (i>>6)&1) + contrib((i>>3)&1, (i>>7)&1)
		hc = max(-1, min(1, hc))
		vc = max(-1, min(1, vc))
		var ctx, xr int
		switch {
		case hc == 1 && vc == 1:
			ctx = 13
		case hc == 1 && vc == 0:
			ctx = 12
		case hc == 1 && vc == -1:
			ctx = 11
		case hc == 0 && vc == 1:
			ctx = 10
		case hc == 0 && vc == 0:
			ctx = 9
		case hc == 0 && vc == -1:
			ctx, xr = 10, 1
		case hc == -1 && vc == 1:
			ctx, xr = 11, 1
		case hc == -1 && vc == 0:
			ctx, xr = 12, 1
		default:
			ctx, xr = 13, 1
		}
		scLUT[i] = uint8(ctx<<1 | xr)
	}
}

func zcHV(h, v, d int) uint8 {
	switch {
	case h == 2:
		return 8
	case h == 1:
		if v >= 1 {
			return 7
		}
		if d >= 1 {
			return 6
		}
		return 5
	case v == 2:
		return 4
	case v == 1:
		return 3
	case d >= 2:
		return 2
	case d == 1:
		return 1
	}
	return 0
}

func zcDiag(hv, d int) uint8 {
	switch {
	case d >= 3:
		return 8
	case d == 2:
		if hv >= 1 {
			return 7
		}
		return 6
	case d == 1:
		if hv >= 2 {
			return 5
		}
		if hv == 1 {
			return 4
		}
		return 3
	case hv >= 2:
		return 2
	case hv == 1:
		return 1
	}
	return 0
}

func signCtx(nb uint32) uint8 {
	return scLUT[(nb>>1)&1|(nb>>5)&2|(nb>>1)&4|(nb>>1)&8|(nb>>4)&0xF0]
}

type mqDec struct {
	data []byte
	pos  int
	c    uint32
	a    uint32
	ct   int
}

func (m *mqDec) at(i int) uint32 {
	if i < len(m.data) {
		return uint32(m.data[i])
	}
	return 0xFF
}

func (m *mqDec) init(d []byte) {
	m.data = d
	m.pos = 0
	m.c = m.at(0) << 16
	m.byteIn()
	m.c <<= 7
	m.ct -= 7
	m.a = 0x8000
}

func (m *mqDec) byteIn() {
	if m.at(m.pos) == 0xFF {
		b := m.at(m.pos + 1)
		if b > 0x8F {
			m.c += 0xFF00
			m.ct = 8
		} else {
			m.pos++
			m.c += b << 9
			m.ct = 7
		}
	} else {
		m.pos++
		m.c += m.at(m.pos) << 8
		m.ct = 8
	}
}

func (m *mqDec) decode(cx *uint8) uint32 {
	s := *cx
	qe := mqQe[s]
	m.a -= qe
	if m.c>>16 < qe {
		return m.lps(cx, s, qe)
	}
	m.c -= qe << 16
	if m.a&0x8000 != 0 {
		return uint32(s & 1)
	}
	return m.mps(cx, s, qe)
}

func (m *mqDec) lps(cx *uint8, s uint8, qe uint32) uint32 {
	var d uint32
	if m.a < qe {
		d = uint32(s & 1)
		*cx = mqNMPS[s]
	} else {
		d = uint32(s&1) ^ 1
		*cx = mqNLPS[s]
	}
	m.a = qe
	m.renorm()
	return d
}

func (m *mqDec) mps(cx *uint8, s uint8, qe uint32) uint32 {
	var d uint32
	if m.a < qe {
		d = uint32(s&1) ^ 1
		*cx = mqNLPS[s]
	} else {
		d = uint32(s & 1)
		*cx = mqNMPS[s]
	}
	m.renorm()
	return d
}

func (m *mqDec) renorm() {
	a, c, ct := m.a, m.c, m.ct
	for {
		if ct == 0 {
			m.c = c
			m.byteIn()
			c, ct = m.c, m.ct
		}
		lz := bits.LeadingZeros32(a) - 16
		if lz > ct {
			lz = ct
		}
		if lz <= 0 {
			lz = 1
		}
		a <<= uint(lz)
		c <<= uint(lz)
		ct -= lz
		if a&0x8000 != 0 {
			break
		}
	}
	m.a, m.c, m.ct = a, c, ct
}

type rawDec struct {
	data []byte
	pos  int
	c    uint32
	ct   int
}

func (r *rawDec) init(d []byte) {
	r.data, r.pos, r.c, r.ct = d, 0, 0, 0
}

func (r *rawDec) bit() uint32 {
	if r.ct == 0 {
		b := uint32(0xFF)
		if r.pos < len(r.data) {
			b = uint32(r.data[r.pos])
		}
		if r.c == 0xFF {
			if b > 0x8F {
				r.c = 0xFF
				r.ct = 8
			} else {
				r.c = b
				r.pos++
				r.ct = 7
			}
		} else {
			r.c = b
			r.pos++
			r.ct = 8
		}
	}
	r.ct--
	return (r.c >> uint(r.ct)) & 1
}

type t1Dec struct {
	w, h, stride int
	flags        []uint32
	mag          []int32
	ctx          [19]uint8
	mq           mqDec
	raw          rawDec
}

func (t *t1Dec) resetCtx() {
	t.ctx = [19]uint8{}
	t.ctx[0] = 4 << 1
	t.ctx[ctxRL] = 3 << 1
	t.ctx[ctxUNI] = 46 << 1
}

func (t *t1Dec) setSig(i int, neg uint32) {
	s := t.stride
	f := t.flags
	if neg != 0 {
		f[i] |= fSig | fNeg
		f[i-s] |= fS | fSNeg
		f[i+s] |= fN | fNNeg
		f[i-1] |= fE | fENeg
		f[i+1] |= fW | fWNeg
	} else {
		f[i] |= fSig
		f[i-s] |= fS
		f[i+s] |= fN
		f[i-1] |= fE
		f[i+1] |= fW
	}
	f[i-s-1] |= fSE
	f[i-s+1] |= fSW
	f[i+s-1] |= fNE
	f[i+s+1] |= fNW
}

func (t *t1Dec) decodeBlock(cb *cblk, orient, mb, style int) bool {
	w, h := cb.x1-cb.x0, cb.y1-cb.y0
	t.w, t.h, t.stride = w, h, w+2
	nf := (w + 2) * (h + 2)
	if cap(t.flags) < nf {
		t.flags = make([]uint32, nf)
	} else {
		t.flags = t.flags[:nf]
		clear(t.flags)
	}
	if cap(t.mag) < w*h {
		t.mag = make([]int32, w*h)
	} else {
		t.mag = t.mag[:w*h]
		clear(t.mag)
	}
	bp := mb - cb.zbp - 1
	if bp < 0 || bp > 29 {
		return false
	}
	t.resetCtx()
	bypass := style&1 != 0
	reset := style&2 != 0
	vsc := style&8 != 0
	segsym := style&32 != 0
	ptype := 2
	pidx := 0
	off := 0
	for _, s := range cb.segs {
		end := min(off+s.length, len(cb.data))
		d := cb.data[off:end]
		off = end
		raw := bypass && pidx >= 10 && ptype != 2
		if raw {
			t.raw.init(d)
		} else {
			t.mq.init(d)
		}
		for k := 0; k < s.passes; k++ {
			if bp < 0 {
				return true
			}
			switch ptype {
			case 0:
				t.sigPass(bp, orient, raw, vsc)
			case 1:
				t.refPass(bp, raw, vsc)
			default:
				t.cleanPass(bp, orient, vsc, segsym)
			}
			if reset {
				t.resetCtx()
			}
			if ptype == 2 {
				ptype = 0
				bp--
			} else {
				ptype++
			}
			pidx++
		}
	}
	return true
}

func (t *t1Dec) sigPass(bp, orient int, raw, vsc bool) {
	oph := int32(3) << uint(bp)
	w, h, st := t.w, t.h, t.stride
	flags, mag := t.flags, t.mag
	zc := &zcLUT[orient]
	for y0 := 0; y0 < h; y0 += 4 {
		y1 := min(y0+4, h)
		for x := 0; x < w; x++ {
			fi := (y0+1)*st + x + 1
			mi := y0*w + x
			for y := y0; y < y1; y, fi, mi = y+1, fi+st, mi+w {
				f := flags[fi]
				if f&(fSig|fVisit) != 0 || f&fNb == 0 {
					continue
				}
				nb := f
				if vsc && y-y0 == 3 {
					nb &^= vscMask
					if nb&fNb == 0 {
						continue
					}
				}
				var bit uint32
				if raw {
					bit = t.raw.bit()
				} else {
					bit = t.mq.decode(&t.ctx[zc[nb&fNb]])
				}
				if bit != 0 {
					var neg uint32
					if raw {
						neg = t.raw.bit()
					} else {
						sc := signCtx(nb)
						neg = t.mq.decode(&t.ctx[sc>>1]) ^ uint32(sc&1)
					}
					mag[mi] = oph
					t.setSig(fi, neg)
				}
				flags[fi] |= fVisit
			}
		}
	}
}

func (t *t1Dec) refPass(bp int, raw, vsc bool) {
	half := int32(1) << uint(bp)
	w, h, st := t.w, t.h, t.stride
	flags, mag := t.flags, t.mag
	for y0 := 0; y0 < h; y0 += 4 {
		y1 := min(y0+4, h)
		for x := 0; x < w; x++ {
			fi := (y0+1)*st + x + 1
			mi := y0*w + x
			for y := y0; y < y1; y, fi, mi = y+1, fi+st, mi+w {
				f := flags[fi]
				if f&(fSig|fVisit) != fSig {
					continue
				}
				var bit uint32
				if raw {
					bit = t.raw.bit()
				} else {
					c := 16
					if f&fRefine == 0 {
						nb := f
						if vsc && y-y0 == 3 {
							nb &^= vscMask
						}
						if nb&fNb != 0 {
							c = 15
						} else {
							c = 14
						}
					}
					bit = t.mq.decode(&t.ctx[c])
				}
				if bit != 0 {
					mag[mi] += half
				} else {
					mag[mi] -= half
				}
				flags[fi] = f | fRefine
			}
		}
	}
}

func (t *t1Dec) cleanPass(bp, orient int, vsc, segsym bool) {
	oph := int32(3) << uint(bp)
	w, h, st := t.w, t.h, t.stride
	flags, mag := t.flags, t.mag
	zc := &zcLUT[orient]
	mq := &t.mq
	ctx := &t.ctx
	for y0 := 0; y0 < h; y0 += 4 {
		y1 := min(y0+4, h)
		for x := 0; x < w; x++ {
			fi := (y0+1)*st + x + 1
			mi := y0*w + x
			y := y0
			if y1-y0 == 4 {
				f3 := flags[fi+3*st]
				if vsc {
					f3 &^= vscMask
				}
				if (flags[fi]|flags[fi+st]|flags[fi+2*st]|f3)&(fSig|fVisit|fNb) == 0 {
					if mq.decode(&ctx[ctxRL]) == 0 {
						continue
					}
					r := int(mq.decode(&ctx[ctxUNI]))<<1 | int(mq.decode(&ctx[ctxUNI]))
					y += r
					fi += r * st
					mi += r * w
					nb := flags[fi]
					if vsc && y-y0 == 3 {
						nb &^= vscMask
					}
					sc := signCtx(nb)
					neg := mq.decode(&ctx[sc>>1]) ^ uint32(sc&1)
					mag[mi] = oph
					t.setSig(fi, neg)
					y++
					fi += st
					mi += w
				}
			}
			for ; y < y1; y, fi, mi = y+1, fi+st, mi+w {
				f := flags[fi]
				if f&(fSig|fVisit) == 0 {
					nb := f
					if vsc && y-y0 == 3 {
						nb &^= vscMask
					}
					if mq.decode(&ctx[zc[nb&fNb]]) != 0 {
						sc := signCtx(nb)
						neg := mq.decode(&ctx[sc>>1]) ^ uint32(sc&1)
						mag[mi] = oph
						t.setSig(fi, neg)
					}
				}
				flags[fi] &^= fVisit
			}
		}
	}
	if segsym {
		for i := 0; i < 4; i++ {
			mq.decode(&ctx[ctxUNI])
		}
	}
}

func (t *t1Dec) store(b *band, cb *cblk, reversible bool, roi int) {
	w, h := t.w, t.h
	bw := b.x1 - b.x0
	off := (cb.y0-b.y0)*bw + (cb.x0 - b.x0)
	scale := b.delta * 0.5
	if roi == 0 {
		for y := 0; y < h; y++ {
			mrow := t.mag[y*w : y*w+w]
			frow := t.flags[(y+1)*t.stride+1 : (y+1)*t.stride+1+w]
			o := off + y*bw
			if reversible {
				dst := b.ci[o : o+w]
				for x, m := range mrow {
					if m == 0 {
						continue
					}
					v := m >> 1
					if frow[x]&fNeg != 0 {
						v = -v
					}
					dst[x] = v
				}
			} else {
				dst := b.cf[o : o+w]
				for x, m := range mrow {
					if m == 0 {
						continue
					}
					v := float32(m) * scale
					if frow[x]&fNeg != 0 {
						v = -v
					}
					dst[x] = v
				}
			}
		}
		return
	}
	var thr int32
	if roi > 0 && roi < 30 {
		thr = int32(1) << uint(roi+1)
	}
	for y := 0; y < h; y++ {
		mrow := t.mag[y*w : y*w+w]
		frow := t.flags[(y+1)*t.stride+1 : (y+1)*t.stride+1+w]
		o := off + y*bw
		if reversible {
			dst := b.ci[o : o+w]
			for x, m := range mrow {
				if m == 0 {
					continue
				}
				if thr != 0 && m >= thr {
					m >>= uint(roi)
				}
				v := m >> 1
				if frow[x]&fNeg != 0 {
					v = -v
				}
				dst[x] = v
			}
		} else {
			dst := b.cf[o : o+w]
			for x, m := range mrow {
				if m == 0 {
					continue
				}
				if thr != 0 && m >= thr {
					m >>= uint(roi)
				}
				v := float32(m) * scale
				if frow[x]&fNeg != 0 {
					v = -v
				}
				dst[x] = v
			}
		}
	}
}
