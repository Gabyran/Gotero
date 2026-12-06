package pdf2zh

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"unicode"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/font/cmap"
	"gotero/internal/pdf/font/encoding"
	"gotero/internal/pdf/font/std14"
)

type fontFace uint8

const (
	faceHelvetica fontFace = iota
	faceGB1
	faceJapan1
	faceKorea1
	faceCNS1
	numFontFaces
)

type fontFaceSpec struct {
	resName   cos.Name
	base      cos.Name
	cmapName  string
	ordering  string
	supp      int
	bbox      [4]int
	ascent    int
	descent   int
	capHeight int
	stemV     int
}

var fontFaceSpecs = [numFontFaces]fontFaceSpec{
	{resName: "GoteroP2Z_H", base: "Helvetica"},
	{resName: "GoteroP2Z_GB", base: "STSong-Light", cmapName: "UniGB-UTF16-H", ordering: "GB1", supp: 4, bbox: [4]int{-25, -254, 1000, 880}, ascent: 880, descent: -120, capHeight: 880, stemV: 93},
	{resName: "GoteroP2Z_JP", base: "KozMinPro-Regular", cmapName: "UniJIS-UTF16-H", ordering: "Japan1", supp: 4, bbox: [4]int{-195, -272, 1110, 1075}, ascent: 880, descent: -120, capHeight: 740, stemV: 86},
	{resName: "GoteroP2Z_KR", base: "HYSMyeongJo-Medium", cmapName: "UniKS-UTF16-H", ordering: "Korea1", supp: 1, bbox: [4]int{-28, -148, 1001, 880}, ascent: 880, descent: -148, capHeight: 880, stemV: 91},
	{resName: "GoteroP2Z_TC", base: "MSung-Light", cmapName: "UniCNS-UTF16-H", ordering: "CNS1", supp: 4, bbox: [4]int{-160, -259, 1015, 888}, ascent: 880, descent: -120, capHeight: 880, stemV: 93},
}

type ansiEntry struct {
	code  byte
	width float64
}

var (
	ansiOnce  sync.Once
	ansiTable map[rune]ansiEntry
)

func loadAnsiTable() map[rune]ansiEntry {
	ansiOnce.Do(func() {
		m := map[rune]ansiEntry{}
		helv, ok := std14.Lookup("Helvetica")
		if !ok {
			ansiTable = m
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
				m[r] = ansiEntry{code: byte(c), width: w}
			}
		}
		ansiTable = m
	})
	return ansiTable
}

type pdfGlyph struct {
	r     rune
	face  fontFace
	n     uint8
	brk   bool
	code  [4]byte
	width float64 // in 1/1000 em units
}

func primaryCJKFace(toLang, text string) fontFace {
	low := strings.ToLower(strings.TrimSpace(toLang))
	switch {
	case strings.HasPrefix(low, "ja"):
		return faceJapan1
	case strings.HasPrefix(low, "ko"):
		return faceKorea1
	case strings.HasPrefix(low, "zh-tw") || strings.HasPrefix(low, "zh-hk") || strings.HasPrefix(low, "zh-hant"):
		return faceCNS1
	}
	for _, r := range text {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			return faceJapan1
		}
		if unicode.Is(unicode.Hangul, r) {
			return faceKorea1
		}
	}
	return faceGB1
}

// encodeGlyphs maps Unicode text into PDF glyphs using Helvetica (WinAnsi) for
// ASCII/Latin and standard Adobe CID CJK fonts (GB1/CNS1/Japan1/Korea1) for CJK.
func encodeGlyphs(text, toLang string) []pdfGlyph {
	ansi := loadAnsiTable()
	primary := primaryCJKFace(toLang, text)
	order := []fontFace{primary}
	for _, f := range []fontFace{faceGB1, faceCNS1, faceJapan1, faceKorea1} {
		if f != primary {
			order = append(order, f)
		}
	}
	var maps [numFontFaces]*cmap.CMap
	var tried [numFontFaces]bool

	rs := []rune(text)
	out := make([]pdfGlyph, 0, len(rs))
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch r {
		case '\r':
			if i+1 < len(rs) && rs[i+1] == '\n' {
				continue
			}
			out = append(out, pdfGlyph{r: '\n', brk: true})
			continue
		case '\n', 0x2028, 0x2029:
			out = append(out, pdfGlyph{r: '\n', brk: true})
			continue
		case '\t':
			r = ' '
		}
		if a, ok := ansi[r]; ok {
			out = append(out, pdfGlyph{r: r, face: faceHelvetica, n: 1, code: [4]byte{a.code}, width: a.width})
			continue
		}
		if r < 0x20 {
			continue
		}
		g := pdfGlyph{r: r, width: 1000}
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
				maps[f], _ = cmap.Predefined(fontFaceSpecs[f].cmapName)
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
			// Fallback to primary CJK face or ASCII space so we never drop an entire paragraph.
			if a, ok := ansi['?']; ok {
				out = append(out, pdfGlyph{r: '?', face: faceHelvetica, n: 1, code: [4]byte{a.code}, width: a.width})
			}
			continue
		}
		out = append(out, g)
	}
	return out
}

func isNoLineStartPunct(r rune) bool {
	switch r {
	case '，', '。', '、', '；', '：', '？', '！', '）', '】', '》', '」', '』', '”', '’', '.', ',', ';', ':', '?', '!', ')', ']':
		return true
	}
	return false
}

// wrapGlyphLines wraps encoded glyphs into visual lines fitting maxWidth at fontSize.
// Supports both CJK character-level wrapping (with basic kinsoku) and Latin word wrapping.
func wrapGlyphLines(gs []pdfGlyph, fontSize, maxWidth float64) [][2]int {
	if len(gs) == 0 || maxWidth <= 0 || fontSize <= 0 {
		return nil
	}
	var lines [][2]int
	start := 0
	width := 0.0
	lastBreak := -1 // index after last good break point (space or CJK char)

	for i := 0; i < len(gs); i++ {
		g := &gs[i]
		if g.brk {
			lines = append(lines, [2]int{start, i})
			start = i + 1
			width = 0
			lastBreak = -1
			continue
		}
		gw := g.width / 1000.0 * fontSize
		if width+gw > maxWidth && i > start {
			cut := i
			if lastBreak > start {
				cut = lastBreak
			}
			// Avoid breaking right before closing/trailing punctuation if possible.
			if cut < len(gs) && isNoLineStartPunct(gs[cut].r) && cut-1 > start {
				// Allow slight overflow or pull one char to next line cleanly.
				if cut == i {
					cut = i - 1
				}
			}
			end := cut
			for end > start && gs[end-1].r == ' ' {
				end--
			}
			lines = append(lines, [2]int{start, end})
			nextStart := cut
			for nextStart < len(gs) && gs[nextStart].r == ' ' {
				nextStart++
			}
			start = nextStart
			i = start - 1
			width = 0
			lastBreak = -1
			continue
		}
		width += gw
		if g.r == ' ' || g.face != faceHelvetica {
			lastBreak = i + 1
		}
	}
	if start < len(gs) {
		end := len(gs)
		for end > start && gs[end-1].r == ' ' {
			end--
		}
		if end > start {
			lines = append(lines, [2]int{start, end})
		}
	}
	return lines
}

// fitTextToBox picks the largest readable fontSize in [minSize, origSize] that
// wraps gs cleanly within (boxW, boxH).
func fitTextToBox(gs []pdfGlyph, origSize, boxW, boxH float64) (float64, float64, [][2]int) {
	if origSize <= 0 {
		origSize = 10
	}
	if boxW < 12 {
		boxW = 12
	}
	if boxH < origSize {
		boxH = origSize * 1.2
	}
	minSize := math.Max(5.5, origSize*0.52)
	const lineHeightRatio = 1.24

	// Start slightly below origSize for CJK since CJK em-squares look optically taller than Latin x-height.
	size := origSize * 0.94
	if size < minSize {
		size = minSize
	}
	bestSize := minSize
	bestLeading := minSize * lineHeightRatio
	var bestLines [][2]int

	for step := 0; step < 12; step++ {
		lines := wrapGlyphLines(gs, size, boxW)
		leading := size * lineHeightRatio
		needH := float64(len(lines)) * leading
		if needH <= boxH*1.06 || size <= minSize+0.05 {
			return size, leading, lines
		}
		bestSize = size
		bestLeading = leading
		bestLines = lines
		// Scale down smoothly toward the required vertical ratio.
		ratio := math.Sqrt(boxH / needH)
		if ratio > 0.92 {
			ratio = 0.92
		}
		if ratio < 0.75 {
			ratio = 0.75
		}
		size *= ratio
		if size < minSize {
			size = minSize
		}
	}
	return bestSize, bestLeading, bestLines
}

// pdfFontPool allocates font objects once per cos.Update and tracks which faces were used.
type pdfFontPool struct {
	u    *cos.Update
	refs [numFontFaces]cos.Ref
}

func newPDFFontPool(u *cos.Update) *pdfFontPool {
	return &pdfFontPool{u: u}
}

func (p *pdfFontPool) fontRef(face fontFace) cos.Ref {
	if r := p.refs[face]; r.Num != 0 {
		return r
	}
	spec := fontFaceSpecs[face]
	ref := p.u.Alloc()
	if face == faceHelvetica {
		p.u.Set(ref, cos.Dict{
			"Type":     cos.Name("Font"),
			"Subtype":  cos.Name("Type1"),
			"BaseFont": spec.base,
			"Encoding": cos.Name("WinAnsiEncoding"),
		})
		p.refs[face] = ref
		return ref
	}
	desc := p.u.Alloc()
	cid := p.u.Alloc()
	p.u.Set(desc, cos.Dict{
		"Type":        cos.Name("FontDescriptor"),
		"FontName":    spec.base,
		"Flags":       cos.Int(6),
		"FontBBox":    cos.Array{cos.Int(spec.bbox[0]), cos.Int(spec.bbox[1]), cos.Int(spec.bbox[2]), cos.Int(spec.bbox[3])},
		"ItalicAngle": cos.Int(0),
		"Ascent":      cos.Int(spec.ascent),
		"Descent":     cos.Int(spec.descent),
		"CapHeight":   cos.Int(spec.capHeight),
		"StemV":       cos.Int(spec.stemV),
	})
	p.u.Set(cid, cos.Dict{
		"Type":     cos.Name("Font"),
		"Subtype":  cos.Name("CIDFontType0"),
		"BaseFont": spec.base,
		"CIDSystemInfo": cos.Dict{
			"Registry":   cos.String("Adobe"),
			"Ordering":   cos.String(spec.ordering),
			"Supplement": cos.Int(spec.supp),
		},
		"FontDescriptor": desc,
		"DW":             cos.Int(1000),
	})
	p.u.Set(ref, cos.Dict{
		"Type":            cos.Name("Font"),
		"Subtype":         cos.Name("Type0"),
		"BaseFont":        spec.base,
		"Encoding":        cos.Name(spec.cmapName),
		"DescendantFonts": cos.Array{cid},
	})
	p.refs[face] = ref
	return ref
}

const hexDigits = "0123456789ABCDEF"

// appendGlyphRun writes PDF text-showing operators for a single line of glyphs,
// switching between Helvetica and CJK CID fonts cleanly.
func appendGlyphRun(b *strings.Builder, gs []pdfGlyph, fontSize float64, used *[numFontFaces]bool) {
	if len(gs) == 0 {
		return
	}
	curFace := fontFace(255)
	i := 0
	for i < len(gs) {
		f := gs[i].face
		if f != curFace {
			used[f] = true
			fmt.Fprintf(b, "/%s %s Tf ", fontFaceSpecs[f].resName, cos.FormatReal(fontSize))
			curFace = f
		}
		j := i + 1
		for j < len(gs) && gs[j].face == f {
			j++
		}
		b.WriteByte('<')
		for k := i; k < j; k++ {
			for n := uint8(0); n < gs[k].n; n++ {
				v := gs[k].code[n]
				b.WriteByte(hexDigits[v>>4])
				b.WriteByte(hexDigits[v&0x0F])
			}
		}
		b.WriteString("> Tj\n")
		i = j
	}
}
