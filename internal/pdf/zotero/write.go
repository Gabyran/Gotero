package zotero

import (
	"context"
	"errors"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
)

const writeNoteSize = 22

const writeNoteIcon = "21.457 0.488 m 21.457 21.457 l 0.457 21.457 l 0.457 10.516 l 10.5 0.488\n" +
	" l h\n" +
	"21.457 0.488 m f\n" +
	"0 0 0 rg\n" +
	"21.914 0.031 m 10.312 0.031 l 0 10.328 l 0 21.91 l 21.914 21.91 l h\n" +
	"1.559 10.059 m 10.043 1.59 l 10.043 10.059 l h\n" +
	"0.914 21 m 0.914 10.973 l 10.957 10.973 l 10.957 0.945 l 21 0.945 l 21 \n" +
	"21 l h\n" +
	"0.914 21 m f"

const freeTextLineHeight = 1.2

var errWriteNilDoc = errors.New("zotero: no document")

type annotWriter struct {
	doc    *pdf.Document
	u      *cos.Update
	fonts  [numFreeTextFaces]cos.Ref
	pages  map[int][]cos.Ref
	glyphs []freeTextGlyph
	lines  [][2]int
	tj     []byte
}

func WriteAnnotations(ctx context.Context, doc *pdf.Document, anns []Annotation) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if doc == nil || doc.COS() == nil {
		return nil, errWriteNilDoc
	}
	w := &annotWriter{doc: doc, u: doc.COS().NewUpdate(), pages: map[int][]cos.Ref{}}
	for i := range anns {
		if i&15 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		w.add(&anns[i])
	}
	if err := w.attach(ctx); err != nil {
		return nil, err
	}
	return w.u.Bytes(ctx)
}

func (w *annotWriter) add(a *Annotation) {
	idx := a.Position.PageIndex
	p, err := w.doc.Page(idx)
	if err != nil || p.Ref.Num == 0 {
		return
	}
	d, ok := w.build(a)
	if !ok {
		return
	}
	ref := w.u.Alloc()
	refs := []cos.Ref{ref}
	if (a.Type == "highlight" || a.Type == "underline") && a.Comment != "" {
		pr := w.u.Alloc()
		w.u.Set(pr, cos.Dict{
			"Type":    cos.Name("Annot"),
			"Subtype": cos.Name("Popup"),
			"Parent":  ref,
			"Rect":    d["Rect"],
		})
		d["Popup"] = pr
		refs = append(refs, pr)
	}
	w.u.Set(ref, d)
	w.pages[idx] = append(w.pages[idx], refs...)
}

func (w *annotWriter) attach(ctx context.Context) error {
	idxs := make([]int, 0, len(w.pages))
	for i := range w.pages {
		idxs = append(idxs, i)
	}
	sort.Ints(idxs)
	for _, i := range idxs {
		if err := ctx.Err(); err != nil {
			return err
		}
		p, _ := w.doc.Page(i)
		pd, ok := cos.AsDict(w.u.Get(p.Ref))
		if !ok {
			pd = p.Dict
		}
		refs := w.pages[i]
		if ar, isRef := pd["Annots"].(cos.Ref); isRef {
			if arr, ok := w.u.Resolve(ar).(cos.Array); ok {
				w.u.Set(ar, w.appendRefs(arr, refs))
				continue
			}
		}
		existing, _ := pd["Annots"].(cos.Array)
		nd := pd.Clone()
		nd["Annots"] = w.appendRefs(existing, refs)
		w.u.Set(p.Ref, nd)
	}
	return nil
}

func (w *annotWriter) appendRefs(arr cos.Array, refs []cos.Ref) cos.Array {
	out := make(cos.Array, 0, len(arr)+len(refs))
	out = append(out, arr...)
	for _, r := range refs {
		out = append(out, r)
	}
	return out
}

func (w *annotWriter) milli(x float64) float64 { return math.Floor(x*1000+0.5) / 1000 }

func (w *annotWriter) finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

func (w *annotWriter) rects(rs [][]float64) ([][4]float64, [4]float64, bool) {
	if len(rs) == 0 {
		return nil, [4]float64{}, false
	}
	out := make([][4]float64, len(rs))
	for i, r := range rs {
		if len(r) < 4 {
			return nil, [4]float64{}, false
		}
		for k := 0; k < 4; k++ {
			if !w.finite(r[k]) {
				return nil, [4]float64{}, false
			}
			out[i][k] = w.milli(r[k])
		}
	}
	c := out[0]
	for _, r := range out {
		c[0] = math.Min(c[0], r[0])
		c[1] = math.Min(c[1], r[1])
		c[2] = math.Max(c[2], r[2])
		c[3] = math.Max(c[3], r[3])
	}
	return out, c, true
}

func (w *annotWriter) paths(ps [][]float64) ([][]float64, [4]float64, bool) {
	if len(ps) == 0 || len(ps[0]) < 2 {
		return nil, [4]float64{}, false
	}
	out := make([][]float64, len(ps))
	for i, p := range ps {
		out[i] = make([]float64, len(p))
		for k, v := range p {
			if !w.finite(v) {
				return nil, [4]float64{}, false
			}
			out[i][k] = w.milli(v)
		}
	}
	x, y := out[0][0], out[0][1]
	c := [4]float64{x, y, x, y}
	for _, p := range out {
		for i := 0; i+1 < len(p); i += 2 {
			c[0] = math.Min(c[0], p[i])
			c[1] = math.Min(c[1], p[i+1])
			c[2] = math.Max(c[2], p[i])
			c[3] = math.Max(c[3], p[i+1])
		}
	}
	return out, c, true
}

func (w *annotWriter) reals(vs ...float64) cos.Array {
	a := make(cos.Array, len(vs))
	for i, v := range vs {
		a[i] = cos.Real(v)
	}
	return a
}

func (w *annotWriter) rect(r [4]float64) cos.Array { return w.reals(r[0], r[1], r[2], r[3]) }

var writeColorRe = regexp.MustCompile(`(?i)^#?([a-f\d]{2})([a-f\d]{2})([a-f\d]{2})$`)

func (w *annotWriter) color(hex string) ([3]float64, bool) {
	m := writeColorRe.FindStringSubmatch(hex)
	if m == nil {
		return [3]float64{}, false
	}
	var c [3]float64
	for i := 0; i < 3; i++ {
		v, _ := strconv.ParseUint(m[i+1], 16, 8)
		c[i] = float64(v) / 255
	}
	return c, true
}

func (w *annotWriter) text(s string) cos.String {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return cos.String(s)
	}
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2, 2+2*len(u))
	b[0], b[1] = 0xfe, 0xff
	for _, c := range u {
		b = append(b, byte(c>>8), byte(c))
	}
	return cos.String(b)
}

var writeDateLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04Z07:00",
	"2006-01-02T15:04",
	"2006-01-02",
}

func (w *annotWriter) date(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, l := range writeDateLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return "D:" + t.UTC().Format("20060102150405") + "Z00'00'", true
		}
	}
	return "", false
}

func (w *annotWriter) tagsJSON(tags []string) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, t := range tags {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('"')
		for _, r := range t {
			switch r {
			case '"':
				b.WriteString(`\"`)
			case '\\':
				b.WriteString(`\\`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			default:
				if r < 0x20 {
					b.WriteString(`\u00`)
					b.WriteByte("0123456789abcdef"[r>>4])
					b.WriteByte("0123456789abcdef"[r&15])
				} else {
					if r == utf8.RuneError {
						r = 0xfffd
					}
					b.WriteRune(r)
				}
			}
		}
		b.WriteByte('"')
	}
	b.WriteByte(']')
	return b.String()
}

func (w *annotWriter) common(a *Annotation, d cos.Dict) {
	d["Type"] = cos.Name("Annot")
	if m, ok := w.date(a.DateModified); ok {
		d["M"] = cos.String(m)
	}
	d["T"] = w.text(a.AuthorName)
	d["NM"] = cos.String("Zotero-" + a.ID)
	d["Zotero:Key"] = cos.String(a.ID)
	d["Zotero:AuthorName"] = w.text(a.AuthorName)
	d["F"] = cos.Int(4)
	if len(a.Tags) > 0 {
		d["Zotero:Tags"] = w.text(w.tagsJSON(a.Tags))
	}
}

func (w *annotWriter) num(b []byte, v float64) []byte {
	if !w.finite(v) {
		return append(b, '0')
	}
	return append(b, cos.FormatReal(v)...)
}

func (w *annotWriter) nums(b []byte, vs ...float64) []byte {
	for i, v := range vs {
		if i > 0 {
			b = append(b, ' ')
		}
		b = w.num(b, v)
	}
	return b
}

func (w *annotWriter) setColor(d cos.Dict, c [3]float64, ok bool) {
	if ok {
		d["C"] = w.reals(c[0], c[1], c[2])
	}
}

func (w *annotWriter) form(bbox cos.Array, res cos.Dict, content []byte) cos.Ref {
	d := cos.Dict{
		"BBox":     bbox,
		"FormType": cos.Int(1),
		"Subtype":  cos.Name("Form"),
		"Type":     cos.Name("XObject"),
	}
	if res != nil {
		d["Resources"] = res
	}
	ref := w.u.Alloc()
	w.u.Set(ref, cos.NewStream(d, content))
	return ref
}

func (w *annotWriter) gstate(g cos.Dict) cos.Dict {
	return cos.Dict{"ExtGState": cos.Dict{"G0": g}}
}

func (w *annotWriter) build(a *Annotation) (cos.Dict, bool) {
	color, colorOK := w.color(a.Color)
	d := cos.Dict{}
	switch a.Type {
	case "highlight", "underline":
		rects, cr, ok := w.rects(a.Position.Rects)
		if !ok {
			return nil, false
		}
		quads := make([]float64, 0, 8*len(rects))
		var p []byte
		for _, r := range rects {
			quads = append(quads, r[0], r[3], r[2], r[3], r[0], r[1], r[2], r[1])
			top := r[3]
			if a.Type == "underline" {
				top = r[1] + 3
			}
			p = w.nums(p, r[0], r[1])
			p = append(p, " m\n"...)
			p = w.nums(p, r[2], r[1])
			p = append(p, " l\n"...)
			p = w.nums(p, r[2], top)
			p = append(p, " l\n"...)
			p = w.nums(p, r[0], top)
			p = append(p, " l\nh\n"...)
		}
		w.common(a, d)
		if a.Type == "highlight" {
			d["Subtype"] = cos.Name("Highlight")
		} else {
			d["Subtype"] = cos.Name("Underline")
		}
		d["Rect"] = w.rect(cr)
		d["QuadPoints"] = w.reals(quads...)
		if a.Comment != "" {
			d["Contents"] = w.text(a.Comment)
		}
		w.setColor(d, color, colorOK)
		s := []byte("/G0 gs\n")
		s = w.nums(s, color[0], color[1], color[2])
		s = append(s, " rg\n"...)
		s = append(s, p...)
		s = append(s, "f\n"...)
		res := w.gstate(cos.Dict{"BM": cos.Name("Multiply"), "CA": cos.Int(1), "ca": cos.Int(1)})
		d["AP"] = cos.Dict{"N": w.form(w.rect(cr), res, s)}
	case "note":
		_, cr, ok := w.rects(a.Position.Rects)
		if !ok {
			return nil, false
		}
		w.common(a, d)
		d["Subtype"] = cos.Name("Text")
		d["Rect"] = w.rect(cr)
		d["Contents"] = w.text(a.Comment)
		w.setColor(d, color, colorOK)
		d["CA"] = cos.Int(1)
		d["Border"] = cos.Array{cos.Int(0), cos.Int(0), cos.Int(1)}
		s := w.nums(nil, color[0], color[1], color[2])
		s = append(s, " rg\n"...)
		s = append(s, writeNoteIcon...)
		d["AP"] = cos.Dict{"N": w.form(cos.Array{cos.Int(0), cos.Int(0), cos.Int(writeNoteSize), cos.Int(writeNoteSize)}, nil, s)}
	case "image":
		_, cr, ok := w.rects(a.Position.Rects)
		if !ok {
			return nil, false
		}
		w.common(a, d)
		d["Subtype"] = cos.Name("Square")
		d["Rect"] = w.rect(cr)
		d["BS"] = cos.Dict{"W": cos.Int(2)}
		w.setColor(d, color, colorOK)
		d["Contents"] = w.text(a.Comment)
		s := []byte("/G0 gs\n")
		s = w.nums(s, color[0], color[1], color[2])
		s = append(s, " RG\n0 0 0 0 k\n2 w\n[] 0 d\n"...)
		s = w.nums(s, cr[0], cr[1], cr[2]-cr[0], cr[3]-cr[1])
		s = append(s, " re\nS\n"...)
		res := w.gstate(cos.Dict{"CA": cos.Int(1), "ca": cos.Int(1)})
		d["AP"] = cos.Dict{"N": w.form(w.rect(cr), res, s)}
	case "ink":
		paths, cr, ok := w.paths(a.Position.Paths)
		if !ok {
			return nil, false
		}
		width := a.Position.Width
		if !w.finite(width) {
			width = 0
		}
		var p []byte
		ink := make(cos.Array, len(paths))
		for k, path := range paths {
			ink[k] = w.reals(path...)
			for i := 0; i+1 < len(path); i += 2 {
				p = w.nums(p, path[i], path[i+1])
				if i == 0 {
					p = append(p, " m\n"...)
				} else {
					p = append(p, " l\n"...)
				}
			}
		}
		cr[0] -= width
		cr[1] -= width
		cr[2] += width
		cr[3] += width
		w.common(a, d)
		d["Subtype"] = cos.Name("Ink")
		d["Rect"] = w.rect(cr)
		d["BS"] = cos.Dict{"S": cos.Name("N"), "Type": cos.Name("Border"), "W": cos.Real(width)}
		d["InkList"] = ink
		w.setColor(d, color, colorOK)
		d["CA"] = cos.Int(1)
		s := []byte("/G0 gs\n")
		s = w.nums(s, color[0], color[1], color[2])
		s = append(s, " RG\n"...)
		s = w.num(s, width)
		s = append(s, " w\n"...)
		s = append(s, p...)
		s = append(s, "S\n"...)
		res := w.gstate(cos.Dict{"CA": cos.Int(1), "ca": cos.Int(1), "LC": cos.Int(1), "LJ": cos.Int(1)})
		d["AP"] = cos.Dict{"N": w.form(w.rect(cr), res, s)}
	case "text":
		_, cr, ok := w.rects(a.Position.Rects)
		if !ok {
			return nil, false
		}
		w.freeText(a, d, cr, color)
	default:
		return nil, false
	}
	return d, true
}

func (w *annotWriter) freeText(a *Annotation, d cos.Dict, cr [4]float64, color [3]float64) {
	rot := a.Position.Rotation
	if !w.finite(rot) {
		rot = 0
	}
	deg := math.Floor(math.Mod(math.Mod(rot, 360)+360, 360) + 0.5)
	fontSize := math.Floor(a.Position.FontSize*10+0.5) / 10
	if !w.finite(fontSize) {
		fontSize = 0
	}
	w.common(a, d)
	d["Subtype"] = cos.Name("FreeText")
	d["Rect"] = w.rect(cr)
	d["Contents"] = w.text(a.Comment)
	d["Zotero:Rect"] = w.rect(cr)
	d["Zotero:Rotation"] = cos.Int(int64(deg))
	d["Zotero:FontSize"] = cos.Real(fontSize)
	d["Zotero:Color"] = w.reals(color[0], color[1], color[2])
	da := append([]byte("/Helvetica "), cos.FormatReal(fontSize)...)
	da = append(da, " Tf "...)
	da = w.nums(da, color[0], color[1], color[2])
	da = append(da, " rg"...)
	d["DA"] = cos.String(da)
	d["CA"] = cos.Int(1)
	d["Border"] = cos.Array{cos.Int(0), cos.Int(0), cos.Int(1)}
	if fontSize <= 0 {
		return
	}
	glyphs, ok := freeTextGlyphs(a.Comment, w.glyphs)
	if !ok {
		return
	}
	w.glyphs = glyphs
	width := cr[2] - cr[0]
	height := cr[3] - cr[1]
	fs := fontSize
	for n := 0; n < 20; n++ {
		maxLines := math.Floor(height / (fs * freeTextLineHeight))
		w.lines = freeTextLines(glyphs, fs, width, w.lines)
		if float64(len(w.lines)) > maxLines && fs > 4 {
			fs -= 0.5
			continue
		}
		break
	}
	th := deg * math.Pi / 180
	c, s := math.Cos(th), math.Sin(th)
	rm := [6]float64{c, s, -s, c, 0, 0}
	apply := func(x, y float64, m [6]float64) [2]float64 {
		return [2]float64{x*m[0] + y*m[2] + m[4], x*m[1] + y*m[3] + m[5]}
	}
	bboxOf := func(ps ...[2]float64) [4]float64 {
		b := [4]float64{ps[0][0], ps[0][1], ps[0][0], ps[0][1]}
		for _, p := range ps[1:] {
			b[0] = math.Min(b[0], p[0])
			b[1] = math.Min(b[1], p[1])
			b[2] = math.Max(b[2], p[0])
			b[3] = math.Max(b[3], p[1])
		}
		return b
	}
	p2 := apply(cr[0], cr[3], rm)
	rm[4] = cr[0] - p2[0]
	rm[5] = cr[3] - p2[1]
	tr := bboxOf(apply(cr[0], cr[1], rm), apply(cr[0], cr[3], rm), apply(cr[2], cr[1], rm), apply(cr[2], cr[3], rm))
	dx := (tr[0]+tr[2])/2 - (cr[0]+cr[2])/2
	dy := (tr[1]+tr[3])/2 - (cr[1]+cr[3])/2
	m := rm
	m[4] -= dx
	m[5] -= dy
	bb := bboxOf(apply(cr[0], cr[1], m), apply(cr[0], cr[3], m), apply(cr[2], cr[3], m), apply(cr[2], cr[1], m))
	for i := range bb {
		bb[i] = w.milli(bb[i])
	}
	d["Rect"] = w.rect(bb)

	var keys [numFreeTextFaces]int
	for i := range keys {
		keys[i] = -1
	}
	fonts := cos.Dict{}
	for _, g := range glyphs {
		if g.brk || keys[g.face] >= 0 {
			continue
		}
		keys[g.face] = len(fonts)
		fonts[cos.Name("F"+strconv.Itoa(len(fonts)))] = w.fontRef(g.face)
	}
	st := []byte("q BT ")
	st = w.nums(st, color[0], color[1], color[2])
	st = append(st, " rg"...)
	refX, refY := cr[0], cr[3]
	for i, ln := range w.lines {
		lineY := refY - float64(i+1)*fs*freeTextLineHeight
		tx := refX - (lineY-refY)*s - dx
		ty := refY + (lineY-refY)*c - dy
		st = append(st, ' ')
		st = w.nums(st, rm[0], rm[1], rm[2], rm[3])
		st = append(st, ' ')
		st = strconv.AppendFloat(st, tx, 'f', 3, 64)
		st = append(st, ' ')
		st = strconv.AppendFloat(st, ty, 'f', 3, 64)
		st = append(st, " Tm"...)
		cur := -1
		w.tj = w.tj[:0]
		flush := func() {
			if len(w.tj) > 0 {
				st = append(st, ' ')
				st = cos.AppendObject(st, cos.String(w.tj))
				st = append(st, " Tj"...)
				w.tj = w.tj[:0]
			}
		}
		for _, g := range glyphs[ln[0]:ln[1]] {
			if int(g.face) != cur {
				flush()
				cur = int(g.face)
				st = append(st, " /F"...)
				st = strconv.AppendInt(st, int64(keys[g.face]), 10)
				st = append(st, ' ')
				st = w.num(st, fs)
				st = append(st, " Tf"...)
			}
			w.tj = append(w.tj, g.code[:g.n]...)
		}
		flush()
	}
	st = append(st, " ET Q"...)
	res := cos.Dict{
		"Font":    fonts,
		"ProcSet": cos.Array{cos.Name("PDF"), cos.Name("Text")},
	}
	d["AP"] = cos.Dict{"N": w.form(w.rect(bb), res, st)}
}
