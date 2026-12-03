package jpx

import "fmt"

const (
	mSOC = 0xFF4F
	mCAP = 0xFF50
	mSIZ = 0xFF51
	mCOD = 0xFF52
	mCOC = 0xFF53
	mQCD = 0xFF5C
	mQCC = 0xFF5D
	mRGN = 0xFF5E
	mPOC = 0xFF5F
	mPPM = 0xFF60
	mPPT = 0xFF61
	mSOT = 0xFF90
	mSOD = 0xFF93
	mEOC = 0xFFD9
)

type compInfo struct {
	prec   int
	signed bool
	dx, dy int
}

type compStyle struct {
	levels     int
	xcb, ycb   int
	cbStyle    int
	reversible bool
	ppx, ppy   [33]uint8
}

type quant struct {
	style int
	guard int
	expn  []uint8
	mant  []uint16
}

type pocEntry struct {
	rs, cs, lye, re, ce, prog int
}

type codParams struct {
	set    bool
	sop    bool
	eph    bool
	prog   int
	layers int
	mct    int
}

type tileInfo struct {
	parts  [][]byte
	ppt    []byte
	hasPPT bool
	ppm    []byte
	cod    codParams
	cs     *compStyle
	coc    []*compStyle
	qcd    *quant
	qcc    []*quant
	rgn    []int
	poc    []pocEntry
}

type codestream struct {
	rsiz                         int
	xsiz, ysiz, xosiz, yosiz     int
	xtsiz, ytsiz, xtosiz, ytosiz int
	comps                        []compInfo
	ntx, nty                     int
	cod                          codParams
	cs                           *compStyle
	coc                          []*compStyle
	qcd                          *quant
	qcc                          []*quant
	rgn                          []int
	poc                          []pocEntry
	ppm                          []byte
	hasPPM                       bool
	ppmChunks                    [][]byte
	nparts                       int
	tiles                        []*tileInfo
	ht                           bool
}

func be16(b []byte) int { return int(b[0])<<8 | int(b[1]) }

func be32(b []byte) int {
	return int(uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3]))
}

func errMarker(name string) error {
	return fmt.Errorf("%w: bad %s marker", ErrFormat, name)
}

func parseSPco(b []byte, custom bool) (*compStyle, error) {
	if len(b) < 5 {
		return nil, errMarker("COD/COC")
	}
	s := &compStyle{
		levels:     int(b[0]),
		xcb:        int(b[1]&0xF) + 2,
		ycb:        int(b[2]&0xF) + 2,
		cbStyle:    int(b[3]),
		reversible: b[4] == 1,
	}
	if s.levels > 32 {
		return nil, errMarker("COD/COC")
	}
	if s.xcb > 10 || s.ycb > 10 {
		return nil, errMarker("COD/COC")
	}
	if b[4] > 1 {
		return nil, fmt.Errorf("%w: wavelet kernel %d", ErrUnsupported, b[4])
	}
	for r := 0; r <= s.levels; r++ {
		if custom && 5+r < len(b) {
			v := b[5+r]
			s.ppx[r], s.ppy[r] = v&0xF, v>>4
		} else {
			s.ppx[r], s.ppy[r] = 15, 15
		}
	}
	return s, nil
}

func parseQuant(b []byte) (*quant, error) {
	if len(b) < 1 {
		return nil, errMarker("QCD/QCC")
	}
	q := &quant{style: int(b[0] & 0x1F), guard: int(b[0] >> 5)}
	b = b[1:]
	switch q.style {
	case 0:
		for _, v := range b {
			q.expn = append(q.expn, v>>3)
			q.mant = append(q.mant, 0)
		}
	case 1, 2:
		for i := 0; i+1 < len(b); i += 2 {
			v := be16(b[i:])
			q.expn = append(q.expn, uint8(v>>11))
			q.mant = append(q.mant, uint16(v&0x7FF))
		}
	default:
		return nil, errMarker("QCD/QCC")
	}
	if len(q.expn) == 0 {
		return nil, errMarker("QCD/QCC")
	}
	return q, nil
}

func (q *quant) get(idx, nb, nl int) (int, int) {
	if q.style == 1 {
		e := int(q.expn[0]) - nl + nb
		if e < 0 {
			e = 0
		}
		return e, int(q.mant[0])
	}
	if idx >= len(q.expn) {
		idx = len(q.expn) - 1
	}
	return int(q.expn[idx]), int(q.mant[idx])
}

func parsePOC(b []byte, nc int) []pocEntry {
	cw := 1
	if nc >= 257 {
		cw = 2
	}
	sz := 5 + 2*cw
	var out []pocEntry
	for len(b) >= sz {
		var e pocEntry
		e.rs = int(b[0])
		o := 1
		if cw == 1 {
			e.cs = int(b[o])
		} else {
			e.cs = be16(b[o:])
		}
		o += cw
		e.lye = be16(b[o:])
		e.re = int(b[o+2])
		o += 3
		if cw == 1 {
			e.ce = int(b[o])
			if e.ce == 0 {
				e.ce = 256
			}
		} else {
			e.ce = be16(b[o:])
			if e.ce == 0 {
				e.ce = 16384
			}
		}
		o += cw
		e.prog = int(b[o])
		out = append(out, e)
		b = b[sz:]
	}
	return out
}

func (cs *codestream) compIndex(b []byte) (int, []byte, bool) {
	if len(cs.comps) < 257 {
		if len(b) < 1 {
			return 0, nil, false
		}
		return int(b[0]), b[1:], int(b[0]) < len(cs.comps)
	}
	if len(b) < 2 {
		return 0, nil, false
	}
	c := be16(b)
	return c, b[2:], c < len(cs.comps)
}

func (cs *codestream) parseSIZ(seg []byte) error {
	if len(seg) < 36 {
		return errMarker("SIZ")
	}
	cs.rsiz = be16(seg)
	cs.xsiz = be32(seg[2:])
	cs.ysiz = be32(seg[6:])
	cs.xosiz = be32(seg[10:])
	cs.yosiz = be32(seg[14:])
	cs.xtsiz = be32(seg[18:])
	cs.ytsiz = be32(seg[22:])
	cs.xtosiz = be32(seg[26:])
	cs.ytosiz = be32(seg[30:])
	nc := be16(seg[34:])
	if nc == 0 || len(seg) < 36+3*nc {
		return errMarker("SIZ")
	}
	if cs.xsiz <= cs.xosiz || cs.ysiz <= cs.yosiz || cs.xtsiz <= 0 || cs.ytsiz <= 0 {
		return errMarker("SIZ")
	}
	if cs.xtosiz > cs.xosiz || cs.ytosiz > cs.yosiz || cs.xtosiz+cs.xtsiz <= cs.xosiz || cs.ytosiz+cs.ytsiz <= cs.yosiz {
		return errMarker("SIZ")
	}
	cs.comps = make([]compInfo, nc)
	for i := range cs.comps {
		s := seg[36+3*i]
		c := compInfo{prec: int(s&0x7F) + 1, signed: s&0x80 != 0, dx: int(seg[37+3*i]), dy: int(seg[38+3*i])}
		if c.dx == 0 || c.dy == 0 {
			return errMarker("SIZ")
		}
		if c.prec > 30 {
			return fmt.Errorf("%w: %d-bit samples", ErrUnsupported, c.prec)
		}
		cs.comps[i] = c
	}
	cs.ntx = ceilDiv(cs.xsiz-cs.xtosiz, cs.xtsiz)
	cs.nty = ceilDiv(cs.ysiz-cs.ytosiz, cs.ytsiz)
	if cs.ntx*cs.nty > 65535 || cs.ntx <= 0 || cs.nty <= 0 {
		return errMarker("SIZ")
	}
	cs.tiles = make([]*tileInfo, cs.ntx*cs.nty)
	cs.coc = make([]*compStyle, nc)
	cs.qcc = make([]*quant, nc)
	cs.rgn = make([]int, nc)
	if cs.rsiz&0x4000 != 0 {
		cs.ht = true
	}
	return nil
}

func parseCOD(seg []byte) (codParams, *compStyle, error) {
	if len(seg) < 5 {
		return codParams{}, nil, errMarker("COD")
	}
	p := codParams{set: true, sop: seg[0]&2 != 0, eph: seg[0]&4 != 0, prog: int(seg[1]), layers: be16(seg[2:]), mct: int(seg[4])}
	if p.layers == 0 {
		p.layers = 1
	}
	s, err := parseSPco(seg[5:], seg[0]&1 != 0)
	return p, s, err
}

func (cs *codestream) parseCOC(seg []byte) (int, *compStyle, error) {
	c, rest, ok := cs.compIndex(seg)
	if !ok || len(rest) < 1 {
		return 0, nil, errMarker("COC")
	}
	s, err := parseSPco(rest[1:], rest[0]&1 != 0)
	return c, s, err
}

func (cs *codestream) parseQCC(seg []byte) (int, *quant, error) {
	c, rest, ok := cs.compIndex(seg)
	if !ok {
		return 0, nil, errMarker("QCC")
	}
	q, err := parseQuant(rest)
	return c, q, err
}

func (cs *codestream) parseRGN(seg []byte) (int, int, bool) {
	c, rest, ok := cs.compIndex(seg)
	if !ok || len(rest) < 2 || rest[0] != 0 {
		return 0, 0, false
	}
	return c, int(rest[1]), true
}

func (cs *codestream) tile(i int) *tileInfo {
	t := cs.tiles[i]
	if t == nil {
		nc := len(cs.comps)
		t = &tileInfo{coc: make([]*compStyle, nc), qcc: make([]*quant, nc), rgn: make([]int, nc)}
		for c := range t.rgn {
			t.rgn[c] = -1
		}
		cs.tiles[i] = t
	}
	return t
}

func parseCodestream(d []byte) (*codestream, error) {
	if len(d) < 4 || be16(d) != mSOC {
		return nil, fmt.Errorf("%w: missing SOC marker", ErrFormat)
	}
	cs := &codestream{}
	pos := 2
	gotSIZ := false
	for {
		if pos+4 > len(d) {
			return nil, fmt.Errorf("%w: truncated main header", ErrFormat)
		}
		m := be16(d[pos:])
		if m == mSOT {
			break
		}
		if m>>8 != 0xFF {
			return nil, fmt.Errorf("%w: bad marker in main header", ErrFormat)
		}
		l := be16(d[pos+2:])
		if l < 2 || pos+2+l > len(d) {
			return nil, fmt.Errorf("%w: bad marker length", ErrFormat)
		}
		seg := d[pos+4 : pos+2+l]
		if !gotSIZ && m != mSIZ {
			return nil, fmt.Errorf("%w: SIZ marker must follow SOC", ErrFormat)
		}
		switch m {
		case mSIZ:
			if err := cs.parseSIZ(seg); err != nil {
				return nil, err
			}
			gotSIZ = true
		case mCAP:
			cs.ht = true
		case mCOD:
			p, s, err := parseCOD(seg)
			if err != nil {
				return nil, err
			}
			cs.cod, cs.cs = p, s
		case mCOC:
			c, s, err := cs.parseCOC(seg)
			if err != nil {
				return nil, err
			}
			cs.coc[c] = s
		case mQCD:
			q, err := parseQuant(seg)
			if err != nil {
				return nil, err
			}
			cs.qcd = q
		case mQCC:
			c, q, err := cs.parseQCC(seg)
			if err != nil {
				return nil, err
			}
			cs.qcc[c] = q
		case mRGN:
			if c, s, ok := cs.parseRGN(seg); ok {
				cs.rgn[c] = s
			}
		case mPOC:
			cs.poc = append(cs.poc, parsePOC(seg, len(cs.comps))...)
		case mPPM:
			if len(seg) > 1 {
				cs.ppm = append(cs.ppm, seg[1:]...)
			}
			cs.hasPPM = true
		}
		pos += 2 + l
	}
	if cs.cs == nil {
		return nil, fmt.Errorf("%w: missing COD marker", ErrFormat)
	}
	if cs.qcd == nil {
		for c := range cs.qcc {
			if cs.qcc[c] == nil {
				return nil, fmt.Errorf("%w: missing QCD marker", ErrFormat)
			}
		}
	}
	if cs.hasPPM {
		b := cs.ppm
		for len(b) >= 4 {
			n := be32(b)
			b = b[4:]
			if n > len(b) {
				n = len(b)
			}
			cs.ppmChunks = append(cs.ppmChunks, b[:n])
			b = b[n:]
		}
	}
	cs.parseTileParts(d, pos)
	return cs, nil
}

func findMarker(d []byte, from int, ntiles int) int {
	for i := from; i+1 < len(d); i++ {
		if d[i] != 0xFF {
			continue
		}
		if d[i+1] == 0xD9 {
			return i
		}
		if d[i+1] == 0x90 && i+12 <= len(d) && be16(d[i+2:]) == 10 && be16(d[i+4:]) < ntiles {
			return i
		}
	}
	return -1
}

func (cs *codestream) parseTileParts(d []byte, pos int) {
	ntiles := len(cs.tiles)
	for pos+2 <= len(d) {
		m := be16(d[pos:])
		if m == mEOC {
			return
		}
		if m != mSOT {
			p := findMarker(d, pos+1, ntiles)
			if p < 0 {
				return
			}
			pos = p
			continue
		}
		if pos+12 > len(d) {
			return
		}
		lsot := be16(d[pos+2:])
		isot := be16(d[pos+4:])
		psot := be32(d[pos+6:])
		start := pos
		if lsot < 10 {
			lsot = 10
		}
		pos += 2 + lsot
		if isot >= ntiles {
			if psot > 0 {
				pos = start + psot
			} else {
				return
			}
			continue
		}
		ti := cs.tile(isot)
		sod := -1
		for pos+4 <= len(d) {
			m := be16(d[pos:])
			if m == mSOD {
				sod = pos + 2
				break
			}
			if m == mSOT || m == mEOC || m>>8 != 0xFF {
				break
			}
			l := be16(d[pos+2:])
			if l < 2 || pos+2+l > len(d) {
				break
			}
			seg := d[pos+4 : pos+2+l]
			cs.parseTileMarker(ti, m, seg)
			pos += 2 + l
		}
		if sod < 0 {
			if pos+2 <= len(d) && be16(d[pos:]) == mSOD {
				sod = pos + 2
			} else {
				p := findMarker(d, pos, ntiles)
				if p < 0 {
					return
				}
				pos = p
				continue
			}
		}
		end := len(d)
		if psot != 0 {
			end = start + psot
		}
		valid := end <= len(d) && end >= sod && (end >= len(d)-1 || (d[end] == 0xFF && (d[end+1] == 0x90 || d[end+1] == 0xD9)))
		if !valid {
			if p := findMarker(d, sod, ntiles); p >= 0 {
				end = p
			} else {
				end = len(d)
			}
		}
		if psot == 0 && end == len(d) && end-2 >= sod && be16(d[end-2:]) == mEOC {
			end -= 2
		}
		ti.parts = append(ti.parts, d[sod:end])
		if cs.hasPPM {
			if cs.nparts < len(cs.ppmChunks) {
				ti.ppm = append(ti.ppm, cs.ppmChunks[cs.nparts]...)
			}
		}
		cs.nparts++
		pos = end
	}
}

func (cs *codestream) parseTileMarker(ti *tileInfo, m int, seg []byte) {
	switch m {
	case mCOD:
		if p, s, err := parseCOD(seg); err == nil {
			ti.cod, ti.cs = p, s
		}
	case mCOC:
		if c, s, err := cs.parseCOC(seg); err == nil {
			ti.coc[c] = s
		}
	case mQCD:
		if q, err := parseQuant(seg); err == nil {
			ti.qcd = q
		}
	case mQCC:
		if c, q, err := cs.parseQCC(seg); err == nil {
			ti.qcc[c] = q
		}
	case mRGN:
		if c, s, ok := cs.parseRGN(seg); ok {
			ti.rgn[c] = s
		}
	case mPOC:
		ti.poc = append(ti.poc, parsePOC(seg, len(cs.comps))...)
	case mPPT:
		if len(seg) > 1 {
			ti.ppt = append(ti.ppt, seg[1:]...)
		}
		ti.hasPPT = true
	}
}

func (cs *codestream) styleFor(ti *tileInfo, c int) *compStyle {
	if ti != nil {
		if ti.coc[c] != nil {
			return ti.coc[c]
		}
		if ti.cs != nil {
			return ti.cs
		}
	}
	if cs.coc[c] != nil {
		return cs.coc[c]
	}
	return cs.cs
}

func (cs *codestream) quantFor(ti *tileInfo, c int) *quant {
	if ti != nil {
		if ti.qcc[c] != nil {
			return ti.qcc[c]
		}
		if ti.qcd != nil {
			return ti.qcd
		}
	}
	if cs.qcc[c] != nil {
		return cs.qcc[c]
	}
	return cs.qcd
}

func (cs *codestream) roiFor(ti *tileInfo, c int) int {
	if ti != nil && ti.rgn[c] >= 0 {
		return ti.rgn[c]
	}
	return cs.rgn[c]
}
