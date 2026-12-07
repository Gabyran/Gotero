//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

type themePrefs map[string]string

func (p themePrefs) get(key, def string) string {
	if v, ok := p[key]; ok {
		return v
	}
	return def
}

func (p themePrefs) set(key, value string) error {
	p[key] = value
	return nil
}

func darkReader(t *testing.T, prefs themePrefs) (*nativeReader, *ui.Tester) {
	t.Helper()
	r, tt, _ := themedReader(t, prefs)
	return r, tt
}

func themedReader(t *testing.T, prefs themePrefs) (*nativeReader, *ui.Tester, *reader.MemoryAnnotations) {
	t.Helper()
	doc, done := openReal(t, filepath.Join("..", "reader", "testdata", "en.pdf"))
	st := reader.NewMemoryAnnotations()
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "en.pdf",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
		ThemePref:   prefs.get,
		ThemeSet:    prefs.set,
	})
	r.dispose = done
	t.Cleanup(r.close)
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 10)
	return r, tt, st
}

func pageTheme(bg, fg [3]uint8) *pdfapi.PageTheme {
	return &pdfapi.PageTheme{Background: bg, Foreground: fg}
}

func TestReaderDarkPixelsFollowAlgorithm(t *testing.T) {
	doc, done := openReal(t, filepath.Join("..", "reader", "testdata", "en.pdf"))
	defer done()
	dark := pageTheme([3]uint8{0x2E, 0x34, 0x40}, [3]uint8{0xD8, 0xDE, 0xE9})
	themed, err := pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: 0, Scale: 1, Theme: dark})
	if err != nil {
		t.Fatal(err)
	}
	if c := themed.RGBAAt(5, 5); c.R != 0x2E || c.G != 0x34 || c.B != 0x40 {
		t.Fatalf("dark page background = %v", c)
	}
	light := 0
	for y := 0; y < themed.Bounds().Dy(); y += 3 {
		for x := 0; x < themed.Bounds().Dx(); x += 3 {
			c := themed.RGBAAt(x, y)
			if c.R > 180 && c.G > 180 {
				light++
			}
		}
	}
	if light < 20 {
		t.Fatalf("no light text pixels: %d", light)
	}

	plain, err := pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: 0, Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	if c := plain.RGBAAt(5, 5); c.R < 240 || c.G < 240 || c.B < 240 {
		t.Fatalf("plain page background = %v", c)
	}
	darkPixels := 0
	for y := 0; y < plain.Bounds().Dy(); y += 3 {
		for x := 0; x < plain.Bounds().Dx(); x += 3 {
			c := plain.RGBAAt(x, y)
			if c.R < 80 && c.G < 80 && c.B < 80 {
				darkPixels++
			}
		}
	}
	if darkPixels < 20 {
		t.Fatalf("no dark text pixels: %d", darkPixels)
	}

	snow := pageTheme([3]uint8{0xEC, 0xEF, 0xF4}, [3]uint8{0x3B, 0x42, 0x52})
	snowed, err := pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: 0, Scale: 1, Theme: snow})
	if err != nil {
		t.Fatal(err)
	}
	if c := snowed.RGBAAt(5, 5); c.R != 0xEC || c.G != 0xEF || c.B != 0xF4 {
		t.Fatalf("snow page background = %v", c)
	}
}

func TestReaderDarkKeepsPhotos(t *testing.T) {
	doc := imagePDF(t)
	dark := pageTheme([3]uint8{0x2E, 0x34, 0x40}, [3]uint8{0xD8, 0xDE, 0xE9})
	themed, err := pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: 0, Scale: 1, Theme: dark})
	if err != nil {
		t.Fatal(err)
	}
	c := themed.RGBAAt(100, 100)
	if c.R < 160 || int(c.R) < 3*int(c.G) || int(c.R) < 3*int(c.B) {
		t.Fatalf("photo pixel inverted: %v", c)
	}
	plain, err := pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: 0, Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	p := plain.RGBAAt(100, 100)
	if p.R < 200 || p.G > 90 || p.B > 90 {
		t.Fatalf("plain photo pixel = %v", p)
	}
}

func TestReaderDarkInvertsScannedPage(t *testing.T) {
	doc, done := openReal(t, filepath.Join("..", "reader", "testdata", "scanned.pdf"))
	defer done()
	dark := pageTheme([3]uint8{0x2E, 0x34, 0x40}, [3]uint8{0xD8, 0xDE, 0xE9})
	lightImg, err := pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: 0, Scale: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	darkImg, err := pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: 0, Scale: 0.5, Theme: dark})
	if err != nil {
		t.Fatal(err)
	}
	mean := func(img *image.RGBA) int {
		sum, n := 0, 0
		for y := 0; y < img.Bounds().Dy(); y += 5 {
			for x := 0; x < img.Bounds().Dx(); x += 5 {
				c := img.RGBAAt(x, y)
				sum += int(c.R) + int(c.G) + int(c.B)
				n++
			}
		}
		return sum / (3 * n)
	}
	if mean(lightImg) < 200 {
		t.Fatalf("scanned page not light: %d", mean(lightImg))
	}
	if mean(darkImg) > 120 {
		t.Fatalf("scanned page not inverted: %d", mean(darkImg))
	}
}

func imagePDF(t *testing.T) pdfapi.Document {
	t.Helper()
	var buf bytes.Buffer
	offsets := []int{}
	obj := func(body string) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	px := make([]byte, 0, 8*8*3)
	for i := 0; i < 8*8; i++ {
		px = append(px, 220, 30, 30)
	}
	buf.WriteString("%PDF-1.4\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /XObject << /Im0 5 0 R >> >> /Contents 4 0 R >>")
	content := "q 100 0 0 100 50 50 cm /Im0 Do Q"
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
	offsets = append(offsets, buf.Len())
	fmt.Fprintf(&buf, "5 0 obj\n<< /Type /XObject /Subtype /Image /Width 8 /Height 8 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Length %d >>\nstream\n", len(px))
	buf.Write(px)
	buf.WriteString("\nendstream\nendobj\n")
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	doc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc
}

func addReaderHighlight(t *testing.T, r *nativeReader, st *reader.MemoryAnnotations) nreader.Annotation {
	t.Helper()
	rects := []pdfapi.Rect{{X0: 72, Y0: 100, X1: 460, Y1: 130}}
	a := nreader.Annotation{
		Key:          "HILITE01",
		Type:         nreader.TypeHighlight,
		Color:        "#ffd400",
		Page:         0,
		PageLabel:    "1",
		Rects:        rects,
		DateAdded:    isoNow(),
		DateModified: isoNow(),
	}
	a.SortIndex = nreader.SortIndex(0, 0, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	return a
}

func highlightPixels(r *nativeReader, a nreader.Annotation) (maxSum, maxR, maxB, minB int) {
	entry := r.bmps[r.pageRequest(0).Key()]
	if entry == nil || entry.img == nil {
		return
	}
	scale := r.pageRequest(0).Scale
	r0 := a.Rects[0]
	x0, x1 := int(r0.X0*scale)+2, int(r0.X1*scale)-2
	y0, y1 := int(r0.Y0*scale)+2, int(r0.Y1*scale)-2
	minB = 255
	maxSum, maxR, maxB = 0, 0, 0
	b := entry.img.Bounds()
	for y := y0; y < y1; y += 3 {
		for x := x0; x < x1; x += 3 {
			if !(image.Point{X: x, Y: y}).In(b) && !(image.Point{X: x - b.Min.X, Y: y - b.Min.Y}).In(b) {
				continue
			}
			px := x
			py := y
			if !(image.Point{X: px, Y: py}).In(b) {
				px -= b.Min.X
				py -= b.Min.Y
			}
			c := entry.img.RGBAAt(px, py)
			sum := int(c.R) + int(c.G) + int(c.B)
			if sum > maxSum {
				maxSum = sum
			}
			if int(c.R) > maxR {
				maxR = int(c.R)
			}
			if int(c.B) > maxB {
				maxB = int(c.B)
			}
			if int(c.B) < minB {
				minB = int(c.B)
			}
		}
	}
	return
}

func TestReaderDarkHighlightRepaints(t *testing.T) {
	r, tt, st := themedReader(t, themePrefs{})
	a := addReaderHighlight(t, r, st)
	tt.SetDark(true)
	settle(tt, 6)
	waitTile(t, r, tt, 0)
	key := r.pageRequest(0).Key()
	if key.Theme != "dark" {
		t.Fatalf("tile key theme = %q", key.Theme)
	}
	maxSum, maxR, maxB, _ := highlightPixels(r, a)
	if maxSum < 250 || maxR < 100 || maxR <= maxB+10 {
		t.Fatalf("dark highlight not visible: sum=%d r=%d b=%d", maxSum, maxR, maxB)
	}

	tt.SetDark(false)
	settle(tt, 8)
	waitTile(t, r, tt, 0)
	key = r.pageRequest(0).Key()
	if key.Theme != "" {
		t.Fatalf("light tile key theme = %q", key.Theme)
	}
	if e := r.bmps[key]; e == nil || e.img == nil {
		t.Fatal("no light bitmap")
	}
	_, _, _, minB := highlightPixels(r, a)
	if minB > 200 {
		t.Fatalf("light highlight not darkened: min blue = %d", minB)
	}
}

func pdfDocWithImage(t *testing.T, pageW, pageH int, content, imgDict string, imgData []byte) pdfapi.Document {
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
	doc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc
}

func TestReaderDarkDeviceGrayScannedPageNoStripes(t *testing.T) {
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
	doc := pdfDocWithImage(
		t,
		pageW, pageH,
		"q 600 0 0 800 0 0 cm /Im0 Do Q",
		fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8", imgW, imgH),
		px,
	)

	themeOf := func(id string) *pdfapi.PageTheme {
		def, ok := readerThemeLookup(id)
		if !ok {
			t.Fatalf("missing theme %q", id)
		}
		return def.pageTheme()
	}
	cases := []struct {
		name   string
		theme  *pdfapi.PageTheme
		wantBG [3]uint8
		wantFG [3]uint8
	}{
		{"light", nil, [3]uint8{248, 248, 248}, [3]uint8{15, 15, 15}},
		{"dark", themeOf("dark"), [3]uint8{0x24, 0x27, 0x2D}, [3]uint8{0xD9, 0xD7, 0xD1}},
		{"black", themeOf("black"), [3]uint8{0x00, 0x00, 0x00}, [3]uint8{0xFF, 0xFF, 0xFF}},
		{"sepia", themeOf("sepia"), [3]uint8{0xF4, 0xEC, 0xD8}, [3]uint8{0x5B, 0x46, 0x36}},
	}

	absDiff := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	checkBand := func(t *testing.T, img *image.RGBA, y int, want [3]uint8, tol int) {
		t.Helper()
		var minR, minG, minB uint8 = 255, 255, 255
		var maxR, maxG, maxB uint8
		for x := 10; x < 170; x++ {
			c := img.RGBAAt(x, y)
			if absDiff(c.R, want[0]) > tol || absDiff(c.G, want[1]) > tol || absDiff(c.B, want[2]) > tol {
				t.Fatalf("y=%d x=%d got %v, want near %v (tol %d)", y, x, c, want, tol)
			}
			minR, maxR = min(minR, c.R), max(maxR, c.R)
			minG, maxG = min(minG, c.G), max(maxG, c.G)
			minB, maxB = min(minB, c.B), max(maxB, c.B)
		}
		if int(maxR-minR) > 4 || int(maxG-minG) > 4 || int(maxB-minB) > 4 {
			t.Fatalf("y=%d vertical stripe variance: R[%d..%d] G[%d..%d] B[%d..%d]", y, minR, maxR, minG, maxG, minB, maxB)
		}
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			img, err := pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: 0, Scale: 0.3, Theme: tc.theme})
			if err != nil {
				t.Fatal(err)
			}
			checkBand(t, img, 30, tc.wantBG, 18)
			checkBand(t, img, 120, tc.wantFG, 26)
		})
	}
}

func TestReaderDarkImageMaskMapsFillColor(t *testing.T) {
	const pageW, pageH = 200, 200
	mask := make([]byte, 32)
	for y := 0; y < 8; y++ {
		mask[y*2] = 0x00
		mask[y*2+1] = 0x00
	}
	for y := 8; y < 16; y++ {
		mask[y*2] = 0xFF
		mask[y*2+1] = 0xFF
	}
	doc := pdfDocWithImage(
		t,
		pageW, pageH,
		"q 0 0 0 rg 100 0 0 100 50 50 cm /Im0 Do Q",
		"/Type /XObject /Subtype /Image /Width 16 /Height 16 /ImageMask true /BitsPerComponent 1",
		mask,
	)

	plain, err := pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: 0, Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	if c := plain.RGBAAt(100, 75); c.R > 10 || c.G > 10 || c.B > 10 {
		t.Fatalf("plain stencil text pixel = %v, want black", c)
	}

	dark := pageTheme([3]uint8{0x2E, 0x34, 0x40}, [3]uint8{0xD8, 0xDE, 0xE9})
	themed, err := pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: 0, Scale: 1, Theme: dark})
	if err != nil {
		t.Fatal(err)
	}
	fg := themed.RGBAAt(100, 75)
	if fg.R < 200 || fg.G < 200 || fg.B < 200 {
		t.Fatalf("dark stencil text pixel stayed dark: %v, want near #D8DEE9", fg)
	}
	bg := themed.RGBAAt(100, 125)
	if bg.R != 0x2E || bg.G != 0x34 || bg.B != 0x40 {
		t.Fatalf("dark unmasked background = %v, want #2E3440", bg)
	}
}
