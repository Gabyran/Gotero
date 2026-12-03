package font

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/font/cff"
	"gotero/internal/pdf/font/cmap"
	"gotero/internal/pdf/font/encoding"
	"gotero/internal/pdf/font/sfnt"
	"gotero/internal/pdf/font/std14"
	"gotero/internal/pdf/font/type1"
	"gotero/internal/pdf/geom"
)

type Kind uint8

const (
	KindType1 Kind = iota
	KindTrueType
	KindType3
	KindCIDType0
	KindCIDType2
)

var ErrNotFont = errors.New("font: not a font dictionary")

type Glyph struct {
	Code     uint32
	Len      int
	CID      uint32
	GID      int
	Advance  float64
	VAdvance float64
	VOrigin  geom.Point
	Unicode  string
	Space    bool
	Name     string
	HScale   float64
}

type Type3 struct {
	Procs     cos.Dict
	Resources cos.Dict
	Matrix    geom.Matrix
}

type cidWidth struct {
	lo, hi uint32
	w      float64
}

type cidVert struct {
	lo, hi uint32
	w1     float64
	vx, vy float64
}

type Font struct {
	Kind         Kind
	BaseFont     string
	Embedded     bool
	Substituted  bool
	Vertical     bool
	Flags        int
	Ascent       float64
	Descent      float64
	ItalicAngle  float64
	Bold         bool
	Type3        *Type3
	prog         program
	simple       bool
	names        [256]string
	codeGID      [256]int32
	widths       [256]float64
	hasWidth     [256]bool
	hscale       [256]float64
	missingWidth float64
	cmap         *cmap.CMap
	cidGID       []uint16
	cidIdentity  bool
	cffCID       *cff.Font
	cidW         []cidWidth
	dw           float64
	cidV         []cidVert
	dw2          [2]float64
	toUnicode    *cmap.CMap
	hasEncoding  bool
	baseEnc      *[256]string
	hexNames     bool
	ucs2         *cmap.CMap
	uniCMap      bool
	gidUnicode   map[int]rune
	ordering     string
	subst        *sfnt.Font
	substCFF     *cff.Font
	mu           sync.RWMutex
	paths        map[int]glyphPath
	hhea         [3]int
	hasHHea      bool
	Text         TextInfo
}

func dictOf(d *cos.Doc, o cos.Object) cos.Dict {
	v, _ := cos.AsDict(d.Resolve(o))
	return v
}

func nameOf(d *cos.Doc, o cos.Object) string {
	n, _ := cos.AsName(d.Resolve(o))
	return string(n)
}

func numOf(d *cos.Doc, o cos.Object) (float64, bool) {
	v, ok := cos.AsFloat(d.Resolve(o))
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func Load(d *cos.Doc, o cos.Object) (*Font, error) {
	fd := dictOf(d, o)
	if fd == nil {
		return nil, ErrNotFont
	}
	sub := nameOf(d, fd["Subtype"])
	f := &Font{BaseFont: nameOf(d, fd["BaseFont"]), paths: map[int]glyphPath{}}
	for i := range f.codeGID {
		f.codeGID[i] = -1
	}
	if s, ok := d.Resolve(fd["ToUnicode"]).(*cos.Stream); ok {
		if data, err := d.StreamData(s); err == nil || len(data) > 0 {
			if cm, err := cmap.Parse(data, cmap.Predefined); err == nil && cm.HasUnicode() {
				f.toUnicode = cm
			}
		}
	} else if n := nameOf(d, fd["ToUnicode"]); n != "" {
		if cm, err := cmap.Predefined(n); err == nil {
			f.toUnicode = cm
		}
	}
	switch sub {
	case "Type0":
		f.loadType0(d, fd)
	case "Type3":
		f.Kind = KindType3
		f.loadType3(d, fd)
	case "TrueType":
		f.Kind = KindTrueType
		f.loadSimple(d, fd)
	default:
		f.Kind = KindType1
		f.loadSimple(d, fd)
	}
	f.loadTextInfo(d, fd)
	return f, nil
}

func (f *Font) descriptor(d *cos.Doc, desc cos.Dict) {
	if desc == nil {
		return
	}
	if v, ok := cos.AsInt(d.Resolve(desc["Flags"])); ok {
		f.Flags = v
	}
	if v, ok := numOf(d, desc["Ascent"]); ok {
		f.Ascent = v / 1000
	}
	if v, ok := numOf(d, desc["Descent"]); ok {
		f.Descent = v / 1000
	}
	if v, ok := numOf(d, desc["ItalicAngle"]); ok {
		f.ItalicAngle = v
	}
	if v, ok := numOf(d, desc["MissingWidth"]); ok {
		f.missingWidth = v / 1000
	}
	if v, ok := numOf(d, desc["FontWeight"]); ok && v >= 600 {
		f.Bold = true
	}
}

func (f *Font) embedded(d *cos.Doc, desc cos.Dict) program {
	if desc == nil {
		return nil
	}
	for _, k := range []cos.Name{"FontFile", "FontFile2", "FontFile3"} {
		s, ok := d.Resolve(desc[k]).(*cos.Stream)
		if !ok {
			continue
		}
		data, _ := d.StreamData(s)
		if len(data) == 0 {
			continue
		}
		if p := parseProgram(data); p != nil {
			f.hhea, f.hasHHea = sfntHHea(data)
			if cp, ok := p.(*cffProg); ok && cp.f.IsCID() {
				f.cffCID = cp.f
			}
			return p
		}
	}
	return nil
}

func parseProgram(data []byte) program {
	if len(data) >= 4 {
		tag := string(data[:4])
		if tag == "\x00\x01\x00\x00" || tag == "true" || tag == "OTTO" || tag == "ttcf" || tag == "typ1" {
			if fs, err := sfnt.ParseCollection(data); err == nil && len(fs) > 0 {
				sf := fs[0]
				if sf.IsCFF() {
					if cf, err := cff.Parse(sf.CFF()); err == nil {
						return &cffProg{f: cf}
					}
				}
				if sf.NumGlyphs() > 0 {
					return &sfntProg{f: sf, scale: 1 / float64(max(sf.UnitsPerEm(), 1))}
				}
			}
		}
		if data[0] == 1 && data[1] == 0 {
			if cf, err := cff.Parse(data); err == nil {
				return &cffProg{f: cf}
			}
		}
	}
	if t, err := type1.Parse(data); err == nil {
		return newT1Prog(t)
	} else if errors.Is(err, type1.ErrCFF) {
		if cf, err := cff.Parse(data); err == nil {
			return &cffProg{f: cf}
		}
	}
	if cf, err := cff.Parse(data); err == nil {
		return &cffProg{f: cf}
	}
	if sf, err := sfnt.Parse(data); err == nil && sf.NumGlyphs() > 0 {
		return &sfntProg{f: sf, scale: 1 / float64(max(sf.UnitsPerEm(), 1))}
	}
	return nil
}

func (f *Font) symbolic() bool { return f.Flags&4 != 0 }

func (f *Font) loadSimple(d *cos.Doc, fd cos.Dict) {
	f.simple = true
	desc := dictOf(d, fd["FontDescriptor"])
	f.descriptor(d, desc)
	stdName, isStd := std14.Standard(f.BaseFont)
	f.prog = f.embedded(d, desc)
	f.Embedded = f.prog != nil
	var builtin [256]string
	hasBuiltin := false
	switch p := f.prog.(type) {
	case *t1Prog:
		builtin = p.f.Encoding()
		hasBuiltin = true
	case *cffProg:
		if enc, ok := p.f.Encoding(); ok {
			for c, g := range enc {
				if g > 0 {
					builtin[c] = p.f.GlyphName(g)
				}
			}
			hasBuiltin = true
		}
	}
	var base *[256]string
	encObj := d.Resolve(fd["Encoding"])
	var diffs cos.Array
	var baseName string
	switch e := encObj.(type) {
	case cos.Name:
		baseName = string(e)
		base, _ = encoding.ByName(baseName)
	case cos.Dict:
		if n := nameOf(d, e["BaseEncoding"]); n != "" {
			baseName = n
			base, _ = encoding.ByName(n)
		}
		diffs, _ = cos.AsArray(d.Resolve(e["Differences"]))
	}
	switch baseName {
	case "MacRomanEncoding", "MacExpertEncoding", "WinAnsiEncoding":
		f.hasEncoding = true
		f.baseEnc = base
	}
	for _, v := range diffs {
		if _, ok := d.Resolve(v).(cos.Name); ok {
			f.hasEncoding = true
			break
		}
	}
	if !f.Embedded {
		if !isStd {
			stdName = std14.Substitute(f.BaseFont, f.Flags, 0)
		}
		f.Substituted = true
		f.loadStd(stdName)
	}
	symName := strings.Contains(strings.ToLower(f.BaseFont), "symbol") || strings.Contains(strings.ToLower(f.BaseFont), "dingbat")
	if base == nil {
		switch {
		case f.Embedded && hasBuiltin && (f.Kind == KindType1 || encObj == nil || f.symbolic()):
			base = &builtin
		case stdName == "Symbol" && !f.Embedded:
			base = &encoding.Symbol
		case stdName == "ZapfDingbats" && !f.Embedded:
			base = &encoding.ZapfDingbats
		case f.Kind == KindTrueType && (f.symbolic() || symName):
			base = nil
		case f.Kind == KindTrueType && f.Flags&32 == 0 && f.Flags != 0:
			base = &encoding.WinAnsi
		case f.Kind == KindTrueType:
			base = &encoding.WinAnsi
		default:
			base = &encoding.Standard
		}
	}
	if base != nil {
		f.names = *base
	}
	code := 0
	for _, v := range diffs {
		switch x := d.Resolve(v).(type) {
		case cos.Int:
			code = int(x)
		case cos.Real:
			code = int(x)
		case cos.Name:
			if code >= 0 && code < 256 {
				f.names[code] = string(x)
			}
			code++
		}
	}
	for _, n := range f.names {
		if len(n) >= 3 && len(n) <= 4 && (n[0] == 'C' || n[0] == 'c') && encoding.ToUnicode(n) == "" {
			if math.IsNaN(jsNumber(n[1:])) && !math.IsNaN(jsParseHex(n[1:])) {
				f.hexNames = true
				break
			}
		}
	}
	hasDiffs := len(diffs) > 0
	f.mapSimpleGlyphs(base != nil, hasDiffs, encObj != nil)
	first, _ := cos.AsInt(d.Resolve(fd["FirstChar"]))
	if ws, ok := cos.AsArray(d.Resolve(fd["Widths"])); ok {
		for i, w := range ws {
			c := first + i
			if c < 0 || c > 255 {
				continue
			}
			if v, ok := numOf(d, w); ok {
				f.widths[c] = v / 1000
				f.hasWidth[c] = true
			}
		}
	}
	if m, ok := std14.Lookup(stdName); ok && (!f.Embedded || isStd) {
		if f.Ascent == 0 {
			f.Ascent, f.Descent = m.Ascent/1000, m.Descent/1000
		}
		for c := 0; c < 256; c++ {
			if f.hasWidth[c] {
				continue
			}
			n := f.names[c]
			if n == "" {
				continue
			}
			if w, ok := m.Width(n); ok {
				f.widths[c] = w / 1000
				f.hasWidth[c] = true
			}
		}
	}
	if f.Ascent == 0 {
		f.Ascent, f.Descent = 0.8, -0.2
	}
	if f.Substituted && f.prog != nil {
		for c := 0; c < 256; c++ {
			g := int(f.codeGID[c])
			if g < 0 || !f.hasWidth[c] || f.widths[c] <= 0 {
				continue
			}
			aw := f.prog.advance(g)
			if aw > 0 {
				s := f.widths[c] / aw
				if s > 0.5 && s < 2 && math.Abs(s-1) > 0.02 {
					f.hscale[c] = s
				}
			}
		}
	}
}

func (f *Font) loadStd(name string) {
	data, ok := std14.FontFile(name)
	if !ok {
		return
	}
	f.prog = parseProgram(data)
	if m, ok := std14.Lookup(name); ok {
		f.Flags |= m.Flags & 0x3
		f.ItalicAngle = m.ItalicAngle
	}
	if sp, ok := f.prog.(*sfntProg); ok {
		f.subst = sp.f
	}
	if cp, ok := f.prog.(*cffProg); ok {
		f.substCFF = cp.f
	}
}

func (f *Font) mapSimpleGlyphs(hasBase, hasDiffs, hasEnc bool) {
	p := f.prog
	if p == nil {
		return
	}
	switch prog := p.(type) {
	case *sfntProg:
		f.mapTrueType(prog.f, hasBase, hasDiffs, hasEnc)
		return
	case *cffProg:
		if prog.f.IsCID() {
			for c := 0; c < 256; c++ {
				if g, ok := prog.f.GIDForCID(c); ok {
					f.codeGID[c] = int32(g)
				}
			}
			return
		}
		var builtin [256]int
		hasB := false
		if f.Embedded {
			builtin, hasB = prog.f.Encoding()
		}
		for c := 0; c < 256; c++ {
			n := f.names[c]
			if n != "" {
				if g, ok := prog.f.GlyphByName(n); ok {
					f.codeGID[c] = int32(g)
					continue
				}
				if g, ok := glyphByAltName(p, n); ok {
					f.codeGID[c] = int32(g)
					continue
				}
			}
			if hasB && builtin[c] > 0 {
				f.codeGID[c] = int32(builtin[c])
			}
		}
		return
	}
	for c := 0; c < 256; c++ {
		n := f.names[c]
		if n == "" {
			continue
		}
		if g, ok := p.byName(n); ok {
			f.codeGID[c] = int32(g)
		} else if g, ok := glyphByAltName(p, n); ok {
			f.codeGID[c] = int32(g)
		}
	}
}

func glyphByAltName(p program, n string) (int, bool) {
	u := encoding.ToUnicode(n)
	if u == "" {
		return 0, false
	}
	r, _ := utf8.DecodeRuneInString(u)
	alt := encoding.NameForRune(r)
	if alt != n {
		if g, ok := p.byName(alt); ok {
			return g, true
		}
	}
	return 0, false
}

func (f *Font) mapTrueType(sf *sfnt.Font, hasBase, hasDiffs, hasEnc bool) {
	has30, has31, has10 := false, false, false
	for _, c := range sf.Cmaps() {
		switch {
		case c.PlatformID == 3 && c.EncodingID == 0:
			has30 = true
		case c.PlatformID == 3 && (c.EncodingID == 1 || c.EncodingID == 10):
			has31 = true
		case c.PlatformID == 1 && c.EncodingID == 0:
			has10 = true
		}
	}
	useSymbolic := f.Embedded && (f.symbolic() && !hasDiffs || !hasBase) && has30
	for c := 0; c < 256; c++ {
		if useSymbolic {
			for _, off := range []uint32{0, 0xf000, 0xf100, 0xf200} {
				if g, ok := sf.Lookup(3, 0, uint32(c)+off); ok && g > 0 {
					f.codeGID[c] = int32(g)
					break
				}
			}
			if f.codeGID[c] < 0 && has10 {
				if g, ok := sf.Lookup(1, 0, uint32(c)); ok && g > 0 {
					f.codeGID[c] = int32(g)
				}
			}
			continue
		}
		n := f.names[c]
		if n != "" {
			if u := encoding.ToUnicode(n); u != "" && has31 {
				r, _ := utf8.DecodeRuneInString(u)
				if g, ok := sf.Lookup(3, 1, uint32(r)); ok && g > 0 {
					f.codeGID[c] = int32(g)
					continue
				}
				if g, ok := sf.Lookup(3, 10, uint32(r)); ok && g > 0 {
					f.codeGID[c] = int32(g)
					continue
				}
			}
			if g, ok := sf.GlyphByName(n); ok && g > 0 {
				f.codeGID[c] = int32(g)
				continue
			}
			if has10 {
				if mc := macCode(n); mc >= 0 {
					if g, ok := sf.Lookup(1, 0, uint32(mc)); ok && g > 0 {
						f.codeGID[c] = int32(g)
						continue
					}
				}
			}
			if !f.Embedded {
				if u := encoding.ToUnicode(n); u != "" {
					r, _ := utf8.DecodeRuneInString(u)
					if g, ok := sf.LookupRune(r); ok && g > 0 {
						f.codeGID[c] = int32(g)
						continue
					}
				}
			}
		}
		if has30 {
			for _, off := range []uint32{0, 0xf000} {
				if g, ok := sf.Lookup(3, 0, uint32(c)+off); ok && g > 0 {
					f.codeGID[c] = int32(g)
					break
				}
			}
			if f.codeGID[c] >= 0 {
				continue
			}
		}
		if has10 {
			if g, ok := sf.Lookup(1, 0, uint32(c)); ok && g > 0 {
				f.codeGID[c] = int32(g)
				continue
			}
		}
		if has31 && n == "" {
			if g, ok := sf.Lookup(3, 1, uint32(c)); ok && g > 0 {
				f.codeGID[c] = int32(g)
				continue
			}
		}
		if !has30 && !has31 && !has10 && f.Embedded && c < sf.NumGlyphs() {
			f.codeGID[c] = int32(c)
		}
	}
}

func macCode(name string) int {
	for i, n := range encoding.MacRoman {
		if n == name {
			return i
		}
	}
	return -1
}

func (f *Font) loadType3(d *cos.Doc, fd cos.Dict) {
	f.simple = true
	t := &Type3{Matrix: geom.Matrix{0.001, 0, 0, 0.001, 0, 0}}
	if arr, ok := cos.AsArray(d.Resolve(fd["FontMatrix"])); ok && len(arr) == 6 {
		var m geom.Matrix
		okAll := true
		for i := range 6 {
			v, ok := numOf(d, arr[i])
			if !ok {
				okAll = false
			}
			m[i] = v
		}
		if okAll && m.Det() != 0 {
			t.Matrix = m
		}
	}
	t.Procs = dictOf(d, fd["CharProcs"])
	t.Resources = dictOf(d, fd["Resources"])
	f.Type3 = t
	f.Embedded = true
	f.descriptor(d, dictOf(d, fd["FontDescriptor"]))
	enc := dictOf(d, fd["Encoding"])
	if enc != nil {
		if n := nameOf(d, enc["BaseEncoding"]); n != "" {
			if b, ok := encoding.ByName(n); ok {
				f.names = *b
			}
		}
		diffs, _ := cos.AsArray(d.Resolve(enc["Differences"]))
		code := 0
		for _, v := range diffs {
			switch x := d.Resolve(v).(type) {
			case cos.Int:
				code = int(x)
			case cos.Real:
				code = int(x)
			case cos.Name:
				if code >= 0 && code < 256 {
					f.names[code] = string(x)
				}
				code++
			}
		}
	}
	first, _ := cos.AsInt(d.Resolve(fd["FirstChar"]))
	if ws, ok := cos.AsArray(d.Resolve(fd["Widths"])); ok {
		for i, w := range ws {
			c := first + i
			if c < 0 || c > 255 {
				continue
			}
			if v, ok := numOf(d, w); ok {
				p := t.Matrix.ApplyVector(geom.Point{X: v})
				f.widths[c] = p.X
				f.hasWidth[c] = true
			}
		}
	}
	f.Ascent, f.Descent = 0.8, -0.2
	if bb, ok := cos.AsArray(d.Resolve(fd["FontBBox"])); ok && len(bb) == 4 {
		y0, _ := numOf(d, bb[1])
		y1, _ := numOf(d, bb[3])
		a := t.Matrix.ApplyVector(geom.Point{Y: y1}).Y
		b := t.Matrix.ApplyVector(geom.Point{Y: y0}).Y
		if a > b && a-b < 10 && a-b > 0.01 {
			f.Ascent, f.Descent = a, b
		}
	}
}

func (f *Font) loadType0(d *cos.Doc, fd cos.Dict) {
	encObj := d.Resolve(fd["Encoding"])
	switch e := encObj.(type) {
	case cos.Name:
		f.cmap, _ = cmap.Predefined(string(e))
		if strings.HasPrefix(string(e), "Uni") && (strings.Contains(string(e), "UCS2") || strings.Contains(string(e), "UTF16")) {
			f.uniCMap = true
		}
	case *cos.Stream:
		if data, _ := d.StreamData(e); len(data) > 0 {
			f.cmap, _ = cmap.Parse(data, cmap.Predefined)
			if f.cmap != nil {
				if v, ok := cos.AsInt(d.Resolve(e.Dict["WMode"])); ok {
					f.cmap.Vertical = v == 1
				}
				if u := nameOf(d, e.Dict["UseCMap"]); u != "" && f.cmap.NumCIDRanges() == 0 {
					if p, err := cmap.Predefined(u); err == nil {
						f.cmap.SetParent(p)
					}
				}
			}
		}
	}
	if f.cmap == nil {
		f.cmap, _ = cmap.Predefined("Identity-H")
	}
	f.Vertical = f.cmap.Vertical
	descs, _ := cos.AsArray(d.Resolve(fd["DescendantFonts"]))
	var cf cos.Dict
	if len(descs) > 0 {
		cf = dictOf(d, descs[0])
	}
	if cf == nil {
		cf = cos.Dict{}
	}
	if sub := nameOf(d, cf["Subtype"]); sub == "CIDFontType2" {
		f.Kind = KindCIDType2
	} else {
		f.Kind = KindCIDType0
	}
	if f.BaseFont == "" {
		f.BaseFont = nameOf(d, cf["BaseFont"])
	}
	if si := dictOf(d, cf["CIDSystemInfo"]); si != nil {
		o, _ := cos.AsString(d.Resolve(si["Ordering"]))
		f.ordering = o
	}
	if f.ordering == "" || f.ordering == "Identity" {
		if f.cmap.Ordering != "" && f.cmap.Ordering != "Identity" {
			f.ordering = f.cmap.Ordering
		}
	}
	desc := dictOf(d, cf["FontDescriptor"])
	f.descriptor(d, desc)
	f.prog = f.embedded(d, desc)
	f.Embedded = f.prog != nil
	f.dw = 1
	if v, ok := numOf(d, cf["DW"]); ok {
		f.dw = v / 1000
	}
	f.parseW(d, cf["W"])
	f.dw2 = [2]float64{0.88, -1}
	if arr, ok := cos.AsArray(d.Resolve(cf["DW2"])); ok && len(arr) == 2 {
		a, _ := numOf(d, arr[0])
		b, _ := numOf(d, arr[1])
		f.dw2 = [2]float64{a / 1000, b / 1000}
	}
	if f.Vertical {
		f.parseW2(d, cf["W2"])
	}
	if f.Kind == KindCIDType2 {
		switch m := d.Resolve(cf["CIDToGIDMap"]).(type) {
		case *cos.Stream:
			if data, _ := d.StreamData(m); len(data) >= 2 {
				f.cidGID = make([]uint16, len(data)/2)
				for i := range f.cidGID {
					f.cidGID[i] = uint16(data[2*i])<<8 | uint16(data[2*i+1])
				}
			}
		default:
			f.cidIdentity = true
		}
	}
	switch f.ordering {
	case "GB1", "CNS1", "Japan1", "Korea1":
		f.ucs2, _ = cmap.UCS2(f.ordering)
	}
	if !f.Embedded {
		f.Substituted = true
		ord := f.ordering
		if ord == "" || ord == "Identity" {
			ord = guessOrdering(f.BaseFont)
		}
		if ord != "" {
			serif := f.Flags&2 != 0 || isSerifCJK(f.BaseFont)
			if sf := SystemCJK(ord, serif); sf != nil {
				f.subst = sf
				f.prog = &sfntProg{f: sf, scale: 1 / float64(max(sf.UnitsPerEm(), 1))}
			}
		}
		if f.prog == nil {
			name := std14.Substitute(f.BaseFont, f.Flags, 0)
			f.loadStd(name)
		}
	}
	if f.Ascent == 0 {
		f.Ascent, f.Descent = 0.88, -0.12
	}
	if f.toUnicode == nil && f.ucs2 == nil && !f.uniCMap {
		if sp, ok := f.prog.(*sfntProg); ok && f.Embedded {
			f.gidUnicode = reverseCmap(sp.f)
		}
	}
}

func guessOrdering(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "simsun") || strings.Contains(n, "simhei") || strings.Contains(n, "song") || strings.Contains(n, "hei") || strings.Contains(n, "kai") || strings.Contains(n, "fangsong") || strings.Contains(n, "yahei") || strings.Contains(n, "stsong") || strings.Contains(n, "gb"):
		return "GB1"
	case strings.Contains(n, "ming") || strings.Contains(n, "big5") || strings.Contains(n, "jhenghei"):
		return "CNS1"
	case strings.Contains(n, "mincho") || strings.Contains(n, "gothic") || strings.Contains(n, "meiryo") || strings.Contains(n, "kozuka") || strings.Contains(n, "hiragino") || strings.Contains(n, "msgothic"):
		return "Japan1"
	case strings.Contains(n, "batang") || strings.Contains(n, "gulim") || strings.Contains(n, "dotum") || strings.Contains(n, "malgun") || strings.Contains(n, "myungjo"):
		return "Korea1"
	}
	for _, r := range name {
		if r >= 0x2e80 {
			return "GB1"
		}
	}
	return ""
}

func isSerifCJK(name string) bool {
	n := strings.ToLower(name)
	for _, k := range []string{"song", "ming", "mincho", "batang", "myungjo", "kai", "fangsong", "serif"} {
		if strings.Contains(n, k) {
			return true
		}
	}
	return false
}

func reverseCmap(sf *sfnt.Font) map[int]rune {
	m := map[int]rune{}
	n := sf.NumGlyphs()
	if n > 70000 {
		return m
	}
	ranges := [][2]rune{{0x20, 0x2fff}, {0x3000, 0x9fff}, {0xac00, 0xd7af}, {0xf900, 0xffef}}
	for _, rg := range ranges {
		for r := rg[0]; r <= rg[1]; r++ {
			if g, ok := sf.LookupRune(r); ok && g > 0 {
				if _, seen := m[g]; !seen {
					m[g] = r
				}
			}
		}
	}
	return m
}

func (f *Font) parseW(d *cos.Doc, o cos.Object) {
	arr, ok := cos.AsArray(d.Resolve(o))
	if !ok {
		return
	}
	for i := 0; i < len(arr); {
		first, ok := numOf(d, arr[i])
		if !ok {
			i++
			continue
		}
		if i+1 >= len(arr) {
			break
		}
		if ws, ok := cos.AsArray(d.Resolve(arr[i+1])); ok {
			for j, w := range ws {
				if v, ok := numOf(d, w); ok {
					c := uint32(first) + uint32(j)
					f.cidW = append(f.cidW, cidWidth{c, c, v / 1000})
				}
			}
			i += 2
			continue
		}
		if i+2 >= len(arr) {
			break
		}
		last, _ := numOf(d, arr[i+1])
		w, _ := numOf(d, arr[i+2])
		if last >= first {
			f.cidW = append(f.cidW, cidWidth{uint32(first), uint32(last), w / 1000})
		}
		i += 3
	}
	sortWidths(f.cidW)
}

func (f *Font) parseW2(d *cos.Doc, o cos.Object) {
	arr, ok := cos.AsArray(d.Resolve(o))
	if !ok {
		return
	}
	for i := 0; i < len(arr); {
		first, ok := numOf(d, arr[i])
		if !ok || i+1 >= len(arr) {
			i++
			continue
		}
		if vs, ok := cos.AsArray(d.Resolve(arr[i+1])); ok {
			for j := 0; j+2 < len(vs); j += 3 {
				w1, _ := numOf(d, vs[j])
				vx, _ := numOf(d, vs[j+1])
				vy, _ := numOf(d, vs[j+2])
				c := uint32(first) + uint32(j/3)
				f.cidV = append(f.cidV, cidVert{c, c, w1 / 1000, vx / 1000, vy / 1000})
			}
			i += 2
			continue
		}
		if i+4 >= len(arr) {
			break
		}
		last, _ := numOf(d, arr[i+1])
		w1, _ := numOf(d, arr[i+2])
		vx, _ := numOf(d, arr[i+3])
		vy, _ := numOf(d, arr[i+4])
		f.cidV = append(f.cidV, cidVert{uint32(first), uint32(last), w1 / 1000, vx / 1000, vy / 1000})
		i += 5
	}
}

func sortWidths(w []cidWidth) {
	for i := 1; i < len(w); i++ {
		for j := i; j > 0 && w[j].lo < w[j-1].lo; j-- {
			w[j], w[j-1] = w[j-1], w[j]
		}
	}
}

func (f *Font) cidWidth(cid uint32) float64 {
	lo, hi := 0, len(f.cidW)
	for lo < hi {
		m := (lo + hi) / 2
		if f.cidW[m].lo <= cid {
			lo = m + 1
		} else {
			hi = m
		}
	}
	for i := lo - 1; i >= 0 && i >= lo-4; i-- {
		if cid >= f.cidW[i].lo && cid <= f.cidW[i].hi {
			return f.cidW[i].w
		}
	}
	return f.dw
}

func (f *Font) cidVertical(cid uint32, w0 float64) (float64, geom.Point) {
	for _, v := range f.cidV {
		if cid >= v.lo && cid <= v.hi {
			return v.w1, geom.Point{X: v.vx, Y: v.vy}
		}
	}
	return f.dw2[1], geom.Point{X: w0 / 2, Y: f.dw2[0]}
}

func (f *Font) IsSimple() bool { return f.simple }

func (f *Font) Decode(s []byte, out []Glyph) []Glyph {
	if f.simple {
		for _, b := range s {
			out = append(out, f.simpleGlyph(b))
		}
		return out
	}
	for len(s) > 0 {
		code, n := f.cmap.Next(s)
		if n <= 0 {
			n = 1
		}
		out = append(out, f.cidGlyph(code, n))
		s = s[n:]
	}
	return out
}

func (f *Font) simpleGlyph(b byte) Glyph {
	g := Glyph{Code: uint32(b), Len: 1, CID: uint32(b), GID: int(f.codeGID[b]), Space: b == 32, Name: f.names[b]}
	switch {
	case f.hasWidth[b]:
		g.Advance = f.widths[b]
	case f.Type3 != nil:
		g.Advance = 0
	case f.prog != nil && g.GID >= 0:
		g.Advance = f.prog.advance(g.GID)
	default:
		g.Advance = f.missingWidth
	}
	g.HScale = f.hscale[b]
	g.Unicode = f.unicodeSimple(b)
	return g
}

func (f *Font) unicodeSimple(b byte) string {
	if f.toUnicode != nil {
		if s, ok := f.toUnicode.Unicode(uint32(b)); ok {
			return s
		}
		if !f.hasEncoding && f.Type3 == nil {
			return ""
		}
	}
	if n := f.names[b]; n != "" {
		if u := encoding.ToUnicode(n); u != "" {
			return u
		}
		if r, ok := glyphNameCode(n, f.hexNames); ok {
			if f.baseEnc != nil && r == rune(b) && f.baseEnc[b] != "" {
				return encoding.ToUnicode(f.baseEnc[b])
			}
			return string(r)
		}
	}
	if sp, ok := f.prog.(*sfntProg); ok && f.Embedded && f.codeGID[b] >= 0 {
		if n := sp.f.GlyphName(int(f.codeGID[b])); n != "" {
			if u := encoding.ToUnicode(n); u != "" {
				return u
			}
		}
	}
	if f.symbolic() && b >= 0x20 {
		return string(rune(b))
	}
	if b >= 0x20 && b < 0x7f {
		return string(rune(b))
	}
	if n := encoding.WinAnsi[b]; n != "" && b >= 0xa0 {
		return encoding.ToUnicode(n)
	}
	return ""
}

func jsNumber(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

func jsParseHex(s string) float64 {
	s = strings.TrimLeft(s, " \t\n\r\f\v")
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	if len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		s = s[2:]
	}
	v, n := 0.0, 0
	for ; n < len(s); n++ {
		c := s[n]
		var d byte
		switch {
		case c >= '0' && c <= '9':
			d = c - '0'
		case c >= 'a' && c <= 'f':
			d = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			d = c - 'A' + 10
		default:
			goto done
		}
		v = v*16 + float64(d)
	}
done:
	if n == 0 {
		return math.NaN()
	}
	if neg {
		v = -v
	}
	return v
}

func glyphNameCode(n string, hex bool) (rune, bool) {
	v := math.NaN()
	switch n[0] {
	case 'G':
		if len(n) == 3 {
			v = jsParseHex(n[1:])
		}
	case 'g':
		if len(n) == 5 {
			v = jsParseHex(n[1:])
		}
	case 'C', 'c':
		if len(n) >= 3 && len(n) <= 4 {
			if hex {
				v = jsParseHex(n[1:])
			} else {
				v = jsNumber(n[1:])
			}
		}
	}
	if v > 0 && v <= 0x10ffff && v == math.Trunc(v) {
		return rune(v), true
	}
	return 0, false
}

func (f *Font) cidGlyph(code uint32, n int) Glyph {
	cid, ok := f.cmap.CID(code)
	if !ok {
		cid = 0
	}
	g := Glyph{Code: code, Len: n, CID: cid, GID: -1, Space: n == 1 && code == 32}
	g.Advance = f.cidWidth(cid)
	if f.Vertical {
		g.VAdvance, g.VOrigin = f.cidVertical(cid, g.Advance)
	}
	g.Unicode = f.unicodeCID(code, cid)
	g.GID = f.cidToGID(cid, g.Unicode)
	return g
}

func (f *Font) unicodeCID(code, cid uint32) string {
	if f.toUnicode != nil {
		if s, ok := f.toUnicode.Unicode(code); ok {
			return s
		}
	}
	if f.uniCMap {
		if code >= 0xd800 && code < 0xe000 {
			return ""
		}
		return string(rune(code))
	}
	if f.ucs2 != nil {
		if s, ok := f.ucs2.Unicode(cid); ok {
			return s
		}
	}
	if f.gidUnicode != nil {
		g := f.cidToGID(cid, "")
		if r, ok := f.gidUnicode[g]; ok {
			return string(r)
		}
	}
	return ""
}

func (f *Font) cidToGID(cid uint32, uni string) int {
	if !f.Embedded {
		if f.subst != nil && uni != "" {
			r, _ := utf8.DecodeRuneInString(uni)
			if g, ok := f.subst.LookupRune(r); ok {
				return g
			}
			return 0
		}
		if f.substCFF != nil && uni != "" {
			r, _ := utf8.DecodeRuneInString(uni)
			if g, ok := f.substCFF.GlyphByName(encoding.NameForRune(r)); ok {
				return g
			}
		}
		return -1
	}
	if f.cffCID != nil {
		if g, ok := f.cffCID.GIDForCID(int(cid)); ok {
			return g
		}
		return 0
	}
	if f.cidGID != nil {
		if int(cid) < len(f.cidGID) {
			return int(f.cidGID[cid])
		}
		return 0
	}
	if f.Kind == KindCIDType2 || f.cidIdentity {
		return int(cid)
	}
	return int(cid)
}

type glyphPath struct {
	p *geom.Path
	b geom.Rect
}

func (f *Font) Path(g *Glyph) *geom.Path {
	p, _ := f.PathBounds(g)
	return p
}

func (f *Font) PathBounds(g *Glyph) (*geom.Path, geom.Rect) {
	if f.prog == nil || g.GID < 0 {
		return nil, geom.Rect{}
	}
	f.mu.RLock()
	gp, ok := f.paths[g.GID]
	f.mu.RUnlock()
	if ok {
		return gp.p, gp.b
	}
	p, _ := f.prog.path(g.GID)
	if p == nil {
		p = &geom.Path{}
	}
	gp = glyphPath{p, p.Bounds()}
	f.mu.Lock()
	if len(f.paths) > 8192 {
		clear(f.paths)
	}
	f.paths[g.GID] = gp
	f.mu.Unlock()
	return gp.p, gp.b
}

func (f *Font) HasProgram() bool { return f.prog != nil }

func (f *Font) Ordering() string { return f.ordering }
