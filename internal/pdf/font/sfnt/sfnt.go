package sfnt

import (
	"errors"
	"math"
	"sync"

	"gotero/internal/pdf/geom"
)

var (
	ErrNotSFNT    = errors.New("sfnt: not an sfnt font")
	ErrCFF        = errors.New("sfnt: font has CFF outlines")
	ErrNoGlyf     = errors.New("sfnt: font has no glyf table")
	ErrGlyphRange = errors.New("sfnt: glyph index out of range")
	ErrMalformed  = errors.New("sfnt: malformed glyph data")
)

const (
	tagTrue = 0x74727565
	tagOTTO = 0x4F54544F
	tagTyp1 = 0x74797031
	tagTTCF = 0x74746366

	maxCollectionFonts = 1024
)

type table struct {
	off, n int
}

type Font struct {
	data   []byte
	tables map[string]table
	flavor uint32

	upem      int
	bbox      geom.Rect
	numGlyphs int
	macStyle  int

	loca      []byte
	glyf      []byte
	locaLong  bool
	locaCount int

	hmtx []byte
	nhm  int
	vmtx []byte
	nvm  int

	ascent, descent, capHeight int
	weight                     int
	italicAngle                float64
	fixedPitch                 bool

	cmaps []cmapSub
	uvs   []byte

	post       []byte
	postOnce   sync.Once
	postNames  postNames
	byNameOnce sync.Once
	byName     map[string]int
}

func Parse(data []byte) (*Font, error) {
	if len(data) >= 12 && u32(data, 0) == tagTTCF {
		var first error = ErrNotSFNT
		for _, off := range collectionOffsets(data) {
			f, err := parseAt(data, off)
			if err == nil {
				return f, nil
			}
			first = err
		}
		return nil, first
	}
	return parseAt(data, 0)
}

func ParseCollection(data []byte) ([]*Font, error) {
	if len(data) < 12 || u32(data, 0) != tagTTCF {
		f, err := parseAt(data, 0)
		if err != nil {
			return nil, err
		}
		return []*Font{f}, nil
	}
	offs := collectionOffsets(data)
	fonts := make([]*Font, 0, len(offs))
	var last error = ErrNotSFNT
	for _, off := range offs {
		f, err := parseAt(data, off)
		if err != nil {
			last = err
			continue
		}
		fonts = append(fonts, f)
	}
	if len(fonts) == 0 {
		return nil, last
	}
	return fonts, nil
}

func collectionOffsets(data []byte) []int {
	n := int(u32(data, 8))
	if lim := (len(data) - 12) / 4; n > lim {
		n = lim
	}
	if n > maxCollectionFonts {
		n = maxCollectionFonts
	}
	if n < 0 {
		n = 0
	}
	offs := make([]int, n)
	for i := range offs {
		offs[i] = int(u32(data, 12+4*i))
	}
	return offs
}

var knownTags = [...]string{"head", "glyf", "loca", "cmap", "maxp", "hmtx", "hhea", "CFF ", "post", "name", "OS/2"}

func parseAt(data []byte, off int) (*Font, error) {
	if off < 0 || off > len(data)-12 {
		return nil, ErrNotSFNT
	}
	ver := u32(data, off)
	n := u16(data, off+4)
	known := ver == 0x00010000 || ver == tagTrue || ver == tagOTTO || ver == tagTyp1
	if n == 0 || (!known && n > 1024) {
		return nil, ErrNotSFNT
	}
	if lim := (len(data) - off - 12) / 16; n > lim {
		n = lim
	}
	f := &Font{data: data, flavor: ver, tables: make(map[string]table, n)}
	for i := 0; i < n; i++ {
		e := off + 12 + 16*i
		to := uint64(u32(data, e+8))
		tl := uint64(u32(data, e+12))
		if to > uint64(len(data)) {
			continue
		}
		if to+tl > uint64(len(data)) {
			tl = uint64(len(data)) - to
		}
		key := string(data[e : e+4])
		if old, ok := f.tables[key]; ok && old.n > 0 {
			continue
		}
		f.tables[key] = table{int(to), int(tl)}
	}
	if len(f.tables) == 0 {
		return nil, ErrNotSFNT
	}
	if !known {
		ok := false
		for _, t := range knownTags {
			if _, has := f.tables[t]; has {
				ok = true
				break
			}
		}
		if !ok {
			return nil, ErrNotSFNT
		}
	}
	f.init()
	return f, nil
}

func (f *Font) table(tag string) []byte {
	t, ok := f.tables[tag]
	if !ok {
		return nil
	}
	return f.data[t.off : t.off+t.n : t.off+t.n]
}

func (f *Font) init() {
	head := f.table("head")
	f.upem = u16(head, 18)
	if f.upem < 16 || f.upem > 16384 {
		if f.IsCFF() || f.flavor == tagOTTO || f.flavor == tagTyp1 {
			f.upem = 1000
		} else {
			f.upem = 2048
		}
	}
	if len(head) >= 44 {
		f.bbox = geom.Rect{X0: float64(i16(head, 36)), Y0: float64(i16(head, 38)), X1: float64(i16(head, 40)), Y1: float64(i16(head, 42))}.Normalize()
	}
	f.macStyle = u16(head, 44)
	locFmt := -1
	if len(head) >= 52 {
		locFmt = i16(head, 50)
	}

	f.numGlyphs = u16(f.table("maxp"), 4)
	f.initLoca(locFmt)
	if f.numGlyphs == 0 && f.locaCount > 1 {
		f.numGlyphs = f.locaCount - 1
	}
	f.initHmtx()
	if f.numGlyphs == 0 {
		f.numGlyphs = f.nhm
	}
	f.initVmtx()
	f.initCmap()
	f.post = f.table("post")

	if f.bbox.Empty() && f.glyf != nil {
		f.bbox = f.scanBBox()
	}
	f.initMetrics()
}

func (f *Font) initLoca(locFmt int) {
	loca := f.table("loca")
	gt, ok := f.tables["glyf"]
	if loca == nil || !ok {
		return
	}
	n := f.numGlyphs
	long := locFmt == 1
	switch locFmt {
	case 0:
	case 1:
		if n > 0 && len(loca) < 4*(n+1) && len(loca) >= 2*(n+1) {
			long = false
		}
	default:
		if n > 0 {
			long = len(loca) >= 4*(n+1)
		} else {
			long = plausibleLongLoca(loca, gt.n)
		}
	}
	f.locaLong = long
	f.loca = loca
	if long {
		f.locaCount = len(loca) / 4
	} else {
		f.locaCount = len(loca) / 2
	}
	end := gt.off + gt.n
	for i := 0; i < f.locaCount; i++ {
		o := gt.off + f.locaOffset(i)
		if o > end && o <= len(f.data) {
			end = o
		}
	}
	f.glyf = f.data[gt.off:end:end]
}

func plausibleLongLoca(loca []byte, glyfLen int) bool {
	if len(loca) < 8 || len(loca)%4 != 0 {
		return false
	}
	prev := uint32(0)
	for i := 0; i+4 <= len(loca); i += 4 {
		v := u32(loca, i)
		if v < prev || uint64(v) > uint64(glyfLen) {
			return false
		}
		prev = v
	}
	return true
}

func (f *Font) locaOffset(i int) int {
	if f.locaLong {
		return int(u32(f.loca, 4*i))
	}
	return 2 * u16(f.loca, 2*i)
}

func (f *Font) initHmtx() {
	f.hmtx = f.table("hmtx")
	if f.hmtx == nil {
		return
	}
	n := u16(f.table("hhea"), 34)
	g := f.numGlyphs
	if n == 0 || 4*n > len(f.hmtx) {
		n = 0
		if g > 0 && len(f.hmtx) >= 2*g {
			n = min((len(f.hmtx)-2*g)/2, g)
		}
		if n < 1 {
			n = len(f.hmtx) / 4
			if g > 0 && n > g {
				n = g
			}
		}
	}
	f.nhm = n
}

func (f *Font) initVmtx() {
	f.vmtx = f.table("vmtx")
	if f.vmtx == nil {
		return
	}
	n := u16(f.table("vhea"), 34)
	if n == 0 || 4*n > len(f.vmtx) {
		n = len(f.vmtx) / 4
		if f.numGlyphs > 0 && n > f.numGlyphs {
			n = f.numGlyphs
		}
	}
	f.nvm = n
}

func (f *Font) scanBBox() geom.Rect {
	var r geom.Rect
	first := true
	for gid := 0; gid < f.numGlyphs; gid++ {
		d, ok := f.glyphData(gid)
		if !ok || len(d) < 10 {
			continue
		}
		g := geom.Rect{X0: float64(i16(d, 2)), Y0: float64(i16(d, 4)), X1: float64(i16(d, 6)), Y1: float64(i16(d, 8))}.Normalize()
		if first {
			r, first = g, false
			continue
		}
		r = geom.Rect{X0: math.Min(r.X0, g.X0), Y0: math.Min(r.Y0, g.Y0), X1: math.Max(r.X1, g.X1), Y1: math.Max(r.Y1, g.Y1)}
	}
	return r
}

func (f *Font) initMetrics() {
	hhea := f.table("hhea")
	os2 := f.table("OS/2")
	asc, desc := 0, 0
	if len(hhea) >= 8 {
		asc, desc = i16(hhea, 4), i16(hhea, 6)
	}
	if asc == 0 && desc == 0 && len(os2) >= 72 {
		asc, desc = i16(os2, 68), i16(os2, 70)
	}
	if asc == 0 && desc == 0 && !f.bbox.Empty() {
		asc, desc = int(f.bbox.Y1), min(int(f.bbox.Y0), 0)
	}
	if asc == 0 && desc == 0 {
		asc, desc = f.upem*4/5, -f.upem/5
	}
	if desc > 0 {
		desc = -desc
	}
	f.ascent, f.descent = asc, desc
	if f.bbox.Empty() {
		f.bbox = geom.Rect{X0: 0, Y0: float64(desc), X1: float64(f.upem), Y1: float64(asc)}
	}

	if u16(os2, 0) >= 2 && len(os2) >= 90 {
		f.capHeight = i16(os2, 88)
	}
	if f.capHeight <= 0 {
		if gid, ok := f.lookupLatin('H'); ok {
			if d, ok := f.glyphData(gid); ok && len(d) >= 10 {
				f.capHeight = i16(d, 8)
			}
		}
	}
	if f.capHeight <= 0 {
		f.capHeight = asc
	}

	f.weight = u16(os2, 4)
	if f.weight >= 1 && f.weight <= 9 {
		f.weight *= 100
	}
	if f.weight > 1000 {
		f.weight = 1000
	}
	if f.weight == 0 {
		f.weight = 400
		if f.macStyle&1 != 0 || u16(os2, 62)&0x20 != 0 {
			f.weight = 700
		}
	}

	if len(f.post) >= 16 {
		f.italicAngle = float64(int32(u32(f.post, 4))) / 65536
		f.fixedPitch = u32(f.post, 12) != 0
	} else if len(os2) >= 36 {
		f.fixedPitch = os2[35] == 9
	}
}

func (f *Font) UnitsPerEm() int { return f.upem }

func (f *Font) NumGlyphs() int { return f.numGlyphs }

func (f *Font) BBox() geom.Rect { return f.bbox }

func (f *Font) Ascent() int { return f.ascent }

func (f *Font) Descent() int { return f.descent }

func (f *Font) CapHeight() int { return f.capHeight }

func (f *Font) Weight() int { return f.weight }

func (f *Font) ItalicAngle() float64 { return f.italicAngle }

func (f *Font) IsFixedPitch() bool { return f.fixedPitch }

func (f *Font) Advance(gid int) int {
	if gid < 0 || f.nhm == 0 {
		return 0
	}
	if gid >= f.nhm {
		gid = f.nhm - 1
	}
	return u16(f.hmtx, 4*gid)
}

func (f *Font) VAdvance(gid int) (int, bool) {
	if gid < 0 || f.nvm == 0 {
		return 0, false
	}
	if gid >= f.nvm {
		gid = f.nvm - 1
	}
	return u16(f.vmtx, 4*gid), true
}

func normTag(tag string) string {
	if len(tag) < 4 {
		return (tag + "    ")[:4]
	}
	return tag
}

func (f *Font) HasTable(tag string) bool {
	_, ok := f.tables[normTag(tag)]
	return ok
}

func (f *Font) Table(tag string) []byte { return f.table(normTag(tag)) }

func (f *Font) IsCFF() bool {
	_, ok := f.tables["CFF "]
	return ok
}

func (f *Font) CFF() []byte { return f.table("CFF ") }

func u8(b []byte, i int) int {
	if i < 0 || i >= len(b) {
		return 0
	}
	return int(b[i])
}

func u16(b []byte, i int) int {
	if i < 0 || i > len(b)-2 {
		return 0
	}
	return int(b[i])<<8 | int(b[i+1])
}

func i16(b []byte, i int) int { return int(int16(u16(b, i))) }

func u24(b []byte, i int) uint32 {
	if i < 0 || i > len(b)-3 {
		return 0
	}
	return uint32(b[i])<<16 | uint32(b[i+1])<<8 | uint32(b[i+2])
}

func u32(b []byte, i int) uint32 {
	if i < 0 || i > len(b)-4 {
		return 0
	}
	return uint32(b[i])<<24 | uint32(b[i+1])<<16 | uint32(b[i+2])<<8 | uint32(b[i+3])
}
