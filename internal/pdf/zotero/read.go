package zotero

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/text"
)

const noteSize = 22

var nowFunc = time.Now

func jsTruthy(o cos.Object) bool {
	switch v := o.(type) {
	case nil, cos.Null:
		return false
	case cos.Bool:
		return bool(v)
	case cos.Int:
		return v != 0
	case cos.Real:
		return v != 0 && !math.IsNaN(float64(v))
	}
	return true
}

func jsToNumber(o cos.Object) float64 {
	switch v := o.(type) {
	case cos.Int:
		return float64(v)
	case cos.Real:
		return float64(v)
	case cos.Bool:
		if v {
			return 1
		}
		return 0
	case nil, cos.Null:
		return 0
	}
	return math.NaN()
}

func cmykToRGB(c, m, y, k float64) [3]float64 {
	return [3]float64{
		255 + c*(-4.387332384609988*c+54.48615194189176*m+18.82290502165302*y+212.25662451639585*k+-285.2331026137004) +
			m*(1.7149763477362134*m-5.6096736904047315*y+-17.873870861415444*k-5.497006427196366) +
			y*(-2.5217340131683033*y-21.248923337353073*k+17.5119270841813) +
			k*(-21.86122147463605*k-189.48180835922747),
		255 + c*(8.841041422036149*c+60.118027045597366*m+6.871425592049007*y+31.159100130055922*k+-79.2970844816548) +
			m*(-15.310361306967817*m+17.575251261109482*y+131.35250912493976*k-190.9453302588951) +
			y*(4.444339102852739*y+9.8632861493405*k-24.86741582555878) +
			k*(-20.737325471181034*k-187.80453709719578),
		255 + c*(0.8842522430003296*c+8.078677503112928*m+30.89978309703729*y-0.23883238689178934*k+-14.183576799673286) +
			m*(10.49593273432072*m+63.02378494754052*y+50.606957656360734*k-112.23884253719248) +
			y*(0.03296041114873217*y+115.60384449646641*k+-193.58209356861505) +
			k*(-22.33816807309886*k-180.12613974708367),
	}
}

func colorArray(d *cos.Doc, o cos.Object) ([]uint8, bool) {
	rgb := make([]uint8, 3)
	a, ok := o.(cos.Array)
	if !ok {
		return rgb, true
	}
	v := make([]float64, len(a))
	for i, x := range a {
		v[i] = jsToNumber(d.Resolve(x))
	}
	switch len(a) {
	case 0:
		return nil, false
	case 1:
		g := u8clamp(v[0] * 255)
		rgb[0], rgb[1], rgb[2] = g, g, g
	case 3:
		for i := range rgb {
			rgb[i] = u8clamp(v[i] * 255)
		}
	case 4:
		c := cmykToRGB(v[0], v[1], v[2], v[3])
		for i := range rgb {
			rgb[i] = u8clamp(c[i])
		}
	}
	return rgb, true
}

func annotColor(d *cos.Doc, a cos.Dict) string {
	var src cos.Object
	for _, k := range []cos.Name{"Zotero:Color", "C", "IC"} {
		if v := d.Resolve(a[k]); jsTruthy(v) {
			src = v
			break
		}
	}
	if src == nil {
		src = d.Resolve(a["IC"])
	}
	rgb, ok := colorArray(d, src)
	if !ok {
		return ""
	}
	if alpha, ok := num(d, a["CA"]); ok {
		if alpha < 0.1 {
			alpha = 0.1
		}
		for i, c := range rgb {
			rgb[i] = u8clamp(alpha*float64(c) + (1-alpha)*255)
		}
	}
	return fmt.Sprintf("#%02x%02x%02x", rgb[0], rgb[1], rgb[2])
}

var pdfDateRe = regexp.MustCompile(`([0-9]{4})([0-9]{2}|)([0-9]{2}|)([0-9]{2}|)([0-9]{2}|)([0-9]{2}|)`)

func jsISO(t time.Time) string {
	y := t.Year()
	rest := t.Format("-01-02T15:04:05.000Z")
	switch {
	case y >= 0 && y <= 9999:
		return fmt.Sprintf("%04d", y) + rest
	case y < 0:
		return fmt.Sprintf("-%06d", -y) + rest
	}
	return fmt.Sprintf("+%06d", y) + rest
}

func pdfDateToISO(s string, now time.Time) string {
	m := pdfDateRe.FindStringSubmatch(s)
	if m == nil {
		return jsISO(now.UTC())
	}
	d := []int{0, 0, 1, 0, 0, 0}
	for i := 1; i <= 6; i++ {
		if m[i] == "" {
			break
		}
		d[i-1], _ = strconv.Atoi(m[i])
	}
	if d[1] != 0 {
		d[1]--
	}
	if d[0] >= 0 && d[0] <= 99 {
		d[0] += 1900
	}
	t := time.Date(d[0], time.Month(d[1]+1), d[2], d[3], d[4], d[5], 0, time.UTC)
	return jsISO(t)
}

func getString(d *cos.Doc, o cos.Object) []byte {
	b, _ := rawString(d.Resolve(o))
	return b
}

func annotationID(d *cos.Doc, a cos.Dict) string {
	if s := getString(d, a["Zotero:Key"]); len(s) > 0 {
		return latin1(s)
	}
	if s := latin1(getString(d, a["NM"])); strings.HasPrefix(s, "Zotero-") {
		return s[len("Zotero-"):]
	}
	return ""
}

func normalizeRect(r []float64) []float64 {
	o := append([]float64(nil), r...)
	if r[0] > r[2] {
		o[0], o[2] = r[2], r[0]
	}
	if r[1] > r[3] {
		o[1], o[3] = r[3], r[1]
	}
	return o
}

func quadPointsToRects(q []float64) [][]float64 {
	var rects [][]float64
	for j := 0; j+8 <= len(q); j += 8 {
		tx, ty := q[j+4], q[j+5]
		bx, by := q[j+2], q[j+3]
		x, y := math.Min(tx, bx), math.Min(ty, by)
		w, h := math.Abs(tx-bx), math.Abs(ty-by)
		rects = append(rects, []float64{x, y, x + w, y + h})
	}
	return rects
}

func resizeAndFitRect(r []float64, w, h float64, view [4]float64) []float64 {
	px, py := r[0]+(r[2]-r[0])/2, r[1]+(r[3]-r[1])/2
	o := []float64{px - noteSize/2, py - noteSize/2, px + noteSize/2, py + noteSize/2}
	if o[0] < 0 {
		o[0], o[2] = 0, w
	}
	if o[1] < 0 {
		o[1], o[3] = 0, h
	}
	if o[2] > view[2] {
		o[0], o[2] = view[2]-w, view[2]
	}
	if o[3] > view[3] {
		o[1], o[3] = view[3]-h, view[3]
	}
	return o
}

func readAnnotation(d *cos.Doc, a cos.Dict, pageIndex int, view [4]float64, now time.Time) (Annotation, bool) {
	sub, ok := d.Resolve(a["Subtype"]).(cos.Name)
	if !ok {
		return Annotation{}, false
	}
	var typ string
	switch sub {
	case "Text":
		typ = "note"
	case "Highlight":
		typ = "highlight"
	case "Underline":
		typ = "underline"
	case "Square":
		typ = "image"
	case "Ink":
		typ = "ink"
	case "FreeText":
		typ = "text"
	default:
		return Annotation{}, false
	}
	an := Annotation{Type: typ, ID: annotationID(d, a)}
	if an.ID == "" && (typ == "image" || typ == "ink" || typ == "text") {
		return Annotation{}, false
	}
	switch typ {
	case "highlight", "underline", "note", "image":
		var rects [][]float64
		if q, ok := numArray(d, a["QuadPoints"]); ok && len(q)%8 == 0 && len(q) > 0 {
			rects = quadPointsToRects(q)
		} else if r, ok := numArray(d, a["Rect"]); ok && len(r)%4 == 0 && len(r) > 0 {
			rects = [][]float64{normalizeRect(r)}
		} else {
			return Annotation{}, false
		}
		if typ == "note" {
			if len(rects) > 1 {
				return Annotation{}, false
			}
			rects = [][]float64{resizeAndFitRect(rects[0], noteSize, noteSize, view)}
		}
		for _, r := range rects {
			for i := range r {
				r[i] = round3(r[i])
			}
		}
		sort.SliceStable(rects, func(i, j int) bool {
			if rects[i][1] != rects[j][1] {
				return rects[j][1] < rects[i][1]
			}
			return rects[i][0] < rects[j][0]
		})
		an.Position = Position{PageIndex: pageIndex, Rects: rects}
	case "ink":
		list, ok := d.Resolve(a["InkList"]).(cos.Array)
		if !ok {
			return Annotation{}, false
		}
		paths := [][]float64{}
		for _, p := range list {
			v, ok := numArray(d, p)
			if !ok || len(v) == 0 || len(v)%2 != 0 {
				return Annotation{}, false
			}
			for i := range v {
				v[i] = round3(v[i])
			}
			paths = append(paths, v)
		}
		bs, ok := d.Resolve(a["BS"]).(cos.Dict)
		if !ok {
			return Annotation{}, false
		}
		w, ok := num(d, bs["W"])
		if !ok {
			return Annotation{}, false
		}
		an.Position = Position{PageIndex: pageIndex, Paths: paths, Width: round3(w)}
	case "text":
		r, ok := numArray(d, a["Zotero:Rect"])
		if !ok || len(r)%4 != 0 || len(r) == 0 {
			return Annotation{}, false
		}
		rot, ok := num(d, a["Zotero:Rotation"])
		if !ok {
			return Annotation{}, false
		}
		rot = jsRound(math.Mod(math.Mod(rot, 360)+360, 360))
		fs, ok := num(d, a["Zotero:FontSize"])
		if !ok {
			return Annotation{}, false
		}
		an.Position = Position{PageIndex: pageIndex, Rotation: rot, FontSize: jsRound(fs*10) / 10, Rects: [][]float64{normalizeRect(r)}}
	}
	an.DateModified = pdfDateToISO(latin1(getString(d, a["M"])), now)
	an.AuthorName = pdfString(getString(d, a["Zotero:AuthorName"]), false)
	an.Comment = pdfString(getString(d, a["Contents"]), false)
	an.Color = annotColor(d, a)
	an.Tags = []string{}
	if jsTruthy(d.Resolve(a["Zotero:Tags"])) {
		var tags []any
		if json.Unmarshal([]byte(pdfString(getString(d, a["Zotero:Tags"]), false)), &tags) == nil && tags != nil {
			out := make([]string, 0, len(tags))
			for _, t := range tags {
				s, ok := t.(string)
				if !ok {
					out = nil
					break
				}
				out = append(out, s)
			}
			if out != nil {
				an.Tags = out
			}
		}
	}
	switch sub {
	case "Text", "Highlight", "Underline":
		an.Transferable = true
	default:
		an.Transferable = an.ID != ""
	}
	return an, true
}

func ReadAnnotations(doc *pdf.Document) []Annotation {
	d := doc.COS()
	now := nowFunc()
	var out []Annotation
	for i := 0; i < doc.NumPages(); i++ {
		p, err := doc.Page(i)
		if err != nil {
			continue
		}
		annots, ok := d.Resolve(p.Dict["Annots"]).(cos.Array)
		if !ok {
			continue
		}
		view := p.View()
		for _, o := range annots {
			a, ok := d.Resolve(o).(cos.Dict)
			if !ok {
				continue
			}
			if an, ok := readAnnotation(d, a, i, view, now); ok {
				out = append(out, an)
			}
		}
	}
	return out
}

func annotationKey(a *Annotation) string {
	var b strings.Builder
	b.WriteString(a.Type)
	b.WriteString(strconv.Itoa(a.Position.PageIndex))
	if a.Type == "ink" {
		b.WriteString(jsNumber(a.Position.Width))
		j, _ := json.Marshal(a.Position.Paths)
		b.Write(j)
	} else {
		j, _ := json.Marshal(a.Position.Rects)
		b.Write(j)
	}
	b.WriteString(a.Comment)
	return b.String()
}

func deduplicate(list []Annotation) []Annotation {
	pos := map[string]int{}
	var out []Annotation
	for _, a := range list {
		k := annotationKey(&a)
		if i, ok := pos[k]; ok {
			out[i] = a
			continue
		}
		pos[k] = len(out)
		out = append(out, a)
	}
	return out
}

var foldLower = cases.Lower(language.Und)

func normalizeCompare(s string) string {
	s = norm.NFD.String(s)
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 0x300 && r <= 0x36f, isJSSpace(r), r >= 0x2010 && r <= 0x2015:
			return -1
		}
		switch r {
		case '-', 0x58a, 0x5be, 0x1400, 0x1806, 0x2e17, 0x2e1a, 0x2e3a, 0x2e3b, 0x301c, 0x3030, 0x30a0, 0xfe31, 0xfe32, 0xfe58, 0xfe63, 0xff0d:
			return -1
		}
		return r
	}, s)
	return foldLower.String(s)
}

func levenshtein(a, b []uint16) int {
	if len(a) < len(b) {
		a, b = b, a
	}
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		prev := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cur := row[j]
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			row[j] = min(row[j]+1, row[j-1]+1, prev+cost)
			prev = cur
		}
	}
	return row[len(b)]
}

func textApproximatelyEqual(a, b string) bool {
	ua := utf16.Encode([]rune(normalizeCompare(a)))
	ub := utf16.Encode([]rune(normalizeCompare(b)))
	return float64(levenshtein(ua, ub)) < float64(len(ua))*0.1
}

func textFromChars(chars []text.Char) string {
	var b strings.Builder
	for _, c := range chars {
		if c.Ignorable {
			continue
		}
		b.WriteString(c.C)
		if c.SpaceAfter || c.LineBreakAfter {
			b.WriteByte(' ')
		}
		if c.ParagraphBreakAfter {
			b.WriteByte(' ')
		}
	}
	return jsTrim(b.String())
}

func toRect4(r []float64) [4]float64 {
	var o [4]float64
	copy(o[:], r)
	return o
}

func jsLess(a, b float64) bool {
	return jsNumber(a) < jsNumber(b)
}

func ImportAnnotations(ctx context.Context, doc *pdf.Document, existing []Annotation) ([]Annotation, []string, error) {
	current := deduplicate(ReadAnnotations(doc))
	keys := map[string]bool{}
	for i := range existing {
		keys[annotationKey(&existing[i])] = true
	}
	curKeys := map[string]bool{}
	imported := []Annotation{}
	for _, a := range current {
		k := annotationKey(&a)
		curKeys[k] = true
		if !keys[k] {
			imported = append(imported, a)
		}
	}
	deleted := []string{}
	for i := range existing {
		if !curKeys[annotationKey(&existing[i])] {
			deleted = append(deleted, existing[i].ID)
		}
	}
	labels := PageLabels(doc)
	cache := map[int][]text.Char{}
	for i := range imported {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		a := &imported[i]
		pi := a.Position.PageIndex
		page, err := doc.Page(pi)
		if err != nil {
			return nil, nil, err
		}
		pageHeight := page.View()[3]
		chars, ok := cache[pi]
		if !ok {
			chars, err = pageChars(ctx, doc, pi)
			if err != nil {
				return nil, nil, err
			}
			cache[pi] = chars
		}
		if pi < len(labels) {
			a.PageLabel = labels[pi]
		}
		offset := 0
		switch a.Type {
		case "highlight", "underline":
			rects := make([][4]float64, len(a.Position.Rects))
			for j, r := range a.Position.Rects {
				rects[j] = toRect4(r)
			}
			if rg, ok := pdf.RangeByRects(chars, rects); ok {
				offset = rg.Start
				a.Text = textFromChars(chars[rg.Start:rg.End])
				if textApproximatelyEqual(a.Comment, a.Text) {
					a.Comment = ""
				}
			}
		case "note", "image", "text":
			offset = pdf.ClosestOffset(chars, toRect4(a.Position.Rects[0]))
		}
		top := 0.0
		if a.Type == "ink" {
			var ys []float64
			for _, p := range a.Position.Paths {
				for j := 1; j < len(p); j += 2 {
					ys = append(ys, p[j])
				}
			}
			if len(ys) == 0 {
				top = math.NaN()
			} else {
				sort.SliceStable(ys, func(i, j int) bool { return jsLess(ys[i], ys[j]) })
				top = pageHeight - ys[0]
			}
		} else {
			top = pageHeight - a.Position.Rects[0][3]
		}
		a.SortIndex = SortIndex(pi, offset, top)
	}
	return imported, deleted, nil
}
