package zotero

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
)

type wtPDF struct {
	objs    map[int]string
	xrefStm bool
	objStm  map[int]bool
	info    int
}

func wtStream(dict, data string) string {
	return fmt.Sprintf("<<%s /Length %d>>\nstream\n%s\nendstream", dict, len(data), data)
}

func wtContent(i int) string {
	return wtStream("", fmt.Sprintf("0 0 1 rg 10 10 30 30 re f BT /F1 10 Tf 20 150 Td (W-UNIQ-P%d) Tj ET", i))
}

func (f wtPDF) bytes() []byte {
	n := 0
	for k := range f.objs {
		n = max(n, k)
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	offs := make([]int, n+3)
	type loc struct{ stm, idx int }
	locs := map[int]loc{}
	var head, body bytes.Buffer
	k := 0
	for num := 1; num <= n; num++ {
		o, ok := f.objs[num]
		if !ok {
			o = "null"
		}
		if f.xrefStm && f.objStm[num] {
			fmt.Fprintf(&head, "%d %d ", num, body.Len())
			body.WriteString(o)
			body.WriteString("\n")
			locs[num] = loc{n + 1, k}
			k++
			continue
		}
		offs[num] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", num, o)
	}
	tr := "/Root 1 0 R /ID [<0102030405060708090a0b0c0d0e0f10><0102030405060708090a0b0c0d0e0f10>]"
	if f.info > 0 {
		tr += fmt.Sprintf(" /Info %d 0 R", f.info)
	}
	if !f.xrefStm {
		xref := b.Len()
		fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", n+1)
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "%010d 00000 n \n", offs[i])
		}
		fmt.Fprintf(&b, "trailer\n<</Size %d %s>>\nstartxref\n%d\n%%%%EOF\n", n+1, tr, xref)
		return b.Bytes()
	}
	size := n + 1
	if k > 0 {
		offs[n+1] = b.Len()
		h := head.String()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", n+1, wtStream(fmt.Sprintf("/Type /ObjStm /N %d /First %d", k, len(h)), h+body.String()))
		size = n + 2
	}
	xnum := size
	size++
	xoff := b.Len()
	offs[xnum] = xoff
	var x []byte
	for i := 0; i < size; i++ {
		l, ok := locs[i]
		switch {
		case i == 0:
			x = append(x, 0, 0, 0, 0, 0, 0xff, 0xff)
		case ok:
			x = append(x, 2, byte(l.stm>>24), byte(l.stm>>16), byte(l.stm>>8), byte(l.stm), byte(l.idx>>8), byte(l.idx))
		default:
			o := offs[i]
			x = append(x, 1, byte(o>>24), byte(o>>16), byte(o>>8), byte(o), 0, 0)
		}
	}
	fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\nstartxref\n%d\n%%%%EOF\n", xnum,
		wtStream(fmt.Sprintf("/Type /XRef /Size %d /W [1 4 2] %s", size, tr), string(x)), xoff)
	return b.Bytes()
}

func wtDocObjects() map[int]string {
	o := map[int]string{
		1:  "<< /Type /Catalog /Pages 2 0 R /PageLabels 20 0 R /Outlines 30 0 R >>",
		2:  "<< /Type /Pages /Kids [3 0 R 4 0 R 9 0 R] /Count 5 /MediaBox [0 0 200 200] /Resources << /Font << /F1 40 0 R >> >> >>",
		3:  "<< /Type /Pages /Parent 2 0 R /Kids [5 0 R 6 0 R] /Count 2 /Rotate 90 >>",
		4:  "<< /Type /Pages /Parent 2 0 R /Kids [7 0 R 8 0 R] /Count 2 >>",
		5:  "<< /Type /Page /Parent 3 0 R /Contents 11 0 R >>",
		6:  "<< /Type /Page /Parent 3 0 R /Contents 12 0 R /Rotate 270 >>",
		7:  "<< /Type /Page /Parent 4 0 R /Contents 13 0 R /Annots 21 0 R >>",
		8:  "<< /Type /Pages /Parent 4 0 R /Kids [10 0 R] /Count 1 >>",
		9:  "<< /Type /Page /Parent 2 0 R /Contents 15 0 R /Annots [22 0 R] >>",
		10: "<< /Type /Page /Parent 8 0 R /Contents 14 0 R >>",
		20: "<< /Nums [0 << /S /r >> 2 << /S /D >> 4 << /S /A /P (X-) /St 3 >>] >>",
		21: "[23 0 R]",
		22: "<< /Type /Annot /Subtype /Link /Rect [0 0 10 10] /Dest [6 0 R /Fit] >>",
		23: "<< /Type /Annot /Subtype /Square /Rect [0 0 1 1] /P 7 0 R >>",
		30: "<< /Type /Outlines /First 31 0 R /Last 35 0 R /Count 5 >>",
		31: "<< /Title (Item 0) /Parent 30 0 R /Next 32 0 R /Dest [5 0 R /XYZ 0 200 0] >>",
		32: "<< /Title (Item 1) /Parent 30 0 R /Prev 31 0 R /Next 33 0 R /Dest [6 0 R /XYZ 0 200 0] >>",
		33: "<< /Title (Item 2) /Parent 30 0 R /Prev 32 0 R /Next 34 0 R /Dest [7 0 R /XYZ 0 200 0] >>",
		34: "<< /Title (Item 3) /Parent 30 0 R /Prev 33 0 R /Next 35 0 R /A << /S /GoTo /D [10 0 R /Fit] >> >>",
		35: "<< /Title (Item 4) /Parent 30 0 R /Prev 34 0 R /Dest [9 0 R /XYZ 0 200 0] >>",
		40: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		41: "<< /Title (W Test) /Producer (wt) >>",
	}
	for i, num := range []int{11, 12, 13, 15, 14} {
		o[num] = wtContent([]int{0, 1, 2, 4, 3}[i])
	}
	return o
}

func wtDoc(xrefStm bool) []byte {
	f := wtPDF{objs: wtDocObjects(), xrefStm: xrefStm, info: 41}
	if xrefStm {
		f.objStm = map[int]bool{}
		for k, v := range f.objs {
			if !strings.Contains(v, "stream") {
				f.objStm[k] = true
			}
		}
	}
	return f.bytes()
}

func wtSimple() []byte {
	return wtPDF{objs: map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] >>",
		4: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] >>",
	}}.bytes()
}

func wtOpen(t *testing.T, b []byte, pw string) *pdf.Document {
	t.Helper()
	d, err := pdf.OpenBytes(b, pdf.Options{Password: pw})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func wtFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var wtEncrypted = []struct{ name, pw string }{
	{"w_rc4_40.pdf", ""},
	{"w_rc4_128.pdf", "pw"},
	{"w_aes128.pdf", ""},
	{"w_aes256.pdf", "pw"},
}

func wtDict(d *pdf.Document, o cos.Object) cos.Dict {
	v, _ := cos.AsDict(d.Resolve(o))
	return v
}

func wtAnnots(t *testing.T, d *pdf.Document, page int) []cos.Dict {
	t.Helper()
	p, err := d.Page(page)
	if err != nil {
		t.Fatal(err)
	}
	arr, _ := cos.AsArray(d.Resolve(p.Dict["Annots"]))
	var out []cos.Dict
	for _, a := range arr {
		if ad := wtDict(d, a); ad != nil {
			out = append(out, ad)
		}
	}
	return out
}

func wtFind(t *testing.T, anns []cos.Dict, sub string) cos.Dict {
	t.Helper()
	for _, a := range anns {
		if s, _ := cos.AsName(a["Subtype"]); string(s) == sub {
			return a
		}
	}
	t.Fatalf("no %s annotation", sub)
	return nil
}

func wtNums(t *testing.T, d *pdf.Document, o cos.Object) []float64 {
	t.Helper()
	arr, ok := cos.AsArray(d.Resolve(o))
	if !ok {
		t.Fatalf("not an array: %#v", o)
	}
	out := make([]float64, len(arr))
	for i, v := range arr {
		f, ok := cos.AsFloat(d.Resolve(v))
		if !ok {
			t.Fatalf("not a number: %#v", v)
		}
		out[i] = f
	}
	return out
}

func wtEqualNums(t *testing.T, what string, got, want []float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
	for i := range got {
		if math.Abs(got[i]-want[i]) > 1e-3 {
			t.Fatalf("%s = %v, want %v", what, got, want)
		}
	}
}

func wtStr(d *pdf.Document, o cos.Object) string {
	s, _ := cos.AsString(d.Resolve(o))
	return s
}

func wtUTF16(s string) string {
	u := utf16.Encode([]rune(s))
	b := []byte{0xfe, 0xff}
	for _, c := range u {
		b = append(b, byte(c>>8), byte(c))
	}
	return string(b)
}

func wtAP(t *testing.T, d *pdf.Document, a cos.Dict) (*cos.Stream, string) {
	t.Helper()
	ap := wtDict(d, a["AP"])
	s, ok := d.Resolve(ap["N"]).(*cos.Stream)
	if !ok {
		t.Fatalf("missing /AP /N: %v", a)
	}
	data, err := d.COS().StreamData(s)
	if err != nil {
		t.Fatal(err)
	}
	return s, string(data)
}

func wtRender(t *testing.T, d *pdf.Document, page int) *image.RGBA {
	t.Helper()
	p, err := d.Page(page)
	if err != nil {
		t.Fatal(err)
	}
	w, h := p.Size()
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	if err := p.Render(context.Background(), img, pdf.RenderOptions{Scale: 1}); err != nil {
		t.Fatal(err)
	}
	return img
}

func wtPixel(img *image.RGBA, x, y float64) [3]int {
	c := img.RGBAAt(int(x), img.Bounds().Dy()-1-int(y))
	return [3]int{int(c.R), int(c.G), int(c.B)}
}

func wtNear(c [3]int, want [3]int, tol int) bool {
	for i := range c {
		if c[i]-want[i] > tol || want[i]-c[i] > tol {
			return false
		}
	}
	return true
}

func wtAllAnnotations() []Annotation {
	return []Annotation{
		{ID: "HIGHLIGH", Type: "highlight", Color: "#ff0000", Comment: "Hi ü", AuthorName: "Alice",
			DateModified: "2024-01-02T03:04:05.678Z", Tags: []string{"a", `b"c`},
			Position: Position{PageIndex: 0, Rects: [][]float64{{20, 20, 80, 40}, {20, 45.12345, 60, 50}}}},
		{ID: "UNDERLIN", Type: "underline", Color: "#00ff00", AuthorName: "Bob", DateModified: "2024-01-02T03:04:05Z",
			Position: Position{PageIndex: 0, Rects: [][]float64{{20, 60, 80, 80}}}},
		{ID: "NOTENOTE", Type: "note", Color: "#ffd400", Comment: "note text", DateModified: "2024-01-02T03:04:05Z",
			Position: Position{PageIndex: 0, Rects: [][]float64{{20, 100, 42, 122}}}},
		{ID: "IMAGEIMG", Type: "image", Color: "#0000ff", DateModified: "2024-01-02T03:04:05Z",
			Position: Position{PageIndex: 0, Rects: [][]float64{{100, 100, 180, 180}}}},
		{ID: "INKINKIN", Type: "ink", Color: "#ff8000", DateModified: "2024-01-02T03:04:05Z",
			Position: Position{PageIndex: 0, Width: 4, Paths: [][]float64{{100, 20, 140, 20, 180, 20}}}},
		{ID: "TEXTTEXT", Type: "text", Color: "#ff00ff", Comment: "Hello", DateModified: "2024-01-02T03:04:05Z",
			Position: Position{PageIndex: 1, FontSize: 14, Rects: [][]float64{{100, 130, 190, 190}}}},
	}
}

func TestWriteAnnotationsRender(t *testing.T) {
	doc := wtOpen(t, wtSimple(), "")
	out, err := WriteAnnotations(context.Background(), doc, wtAllAnnotations())
	if err != nil {
		t.Fatal(err)
	}
	d := wtOpen(t, out, "")
	img := wtRender(t, d, 0)
	cases := []struct {
		name string
		x, y float64
		want [3]int
	}{
		{"highlight", 50, 30, [3]int{255, 0, 0}},
		{"underline", 50, 61.5, [3]int{0, 255, 0}},
		{"above underline", 50, 70, [3]int{255, 255, 255}},
		{"note fill", 35, 115, [3]int{255, 212, 0}},
		{"image border", 140, 100.5, [3]int{0, 0, 255}},
		{"image inside", 140, 140, [3]int{255, 255, 255}},
		{"ink", 140, 20, [3]int{255, 128, 0}},
	}
	for _, c := range cases {
		if got := wtPixel(img, c.x, c.y); !wtNear(got, c.want, 60) {
			t.Errorf("%s at (%v,%v) = %v, want %v", c.name, c.x, c.y, got, c.want)
		}
	}
	img = wtRender(t, d, 1)
	magenta := 0
	for y := 130; y < 190; y++ {
		for x := 100; x < 190; x++ {
			if c := wtPixel(img, float64(x), float64(y)); c[0] > 150 && c[1] < 120 && c[2] > 150 {
				magenta++
			}
		}
	}
	if magenta < 10 {
		t.Errorf("FreeText rendered %d magenta pixels", magenta)
	}
}

func TestWriteAnnotationsEncrypted(t *testing.T) {
	for _, fx := range wtEncrypted {
		t.Run(fx.name, func(t *testing.T) {
			orig := wtFixture(t, fx.name)
			doc := wtOpen(t, orig, fx.pw)
			if !doc.COS().Encrypted() {
				t.Fatal("fixture is not encrypted")
			}
			comment := "密码 ünï (x)"
			anns := []Annotation{
				{ID: "ENCHIGHL", Type: "highlight", Color: "#ff0000", Comment: comment, AuthorName: "作者",
					Tags: []string{"标签"}, Position: Position{PageIndex: 1, Rects: [][]float64{{60, 60, 150, 120}}}},
				{ID: "ENCTEXTX", Type: "text", Color: "#00ff00", Comment: "中文 abc",
					Position: Position{PageIndex: 1, FontSize: 12, Rects: [][]float64{{60, 130, 190, 190}}}},
			}
			out, err := WriteAnnotations(context.Background(), doc, anns)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(out, orig) {
				t.Fatal("prefix changed")
			}
			if strings.Contains(string(out[len(orig):]), "密码") || bytes.Contains(out[len(orig):], []byte(wtUTF16(comment)[2:8])) {
				t.Fatal("plaintext leaked into encrypted update")
			}
			if fx.pw != "" {
				if _, err := pdf.OpenBytes(out, pdf.Options{}); err == nil {
					t.Fatal("output opened without password")
				}
			}
			d := wtOpen(t, out, fx.pw)
			if !d.COS().Encrypted() || d.COS().Repaired() {
				t.Fatalf("encrypted=%v repaired=%v", d.COS().Encrypted(), d.COS().Repaired())
			}
			if d.COS().EncryptRef() != doc.COS().EncryptRef() {
				t.Fatal("/Encrypt reference changed")
			}
			hl := wtFind(t, wtAnnots(t, d, 1), "Highlight")
			if g := wtStr(d, hl["Contents"]); g != wtUTF16(comment) {
				t.Fatalf("Contents = %q", g)
			}
			if g := wtStr(d, hl["T"]); g != wtUTF16("作者") {
				t.Fatalf("T = %q", g)
			}
			if g := wtStr(d, hl["Zotero:Tags"]); g != wtUTF16(`["标签"]`) {
				t.Fatalf("Tags = %q", g)
			}
			if _, c := wtAP(t, d, hl); !strings.HasPrefix(c, "/G0 gs\n1 0 0 rg\n") {
				t.Fatalf("AP = %q", c)
			}
			ft := wtFind(t, wtAnnots(t, d, 1), "FreeText")
			if _, c := wtAP(t, d, ft); !strings.Contains(c, " Tf (") {
				t.Fatalf("FreeText AP = %q", c)
			}
			img := wtRender(t, d, 1)
			if got := wtPixel(img, 100, 90); !wtNear(got, [3]int{255, 0, 0}, 60) {
				t.Fatalf("highlight pixel = %v", got)
			}
		})
	}
}

func TestWriteAnnotationsNoop(t *testing.T) {
	orig := wtSimple()
	doc := wtOpen(t, orig, "")
	out, err := WriteAnnotations(context.Background(), doc, []Annotation{
		{Type: "nope", Position: Position{Rects: [][]float64{{0, 0, 1, 1}}}},
		{Type: "highlight", Position: Position{PageIndex: -1, Rects: [][]float64{{0, 0, 1, 1}}}},
		{Type: "ink", Position: Position{Paths: [][]float64{{1}}}},
		{Type: "note", Position: Position{Rects: [][]float64{{0, 0, math.NaN(), 1}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, orig) {
		t.Fatal("no valid annotations must leave the file unchanged")
	}
	if _, err := WriteAnnotations(context.Background(), nil, nil); err == nil {
		t.Fatal("nil document")
	}
}

func TestWriteAnnotationsRepaired(t *testing.T) {
	orig := wtDoc(false)
	i := bytes.LastIndex(orig, []byte("startxref\n"))
	broken := append(append([]byte{}, orig[:i]...), []byte("startxref\n999999\n%%EOF\n")...)
	doc := wtOpen(t, broken, "")
	if !doc.COS().Repaired() {
		t.Skip("cos did not need repair")
	}
	out, err := WriteAnnotations(context.Background(), doc, wtAllAnnotations()[:1])
	if err != nil {
		t.Fatal(err)
	}
	if bytes.HasPrefix(out, broken) {
		t.Fatal("repaired documents must be rewritten")
	}
	d := wtOpen(t, out, "")
	if d.COS().Repaired() || d.NumPages() != 5 {
		t.Fatalf("repaired=%v pages=%d", d.COS().Repaired(), d.NumPages())
	}
	wtFind(t, wtAnnots(t, d, 0), "Highlight")
}
