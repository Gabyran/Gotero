package render

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"testing"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

func TestColorMapperGrayStats(t *testing.T) {
	bilevel := &pimage{w: 4, h: 2, n: 1, pix: []uint8{0, 255, 0, 255, 255, 0, 255, 0}}
	if got := imageColors(bilevel, 3); got != 2 {
		t.Fatalf("bilevel imageColors = %d, want 2", got)
	}
	if got := imageLightness(bilevel); got != 127 {
		t.Fatalf("bilevel imageLightness = %d, want 127", got)
	}
	if got := imageNeutralRatio(bilevel); got != 1 {
		t.Fatalf("bilevel imageNeutralRatio = %v, want 1", got)
	}

	tri := &pimage{w: 3, h: 1, n: 1, pix: []uint8{10, 120, 240}}
	if got := imageColors(tri, 3); got != 3 {
		t.Fatalf("tri imageColors = %d, want 3", got)
	}
	if got := imageLightness(tri); got != 123 {
		t.Fatalf("tri imageLightness = %d, want 123", got)
	}

	if got := imageColors(nil, 3); got != 0 {
		t.Fatalf("nil imageColors = %d, want 0", got)
	}
	if got := imageColors(&pimage{w: 1, h: 1, n: 0, pix: []uint8{1}}, 3); got != 0 {
		t.Fatalf("n=0 imageColors = %d, want 0", got)
	}
	if got := imageLightness(&pimage{w: 1, h: 1, n: 0, pix: []uint8{1}}); got != 0 {
		t.Fatalf("n=0 imageLightness = %d, want 0", got)
	}
	if got := imageNeutralRatio(&pimage{w: 1, h: 1, n: 1, pix: nil}); got != 0 {
		t.Fatalf("empty imageNeutralRatio = %v, want 0", got)
	}
}

func TestColorMapperGrayGuards(t *testing.T) {
	m := newColorMapper(&Theme{
		Background: [3]uint8{0x2E, 0x34, 0x40},
		Foreground: [3]uint8{0xD8, 0xDE, 0xE9},
	})
	orig := []uint8{250, 20, 250, 20}
	for _, n := range []int{0, 1, 2} {
		p := &pimage{w: 2, h: 2, n: n, pix: append([]uint8(nil), orig...)}
		m.invertImage(p)
		m.gradientImage(p)
		m.replaceImage(p)
		if !bytes.Equal(p.pix, orig) {
			t.Fatalf("n=%d mutated by guard: got %v, want %v", n, p.pix, orig)
		}
	}
	m.invertImage(nil)
	m.gradientImage(nil)
	m.replaceImage(nil)
}

func assertChannelNear(t *testing.T, label string, got [3]uint8, want [3]uint8, tol int) {
	t.Helper()
	abs := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	if abs(got[0], want[0]) > tol || abs(got[1], want[1]) > tol || abs(got[2], want[2]) > tol {
		t.Fatalf("%s = %v, want near %v (tol %d)", label, got, want, tol)
	}
}

func TestThemeImageGrayFullPageThemes(t *testing.T) {
	w, h := 60, 40
	srcPix := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		v := uint8(248)
		if y >= 15 && y < 25 {
			v = 15
		}
		for x := 0; x < w; x++ {
			srcPix[y*w+x] = v
		}
	}
	srcCopy := append([]uint8(nil), srcPix...)
	src := &pimage{w: w, h: h, n: 1, pix: srcPix}

	cases := []struct {
		name   string
		theme  Theme
		wantBG [3]uint8
		wantFG [3]uint8
	}{
		{
			name:   "dark",
			theme:  Theme{Background: [3]uint8{0x2E, 0x34, 0x40}, Foreground: [3]uint8{0xD8, 0xDE, 0xE9}},
			wantBG: [3]uint8{0x2E, 0x34, 0x40},
			wantFG: [3]uint8{0xD8, 0xDE, 0xE9},
		},
		{
			name:   "black",
			theme:  Theme{Background: [3]uint8{0x00, 0x00, 0x00}, Foreground: [3]uint8{0xFF, 0xFF, 0xFF}, InvertImages: true},
			wantBG: [3]uint8{0x00, 0x00, 0x00},
			wantFG: [3]uint8{0xFF, 0xFF, 0xFF},
		},
		{
			name:   "sepia",
			theme:  Theme{Background: [3]uint8{0xF4, 0xEC, 0xD8}, Foreground: [3]uint8{0x5B, 0x46, 0x36}},
			wantBG: [3]uint8{0xF4, 0xEC, 0xD8},
			wantFG: [3]uint8{0x5B, 0x46, 0x36},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newColorMapper(&tc.theme)
			out, dim := m.themeImage(src, 1000, 1000)
			if dim != 1 {
				t.Fatalf("dim = %v, want 1", dim)
			}
			if out.n != 3 || len(out.pix) != w*h*3 {
				t.Fatalf("out shape = (%dx%d n=%d len=%d), want n=3 len=%d", out.w, out.h, out.n, len(out.pix), w*h*3)
			}
			if !bytes.Equal(src.pix, srcCopy) {
				t.Fatal("source pimage was mutated")
			}
			for x := 0; x < w; x++ {
				bgOff := (5*w + x) * 3
				bg := [3]uint8{out.pix[bgOff], out.pix[bgOff+1], out.pix[bgOff+2]}
				assertChannelNear(t, fmt.Sprintf("bg x=%d", x), bg, tc.wantBG, 16)

				fgOff := (20*w + x) * 3
				fg := [3]uint8{out.pix[fgOff], out.pix[fgOff+1], out.pix[fgOff+2]}
				assertChannelNear(t, fmt.Sprintf("fg x=%d", x), fg, tc.wantFG, 24)
			}
		})
	}
}

func TestThemeImageGraySmallReplace(t *testing.T) {
	w, h := 16, 16
	pix := make([]uint8, w*h)
	for i := range pix {
		if i%2 == 0 {
			pix[i] = 255
		} else {
			pix[i] = 0
		}
	}
	src := &pimage{w: w, h: h, n: 1, pix: pix}
	m := newColorMapper(&Theme{
		Background: [3]uint8{0x2E, 0x34, 0x40},
		Foreground: [3]uint8{0xD8, 0xDE, 0xE9},
	})
	out, _ := m.themeImage(src, 10000, 256)
	if out.n != 3 || len(out.pix) != w*h*3 {
		t.Fatalf("out shape = (n=%d len=%d), want n=3 len=%d", out.n, len(out.pix), w*h*3)
	}
	for i := 0; i < w*h; i++ {
		got := [3]uint8{out.pix[i*3], out.pix[i*3+1], out.pix[i*3+2]}
		if i%2 == 0 {
			if got != [3]uint8{0x2E, 0x34, 0x40} {
				t.Fatalf("pixel %d bg = %v, want {2E 34 40}", i, got)
			}
		} else {
			if got != [3]uint8{0xD8, 0xDE, 0xE9} {
				t.Fatalf("pixel %d fg = %v, want {D8 DE E9}", i, got)
			}
		}
	}
}

func buildPDFWithImageStream(t *testing.T, pageW, pageH int, content string, imgDict string, imgData []byte) *cos.Doc {
	t.Helper()
	var buf bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	buf.WriteString("%PDF-1.4\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Resources << /XObject << /Im0 5 0 R >> >> /Contents 4 0 R >>", pageW, pageH))
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
	offsets = append(offsets, buf.Len())
	fmt.Fprintf(&buf, "5 0 obj\n<< %s /Length %d >>\nstream\n", imgDict, len(imgData))
	buf.Write(imgData)
	buf.WriteString("\nendstream\nendobj\n")
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	doc, err := cos.OpenBytes(buf.Bytes(), cos.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc
}

func renderPageDirect(t *testing.T, doc *cos.Doc, pageW, pageH int, scale float64, theme *Theme) *image.RGBA {
	t.Helper()
	w := int(float64(pageW) * scale)
	h := int(float64(pageH) * scale)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	c := NewCanvas(dst, dst.Rect)
	defer c.Release()
	bg := [4]uint8{255, 255, 255, 255}
	if theme != nil {
		bg = [4]uint8{theme.Background[0], theme.Background[1], theme.Background[2], 255}
	}
	c.Fill(dst.Rect, bg)

	root, _ := cos.AsDict(doc.Resolve(doc.Trailer()["Root"]))
	pages, _ := cos.AsDict(doc.Resolve(root["Pages"]))
	kids, _ := cos.AsArray(doc.Resolve(pages["Kids"]))
	page, _ := cos.AsDict(doc.Resolve(kids[0]))
	res, _ := cos.AsDict(doc.Resolve(page["Resources"]))
	cs, _ := doc.Resolve(page["Contents"]).(*cos.Stream)
	content, err := doc.StreamData(cs)
	if err != nil {
		t.Fatal(err)
	}

	m := geom.Translate(0, -float64(pageH)).Mul(geom.Scale(scale, -scale))
	r := New(doc, c, m, Options{Theme: theme})
	r.ClipRect(geom.Rect{X0: 0, Y0: 0, X1: float64(pageW), Y1: float64(pageH)})
	if err := r.Run(context.Background(), content, res); err != nil {
		t.Fatal(err)
	}
	return dst
}

func assertRowUniformNoStripes(t *testing.T, img *image.RGBA, y, x0, x1 int, want [3]uint8, tol int) {
	t.Helper()
	var minR, minG, minB uint8 = 255, 255, 255
	var maxR, maxG, maxB uint8
	for x := x0; x < x1; x++ {
		c := img.RGBAAt(x, y)
		assertChannelNear(t, fmt.Sprintf("pixel(%d,%d)", x, y), [3]uint8{c.R, c.G, c.B}, want, tol)
		if c.R < minR {
			minR = c.R
		}
		if c.G < minG {
			minG = c.G
		}
		if c.B < minB {
			minB = c.B
		}
		if c.R > maxR {
			maxR = c.R
		}
		if c.G > maxG {
			maxG = c.G
		}
		if c.B > maxB {
			maxB = c.B
		}
	}
	if int(maxR-minR) > 4 || int(maxG-minG) > 4 || int(maxB-minB) > 4 {
		t.Fatalf("row y=%d has vertical stripe variance: R[%d..%d] G[%d..%d] B[%d..%d]", y, minR, maxR, minG, maxG, minB, maxB)
	}
}

func TestRenderDeviceGrayScannedPageAt03x(t *testing.T) {
	const pageW, pageH = 600, 800
	const imgW, imgH = 300, 400
	px := make([]byte, imgW*imgH)
	for y := 0; y < imgH; y++ {
		v := byte(248)
		if y >= 150 && y < 250 {
			v = 15
		}
		for x := 0; x < imgW; x++ {
			px[y*imgW+x] = v
		}
	}
	doc := buildPDFWithImageStream(
		t,
		pageW, pageH,
		"q 600 0 0 800 0 0 cm /Im0 Do Q",
		fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8", imgW, imgH),
		px,
	)

	cases := []struct {
		name   string
		theme  *Theme
		wantBG [3]uint8
		wantFG [3]uint8
	}{
		{
			name:   "light",
			theme:  nil,
			wantBG: [3]uint8{248, 248, 248},
			wantFG: [3]uint8{15, 15, 15},
		},
		{
			name:   "dark",
			theme:  &Theme{Background: [3]uint8{0x2E, 0x34, 0x40}, Foreground: [3]uint8{0xD8, 0xDE, 0xE9}},
			wantBG: [3]uint8{0x2E, 0x34, 0x40},
			wantFG: [3]uint8{0xD8, 0xDE, 0xE9},
		},
		{
			name:   "black",
			theme:  &Theme{Background: [3]uint8{0x00, 0x00, 0x00}, Foreground: [3]uint8{0xFF, 0xFF, 0xFF}, InvertImages: true},
			wantBG: [3]uint8{0x00, 0x00, 0x00},
			wantFG: [3]uint8{0xFF, 0xFF, 0xFF},
		},
		{
			name:   "sepia",
			theme:  &Theme{Background: [3]uint8{0xF4, 0xEC, 0xD8}, Foreground: [3]uint8{0x5B, 0x46, 0x36}},
			wantBG: [3]uint8{0xF4, 0xEC, 0xD8},
			wantFG: [3]uint8{0x5B, 0x46, 0x36},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			img := renderPageDirect(t, doc, pageW, pageH, 0.3, tc.theme)
			// Page size at 0.3x: 180 x 240. Text band y in [150..250]/400 * 240 = [90..150].
			assertRowUniformNoStripes(t, img, 30, 10, 170, tc.wantBG, 18)
			assertRowUniformNoStripes(t, img, 120, 10, 170, tc.wantFG, 26)
			if tc.name == "sepia" {
				c := img.RGBAAt(90, 30)
				if !(c.R > c.G && c.G > c.B) {
					t.Fatalf("sepia background lost warm tint: %v", c)
				}
			}
			if tc.name == "dark" {
				c := img.RGBAAt(90, 30)
				if !(c.B > c.G && c.G > c.R) {
					t.Fatalf("dark background lost Nord cool tint: %v", c)
				}
			}
		})
	}
}

func TestRenderImageMaskDarkThemeColor(t *testing.T) {
	const pageW, pageH = 200, 200
	// 16x16 1-bit stencil mask (2 bytes per row): top 8 rows = 0x00 (painted), bottom 8 rows = 0xFF (transparent)
	mask := make([]byte, 32)
	for y := 0; y < 8; y++ {
		mask[y*2] = 0x00
		mask[y*2+1] = 0x00
	}
	for y := 8; y < 16; y++ {
		mask[y*2] = 0xFF
		mask[y*2+1] = 0xFF
	}
	doc := buildPDFWithImageStream(
		t,
		pageW, pageH,
		"q 0 0 0 rg 100 0 0 100 50 50 cm /Im0 Do Q",
		"/Type /XObject /Subtype /Image /Width 16 /Height 16 /ImageMask true /BitsPerComponent 1",
		mask,
	)

	plain := renderPageDirect(t, doc, pageW, pageH, 1, nil)
	if c := plain.RGBAAt(100, 75); c != (color.RGBA{0, 0, 0, 255}) {
		t.Fatalf("plain masked pixel = %v, want black", c)
	}
	if c := plain.RGBAAt(100, 125); c != (color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("plain unmasked pixel = %v, want white", c)
	}

	dark := &Theme{Background: [3]uint8{0x2E, 0x34, 0x40}, Foreground: [3]uint8{0xD8, 0xDE, 0xE9}}
	themed := renderPageDirect(t, doc, pageW, pageH, 1, dark)
	fg := themed.RGBAAt(100, 75)
	assertChannelNear(t, "dark masked pixel", [3]uint8{fg.R, fg.G, fg.B}, dark.Foreground, 4)
	bg := themed.RGBAAt(100, 125)
	assertChannelNear(t, "dark unmasked pixel", [3]uint8{bg.R, bg.G, bg.B}, dark.Background, 2)
}
