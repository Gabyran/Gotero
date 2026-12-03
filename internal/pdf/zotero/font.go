package zotero

import (
	"sync"
	"unicode"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/font/cmap"
	"gotero/internal/pdf/font/encoding"
	"gotero/internal/pdf/font/std14"
)

type freeTextFace struct {
	base      cos.Name
	cmap      string
	ordering  string
	supp      int
	bbox      [4]int
	ascent    int
	descent   int
	capHeight int
	stemV     int
}

const (
	faceHelvetica uint8 = iota
	faceGB1
	faceJapan1
	faceKorea1
	faceCNS1
	numFreeTextFaces
)

var freeTextFaces = [numFreeTextFaces]freeTextFace{
	{base: "Helvetica"},
	{"STSong-Light", "UniGB-UTF16-H", "GB1", 4, [4]int{-25, -254, 1000, 880}, 880, -120, 880, 93},
	{"KozMinPro-Regular", "UniJIS-UTF16-H", "Japan1", 4, [4]int{-195, -272, 1110, 1075}, 880, -120, 740, 86},
	{"HYSMyeongJo-Medium", "UniKS-UTF16-H", "Korea1", 1, [4]int{-28, -148, 1001, 880}, 880, -148, 880, 91},
	{"MSung-Light", "UniCNS-UTF16-H", "CNS1", 4, [4]int{-160, -259, 1015, 888}, 880, -120, 880, 93},
}

type freeTextGlyph struct {
	r     rune
	face  uint8
	n     uint8
	brk   bool
	code  [4]byte
	width float64
}

type ansiGlyph struct {
	code  byte
	width float64
}

var (
	freeTextAnsiOnce sync.Once
	freeTextAnsi     map[rune]ansiGlyph
)

func freeTextAnsiTable() map[rune]ansiGlyph {
	freeTextAnsiOnce.Do(func() {
		m := map[rune]ansiGlyph{}
		helv, ok := std14.Lookup("Helvetica")
		if !ok {
			freeTextAnsi = m
			return
		}
		for c := 32; c < 256; c++ {
			name := encoding.WinAnsi[c]
			if name == "" || c == 127 {
				continue
			}
			w, ok := helv.Width(name)
			if !ok {
				continue
			}
			rs := []rune(encoding.ToUnicode(name))
			if len(rs) != 1 {
				continue
			}
			r := rs[0]
			if c == 0xa0 {
				r = 0xa0
			} else if c == 0xad {
				r = 0xad
			}
			if _, dup := m[r]; !dup {
				m[r] = ansiGlyph{code: byte(c), width: w}
			}
		}
		freeTextAnsi = m
	})
	return freeTextAnsi
}

func freeTextCJKFace(text string) uint8 {
	face := faceGB1
	for _, r := range text {
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			return faceJapan1
		case unicode.Is(unicode.Hangul, r):
			face = faceKorea1
		}
	}
	return face
}

func freeTextGlyphs(text string, out []freeTextGlyph) ([]freeTextGlyph, bool) {
	ansi := freeTextAnsiTable()
	out = out[:0]
	var order []uint8
	var maps [numFreeTextFaces]*cmap.CMap
	var tried [numFreeTextFaces]bool
	rs := []rune(text)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch r {
		case '\r':
			if i+1 < len(rs) && rs[i+1] == '\n' {
				continue
			}
			out = append(out, freeTextGlyph{r: '\n', brk: true})
			continue
		case '\n', 0x2028, 0x2029:
			out = append(out, freeTextGlyph{r: '\n', brk: true})
			continue
		case '\t':
			r = ' '
		}
		if a, ok := ansi[r]; ok {
			out = append(out, freeTextGlyph{r: r, face: faceHelvetica, n: 1, code: [4]byte{a.code}, width: a.width})
			continue
		}
		if r < 0x20 {
			return nil, false
		}
		if order == nil {
			p := freeTextCJKFace(text)
			order = []uint8{p}
			for _, f := range []uint8{faceGB1, faceJapan1, faceKorea1, faceCNS1} {
				if f != p {
					order = append(order, f)
				}
			}
		}
		g := freeTextGlyph{r: r, width: 1000}
		var code uint32
		if r < 0x10000 {
			g.n = 2
			g.code = [4]byte{byte(r >> 8), byte(r)}
			code = uint32(r)
		} else {
			v := r - 0x10000
			hi, lo := 0xd800+(v>>10), 0xdc00+(v&0x3ff)
			g.n = 4
			g.code = [4]byte{byte(hi >> 8), byte(hi), byte(lo >> 8), byte(lo)}
			code = uint32(hi)<<16 | uint32(lo)
		}
		found := false
		for _, f := range order {
			if !tried[f] {
				tried[f] = true
				maps[f], _ = cmap.Predefined(freeTextFaces[f].cmap)
			}
			if maps[f] == nil {
				continue
			}
			if cid, ok := maps[f].CID(code); ok && cid != 0 {
				g.face = f
				found = true
				break
			}
		}
		if !found {
			return nil, false
		}
		out = append(out, g)
	}
	return out, true
}

func freeTextLines(gs []freeTextGlyph, fontSize, maxWidth float64, out [][2]int) [][2]int {
	out = out[:0]
	start, n := 0, 0
	width := 0.0
	for i := 0; i < len(gs); i++ {
		g := &gs[i]
		if g.brk {
			out = append(out, [2]int{start, i})
			start, n, width = i+1, 0, 0
			continue
		}
		if g.r == ' ' {
			next := 0.0
			for j := i + 1; j < len(gs) && gs[j].r != ' ' && !gs[j].brk; j++ {
				next += gs[j].width / 1000 * fontSize
			}
			if width+next > maxWidth && n > 0 {
				out = append(out, [2]int{start, i})
				start, n, width = i+1, 0, 0
				continue
			}
		}
		n++
		width += g.width / 1000 * fontSize
	}
	if n > 0 {
		out = append(out, [2]int{start, len(gs)})
	}
	return out
}

func (w *annotWriter) fontRef(face uint8) cos.Ref {
	if r := w.fonts[face]; r.Num != 0 {
		return r
	}
	u := w.u
	f := freeTextFaces[face]
	ref := u.Alloc()
	if face == faceHelvetica {
		u.Set(ref, cos.Dict{
			"Type":     cos.Name("Font"),
			"Subtype":  cos.Name("Type1"),
			"BaseFont": f.base,
			"Encoding": cos.Name("WinAnsiEncoding"),
		})
		w.fonts[face] = ref
		return ref
	}
	desc := u.Alloc()
	cid := u.Alloc()
	u.Set(desc, cos.Dict{
		"Type":        cos.Name("FontDescriptor"),
		"FontName":    f.base,
		"Flags":       cos.Int(6),
		"FontBBox":    cos.Array{cos.Int(f.bbox[0]), cos.Int(f.bbox[1]), cos.Int(f.bbox[2]), cos.Int(f.bbox[3])},
		"ItalicAngle": cos.Int(0),
		"Ascent":      cos.Int(f.ascent),
		"Descent":     cos.Int(f.descent),
		"CapHeight":   cos.Int(f.capHeight),
		"StemV":       cos.Int(f.stemV),
	})
	u.Set(cid, cos.Dict{
		"Type":     cos.Name("Font"),
		"Subtype":  cos.Name("CIDFontType0"),
		"BaseFont": f.base,
		"CIDSystemInfo": cos.Dict{
			"Registry":   cos.String("Adobe"),
			"Ordering":   cos.String(f.ordering),
			"Supplement": cos.Int(f.supp),
		},
		"FontDescriptor": desc,
		"DW":             cos.Int(1000),
	})
	u.Set(ref, cos.Dict{
		"Type":            cos.Name("Font"),
		"Subtype":         cos.Name("Type0"),
		"BaseFont":        f.base,
		"Encoding":        cos.Name(f.cmap),
		"DescendantFonts": cos.Array{cid},
	})
	w.fonts[face] = ref
	return ref
}
