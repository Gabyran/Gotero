package render

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

type wp4GlyphSnap struct {
	Code     uint32
	Unicode  string
	Mode     int
	Visible  bool
	Vertical bool
	Color    [4]uint8
	TM       geom.Matrix
	CTM      geom.Matrix
	Trm      geom.Matrix
	Quad     [4]geom.Point
	Origin   geom.Point
	Advance  geom.Point
	Size     float64
	FontSize float64
	HScale   float64
	Rise     float64
}

func wp4SnapGlyph(ev *GlyphEvent) wp4GlyphSnap {
	return wp4GlyphSnap{
		Code:     ev.Glyph.Code,
		Unicode:  ev.Glyph.Unicode,
		Mode:     ev.Mode,
		Visible:  ev.Visible,
		Vertical: ev.Vertical,
		Color:    ev.Color,
		TM:       ev.TM,
		CTM:      ev.CTM,
		Trm:      ev.Trm,
		Quad:     ev.Quad,
		Origin:   ev.Origin,
		Advance:  ev.Advance,
		Size:     ev.Size,
		FontSize: ev.FontSize,
		HScale:   ev.HScale,
		Rise:     ev.Rise,
	}
}

func wp4GlyphsEqual(a, b []wp4GlyphSnap) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !wp4GlyphEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func wp4FloatBitEqual(x, y float64) bool {
	if math.IsNaN(x) && math.IsNaN(y) {
		return true
	}
	return x == y
}

func wp4MatrixEqual(a, b geom.Matrix) bool {
	for i := range 6 {
		if !wp4FloatBitEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func wp4PointEqual(a, b geom.Point) bool {
	return wp4FloatBitEqual(a.X, b.X) && wp4FloatBitEqual(a.Y, b.Y)
}

func wp4GlyphEqual(a, b wp4GlyphSnap) bool {
	if a.Code != b.Code || a.Unicode != b.Unicode || a.Mode != b.Mode ||
		a.Visible != b.Visible || a.Vertical != b.Vertical || a.Color != b.Color {
		return false
	}
	if !wp4MatrixEqual(a.TM, b.TM) || !wp4MatrixEqual(a.CTM, b.CTM) || !wp4MatrixEqual(a.Trm, b.Trm) {
		return false
	}
	for i := range 4 {
		if !wp4PointEqual(a.Quad[i], b.Quad[i]) {
			return false
		}
	}
	return wp4PointEqual(a.Origin, b.Origin) &&
		wp4PointEqual(a.Advance, b.Advance) &&
		wp4FloatBitEqual(a.Size, b.Size) &&
		wp4FloatBitEqual(a.FontSize, b.FontSize) &&
		wp4FloatBitEqual(a.HScale, b.HScale) &&
		wp4FloatBitEqual(a.Rise, b.Rise)
}

func wp4BuildTestPDF(t testing.TB, pageContent string, extraObjs map[int]string, pageResExtra string) []byte {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	maxID := 5
	for id := range extraObjs {
		if id > maxID {
			maxID = id
		}
	}
	offs := make([]int, maxID+1)
	writeObj := func(id int, body string) {
		offs[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
	}
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	res := fmt.Sprintf("<< /Font << /F1 4 0 R >> %s >>", pageResExtra)
	writeObj(3, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources %s /Contents 5 0 R >>", res))
	writeObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(5, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(pageContent), pageContent))
	for id := 6; id <= maxID; id++ {
		if body, ok := extraObjs[id]; ok {
			writeObj(id, body)
		}
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", maxID+1)
	for i := 1; i <= maxID; i++ {
		if offs[i] == 0 {
			fmt.Fprintf(&buf, "0000000000 65535 f \n")
		} else {
			fmt.Fprintf(&buf, "%010d 00000 n \n", offs[i])
		}
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", maxID+1, xref)
	return buf.Bytes()
}

func wp4RunBoth(t *testing.T, doc *cos.Doc, content []byte, res cos.Dict, opt Options) (want, got []wp4GlyphSnap, errWant, errGot error) {
	t.Helper()
	opt1 := opt
	opt1.NoPaint = true
	opt1.Cache = NewCache(0)
	opt1.OnGlyph = func(ev *GlyphEvent) {
		want = append(want, wp4SnapGlyph(ev))
	}
	r1 := New(doc, nil, geom.Identity, opt1)
	r1.ctx = context.Background()
	r1.res = append(r1.res, res)
	errWant = r1.execOps(content)

	opt2 := opt
	opt2.NoPaint = true
	opt2.Cache = NewCache(0)
	opt2.OnGlyph = func(ev *GlyphEvent) {
		got = append(got, wp4SnapGlyph(ev))
	}
	r2 := New(doc, nil, geom.Identity, opt2)
	r2.ctx = context.Background()
	r2.res = append(r2.res, res)
	errGot = r2.execText(content)
	return want, got, errWant, errGot
}

func wp4PageResAndContent(t testing.TB, pdfBytes []byte) (*cos.Doc, cos.Dict, []byte) {
	t.Helper()
	doc, err := cos.OpenBytes(pdfBytes, cos.Options{})
	if err != nil {
		t.Fatal(err)
	}
	root, _ := cos.AsDict(doc.Resolve(doc.Trailer()["Root"]))
	pages, _ := cos.AsDict(doc.Resolve(root["Pages"]))
	kids, _ := cos.AsArray(doc.Resolve(pages["Kids"]))
	page, _ := cos.AsDict(doc.Resolve(kids[0]))
	res, _ := cos.AsDict(doc.Resolve(page["Resources"]))
	stm, _ := doc.Resolve(page["Contents"]).(*cos.Stream)
	content, err := doc.StreamData(stm)
	if err != nil {
		t.Fatal(err)
	}
	return doc, res, content
}

func wp4VectorDotBlock(x, y float64) string {
	return fmt.Sprintf(
		"q 1 0 0 1 %.2f %.2f cm\n0 0 m\n0.66 0 1.3 0.266 1.77 0.735 c\n2.23 1.204 2.5 1.84 2.5 2.5 c\n2.5 3.164 2.23 3.801 1.77 4.27 c\n1.3 4.739 0.66 5 0 5 c\n-0.66 5 -1.3 4.739 -1.77 4.27 c\n-2.24 3.801 -2.5 3.164 -2.5 2.5 c\n-2.5 1.84 -2.24 1.204 -1.77 0.735 c\n-1.3 0.266 -0.66 0 0 0 c\nf\nQ\n",
		x, y,
	)
}

func TestWP4ExecTextVectorAllocs(t *testing.T) {
	var sb bytes.Buffer
	sb.WriteString("0 TL\nq\n0.1 0 0 0.1 0 0 cm\n")
	for i := range 4000 {
		if i == 500 || i == 2500 {
			sb.WriteString("BT /F1 10 Tf 60.5 27.3 Td (AxisLabel) Tj ET\n")
		}
		sb.WriteString(wp4VectorDotBlock(float64(i%100)*10.5, float64(i/100)*12.25))
	}
	sb.WriteString("Q\nBT /F1 12 Tf 10 20 Td [(Final)-25(Text)] TJ ET\n")

	pdfBytes := wp4BuildTestPDF(t, sb.String(), nil, "")
	doc, res, content := wp4PageResAndContent(t, pdfBytes)
	defer doc.Close()

	want, got, errW, errG := wp4RunBoth(t, doc, content, res, Options{TextCompat: true})
	if errW != nil || errG != nil {
		t.Fatalf("err want=%v got=%v", errW, errG)
	}
	if len(want) == 0 || !wp4GlyphsEqual(want, got) {
		t.Fatalf("glyph mismatch: want=%d got=%d", len(want), len(got))
	}

	cache := NewCache(0)
	var glyphs int
	runOnce := func() {
		glyphs = 0
		r := New(doc, nil, geom.Identity, Options{
			Cache:      cache,
			NoPaint:    true,
			TextCompat: true,
			OnGlyph:    func(*GlyphEvent) { glyphs++ },
		})
		if err := r.Run(context.Background(), content, res); err != nil {
			t.Fatal(err)
		}
	}
	runOnce()
	if glyphs != len(want) {
		t.Fatalf("warmup glyphs=%d want=%d", glyphs, len(want))
	}
	allocs := testing.AllocsPerRun(5, runOnce)
	if allocs > 200 {
		t.Fatalf("execText allocated %.0f objects on 4000-dot vector stream, want <= 200", allocs)
	}
}

func TestWP4ExecTextMatchesExecOpsEdgeCases(t *testing.T) {
	formText := "q 2 0 0 2 5 6 cm BT /F1 10 Tf 1 2 Td (FromForm) Tj ET Q"
	formNoText := "q 1 0 0 1 10 20 cm 0 0 m 10 10 l 20 0 l h f Q"
	formNested := "q /FmT Do /FmE Do Q"
	extraObjs := map[int]string{
		6: fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 100 100] /Matrix [1 0 0 1 3 4] /Resources << /Font << /F1 4 0 R >> >> /Length %d >>\nstream\n%s\nendstream", len(formText), formText),
		7: fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 100 100] /Length %d >>\nstream\n%s\nendstream", len(formNoText), formNoText),
		8: fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 100 100] /Resources << /XObject << /FmT 6 0 R /FmE 7 0 R >> >> /Length %d >>\nstream\n%s\nendstream", len(formNested), formNested),
		9: "<< /Type /ExtGState /Font [4 0 R 14] >>",
	}
	resExtra := "/XObject << /FmT 6 0 R /FmE 7 0 R /FmN 8 0 R >> /ExtGState << /GS1 9 0 R >> /Properties << /OCOff << /Type /OCG /Name (Off) >> /OCOn << /Type /OCG /Name (On) >> >>"

	cases := []struct {
		name    string
		content string
		visible func(cos.Object) bool
	}{
		{
			name: "all_text_ops_and_gs",
			content: `
0.5 0 0 0.5 10 20 cm
BT
/F1 12 Tf
1 Tc 2 Tw 110 Tz 15 TL 3 Ts 0 Tr
10 20 Td (Hello) Tj
5 -12 TD (World) '
1.5 0.5 (Quotes) "
T*
1 0 0 1 100 200 Tm
[(A)-120(B)0(C)50()(D)] TJ
ET
q /GS1 gs BT 5 5 Td (ViaGS) Tj ET Q
`,
		},
		{
			name: "fake_ops_in_strings_hex_comments",
			content: "BT /F1 12 Tf 10 20 Td " +
				"(BT /F1 99 Tf (nested (parens)) \\( \\) \\\\ \\050 \\\n \\\r\n q Q cm Do BI Tj ET) Tj " +
				"<4254202866616B652920546A204554 414> Tj " +
				"% BT /F1 99 Tf (commentFake) Tj ET\r" +
				"% q 5 0 0 5 0 0 cm Do\n" +
				"(RealAfterComment) Tj ET",
		},
		{
			name: "inline_image_with_fake_ops_and_length_hint",
			content: "BT /F1 12 Tf 10 20 Td (BeforeBI) Tj ET\n" +
				"BI /W 2 /H 2 /BPC 8 /CS /G /L 28 ID BT (fake) Tj EI q Q cm Do\x00\x01\x02 EI\n" +
				"BI /W 1 /H 1 /BPC 8 /CS /G ID \x80 EI\n" +
				"BT 30 40 Td (AfterBI) Tj ET",
		},
		{
			name: "forms_and_ocg_visibility",
			content: `
/Artifact BMC BT /F1 10 Tf (Vis1) Tj ET EMC
/OC /OCOff BDC BT /F1 10 Tf (Hidden1) Tj ET /FmT Do EMC
/OC /OCOn BDC BT /F1 10 Tf (Vis2) Tj ET /FmN Do EMC
/OC << /Type /OCG /Name (InlineOff) >> BDC BT (Hidden2) Tj ET EMC
`,
			visible: func(oc cos.Object) bool {
				if d, ok := oc.(cos.Dict); ok {
					if s, ok := d["Name"].(cos.String); ok && string(s) == "InlineOff" {
						return false
					}
					if s, ok := d["Name"].(cos.String); ok && string(s) == "Off" {
						return false
					}
				}
				return true
			},
		},
		{
			name: "nested_q_cm_Q_unbalanced_and_extra_Q",
			content: `
Q Q
q 2 0 0 2 1 2 cm
  q 3 0 0 3 4 5 cm 0 0 m 1 2 3 4 5 6 c f Q
  1 0 0 1 7 8 cm
  BT /F1 10 Tf (InsideQ) Tj ET
Q
q 4 0 0 4 9 10 cm 0 0 m 5 5 l S
BT /F1 10 Tf (UnbalancedQ) Tj ET
`,
		},
		{
			name: "malformed_numbers_and_keywords_and_64arg_cap",
			content: `
BT /F1 12 Tf
1-2 10 20 Td (A) Tj
c123 30 40 Td (B) Tj
123c 50 60 Td (C) Tj
1.5e-2 2.5e+1 Td (D) Tj
--5 +-3 Td (E) Tj
- + . Td (F) Tj
1..2 3.4.5 Td (G) Tj
10 20 true cm (H) Tj
1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27 28 29 30 31 32 33 34 35 36 37 38 39 40 41 42 43 44 45 46 47 48 49 50 51 52 53 54 55 56 57 58 59 60 61 62 63 64 65 66 67 68 69 70 cm (I) Tj
) ] > >> { } 5 6 Td (J) Tj
[(K) [1 2] << /A 1 >> /Name true null -50 (L)] TJ
ET
`,
		},
		{
			name:    "unterminated_string_and_array",
			content: "BT /F1 12 Tf (OK) Tj [(StillInArr) -10 (unclosed",
		},
		{
			name: "deep_q_over_512",
			content: func() string {
				var b bytes.Buffer
				for range 520 {
					b.WriteString("q 1 0 0 1 1 0 cm ")
				}
				b.WriteString("BT /F1 10 Tf (Deep) Tj ET ")
				for range 520 {
					b.WriteString("Q ")
				}
				return b.String()
			}(),
		},
	}

	for _, tc := range cases {
		for _, compat := range []bool{true, false} {
			name := fmt.Sprintf("%s/compat=%v", tc.name, compat)
			t.Run(name, func(t *testing.T) {
				pdfBytes := wp4BuildTestPDF(t, tc.content, extraObjs, resExtra)
				doc, res, content := wp4PageResAndContent(t, pdfBytes)
				defer doc.Close()
				vis := tc.visible
				if vis != nil {
					orig := vis
					vis = func(o cos.Object) bool { return orig(doc.Resolve(o)) }
				}
				want, got, errW, errG := wp4RunBoth(t, doc, content, res, Options{TextCompat: compat, Visible: vis})
				if (errW == nil) != (errG == nil) {
					t.Fatalf("err mismatch: want=%v got=%v", errW, errG)
				}
				if !wp4GlyphsEqual(want, got) {
					t.Fatalf("glyph mismatch:\nwant (%d): %+v\ngot  (%d): %+v", len(want), want, len(got), got)
				}
			})
		}
	}
}

func TestWP4ExecTextDifferentialRandom(t *testing.T) {
	formText := "BT /F1 9 Tf (Sub) Tj ET"
	extraObjs := map[int]string{
		6: fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 50 50] /Resources << /Font << /F1 4 0 R >> >> /Length %d >>\nstream\n%s\nendstream", len(formText), formText),
		7: "<< /Type /ExtGState /Font [4 0 R 11] >>",
	}
	resExtra := "/XObject << /F1X 6 0 R >> /ExtGState << /G1 7 0 R >>"
	pdfBytes := wp4BuildTestPDF(t, "BT /F1 10 Tf (x) Tj ET", extraObjs, resExtra)
	doc, res, _ := wp4PageResAndContent(t, pdfBytes)
	defer doc.Close()

	rng := rand.New(rand.NewSource(20261230))
	frags := []string{
		"q ", "Q ", "1 0 0 1 2.5 -3.25 cm ", "0.5 0.1 -0.1 0.5 1 2 cm ",
		"0 0 m ", "1 2 l ", "1 2 3 4 5 6 c ", "1 2 3 4 v ", "1 2 3 4 y ", "h ", "0 0 10 10 re ",
		"f ", "f* ", "S ", "s ", "B ", "b ", "n ", "W n ", "0.5 g ", "1 0 0 rg ", "0 0 1 RG ", "2 w ", "[2 1] 0 d ",
		"BT ", "ET ", "/F1 10 Tf ", "/G1 gs ", "1.5 Tc ", "0.5 Tw ", "95 Tz ", "12 TL ", "2 Ts ", "0 Tr ", "3 Tr ",
		"5 -10 Td ", "2 -8 TD ", "1 0 0 1 3 4 Tm ", "T* ",
		"(abc) Tj ", "(BT q Q cm \\(x\\) \\061) Tj ", "<4869> Tj ", "(ln) ' ", "1 2 (dq) \" ",
		"[(a)-50(b)0(c)25] TJ ", "[/X (p) 10 <41>] TJ ",
		"/F1X Do ", "/Tag BMC ", "/OC << /K 1 >> BDC ", "EMC ",
		"% BT (fake) Tj cm q Q\n", "% fake2\r",
		"BI /W 1 /H 1 /BPC 8 /CS /G ID \x42 EI ",
		"1-2 ", "c9 ", "9c ", "1.2e-1 ", "--2 ", ". ", "true ", "false ", "null ", ") ", "] ", ">> ",
	}

	for trial := range 300 {
		var sb bytes.Buffer
		n := 10 + rng.Intn(40)
		for range n {
			sb.WriteString(frags[rng.Intn(len(frags))])
		}
		if trial%10 == 0 {
			sb.WriteString("BT /F1 10 Tf (tail")
		}
		content := sb.Bytes()
		want, got, errW, errG := wp4RunBoth(t, doc, content, res, Options{TextCompat: trial%2 == 0})
		if (errW == nil) != (errG == nil) {
			t.Fatalf("trial %d err mismatch: want=%v got=%v content=%q", trial, errW, errG, string(content))
		}
		if !wp4GlyphsEqual(want, got) {
			t.Fatalf("trial %d mismatch (want %d got %d)\ncontent=%q", trial, len(want), len(got), string(content))
		}
	}
}

func TestWP4ExecTextMatchesExecOpsOnRepoTestdataPDFs(t *testing.T) {
	globs := []string{
		"../../reader/testdata/*.pdf",
		"../zotero/testdata/*.pdf",
		"../../recognize/testdata/*.pdf",
		"../../connector/testdata/*.pdf",
	}
	var paths []string
	for _, g := range globs {
		m, err := filepath.Glob(g)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, m...)
	}
	if len(paths) == 0 {
		t.Fatal("no testdata PDFs found")
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		t.Run(filepath.Base(path), func(t *testing.T) {
			doc, err := cos.OpenFile(path, cos.Options{})
			if err != nil {
				t.Skipf("open %s: %v", path, err)
			}
			defer doc.Close()
			pages := wp4CollectPages(doc)
			for pi, pg := range pages {
				content := wp4PageContentBytes(doc, pg.dict)
				want, got, errW, errG := wp4RunBoth(t, doc, content, pg.res, Options{TextCompat: true})
				if (errW == nil) != (errG == nil) {
					t.Fatalf("%s p%d err want=%v got=%v", path, pi, errW, errG)
				}
				if !reflect.DeepEqual(want, got) {
					t.Fatalf("%s p%d mismatch: want %d glyphs, got %d glyphs", path, pi, len(want), len(got))
				}
			}
		})
	}
}

type wp4PageInfo struct {
	dict cos.Dict
	res  cos.Dict
}

func wp4CollectPages(doc *cos.Doc) []wp4PageInfo {
	root, _ := cos.AsDict(doc.Resolve(doc.Trailer()["Root"]))
	if root == nil {
		return nil
	}
	var out []wp4PageInfo
	var walk func(o cos.Object, inhRes cos.Dict, depth int)
	walk = func(o cos.Object, inhRes cos.Dict, depth int) {
		if depth > 32 || len(out) > 64 {
			return
		}
		d, _ := cos.AsDict(doc.Resolve(o))
		if d == nil {
			return
		}
		if r, ok := cos.AsDict(doc.Resolve(d["Resources"])); ok {
			inhRes = r
		}
		typ, _ := cos.AsName(doc.Resolve(d["Type"]))
		kids, hasKids := cos.AsArray(doc.Resolve(d["Kids"]))
		if typ == "Pages" || (typ != "Page" && hasKids) {
			for _, k := range kids {
				walk(k, inhRes, depth+1)
			}
			return
		}
		out = append(out, wp4PageInfo{dict: d, res: inhRes})
	}
	walk(root["Pages"], nil, 0)
	return out
}

func wp4PageContentBytes(doc *cos.Doc, page cos.Dict) []byte {
	c := doc.Resolve(page["Contents"])
	var out []byte
	switch v := c.(type) {
	case *cos.Stream:
		b, _ := doc.StreamData(v)
		out = append(out, b...)
	case cos.Array:
		for _, e := range v {
			if s, ok := doc.Resolve(e).(*cos.Stream); ok {
				b, _ := doc.StreamData(s)
				out = append(out, b...)
				out = append(out, '\n')
			}
		}
	}
	return out
}

type wp4CancelAfter struct {
	context.Context
	left int32
}

func (c *wp4CancelAfter) Err() error {
	if atomic.AddInt32(&c.left, -1) < 0 {
		return context.Canceled
	}
	return nil
}

func TestWP4ExecTextCancelCtx(t *testing.T) {
	var sb bytes.Buffer
	for i := range 2000 {
		sb.WriteString(wp4VectorDotBlock(float64(i), 0))
	}
	sb.WriteString("BT /F1 12 Tf (ShouldNotReach) Tj ET\n")
	pdfBytes := wp4BuildTestPDF(t, sb.String(), nil, "")
	doc, res, content := wp4PageResAndContent(t, pdfBytes)
	defer doc.Close()

	var glyphs int
	r := New(doc, nil, geom.Identity, Options{
		NoPaint:    true,
		TextCompat: true,
		OnGlyph:    func(*GlyphEvent) { glyphs++ },
	})
	ctx := &wp4CancelAfter{Context: context.Background(), left: 2}
	err := r.Run(ctx, content, res)
	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v (glyphs=%d)", err, glyphs)
	}
	if glyphs != 0 {
		t.Fatalf("expected 0 glyphs after cancel, got %d", glyphs)
	}
}
