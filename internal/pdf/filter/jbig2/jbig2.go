package jbig2

import (
	"context"
	"encoding/binary"
	"errors"
)

var ErrNoPage = errors.New("jbig2: no page information segment")

type decodeError string

func (e decodeError) Error() string { return "jbig2: " + string(e) }

func fail(msg string) {
	panic(decodeError(msg))
}

var panicHook func(any)

const (
	maxPixels  = 1 << 30
	maxBudget  = 1 << 28
	maxOps     = 1 << 31
	maxWidth   = 1 << 20
	unknownLen = 0xffffffff
)

type segment struct {
	number uint32
	typ    int
	refs   []uint32
	data   []byte
	rows   int
}

type symbolDict struct {
	syms       []*bitmap
	gbCx, grCx []byte
}

type patternDict struct {
	pats []*bitmap
}

type regionInfo struct {
	w, h, x, y, op int
}

type region struct {
	info regionInfo
	bm   *bitmap
}

type canceled struct{}

type state struct {
	ctx           context.Context
	canceled      bool
	budget        int
	ops           int
	results       map[uint32]any
	page          *bitmap
	pageDefault   int
	unknownHeight bool
	maxHeight     int
	done          bool
}

func be16(d []byte) int {
	if len(d) < 2 {
		fail("truncated data")
	}
	return int(d[0])<<8 | int(d[1])
}

func be32(d []byte) uint32 {
	if len(d) < 4 {
		fail("truncated data")
	}
	return uint32(d[0])<<24 | uint32(d[1])<<16 | uint32(d[2])<<8 | uint32(d[3])
}

func need(d []byte, n int) {
	if len(d) < n {
		fail("truncated data")
	}
}

func (st *state) charge(n int) {
	st.budget -= n
	if st.budget < 0 {
		fail("memory limit exceeded")
	}
}

func (st *state) work(b *bitmap) {
	st.ops += b.h*(b.stride+1) + 1
	if st.ops > maxOps {
		fail("work limit exceeded")
	}
}

func (st *state) alloc(w, h int) *bitmap {
	if w < 0 || h < 0 || w > maxWidth || h > maxHeight || (w > 0 && h > maxPixels/w) {
		fail("bitmap too large")
	}
	st.charge(((w + 7) >> 3) * h)
	return newBitmap(w, h)
}

func (st *state) try(f func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
			if _, isCancel := r.(canceled); isCancel {
				st.canceled = true
				return
			}
			if panicHook != nil {
				panicHook(r)
			}
		}
	}()
	f()
	return true
}

// checkCtx aborts the decode in progress when ctx is done.
func (st *state) checkCtx() {
	if st.ctx != nil && st.ctx.Err() != nil {
		panic(canceled{})
	}
}

func ctxErr(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}

// Globals holds pre-decoded JBIG2 global segments (shared symbol dictionaries,
// pattern dictionaries, and custom Huffman tables) that can be safely reused
// across multiple pages sharing the same JBIG2Globals stream.
type Globals struct {
	results map[uint32]any
}

// ParseGlobals decodes a JBIG2Globals stream once for reuse across pages.
func ParseGlobals(ctx context.Context, globals []byte) (*Globals, error) {
	if len(globals) == 0 {
		return nil, nil
	}
	st := &state{ctx: ctx, budget: maxBudget, results: make(map[uint32]any)}
	for _, s := range parseSegments(globals) {
		if err := ctxErr(ctx); err != nil {
			return nil, err
		}
		switch s.typ {
		case 0, 16, 53:
			st.process(s)
		}
		if st.canceled {
			return nil, ctxErr(ctx)
		}
	}
	return &Globals{results: st.results}, nil
}

func Decode(ctx context.Context, data, globals []byte) (img []byte, width, height int, err error) {
	var g *Globals
	if len(globals) > 0 {
		g, err = ParseGlobals(ctx, globals)
		if err != nil {
			return nil, 0, 0, err
		}
	}
	return DecodeWithGlobals(ctx, data, g)
}

// DecodeWithGlobals decodes a JBIG2 page stream using pre-decoded Globals.
func DecodeWithGlobals(ctx context.Context, data []byte, g *Globals) (img []byte, width, height int, err error) {
	res := make(map[uint32]any, 8)
	if g != nil && len(g.results) > 0 {
		res = make(map[uint32]any, len(g.results)+8)
		for k, v := range g.results {
			res[k] = v
		}
	}
	st := &state{ctx: ctx, budget: maxBudget, results: res}
	for _, s := range parseSegments(data) {
		if err := ctxErr(ctx); err != nil {
			return nil, 0, 0, err
		}
		if st.done {
			break
		}
		st.process(s)
		if st.canceled {
			return nil, 0, 0, ctxErr(ctx)
		}
	}
	if st.page == nil {
		return nil, 0, 0, ErrNoPage
	}
	p := st.page
	// Invert in-place (st.page is freshly allocated per decode and never shared).
	out := p.data
	i := 0
	for ; i+8 <= len(out); i += 8 {
		v := binary.LittleEndian.Uint64(out[i : i+8])
		binary.LittleEndian.PutUint64(out[i:i+8], ^v)
	}
	for ; i < len(out); i++ {
		out[i] = ^out[i]
	}
	return out, p.w, p.h, nil
}

func parseSegments(data []byte) []segment {
	var segs []segment
	pos := 0
	for pos < len(data) && len(segs) < 1<<20 {
		s, next, ok := parseSegment(data, pos)
		if !ok {
			break
		}
		segs = append(segs, s)
		if s.typ == 51 || next <= pos {
			break
		}
		pos = next
	}
	return segs
}

func parseSegment(data []byte, pos int) (s segment, next int, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
		}
	}()
	d := data[pos:]
	need(d, 6)
	s.number = be32(d)
	flags := d[4]
	s.typ = int(flags & 0x3f)
	s.rows = -1
	count := int(d[5] >> 5)
	p := 6
	if count == 7 {
		count = int(be32(d[5:]) & 0x1fffffff)
		p = 9 + (count+8)>>3
	} else if count > 4 {
		return s, 0, false
	}
	refSize := 4
	if s.number <= 256 {
		refSize = 1
	} else if s.number <= 65536 {
		refSize = 2
	}
	if count > (len(d)-p)/refSize {
		return s, 0, false
	}
	s.refs = make([]uint32, count)
	for i := range s.refs {
		switch refSize {
		case 1:
			s.refs[i] = uint32(d[p])
		case 2:
			s.refs[i] = uint32(be16(d[p:]))
		default:
			s.refs[i] = be32(d[p:])
		}
		p += refSize
	}
	if flags&0x40 != 0 {
		p += 4
	} else {
		p++
	}
	need(d, p+4)
	length := be32(d[p:])
	p += 4
	body := d[p:]
	if length == unknownLen {
		if s.typ != 38 && s.typ != 39 {
			return s, 0, false
		}
		n, rows := findRegionEnd(body)
		if n < 0 {
			s.data = body
			return s, len(data), true
		}
		s.data = body[:n]
		s.rows = rows
		return s, pos + p + n + 6, true
	}
	if int64(length) > int64(len(body)) {
		s.data = body
		return s, len(data), true
	}
	s.data = body[:length]
	return s, pos + p + int(length), true
}

func findRegionEnd(body []byte) (int, int) {
	if len(body) < 18 {
		return -1, 0
	}
	height := be32(body[4:])
	var m0, m1 byte
	if body[17]&1 == 0 {
		m0, m1 = 0xff, 0xac
	}
	for pass := 0; pass < 2; pass++ {
		for i := 18; i+6 <= len(body); i++ {
			if body[i] != m0 || body[i+1] != m1 {
				continue
			}
			rows := be32(body[i+2:])
			if rows == height || (pass == 1 && rows < height) {
				return i, int(rows)
			}
		}
	}
	return -1, 0
}

func (st *state) process(s segment) {
	st.try(func() {
		switch s.typ {
		case 0:
			st.symbolDict(s)
		case 4, 6, 7:
			st.textRegion(s)
		case 16:
			st.patternDict(s)
		case 20, 22, 23:
			st.halftoneRegion(s)
		case 36, 38, 39:
			st.genericRegion(s)
		case 40, 42, 43:
			st.refinementRegion(s)
		case 48:
			st.pageInfo(s)
		case 49, 51:
			if st.page != nil {
				st.done = true
			}
		case 50:
			if st.page != nil {
				st.growPage(int(be32(s.data)) + 1)
			}
		case 53:
			st.results[s.number] = parseTable(s.data)
		}
	})
}

func (st *state) pageInfo(s segment) {
	if st.page != nil {
		st.done = true
		return
	}
	d := s.data
	need(d, 19)
	w := int(be32(d))
	h := int64(be32(d[4:]))
	flags := d[16]
	if w > maxWidth {
		fail("page too wide")
	}
	st.maxHeight = maxHeight
	if w > 0 && maxPixels/w < maxHeight {
		st.maxHeight = maxPixels / w
	}
	if h == unknownLen {
		st.unknownHeight = true
		h = 0
	}
	if h > int64(st.maxHeight) {
		fail("page too large")
	}
	st.page = st.alloc(w, int(h))
	st.pageDefault = int(flags>>2) & 1
	if st.pageDefault == 1 {
		st.page.fillOnes()
	}
}

func (st *state) growPage(h int) {
	p := st.page
	if !st.unknownHeight || h <= p.h {
		return
	}
	if h > st.maxHeight {
		h = st.maxHeight
	}
	if h <= p.h {
		return
	}
	n := h * p.stride
	st.charge(n - len(p.data))
	old := len(p.data)
	if n > cap(p.data) {
		c := 2 * cap(p.data)
		if c < n {
			c = n
		}
		if c > st.maxHeight*p.stride {
			c = st.maxHeight * p.stride
		}
		nd := make([]byte, old, c)
		copy(nd, p.data)
		p.data = nd
	}
	p.data = p.data[:n]
	var fill byte
	if st.pageDefault == 1 {
		fill = 0xff
	}
	for i := old; i < n; i++ {
		p.data[i] = fill
	}
	p.h = h
}

func parseRegionInfo(d []byte) regionInfo {
	need(d, 17)
	ri := regionInfo{
		w:  int(be32(d)),
		h:  int(be32(d[4:])),
		x:  int(be32(d[8:])),
		y:  int(be32(d[12:])),
		op: int(d[16] & 7),
	}
	if ri.op > opReplace {
		ri.op = opOr
	}
	return ri
}

func (st *state) store(s segment, ri regionInfo, bm *bitmap) {
	switch s.typ {
	case 4, 20, 36, 40:
		st.results[s.number] = &region{info: ri, bm: bm}
		return
	}
	if st.page == nil {
		return
	}
	if st.unknownHeight {
		end := int64(ri.y) + int64(bm.h)
		if end > int64(st.maxHeight) {
			end = int64(st.maxHeight)
		}
		st.growPage(int(end))
	}
	st.page.compose(bm, ri.x, ri.y, ri.op)
}

func (st *state) lookup(refs []uint32) (syms []*bitmap, tables []*huffTable, dicts []*symbolDict, pats *patternDict, reg *region) {
	for _, r := range refs {
		switch v := st.results[r].(type) {
		case *symbolDict:
			syms = append(syms, v.syms...)
			dicts = append(dicts, v)
		case *huffTable:
			tables = append(tables, v)
		case *patternDict:
			if pats == nil {
				pats = v
			}
		case *region:
			if reg == nil {
				reg = v
			}
		}
	}
	return
}

func readAT(d []byte, n int) ([]point, []byte) {
	need(d, 2*n)
	at := make([]point, n)
	for i := range at {
		at[i] = point{int(int8(d[2*i])), int(int8(d[2*i+1]))}
	}
	return at, d[2*n:]
}

func (st *state) genericRegion(s segment) {
	ri := parseRegionInfo(s.data)
	if s.rows >= 0 {
		ri.h = s.rows
	}
	d := s.data[17:]
	need(d, 1)
	flags := d[0]
	d = d[1:]
	mmr := flags&1 != 0
	template := int(flags>>1) & 3
	tpgdon := flags&8 != 0
	if flags&16 != 0 && !mmr {
		fail("extended generic templates are not supported")
	}
	var at []point
	if !mmr {
		n := 1
		if template == 0 {
			n = 4
		}
		at, d = readAT(d, n)
	}
	bm := st.alloc(ri.w, ri.h)
	st.try(func() {
		if mmr {
			decodeGenericMMR(d, bm, false)
			return
		}
		decodeGenericArith(newMQ(d), newGenericContexts(), bm, genericParams{template: template, tpgdon: tpgdon, at: at}, st.checkCtx)
	})
	st.store(s, ri, bm)
}

func (st *state) refinementRegion(s segment) {
	ri := parseRegionInfo(s.data)
	d := s.data[17:]
	need(d, 1)
	flags := d[0]
	d = d[1:]
	template := int(flags & 1)
	tpgron := flags&2 != 0
	var at []point
	if template == 0 {
		at, d = readAT(d, 2)
	}
	_, _, _, _, reg := st.lookup(s.refs)
	var ref *bitmap
	if reg != nil {
		ref = reg.bm
	} else if st.page != nil {
		ref = st.crop(st.page, ri.x, ri.y, ri.w, ri.h)
	} else {
		ref = emptyBitmap
	}
	bm := st.alloc(ri.w, ri.h)
	st.try(func() {
		decodeRefine(newMQ(d), newRefineContexts(), bm, refineParams{template: template, ref: ref, tpgron: tpgron, at: at})
	})
	st.store(s, ri, bm)
}
