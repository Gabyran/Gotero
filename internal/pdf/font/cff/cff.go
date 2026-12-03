package cff

import (
	"errors"
	"math"
	"strconv"
	"sync"

	"gotero/internal/pdf/geom"
)

var (
	ErrFormat = errors.New("cff: invalid font data")
	ErrGlyph  = errors.New("cff: glyph out of range")
	ErrLimit  = errors.New("cff: charstring exceeds limits")
)

const (
	maxStack   = 48
	maxDepth   = 16
	maxOps     = 1 << 18
	maxPoints  = 1 << 17
	maxFDs     = 256
	nStdString = len(stdStrings)
)

var defaultMatrix = geom.Matrix{0.001, 0, 0, 0.001, 0, 0}

type index struct {
	buf     []byte
	count   int
	offSize int
	offPos  int
	base    int
}

func readIndex(buf []byte, pos int) (index, int, error) {
	if pos < 0 || pos+2 > len(buf) {
		return index{}, pos, ErrFormat
	}
	count := int(buf[pos])<<8 | int(buf[pos+1])
	if count == 0 {
		return index{}, pos + 2, nil
	}
	if pos+3 > len(buf) {
		return index{}, pos, ErrFormat
	}
	offSize := int(buf[pos+2])
	if offSize < 1 || offSize > 4 {
		return index{}, pos, ErrFormat
	}
	offPos := pos + 3
	if offPos+(count+1)*offSize > len(buf) {
		return index{}, pos, ErrFormat
	}
	x := index{buf: buf, count: count, offSize: offSize, offPos: offPos, base: offPos + (count+1)*offSize - 1}
	end := x.base + x.off(count)
	if end > len(buf) {
		end = len(buf)
	}
	if end < x.base+1 {
		end = x.base + 1
	}
	return x, end, nil
}

func (x *index) off(i int) int {
	p := x.offPos + i*x.offSize
	v := 0
	for _, b := range x.buf[p : p+x.offSize] {
		v = v<<8 | int(b)
	}
	return v
}

func (x *index) get(i int) []byte {
	if i < 0 || i >= x.count {
		return nil
	}
	s := x.base + x.off(i)
	e := x.base + x.off(i+1)
	if s <= x.base {
		s = x.base + 1
	}
	if e > len(x.buf) {
		e = len(x.buf)
	}
	if s > e {
		return nil
	}
	return x.buf[s:e]
}

func subrBias(n int) int {
	switch {
	case n < 1240:
		return 107
	case n < 33900:
		return 1131
	}
	return 32768
}

func toInt(v float64) int {
	switch {
	case v != v:
		return 0
	case v > math.MaxInt32:
		return math.MaxInt32
	case v < math.MinInt32:
		return math.MinInt32
	}
	return int(v)
}

func parseDict(b []byte, fn func(op int, args []float64)) {
	var args [maxStack]float64
	n := 0
	for i := 0; i < len(b); {
		c := b[i]
		var v float64
		switch {
		case c <= 27 || c == 31:
			op := int(c)
			i++
			if c == 12 {
				if i >= len(b) {
					return
				}
				op = 1200 + int(b[i])
				i++
			}
			fn(op, args[:n])
			n = 0
			continue
		case c == 28:
			if i+3 > len(b) {
				return
			}
			v = float64(int16(uint16(b[i+1])<<8 | uint16(b[i+2])))
			i += 3
		case c == 29:
			if i+5 > len(b) {
				return
			}
			v = float64(int32(uint32(b[i+1])<<24 | uint32(b[i+2])<<16 | uint32(b[i+3])<<8 | uint32(b[i+4])))
			i += 5
		case c == 30:
			v, i = parseReal(b, i+1)
		case c <= 246:
			v = float64(int(c) - 139)
			i++
		case c <= 250:
			if i+2 > len(b) {
				return
			}
			v = float64((int(c)-247)*256 + int(b[i+1]) + 108)
			i += 2
		case c <= 254:
			if i+2 > len(b) {
				return
			}
			v = float64(-(int(c)-251)*256 - int(b[i+1]) - 108)
			i += 2
		default:
			i++
			continue
		}
		if n < maxStack {
			args[n] = v
			n++
		}
	}
}

func parseReal(b []byte, i int) (float64, int) {
	var s [40]byte
	n := 0
	put := func(c byte) {
		if n < len(s) {
			s[n] = c
			n++
		}
	}
	for ; i < len(b); i++ {
		c := b[i]
		for _, nib := range [2]byte{c >> 4, c & 15} {
			switch {
			case nib <= 9:
				put('0' + nib)
			case nib == 0xa:
				put('.')
			case nib == 0xb:
				put('E')
			case nib == 0xc:
				put('E')
				put('-')
			case nib == 0xe:
				put('-')
			case nib == 0xf:
				return realValue(s[:n]), i + 1
			}
		}
	}
	return realValue(s[:n]), i
}

func realValue(s []byte) float64 {
	for len(s) > 0 {
		v, err := strconv.ParseFloat(string(s), 64)
		if err == nil {
			return v
		}
		if errors.Is(err, strconv.ErrRange) {
			if math.IsInf(v, 0) {
				return 0
			}
			return v
		}
		s = s[:len(s)-1]
	}
	return 0
}

type private struct {
	subrs    index
	bias     int
	defWidth float64
	nomWidth float64
}

type fdict struct {
	priv   private
	matrix geom.Matrix
}

type topDict struct {
	bbox        [4]float64
	matrix      geom.Matrix
	hasMatrix   bool
	charset     int
	encoding    int
	charStrings int
	privSize    int
	privOff     int
	hasPrivate  bool
	csType      int
	ros         [3]int
	hasROS      bool
	fdArray     int
	fdSelect    int
}

func matrixFrom(args []float64) (geom.Matrix, bool) {
	if len(args) < 6 {
		return geom.Matrix{}, false
	}
	var m geom.Matrix
	copy(m[:], args[:6])
	d := m.Det()
	if d == 0 || math.IsNaN(d) || math.IsInf(d, 0) {
		return geom.Matrix{}, false
	}
	return m, true
}

func parseTop(b []byte) topDict {
	t := topDict{csType: 2, charStrings: -1, fdArray: -1, fdSelect: -1}
	parseDict(b, func(op int, a []float64) {
		switch op {
		case 5:
			if len(a) >= 4 {
				copy(t.bbox[:], a[:4])
			}
		case 15:
			if len(a) >= 1 {
				t.charset = toInt(a[0])
			}
		case 16:
			if len(a) >= 1 {
				t.encoding = toInt(a[0])
			}
		case 17:
			if len(a) >= 1 {
				t.charStrings = toInt(a[0])
			}
		case 18:
			if len(a) >= 2 {
				t.privSize = toInt(a[0])
				t.privOff = toInt(a[1])
				t.hasPrivate = true
			}
		case 1206:
			if len(a) >= 1 {
				t.csType = toInt(a[0])
			}
		case 1207:
			t.matrix, t.hasMatrix = matrixFrom(a)
		case 1230:
			if len(a) >= 3 {
				t.ros = [3]int{toInt(a[0]), toInt(a[1]), toInt(a[2])}
				t.hasROS = true
			}
		case 1236:
			if len(a) >= 1 {
				t.fdArray = toInt(a[0])
			}
		case 1237:
			if len(a) >= 1 {
				t.fdSelect = toInt(a[0])
			}
		}
	})
	return t
}

func parsePrivate(buf []byte, size, off int) private {
	p := private{bias: 107}
	if off < 0 || off > len(buf) || size < 0 {
		return p
	}
	end := len(buf)
	if size <= len(buf)-off {
		end = off + size
	}
	subrs := -1
	parseDict(buf[off:end], func(op int, a []float64) {
		if len(a) < 1 {
			return
		}
		switch op {
		case 19:
			subrs = toInt(a[0])
		case 20:
			p.defWidth = a[0]
		case 21:
			p.nomWidth = a[0]
		}
	})
	if subrs > 0 && subrs <= len(buf)-off {
		if x, _, err := readIndex(buf, off+subrs); err == nil {
			p.subrs = x
			p.bias = subrBias(x.count)
		}
	}
	return p
}

type Font struct {
	buf         []byte
	name        string
	cid         bool
	csType      int
	bbox        geom.Rect
	matrix      geom.Matrix
	charStrings index
	gsubrs      index
	gbias       int
	strings     index
	charset     []uint16
	fds         []fdict
	fdSelect    []uint8
	encOff      int
	ros         [3]int

	namesOnce sync.Once
	names     []string
	nameMap   map[string]int

	cidOnce  sync.Once
	cidToGID []uint16
}

func Parse(data []byte) (*Font, error) {
	if c := sfntCFF(data); c != nil {
		data = c
	}
	if len(data) > 0 && data[0] != 1 {
		for i, b := range data {
			if b == 1 {
				data = data[i:]
				break
			}
		}
	}
	if len(data) < 4 || data[0] != 1 {
		return nil, ErrFormat
	}
	hdr := int(data[2])
	if hdr < 4 {
		hdr = 4
	}
	names, pos, err := readIndex(data, hdr)
	if err != nil || names.count == 0 {
		return nil, ErrFormat
	}
	tops, pos, err := readIndex(data, pos)
	if err != nil || tops.count == 0 {
		return nil, ErrFormat
	}
	f := &Font{buf: data, name: string(names.get(0)), gbias: 107}
	if strs, p, err := readIndex(data, pos); err == nil {
		f.strings = strs
		if g, _, err := readIndex(data, p); err == nil {
			f.gsubrs = g
			f.gbias = subrBias(g.count)
		}
	}
	td := parseTop(tops.get(0))
	if td.charStrings <= 0 || td.charStrings >= len(data) {
		return nil, ErrFormat
	}
	cs, _, err := readIndex(data, td.charStrings)
	if err != nil || cs.count == 0 {
		return nil, ErrFormat
	}
	f.charStrings = cs
	f.csType = td.csType
	if f.csType != 1 {
		f.csType = 2
	}
	f.bbox = geom.Rect{X0: td.bbox[0], Y0: td.bbox[1], X1: td.bbox[2], Y1: td.bbox[3]}.Normalize()
	f.matrix = defaultMatrix
	if td.hasMatrix {
		f.matrix = td.matrix
	}
	f.cid = td.hasROS
	f.ros = td.ros
	f.encOff = td.encoding
	f.charset = parseCharset(data, td.charset, cs.count, f.cid)

	if f.cid {
		f.fds = f.parseFDArray(td)
		if len(f.fds) > 1 {
			f.fdSelect = parseFDSelect(data, td.fdSelect, cs.count)
		}
	}
	if len(f.fds) == 0 {
		fd := fdict{priv: private{bias: 107}, matrix: f.matrix}
		if td.hasPrivate {
			fd.priv = parsePrivate(data, td.privSize, td.privOff)
		}
		f.fds = []fdict{fd}
	}
	return f, nil
}

func (f *Font) parseFDArray(td topDict) []fdict {
	if td.fdArray <= 0 || td.fdArray >= len(f.buf) {
		return nil
	}
	x, _, err := readIndex(f.buf, td.fdArray)
	if err != nil || x.count == 0 {
		return nil
	}
	n := min(x.count, maxFDs)
	fds := make([]fdict, n)
	for i := range fds {
		size, off, has := 0, 0, false
		var m geom.Matrix
		hasM := false
		parseDict(x.get(i), func(op int, a []float64) {
			switch op {
			case 18:
				if len(a) >= 2 {
					size, off, has = toInt(a[0]), toInt(a[1]), true
				}
			case 1207:
				m, hasM = matrixFrom(a)
			}
		})
		fd := &fds[i]
		fd.priv = private{bias: 107}
		if has {
			fd.priv = parsePrivate(f.buf, size, off)
		}
		switch {
		case !hasM:
			fd.matrix = f.matrix
		case !td.hasMatrix || td.matrix == geom.Identity:
			fd.matrix = m
		default:
			fd.matrix = m.Mul(td.matrix)
		}
	}
	return fds
}

func be16(b []byte, p int) int {
	return int(b[p])<<8 | int(b[p+1])
}

func parseCharset(buf []byte, off, n int, cid bool) []uint16 {
	cs := make([]uint16, n)
	pre := func(tab []uint16) {
		copy(cs, tab)
	}
	identity := func() {
		for i := range cs {
			cs[i] = uint16(i)
		}
	}
	if off <= 2 || off >= len(buf) {
		switch {
		case cid:
			identity()
		case off == 1:
			pre(expertCharset[:])
		case off == 2:
			pre(expertSubsetCharset[:])
		default:
			for i := range cs[:min(n, 229)] {
				cs[i] = uint16(i)
			}
		}
		return cs
	}
	p := off + 1
	gid := 1
	switch buf[off] {
	case 0:
		for gid < n && p+2 <= len(buf) {
			cs[gid] = uint16(be16(buf, p))
			gid++
			p += 2
		}
	case 1, 2:
		long := buf[off] == 2
		for gid < n {
			var first, left int
			if long {
				if p+4 > len(buf) {
					break
				}
				first, left = be16(buf, p), be16(buf, p+2)
				p += 4
			} else {
				if p+3 > len(buf) {
					break
				}
				first, left = be16(buf, p), int(buf[p+2])
				p += 3
			}
			for k := 0; k <= left && gid < n; k++ {
				cs[gid] = uint16(first + k)
				gid++
			}
		}
	default:
		if cid {
			identity()
		}
	}
	return cs
}

func parseFDSelect(buf []byte, off, n int) []uint8 {
	sel := make([]uint8, n)
	if off <= 0 || off >= len(buf) {
		return sel
	}
	switch buf[off] {
	case 0:
		copy(sel, buf[off+1:])
	case 3:
		if off+3 > len(buf) {
			return sel
		}
		nr := be16(buf, off+1)
		p := off + 3
		done := 0
		for r := 0; r < nr && p+3 <= len(buf); r++ {
			first, fd := be16(buf, p), buf[p+2]
			next := n
			if p+5 <= len(buf) {
				next = be16(buf, p+3)
			}
			for g := max(first, done); g < next && g < n; g++ {
				sel[g] = fd
			}
			done = max(done, next)
			p += 3
		}
	}
	return sel
}

func sfntCFF(data []byte) []byte {
	if len(data) < 12 {
		return nil
	}
	tag := string(data[:4])
	if tag != "OTTO" && tag != "\x00\x01\x00\x00" && tag != "true" {
		return nil
	}
	n := be16(data, 4)
	for i := 0; i < n; i++ {
		r := 12 + 16*i
		if r+16 > len(data) {
			break
		}
		if string(data[r:r+4]) != "CFF " {
			continue
		}
		off := int(uint32(data[r+8])<<24 | uint32(data[r+9])<<16 | uint32(data[r+10])<<8 | uint32(data[r+11]))
		ln := int(uint32(data[r+12])<<24 | uint32(data[r+13])<<16 | uint32(data[r+14])<<8 | uint32(data[r+15]))
		if off >= len(data) {
			return nil
		}
		return data[off : off+min(ln, len(data)-off)]
	}
	return nil
}

func (f *Font) Name() string        { return f.name }
func (f *Font) NumGlyphs() int      { return f.charStrings.count }
func (f *Font) IsCID() bool         { return f.cid }
func (f *Font) BBox() geom.Rect     { return f.bbox }
func (f *Font) CharstringType() int { return f.csType }

func (f *Font) fd(gid int) *fdict {
	if gid >= 0 && gid < len(f.fdSelect) {
		if i := int(f.fdSelect[gid]); i < len(f.fds) {
			return &f.fds[i]
		}
	}
	return &f.fds[0]
}

func (f *Font) FontMatrix(gid int) geom.Matrix {
	if !f.cid {
		return f.matrix
	}
	return f.fd(gid).matrix
}

func (f *Font) ROS() (registry, ordering string, supplement int, ok bool) {
	if !f.cid {
		return "", "", 0, false
	}
	return f.sidString(f.ros[0]), f.sidString(f.ros[1]), f.ros[2], true
}

func (f *Font) sidString(sid int) string {
	if sid >= 0 && sid < nStdString {
		return stdStrings[sid]
	}
	return string(f.strings.get(sid - nStdString))
}

func (f *Font) loadNames() {
	f.namesOnce.Do(func() {
		if f.cid {
			return
		}
		f.names = make([]string, len(f.charset))
		f.nameMap = make(map[string]int, len(f.charset))
		for gid, sid := range f.charset {
			s := f.sidString(int(sid))
			f.names[gid] = s
			if _, dup := f.nameMap[s]; !dup && s != "" {
				f.nameMap[s] = gid
			}
		}
	})
}

func (f *Font) GlyphName(gid int) string {
	if f.cid || gid < 0 || gid >= len(f.charset) {
		return ""
	}
	f.loadNames()
	return f.names[gid]
}

func (f *Font) GlyphByName(name string) (int, bool) {
	if f.cid {
		return 0, false
	}
	f.loadNames()
	gid, ok := f.nameMap[name]
	return gid, ok
}

func (f *Font) gidForSID(sid int) int {
	if sid <= 0 {
		return 0
	}
	gid, _ := f.GlyphByName(f.sidString(sid))
	return gid
}

func (f *Font) GIDForCID(cid int) (int, bool) {
	if !f.cid {
		return cid, cid >= 0 && cid < f.NumGlyphs()
	}
	if cid == 0 {
		return 0, true
	}
	f.cidOnce.Do(func() {
		hi := 0
		for _, c := range f.charset {
			hi = max(hi, int(c))
		}
		f.cidToGID = make([]uint16, hi+1)
		for gid := len(f.charset) - 1; gid > 0; gid-- {
			f.cidToGID[f.charset[gid]] = uint16(gid)
		}
	})
	if cid < 0 || cid >= len(f.cidToGID) || f.cidToGID[cid] == 0 {
		return 0, false
	}
	return int(f.cidToGID[cid]), true
}

func (f *Font) Encoding() (codeToGID [256]int, ok bool) {
	if f.cid {
		return codeToGID, false
	}
	switch f.encOff {
	case 0:
		for c, sid := range stdEncoding {
			codeToGID[c] = f.gidForSID(int(sid))
		}
		return codeToGID, true
	case 1:
		for c, sid := range expertEncoding {
			codeToGID[c] = f.gidForSID(int(sid))
		}
		return codeToGID, true
	}
	b := f.buf
	p := f.encOff
	if p < 0 || p+2 > len(b) {
		return codeToGID, false
	}
	format := b[p]
	cnt := int(b[p+1])
	p += 2
	n := f.NumGlyphs()
	switch format & 0x7f {
	case 0:
		for i := 0; i < cnt && p < len(b); i++ {
			if i+1 < n {
				codeToGID[b[p]] = i + 1
			}
			p++
		}
	case 1:
		gid := 1
		for r := 0; r < cnt && p+2 <= len(b); r++ {
			first, left := int(b[p]), int(b[p+1])
			p += 2
			for k := 0; k <= left; k++ {
				if c := first + k; c < 256 && gid < n {
					codeToGID[c] = gid
				}
				gid++
			}
		}
	default:
		return codeToGID, false
	}
	if format&0x80 != 0 && p < len(b) {
		ns := int(b[p])
		p++
		for i := 0; i < ns && p+3 <= len(b); i++ {
			codeToGID[b[p]] = f.gidForSID(be16(b, p+1))
			p += 3
		}
	}
	return codeToGID, true
}

func (f *Font) stdGID(code float64) (int, bool) {
	c := toInt(code)
	if f.cid || c < 0 || c > 255 || stdEncoding[c] == 0 {
		return 0, false
	}
	return f.GlyphByName(stdStrings[stdEncoding[c]])
}

func (f *Font) GlyphPath(gid int) (*geom.Path, error) {
	p := &geom.Path{}
	err := f.AppendGlyphPath(p, gid)
	return p, err
}

func (f *Font) AppendGlyphPath(p *geom.Path, gid int) error {
	if gid < 0 || gid >= f.NumGlyphs() {
		return ErrGlyph
	}
	var t interp
	t.f = f
	t.p = p
	t.ptLimit = len(p.Pts) + maxPoints
	return t.glyph(gid, 0, 0, 0)
}

func (f *Font) Width(gid int) float64 {
	if gid < 0 || gid >= f.NumGlyphs() {
		return 0
	}
	var t interp
	t.f = f
	t.widthOnly = true
	t.glyph(gid, 0, 0, 1)
	if !t.hasWidth {
		return t.priv.defWidth
	}
	if f.csType == 1 {
		return t.width
	}
	return t.priv.nomWidth + t.width
}
