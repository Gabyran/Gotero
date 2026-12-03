package zotero

import (
	"context"
	"math"
	"unicode/utf8"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
)

type OCRWord struct {
	Text string
	Rect [4]float64
}

type OCRPage struct {
	PageIndex int
	Rotate    int
	Words     []OCRWord
}

const ocrHex = "0123456789ABCDEF"

type textLayerWriter struct {
	doc     *pdf.Document
	u       *cos.Update
	fontRef cos.Ref
}

func WriteTextLayer(ctx context.Context, doc *pdf.Document, pages []OCRPage) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if doc == nil || doc.COS() == nil {
		return nil, errWriteNilDoc
	}
	u := doc.COS().NewUpdate()
	w := &textLayerWriter{doc: doc, u: u}
	n := doc.NumPages()
	seen := map[int]int{}
	var order []int
	var grouped [][]OCRWord
	var rotates []int
	for _, page := range pages {
		if page.PageIndex < 0 || page.PageIndex >= n || len(page.Words) == 0 {
			continue
		}
		if i, ok := seen[page.PageIndex]; ok {
			grouped[i] = append(grouped[i], page.Words...)
			continue
		}
		seen[page.PageIndex] = len(order)
		order = append(order, page.PageIndex)
		grouped = append(grouped, append([]OCRWord(nil), page.Words...))
		rotates = append(rotates, page.Rotate)
	}
	for i, idx := range order {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p, err := doc.Page(idx)
		if err != nil || p.Ref.Num == 0 {
			continue
		}
		content := w.pageContent(grouped[i], rotates[i])
		if content == nil {
			continue
		}
		prefix := u.Alloc()
		u.Set(prefix, cos.NewStream(cos.Dict{}, []byte("q")))
		suffix := u.Alloc()
		u.Set(suffix, cos.NewStream(cos.Dict{}, append([]byte("Q\n"), content...)))
		d := p.Dict.Clone()
		d["Contents"] = w.contents(p, prefix, suffix)
		d["Resources"] = w.resources(p)
		u.Set(p.Ref, d)
	}
	return u.Bytes(ctx)
}

func (w *textLayerWriter) pageContent(words []OCRWord, rotate int) []byte {
	var b []byte
	for _, word := range words {
		x0, y0, x1, y1 := word.Rect[0], word.Rect[1], word.Rect[2], word.Rect[3]
		var m [6]float64
		var size, length float64
		switch rotate {
		case 90:
			m = [6]float64{0, 1, -1, 0, x1, y0}
			size, length = x1-x0, y1-y0
		case 180:
			m = [6]float64{-1, 0, 0, -1, x1, y1}
			size, length = y1-y0, x1-x0
		case 270:
			m = [6]float64{0, -1, 1, 0, x0, y1}
			size, length = x1-x0, y1-y0
		default:
			m = [6]float64{1, 0, 0, 1, x0, y0}
			size, length = y1-y0, x1-x0
		}
		if word.Text == "" || size <= 0 || length <= 0 {
			continue
		}
		n := utf8.RuneCountInString(word.Text)
		if n == 0 {
			continue
		}
		hscale := length / float64(n) / size / 0.5 * 100
		if !ocrFinite(size) || !ocrFinite(hscale) {
			continue
		}
		ok := true
		for _, v := range m {
			if !ocrFinite(v) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if b == nil {
			b = append(b, "BT 3 Tr\n"...)
		}
		b = append(b, "/GoteroOCR "...)
		b = append(b, cos.FormatReal(size)...)
		b = append(b, " Tf\n"...)
		b = append(b, cos.FormatReal(hscale)...)
		b = append(b, " Tz\n"...)
		for i, v := range m {
			if i > 0 {
				b = append(b, ' ')
			}
			b = append(b, cos.FormatReal(v)...)
		}
		b = append(b, " Tm\n<"...)
		for _, r := range word.Text {
			if r > 0xFFFF {
				r = 0xFFFD
			}
			b = append(b, ocrHex[r>>12], ocrHex[(r>>8)&15], ocrHex[(r>>4)&15], ocrHex[r&15])
		}
		b = append(b, "> Tj\n"...)
	}
	if b == nil {
		return nil
	}
	return append(b, "ET\n"...)
}

func ocrFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func (w *textLayerWriter) contents(p *pdf.Page, prefix, suffix cos.Ref) cos.Array {
	arr := cos.Array{prefix}
	var add func(o cos.Object)
	add = func(o cos.Object) {
		switch v := w.u.Resolve(o).(type) {
		case *cos.Stream:
			if r, ok := o.(cos.Ref); ok && r.Num != 0 {
				arr = append(arr, r)
				return
			}
			r := w.u.Alloc()
			w.u.Set(r, v)
			arr = append(arr, r)
		case cos.Array:
			for _, e := range v {
				add(e)
			}
		}
	}
	add(p.Dict["Contents"])
	return append(arr, suffix)
}

func (w *textLayerWriter) resources(p *pdf.Page) cos.Dict {
	res := cos.Dict{}
	if p.Resources != nil {
		res = p.Resources.Clone()
	}
	fonts, _ := cos.AsDict(w.u.Resolve(res["Font"]))
	if fonts == nil {
		fonts = cos.Dict{}
	} else {
		fonts = fonts.Clone()
	}
	fonts["GoteroOCR"] = w.font()
	res["Font"] = fonts
	return res
}

func (w *textLayerWriter) font() cos.Ref {
	if w.fontRef.Num != 0 {
		return w.fontRef
	}
	prog := ocrFontProgram()
	file := w.u.Alloc()
	w.u.Set(file, cos.NewStream(cos.Dict{"Length1": cos.Int(len(prog))}, prog))
	desc := w.u.Alloc()
	w.u.Set(desc, cos.Dict{
		"Type":         cos.Name("FontDescriptor"),
		"FontName":     cos.Name("GoteroOCR"),
		"Flags":        cos.Int(4),
		"FontBBox":     cos.Array{cos.Int(0), cos.Int(-200), cos.Int(ocrGlyphWidth), cos.Int(800)},
		"ItalicAngle":  cos.Int(0),
		"Ascent":       cos.Int(800),
		"Descent":      cos.Int(-200),
		"CapHeight":    cos.Int(700),
		"StemV":        cos.Int(80),
		"MissingWidth": cos.Int(ocrGlyphWidth),
		"FontFile2":    file,
	})
	c2g := make([]byte, 1<<17)
	for i := 0; i < 1<<16; i++ {
		c2g[2*i+1] = 1
	}
	c2gRef := w.u.Alloc()
	w.u.Set(c2gRef, cos.NewStream(cos.Dict{}, c2g))
	toUnicode := w.u.Alloc()
	w.u.Set(toUnicode, cos.NewStream(cos.Dict{}, ocrToUnicode()))
	cid := w.u.Alloc()
	w.u.Set(cid, cos.Dict{
		"Type":     cos.Name("Font"),
		"Subtype":  cos.Name("CIDFontType2"),
		"BaseFont": cos.Name("GoteroOCR"),
		"CIDSystemInfo": cos.Dict{
			"Registry":   cos.String("Adobe"),
			"Ordering":   cos.String("Identity"),
			"Supplement": cos.Int(0),
		},
		"FontDescriptor": desc,
		"DW":             cos.Int(ocrGlyphWidth),
		"CIDToGIDMap":    c2gRef,
	})
	type0 := w.u.Alloc()
	w.u.Set(type0, cos.Dict{
		"Type":            cos.Name("Font"),
		"Subtype":         cos.Name("Type0"),
		"BaseFont":        cos.Name("GoteroOCR"),
		"Encoding":        cos.Name("Identity-H"),
		"DescendantFonts": cos.Array{cid},
		"ToUnicode":       toUnicode,
	})
	w.fontRef = type0
	return type0
}

func ocrToUnicode() []byte {
	const head = "/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n" +
		"/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n" +
		"1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n256 beginbfrange\n"
	b := []byte(head)
	for i := 0; i < 256; i++ {
		h := byte(i)
		b = append(b,
			'<', ocrHex[h>>4], ocrHex[h&15], '0', '0', '>', ' ',
			'<', ocrHex[h>>4], ocrHex[h&15], 'F', 'F', '>', ' ',
			'<', ocrHex[h>>4], ocrHex[h&15], '0', '0', '>', '\n')
	}
	return append(b, "endbfrange\nendcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n"...)
}
