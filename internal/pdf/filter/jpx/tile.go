package jpx

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"math/bits"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

func ceilDiv(a, b int) int { return (a + b - 1) / b }

func ceilDivPow2(a, s int) int { return -((-a) >> uint(s)) }

type seg struct {
	passes    int
	maxPasses int
	length    int
}

type cblk struct {
	x0, y0, x1, y1 int
	included       bool
	lblock         int
	zbp            int
	data           []byte
	segs           []seg
}

type tagTree struct {
	w, h  int
	nodes []int32
}

func tagTreeSize(w, h int) int {
	n := 0
	for {
		n += w * h
		if w <= 1 && h <= 1 {
			return n
		}
		w, h = (w+1)>>1, (h+1)>>1
	}
}

func (t *tagTree) init(w, h int, nodes []int32) {
	t.w, t.h, t.nodes = w, h, nodes
	for i := 0; i < len(nodes); i += 2 {
		nodes[i] = math.MaxInt32
		nodes[i+1] = 0
	}
}

func (t *tagTree) decode(br *bitReader, leaf int, thr int32) bool {
	var path [48]int
	n := 0
	x, y := leaf%t.w, leaf/t.w
	w, h := t.w, t.h
	off := 0
	for n < len(path) {
		path[n] = off + y*w + x
		n++
		if w <= 1 && h <= 1 {
			break
		}
		off += w * h
		x, y = x>>1, y>>1
		w, h = (w+1)>>1, (h+1)>>1
	}
	low := int32(0)
	nodes := t.nodes
	for k := n - 1; k >= 0; k-- {
		i := path[k] * 2
		if low > nodes[i+1] {
			nodes[i+1] = low
		} else {
			low = nodes[i+1]
		}
		for low < thr && low < nodes[i] {
			if br.bit() != 0 {
				nodes[i] = low
			} else {
				low++
			}
		}
		nodes[i+1] = low
	}
	return nodes[path[0]*2] < thr
}

func (t *tagTree) value(br *bitReader, leaf int) int {
	thr := int32(1)
	for !t.decode(br, leaf, thr) {
		thr++
		if thr > 64 || br.eof {
			return 64
		}
	}
	return int(t.nodes[leaf*2])
}

type bitReader struct {
	data []byte
	pos  int
	buf  uint32
	n    uint
	ff   bool
	eof  bool
}

func (b *bitReader) bit() uint32 {
	if b.n == 0 {
		if b.pos >= len(b.data) {
			b.eof = true
			return 0
		}
		v := b.data[b.pos]
		b.pos++
		if b.ff {
			b.n = 7
		} else {
			b.n = 8
		}
		b.ff = v == 0xFF
		b.buf = uint32(v)
	}
	b.n--
	return (b.buf >> b.n) & 1
}

func (b *bitReader) bits(k int) int {
	v := 0
	for ; k > 0; k-- {
		v = v<<1 | int(b.bit())
	}
	return v
}

func (b *bitReader) align() {
	b.n = 0
	if b.ff {
		b.pos++
		b.ff = false
	}
}

type precBand struct {
	cw, ch     int
	cblks      []cblk
	incl, imsb tagTree
}

type precinct struct {
	bands [3]precBand
	done  int
}

type band struct {
	kind           int
	x0, y0, x1, y1 int
	mb             int
	delta          float32
	ci             []int32
	cf             []float32
}

type resolution struct {
	x0, y0, x1, y1 int
	ppx, ppy       int
	pw, ph         int
	xcb, ycb       int
	nb             int
	bands          [3]band
	precs          []precinct
}

type tileComp struct {
	x0, y0, x1, y1 int
	cs             *compStyle
	nres, keep     int
	roi            int
	res            []resolution
	outI           []int32
	outF           []float32
}

type pend struct {
	cb  *cblk
	seg int
	n   int
}

type tileDecoder struct {
	ctx                context.Context
	canceled           bool
	cs                 *codestream
	ti                 *tileInfo
	reduce             int
	tx0, ty0, tx1, ty1 int
	comps              []tileComp
	cod                codParams
	maxRes             int
	body               []byte
	bpos               int
	hdr                []byte
	hpos               int
	sepHdr             bool
	pending            []pend
}

const maxCblksPerTile = 1 << 24

func (td *tileDecoder) setup(t int) error {
	cs := td.cs
	p, q := t%cs.ntx, t/cs.ntx
	td.tx0 = max(cs.xtosiz+p*cs.xtsiz, cs.xosiz)
	td.tx1 = min(cs.xtosiz+(p+1)*cs.xtsiz, cs.xsiz)
	td.ty0 = max(cs.ytosiz+q*cs.ytsiz, cs.yosiz)
	td.ty1 = min(cs.ytosiz+(q+1)*cs.ytsiz, cs.ysiz)
	if td.tx1 <= td.tx0 || td.ty1 <= td.ty0 {
		return fmt.Errorf("%w: empty tile", ErrFormat)
	}
	td.cod = cs.cod
	if td.ti.cod.set {
		td.cod = td.ti.cod
	}
	if td.cod.layers <= 0 {
		td.cod.layers = 1
	}
	td.comps = make([]tileComp, len(cs.comps))
	total := 0
	for c := range td.comps {
		tc := &td.comps[c]
		ci := cs.comps[c]
		st := cs.styleFor(td.ti, c)
		if st.cbStyle&0x40 != 0 {
			return fmt.Errorf("%w: HTJ2K code-blocks", ErrUnsupported)
		}
		qt := cs.quantFor(td.ti, c)
		if qt == nil {
			return fmt.Errorf("%w: missing quantization", ErrFormat)
		}
		tc.cs = st
		tc.roi = cs.roiFor(td.ti, c)
		tc.x0 = ceilDiv(td.tx0, ci.dx)
		tc.y0 = ceilDiv(td.ty0, ci.dy)
		tc.x1 = ceilDiv(td.tx1, ci.dx)
		tc.y1 = ceilDiv(td.ty1, ci.dy)
		tc.nres = st.levels + 1
		tc.keep = max(tc.nres-td.reduce, 1)
		td.maxRes = max(td.maxRes, tc.nres)
		allocRes := tc.nres
		if td.cod.prog == 1 && len(td.ti.poc) == 0 && len(td.cs.poc) == 0 {
			allocRes = tc.keep
		}
		tc.res = make([]resolution, allocRes)
		for r := range tc.res {
			n, err := td.setupRes(tc, ci, qt, r)
			if err != nil {
				return err
			}
			total += n
			if total > maxCblksPerTile {
				return fmt.Errorf("%w: too many code-blocks", ErrFormat)
			}
		}
	}
	return nil
}

func (res *resolution) precBandArea(k, bi int) (int, int, int, int) {
	b := &res.bands[bi]
	sx, sy := res.ppx, res.ppy
	if b.kind != 0 {
		sx--
		sy--
	}
	i, j := k%res.pw, k/res.pw
	gx := ((res.x0 >> uint(res.ppx)) + i) << uint(sx)
	gy := ((res.y0 >> uint(res.ppy)) + j) << uint(sy)
	return max(gx, b.x0), max(gy, b.y0), min(gx+1<<uint(sx), b.x1), min(gy+1<<uint(sy), b.y1)
}

func (td *tileDecoder) setupRes(tc *tileComp, ci compInfo, qt *quant, r int) (int, error) {
	st := tc.cs
	nl := st.levels
	res := &tc.res[r]
	s := nl - r
	res.x0 = ceilDivPow2(tc.x0, s)
	res.y0 = ceilDivPow2(tc.y0, s)
	res.x1 = ceilDivPow2(tc.x1, s)
	res.y1 = ceilDivPow2(tc.y1, s)
	ppx, ppy := int(st.ppx[r]), int(st.ppy[r])
	if r > 0 {
		ppx, ppy = max(ppx, 1), max(ppy, 1)
	}
	res.ppx, res.ppy = ppx, ppy
	if res.x1 > res.x0 && res.y1 > res.y0 {
		res.pw = ceilDivPow2(res.x1, ppx) - (res.x0 >> uint(ppx))
		res.ph = ceilDivPow2(res.y1, ppy) - (res.y0 >> uint(ppy))
	}
	sub := 0
	if r > 0 {
		sub = 1
	}
	res.xcb = min(st.xcb, ppx-sub)
	res.ycb = min(st.ycb, ppy-sub)
	if r == 0 {
		res.nb = 1
		b := &res.bands[0]
		b.kind = 0
		b.x0, b.y0, b.x1, b.y1 = res.x0, res.y0, res.x1, res.y1
		setupQuant(b, qt, 0, nl, nl, ci.prec)
	} else {
		res.nb = 3
		nb := nl - r + 1
		for i := 0; i < 3; i++ {
			b := &res.bands[i]
			b.kind = i + 1
			xo, yo := b.kind&1, b.kind>>1
			b.x0 = ceilDivPow2(tc.x0-(xo<<uint(nb-1)), nb)
			b.x1 = ceilDivPow2(tc.x1-(xo<<uint(nb-1)), nb)
			b.y0 = ceilDivPow2(tc.y0-(yo<<uint(nb-1)), nb)
			b.y1 = ceilDivPow2(tc.y1-(yo<<uint(nb-1)), nb)
			setupQuant(b, qt, 3*(r-1)+1+i, nb, nl, ci.prec)
		}
	}
	np := res.pw * res.ph
	if np <= 0 {
		return 0, nil
	}
	if np > maxCblksPerTile {
		return 0, fmt.Errorf("%w: too many precincts", ErrFormat)
	}
	res.precs = make([]precinct, np)
	ncb, nnodes := 0, 0
	for k := 0; k < np; k++ {
		for bi := 0; bi < res.nb; bi++ {
			x0, y0, x1, y1 := res.precBandArea(k, bi)
			if x0 >= x1 || y0 >= y1 {
				continue
			}
			cw := ceilDivPow2(x1, res.xcb) - (x0 >> uint(res.xcb))
			ch := ceilDivPow2(y1, res.ycb) - (y0 >> uint(res.ycb))
			pb := &res.precs[k].bands[bi]
			pb.cw, pb.ch = cw, ch
			ncb += cw * ch
			nnodes += tagTreeSize(cw, ch)
			if ncb > maxCblksPerTile {
				return 0, fmt.Errorf("%w: too many code-blocks", ErrFormat)
			}
		}
	}
	cbs := make([]cblk, ncb)
	nodes := make([]int32, 4*nnodes)
	for k := 0; k < np; k++ {
		for bi := 0; bi < res.nb; bi++ {
			pb := &res.precs[k].bands[bi]
			if pb.cw == 0 || pb.ch == 0 {
				continue
			}
			x0, y0, x1, y1 := res.precBandArea(k, bi)
			n := pb.cw * pb.ch
			pb.cblks = cbs[:n:n]
			cbs = cbs[n:]
			tn := 2 * tagTreeSize(pb.cw, pb.ch)
			pb.incl.init(pb.cw, pb.ch, nodes[:tn:tn])
			pb.imsb.init(pb.cw, pb.ch, nodes[tn:2*tn:2*tn])
			nodes = nodes[2*tn:]
			cbx0 := x0 >> uint(res.xcb)
			cby0 := y0 >> uint(res.ycb)
			for j := 0; j < pb.ch; j++ {
				for i := 0; i < pb.cw; i++ {
					cb := &pb.cblks[j*pb.cw+i]
					cb.x0 = max((cbx0+i)<<uint(res.xcb), x0)
					cb.x1 = min((cbx0+i+1)<<uint(res.xcb), x1)
					cb.y0 = max((cby0+j)<<uint(res.ycb), y0)
					cb.y1 = min((cby0+j+1)<<uint(res.ycb), y1)
				}
			}
		}
	}
	return ncb, nil
}

var bandGain = [4]int{0, 1, 1, 2}

func setupQuant(b *band, q *quant, idx, nb, nl, prec int) {
	e, m := q.get(idx, nb, nl)
	b.mb = q.guard + e - 1
	b.delta = float32(math.Ldexp(1+float64(m)/2048, prec+bandGain[b.kind]-e))
}

func (td *tileDecoder) t2() {
	defer func() { _ = recover() }()
	ti := td.ti
	if len(ti.parts) == 1 {
		td.body = ti.parts[0]
	} else {
		n := 0
		for _, p := range ti.parts {
			n += len(p)
		}
		td.body = make([]byte, 0, n)
		for _, p := range ti.parts {
			td.body = append(td.body, p...)
		}
	}
	if ti.hasPPT {
		td.hdr, td.sepHdr = ti.ppt, true
	} else if td.cs.hasPPM {
		td.hdr, td.sepHdr = ti.ppm, true
	}
	pocs := ti.poc
	if len(pocs) == 0 {
		pocs = td.cs.poc
	}
	for _, p := range pocs {
		if !td.progression(p) {
			return
		}
	}
	td.progression(pocEntry{0, 0, td.cod.layers, td.maxRes, len(td.comps), td.cod.prog})
}

type visit struct{ y, x, c, r, k int }

func (td *tileDecoder) collect(vs []visit, rs, re, cs, ce int) []visit {
	for c := cs; c < ce; c++ {
		tc := &td.comps[c]
		ci := td.cs.comps[c]
		for r := rs; r < min(re, tc.nres); r++ {
			res := &tc.res[r]
			s := uint(tc.nres - 1 - r)
			for k := range res.precs {
				i, j := k%res.pw, k/res.pw
				x := (((res.x0 >> uint(res.ppx)) + i) << uint(res.ppx)) << s * ci.dx
				y := (((res.y0 >> uint(res.ppy)) + j) << uint(res.ppy)) << s * ci.dy
				vs = append(vs, visit{max(y, td.ty0), max(x, td.tx0), c, r, k})
			}
		}
	}
	return vs
}

func cmpVisit(a, b visit) int {
	if c := cmp.Compare(a.y, b.y); c != 0 {
		return c
	}
	if c := cmp.Compare(a.x, b.x); c != 0 {
		return c
	}
	if c := cmp.Compare(a.c, b.c); c != 0 {
		return c
	}
	return cmp.Compare(a.r, b.r)
}

func (td *tileDecoder) progression(p pocEntry) bool {
	lye := min(p.lye, td.cod.layers)
	re := min(p.re, td.maxRes)
	ce := min(p.ce, len(td.comps))
	rs, cs := p.rs, p.cs
	if rs >= re || cs >= ce || lye <= 0 {
		return true
	}
	switch p.prog {
	case 0:
		for l := 0; l < lye; l++ {
			for r := rs; r < re; r++ {
				for c := cs; c < ce; c++ {
					if !td.precincts(c, r, l) {
						return false
					}
				}
			}
		}
	case 1:
		maxKeep := 0
		for c := cs; c < ce; c++ {
			maxKeep = max(maxKeep, td.comps[c].keep)
		}
		if len(td.ti.poc) == 0 && len(td.cs.poc) == 0 && re > maxKeep {
			re = maxKeep
		}
		for r := rs; r < re; r++ {
			for l := 0; l < lye; l++ {
				for c := cs; c < ce; c++ {
					if !td.precincts(c, r, l) {
						return false
					}
				}
			}
		}
	case 2, 3, 4:
		var groups [][4]int
		switch p.prog {
		case 2:
			for r := rs; r < re; r++ {
				groups = append(groups, [4]int{r, r + 1, cs, ce})
			}
		case 3:
			groups = append(groups, [4]int{rs, re, cs, ce})
		case 4:
			for c := cs; c < ce; c++ {
				groups = append(groups, [4]int{rs, re, c, c + 1})
			}
		}
		var vs []visit
		for _, g := range groups {
			vs = td.collect(vs[:0], g[0], g[1], g[2], g[3])
			slices.SortFunc(vs, cmpVisit)
			for _, v := range vs {
				for l := 0; l < lye; l++ {
					if !td.packetOnce(v.c, v.r, v.k, l) {
						return false
					}
				}
			}
		}
	}
	return true
}

func (td *tileDecoder) precincts(c, r, l int) bool {
	if td.ctx != nil && td.ctx.Err() != nil {
		td.canceled = true
		return false
	}
	tc := &td.comps[c]
	if r >= len(tc.res) {
		return true
	}
	for k := range tc.res[r].precs {
		if !td.packetOnce(c, r, k, l) {
			return false
		}
	}
	return true
}

func (td *tileDecoder) packetOnce(c, r, k, l int) bool {
	prec := &td.comps[c].res[r].precs[k]
	if l < prec.done {
		return true
	}
	prec.done = l + 1
	return td.packet(c, r, k, l)
}

func numPasses(br *bitReader) int {
	if br.bit() == 0 {
		return 1
	}
	if br.bit() == 0 {
		return 2
	}
	v := br.bits(2)
	if v != 3 {
		return 3 + v
	}
	v = br.bits(5)
	if v != 31 {
		return 6 + v
	}
	return 37 + br.bits(7)
}

func segMax(style int, prev *seg) int {
	if style&4 != 0 {
		return 1
	}
	if style&1 != 0 {
		if prev == nil {
			return 10
		}
		if prev.maxPasses == 1 || prev.maxPasses == 10 {
			return 2
		}
		return 1
	}
	return math.MaxInt32
}

func (td *tileDecoder) packet(c, r, k, l int) bool {
	tc := &td.comps[c]
	res := &tc.res[r]
	prec := &res.precs[k]
	body := td.body
	if td.bpos+6 <= len(body) && body[td.bpos] == 0xFF && body[td.bpos+1] == 0x91 {
		td.bpos += 6
	}
	var br bitReader
	if td.sepHdr {
		br.data, br.pos = td.hdr, td.hpos
	} else {
		br.data, br.pos = body, td.bpos
	}
	if br.pos >= len(br.data) {
		return false
	}
	style := tc.cs.cbStyle
	td.pending = td.pending[:0]
	if br.bit() != 0 {
		for bi := 0; bi < res.nb; bi++ {
			pb := &prec.bands[bi]
			for i := range pb.cblks {
				cb := &pb.cblks[i]
				var inc bool
				if !cb.included {
					inc = pb.incl.decode(&br, i, int32(l+1))
				} else {
					inc = br.bit() != 0
				}
				if !inc {
					continue
				}
				if !cb.included {
					cb.zbp = pb.imsb.value(&br, i)
					cb.included = true
					cb.lblock = 3
				}
				n := numPasses(&br)
				for br.bit() != 0 && !br.eof {
					cb.lblock++
				}
				var si int
				if len(cb.segs) == 0 {
					cb.segs = append(cb.segs, seg{maxPasses: segMax(style, nil)})
				} else if s := &cb.segs[len(cb.segs)-1]; s.passes >= s.maxPasses {
					cb.segs = append(cb.segs, seg{maxPasses: segMax(style, s)})
				}
				si = len(cb.segs) - 1
				for n > 0 {
					s := &cb.segs[si]
					take := min(s.maxPasses-s.passes, n)
					nbits := cb.lblock + bits.Len(uint(take)) - 1
					if nbits > 32 {
						return false
					}
					length := br.bits(nbits)
					s.passes += take
					td.pending = append(td.pending, pend{cb, si, length})
					n -= take
					if n > 0 {
						cb.segs = append(cb.segs, seg{maxPasses: segMax(style, &cb.segs[si])})
						si++
					}
				}
				if br.eof {
					return false
				}
			}
		}
	}
	br.align()
	if br.eof {
		return false
	}
	pos := br.pos
	if pos+2 <= len(br.data) && br.data[pos] == 0xFF && br.data[pos+1] == 0x92 {
		pos += 2
	}
	if td.sepHdr {
		td.hpos = pos
	} else {
		td.bpos = pos
	}
	keep := r < tc.keep
	ok := true
	for _, p := range td.pending {
		n := p.n
		if avail := len(body) - td.bpos; n > avail {
			n = avail
			ok = false
		}
		if keep {
			p.cb.data = append(p.cb.data, body[td.bpos:td.bpos+n]...)
			p.cb.segs[p.seg].length += n
		}
		td.bpos += n
	}
	return ok
}

type t1Job struct {
	tc *tileComp
	b  *band
	cb *cblk
}

func (td *tileDecoder) t1() {
	var jobs []t1Job
	for c := range td.comps {
		tc := &td.comps[c]
		for r := 0; r < tc.keep; r++ {
			res := &tc.res[r]
			for bi := 0; bi < res.nb; bi++ {
				b := &res.bands[bi]
				n := max(b.x1-b.x0, 0) * max(b.y1-b.y0, 0)
				if tc.cs.reversible {
					b.ci = make([]int32, n)
				} else {
					b.cf = make([]float32, n)
				}
			}
			for k := range res.precs {
				for bi := 0; bi < res.nb; bi++ {
					pb := &res.precs[k].bands[bi]
					for i := range pb.cblks {
						cb := &pb.cblks[i]
						if len(cb.segs) > 0 && cb.x1 > cb.x0 && cb.y1 > cb.y0 {
							jobs = append(jobs, t1Job{tc, &res.bands[bi], cb})
						}
					}
				}
			}
		}
	}
	workers := min(runtime.GOMAXPROCS(0), len(jobs)/4)
	if workers <= 1 {
		var t t1Dec
		for i := range jobs {
			runJob(&t, &jobs[i])
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var t t1Dec
			for {
				i := int(next.Add(1) - 1)
				if i >= len(jobs) {
					return
				}
				runJob(&t, &jobs[i])
			}
		}()
	}
	wg.Wait()
}

func runJob(t *t1Dec, j *t1Job) {
	defer func() { _ = recover() }()
	cs := j.tc.cs
	if t.decodeBlock(j.cb, orientOf[j.b.kind], j.b.mb+j.tc.roi, cs.cbStyle) {
		t.store(j.b, j.cb, cs.reversible, j.tc.roi)
	}
	j.cb.data = nil
}

func (td *tileDecoder) reconstruct() {
	if len(td.comps) == 1 {
		td.comps[0].reconstruct()
		return
	}
	var wg sync.WaitGroup
	for c := range td.comps {
		wg.Add(1)
		go func(tc *tileComp) {
			defer wg.Done()
			defer func() { _ = recover() }()
			tc.reconstruct()
		}(&td.comps[c])
	}
	wg.Wait()
}

func (tc *tileComp) reconstruct() {
	if tc.cs.reversible {
		tc.outI = tc.idwtInt()
	} else {
		tc.outF = tc.idwtFloat()
	}
	for r := range tc.res {
		for bi := range tc.res[r].bands {
			b := &tc.res[r].bands[bi]
			b.ci, b.cf = nil, nil
		}
		tc.res[r].precs = nil
	}
}

type plane struct {
	x0, y0, w, h int
	data         []int32
}

func (td *tileDecoder) output(planes []plane) {
	comps := td.comps
	cinfo := td.cs.comps
	if td.cod.mct == 1 && len(comps) >= 3 {
		r0 := &comps[0].res[comps[0].keep-1]
		same := true
		for c := 1; c < 3; c++ {
			rc := &comps[c].res[comps[c].keep-1]
			if rc.x0 != r0.x0 || rc.x1 != r0.x1 || rc.y0 != r0.y0 || rc.y1 != r0.y1 || comps[c].cs.reversible != comps[0].cs.reversible {
				same = false
			}
		}
		if same {
			if comps[0].cs.reversible {
				a, b, c := comps[0].outI, comps[1].outI, comps[2].outI
				if len(a) == len(b) && len(a) == len(c) {
					for i := range a {
						y, u, v := a[i], b[i], c[i]
						g := y - (u+v)>>2
						a[i], b[i], c[i] = v+g, g, u+g
					}
				}
			} else {
				a, b, c := comps[0].outF, comps[1].outF, comps[2].outF
				if len(a) == len(b) && len(a) == len(c) {
					for i := range a {
						y, u, v := a[i], b[i], c[i]
						a[i] = y + 1.402*v
						b[i] = y - 0.344136*u - 0.714136*v
						c[i] = y + 1.772*u
					}
				}
			}
		}
	}
	for c := range comps {
		tc := &comps[c]
		res := &tc.res[tc.keep-1]
		w, h := res.x1-res.x0, res.y1-res.y0
		pl := &planes[c]
		ox, oy := res.x0-pl.x0, res.y0-pl.y0
		ci := cinfo[c]
		var lo, hi, shift int32
		if ci.signed {
			lo, hi = -(1 << uint(ci.prec-1)), 1<<uint(ci.prec-1)-1
		} else {
			lo, hi, shift = 0, 1<<uint(ci.prec)-1, 1<<uint(ci.prec-1)
		}
		xa, xb := max(0, -ox), min(w, pl.w-ox)
		if xa >= xb {
			continue
		}
		for y := 0; y < h; y++ {
			py := oy + y
			if py < 0 || py >= pl.h {
				continue
			}
			dst := pl.data[py*pl.w+ox+xa : py*pl.w+ox+xb]
			if tc.outI != nil {
				src := tc.outI[y*w+xa : y*w+xb]
				for i, v := range src {
					v += shift
					if v < lo {
						v = lo
					} else if v > hi {
						v = hi
					}
					dst[i] = v
				}
			} else if tc.outF != nil {
				src := tc.outF[y*w+xa : y*w+xb]
				fs := float32(shift) + 0.5
				flo, fhi := float32(lo), float32(hi)
				if lo == 0 {
					for i, f := range src {
						f += fs
						if f <= 0 {
							dst[i] = 0
						} else if f >= fhi {
							dst[i] = hi
						} else {
							dst[i] = int32(f)
						}
					}
				} else {
					for i, f := range src {
						f += fs
						if f <= flo {
							dst[i] = lo
						} else if f >= fhi {
							dst[i] = hi
						} else {
							iv := int32(f)
							if float32(iv) > f {
								iv--
							}
							dst[i] = iv
						}
					}
				}
			}
		}
	}
}

func decodeTile(ctx context.Context, cs *codestream, t, reduce int, planes []plane) error {
	td := &tileDecoder{cs: cs, ti: cs.tiles[t], reduce: reduce, ctx: ctx}
	if err := td.setup(t); err != nil {
		return err
	}
	td.t2()
	if td.canceled {
		return ctx.Err()
	}
	td.t1()
	td.reconstruct()
	td.output(planes)
	return nil
}
