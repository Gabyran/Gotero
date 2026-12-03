package font

import (
	"encoding/binary"
	"math"
	"regexp"
	"strings"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

type TextInfo struct {
	Name      string
	Ascent    float64
	Descent   float64
	CapHeight float64
	Bold      bool
	Italic    bool
	Monospace bool
	BBox      geom.Rect
}

var (
	boldRe   = regexp.MustCompile(`(?i)bold`)
	italicRe = regexp.MustCompile(`(?i)oblique|italic`)
)

func (f *Font) loadTextInfo(d *cos.Doc, fd cos.Dict) {
	dict := fd
	if f.Kind == KindCIDType0 || f.Kind == KindCIDType2 {
		if descs, ok := cos.AsArray(d.Resolve(fd["DescendantFonts"])); ok && len(descs) > 0 {
			if cf := dictOf(d, descs[0]); cf != nil {
				dict = cf
			}
		}
	}
	desc := dictOf(d, dict["FontDescriptor"])
	base := nameOf(d, dict["BaseFont"])
	fn := ""
	if desc != nil {
		if fn = nameOf(d, desc["FontName"]); fn == "" {
			fn, _ = cos.AsString(d.Resolve(desc["FontName"]))
		}
	}
	name := fn
	switch {
	case f.Kind == KindType3:
		if name == "" {
			name = "Type3"
		}
	case fn == "":
		name = base
	case base != "" && fn != base && (strings.HasPrefix(base, fn) || !knownName(fn) && knownName(base)):
		name = base
	}
	t := TextInfo{Name: name}
	nan := math.NaN()
	t.Ascent, t.Descent, t.CapHeight = nan, nan, nan
	flags := f.Flags
	if desc != nil {
		if v, ok := numOf(d, desc["Ascent"]); ok {
			t.Ascent = v
		}
		if v, ok := numOf(d, desc["Descent"]); ok {
			t.Descent = v
		}
		t.CapHeight = 0
		if v, ok := numOf(d, desc["CapHeight"]); ok {
			t.CapHeight = v
		}
		if b, ok := rectOf(d, desc["FontBBox"]); ok {
			t.BBox = b
		}
	} else {
		t.CapHeight = 0
	}
	if b, ok := rectOf(d, dict["FontBBox"]); ok && t.BBox.Empty() {
		t.BBox = b
	}
	t.Ascent /= 1000
	t.Descent /= 1000
	t.CapHeight /= 1000
	norm := normName(name)
	stdName := pdfjsStd[norm]
	missing := !f.Embedded && f.Type3 == nil && stdName == ""
	t.Monospace = flags&1 != 0
	if desc != nil || f.Kind == KindType3 {
		t.Monospace = widthsMonospace(d, fd, dict, desc, f.Kind == KindCIDType0 || f.Kind == KindCIDType2, stdName)
	}
	t.Bold = boldRe.MatchString(name) || flags&(1<<18) != 0
	t.Italic = italicRe.MatchString(name) || flags&(1<<6) != 0
	switch {
	case f.Embedded && f.hasHHea:
		upem := float64(f.hhea[2])
		t.Ascent = float64(f.hhea[0]) / upem
		t.Descent = float64(f.hhea[1]) / upem
	case !f.Embedded && strings.HasPrefix(stdName, "Helvetica"):
		t.Ascent, t.Descent = 1854.0/2048, -434.0/2048
	case missing:
		mapped := norm
		if s := pdfjsNonStd[norm]; s != "" {
			mapped = s
		}
		if m, ok := pdfjsBasic[mapped]; ok {
			if math.IsNaN(t.Ascent) {
				t.Ascent = m[0] / 1000
			}
			if math.IsNaN(t.Descent) {
				t.Descent = m[1] / 1000
			}
			if math.IsNaN(t.CapHeight) {
				t.CapHeight = m[2] / 1000
			}
		}
		t.Bold = boldRe.MatchString(mapped)
		t.Italic = italicRe.MatchString(mapped)
	}
	f.Text = t
}

func widthsMonospace(d *cos.Doc, fd, dict, desc cos.Dict, composite bool, stdName string) bool {
	var ws []float64
	def := 0.0
	if composite {
		def = 1000
		if v, ok := numOf(d, dict["DW"]); ok {
			def = math.Ceil(v)
		}
		arr, _ := cos.AsArray(d.Resolve(dict["W"]))
		for i := 0; i+1 < len(arr) && len(ws) < 1<<16; i++ {
			if _, ok := cos.AsInt(d.Resolve(arr[i])); !ok {
				break
			}
			i++
			switch c := d.Resolve(arr[i]).(type) {
			case cos.Array:
				for _, w := range c {
					if v, ok := numOf(d, w); ok {
						ws = append(ws, v)
					}
				}
			case cos.Int:
				if i+1 >= len(arr) {
					break
				}
				i++
				if v, ok := numOf(d, arr[i]); ok {
					ws = append(ws, v)
				}
			default:
				i = len(arr)
			}
		}
	} else if arr, ok := cos.AsArray(d.Resolve(fd["Widths"])); ok {
		for _, w := range arr {
			if v, ok := numOf(d, w); ok {
				ws = append(ws, v)
			}
		}
		if v, ok := numOf(d, desc["MissingWidth"]); ok {
			def = v
		}
	} else {
		return strings.HasPrefix(stdName, "Courier")
	}
	first := def
	for _, w := range ws {
		if w == 0 {
			continue
		}
		if first == 0 {
			first = w
			continue
		}
		if first != w {
			return false
		}
	}
	return true
}

func normName(s string) string {
	return strings.NewReplacer(",", "-", "_", "-", " ", "", "\t", "", "\n", "", "\r", "", "\f", "").Replace(s)
}

func knownName(s string) bool {
	n := normName(s)
	return pdfjsStd[n] != "" || pdfjsNonStd[n] != ""
}

func rectOf(d *cos.Doc, o cos.Object) (geom.Rect, bool) {
	a, ok := cos.AsArray(d.Resolve(o))
	if !ok || len(a) != 4 {
		return geom.Rect{}, false
	}
	var v [4]float64
	for i := range v {
		x, ok := numOf(d, a[i])
		if !ok {
			return geom.Rect{}, false
		}
		v[i] = x
	}
	return geom.Rect{X0: math.Min(v[0], v[2]), Y0: math.Min(v[1], v[3]), X1: math.Max(v[0], v[2]), Y1: math.Max(v[1], v[3])}, true
}

func sfntHHea(data []byte) ([3]int, bool) {
	var out [3]int
	if len(data) < 12 {
		return out, false
	}
	off := 0
	switch string(data[:4]) {
	case "ttcf":
		if len(data) < 16 {
			return out, false
		}
		off = int(binary.BigEndian.Uint32(data[12:]))
	case "\x00\x01\x00\x00", "true", "OTTO", "typ1":
	default:
		return out, false
	}
	if off < 0 || off+12 > len(data) {
		return out, false
	}
	n := int(binary.BigEndian.Uint16(data[off+4:]))
	var head, hhea []byte
	for i := 0; i < n; i++ {
		e := off + 12 + 16*i
		if e+16 > len(data) {
			break
		}
		o := int(binary.BigEndian.Uint32(data[e+8:]))
		l := int(binary.BigEndian.Uint32(data[e+12:]))
		if o < 0 || l < 0 || o+l > len(data) || o+l < o {
			continue
		}
		switch string(data[e : e+4]) {
		case "head":
			head = data[o : o+l]
		case "hhea":
			hhea = data[o : o+l]
		}
	}
	if len(head) < 20 || len(hhea) < 8 {
		return out, false
	}
	out[2] = int(binary.BigEndian.Uint16(head[18:]))
	out[0] = int(int16(binary.BigEndian.Uint16(hhea[4:])))
	out[1] = int(int16(binary.BigEndian.Uint16(hhea[6:])))
	if out[2] == 0 {
		return out, false
	}
	return out, true
}

var pdfjsBasic = map[string][3]float64{
	"Courier":               {629, -157, 562},
	"Courier-Bold":          {629, -157, 562},
	"Courier-Oblique":       {629, -157, 562},
	"Courier-BoldOblique":   {629, -157, 562},
	"Helvetica":             {718, -207, 718},
	"Helvetica-Bold":        {718, -207, 718},
	"Helvetica-Oblique":     {718, -207, 718},
	"Helvetica-BoldOblique": {718, -207, 718},
	"Times-Roman":           {683, -217, 662},
	"Times-Bold":            {683, -217, 676},
	"Times-Italic":          {683, -217, 653},
	"Times-BoldItalic":      {683, -217, 669},
	"Symbol":                {math.NaN(), math.NaN(), math.NaN()},
	"ZapfDingbats":          {math.NaN(), math.NaN(), math.NaN()},
}

var pdfjsNonStd = map[string]string{
	"Calibri": "Helvetica", "Calibri-Bold": "Helvetica-Bold", "Calibri-BoldItalic": "Helvetica-BoldOblique", "Calibri-Italic": "Helvetica-Oblique",
	"CenturyGothic": "Helvetica", "CenturyGothic-Bold": "Helvetica-Bold", "CenturyGothic-BoldItalic": "Helvetica-BoldOblique", "CenturyGothic-Italic": "Helvetica-Oblique",
	"GillSansMT": "Helvetica", "GillSansMT-Bold": "Helvetica-Bold", "GillSansMT-BoldItalic": "Helvetica-BoldOblique", "GillSansMT-Italic": "Helvetica-Oblique",
	"Impact": "Helvetica", "ItcSymbol-Bold": "Helvetica-Bold", "ItcSymbol-BoldItalic": "Helvetica-BoldOblique", "ItcSymbol-Book": "Helvetica",
	"ItcSymbol-BookItalic": "Helvetica-Oblique", "ItcSymbol-Medium": "Helvetica", "ItcSymbol-MediumItalic": "Helvetica-Oblique",
	"LucidaConsole": "Courier", "LucidaConsole-Bold": "Courier-Bold", "LucidaConsole-BoldItalic": "Courier-BoldOblique", "LucidaConsole-Italic": "Courier-Oblique",
	"LucidaSans-Demi": "Helvetica-Bold", "NuptialScript": "Times-Italic", "SegoeUISymbol": "Helvetica",
}

var pdfjsStd = map[string]string{
	"Times-Roman": "Times-Roman", "Helvetica": "Helvetica", "Courier": "Courier", "Symbol": "Symbol", "Times-Bold": "Times-Bold",
	"Helvetica-Bold": "Helvetica-Bold", "Courier-Bold": "Courier-Bold", "ZapfDingbats": "ZapfDingbats", "Times-Italic": "Times-Italic",
	"Helvetica-Oblique": "Helvetica-Oblique", "Courier-Oblique": "Courier-Oblique", "Times-BoldItalic": "Times-BoldItalic",
	"Helvetica-BoldOblique": "Helvetica-BoldOblique", "Courier-BoldOblique": "Courier-BoldOblique",
	"ArialNarrow": "Helvetica", "ArialNarrow-Bold": "Helvetica-Bold", "ArialNarrow-BoldItalic": "Helvetica-BoldOblique", "ArialNarrow-Italic": "Helvetica-Oblique",
	"ArialBlack": "Helvetica", "ArialBlack-Bold": "Helvetica-Bold", "ArialBlack-BoldItalic": "Helvetica-BoldOblique", "ArialBlack-Italic": "Helvetica-Oblique",
	"Arial-Black": "Helvetica", "Arial-Black-Bold": "Helvetica-Bold", "Arial-Black-BoldItalic": "Helvetica-BoldOblique", "Arial-Black-Italic": "Helvetica-Oblique",
	"Arial": "Helvetica", "Arial-Bold": "Helvetica-Bold", "Arial-BoldItalic": "Helvetica-BoldOblique", "Arial-Italic": "Helvetica-Oblique",
	"ArialMT": "Helvetica", "Arial-BoldItalicMT": "Helvetica-BoldOblique", "Arial-BoldMT": "Helvetica-Bold", "Arial-ItalicMT": "Helvetica-Oblique",
	"Arial-BoldItalicMT-BoldItalic": "Helvetica-BoldOblique", "Arial-BoldMT-Bold": "Helvetica-Bold", "Arial-ItalicMT-Italic": "Helvetica-Oblique",
	"ArialUnicodeMS": "Helvetica", "ArialUnicodeMS-Bold": "Helvetica-Bold", "ArialUnicodeMS-BoldItalic": "Helvetica-BoldOblique", "ArialUnicodeMS-Italic": "Helvetica-Oblique",
	"Courier-BoldItalic": "Courier-BoldOblique", "Courier-Italic": "Courier-Oblique", "CourierNew": "Courier", "CourierNew-Bold": "Courier-Bold",
	"CourierNew-BoldItalic": "Courier-BoldOblique", "CourierNew-Italic": "Courier-Oblique", "CourierNewPS-BoldItalicMT": "Courier-BoldOblique",
	"CourierNewPS-BoldMT": "Courier-Bold", "CourierNewPS-ItalicMT": "Courier-Oblique", "CourierNewPSMT": "Courier",
	"Helvetica-BoldItalic": "Helvetica-BoldOblique", "Helvetica-Italic": "Helvetica-Oblique", "HelveticaLTStd-Bold": "Helvetica-Bold",
	"Symbol-Bold": "Symbol", "Symbol-BoldItalic": "Symbol", "Symbol-Italic": "Symbol",
	"TimesNewRoman": "Times-Roman", "TimesNewRoman-Bold": "Times-Bold", "TimesNewRoman-BoldItalic": "Times-BoldItalic", "TimesNewRoman-Italic": "Times-Italic",
	"TimesNewRomanPS": "Times-Roman", "TimesNewRomanPS-Bold": "Times-Bold", "TimesNewRomanPS-BoldItalic": "Times-BoldItalic",
	"TimesNewRomanPS-BoldItalicMT": "Times-BoldItalic", "TimesNewRomanPS-BoldMT": "Times-Bold", "TimesNewRomanPS-Italic": "Times-Italic",
	"TimesNewRomanPS-ItalicMT": "Times-Italic", "TimesNewRomanPSMT": "Times-Roman", "TimesNewRomanPSMT-Bold": "Times-Bold",
	"TimesNewRomanPSMT-BoldItalic": "Times-BoldItalic", "TimesNewRomanPSMT-Italic": "Times-Italic",
}
