package ocrpdf

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"strings"
	"testing"

	"gotero/internal/ocr"
	"gotero/internal/pdf"
)

func buildScannedJPEGPDF(t *testing.T, imgs []*image.RGBA, pageW, pageH float64) []byte {
	t.Helper()
	var buf bytes.Buffer
	var offsets []int
	writeObj := func(num int, body []byte) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n", num)
		buf.Write(body)
		buf.WriteString("\nendobj\n")
	}

	buf.WriteString("%PDF-1.4\n")
	// 1: Catalog, 2: Pages
	// Per page i (0-based):
	//   pageObj = 3 + i*3
	//   imgObj  = 4 + i*3
	//   contObj = 5 + i*3
	var kids []string
	for i := range imgs {
		kids = append(kids, fmt.Sprintf("%d 0 R", 3+i*3))
	}
	writeObj(1, []byte("<< /Type /Catalog /Pages 2 0 R >>"))
	writeObj(2, []byte(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(imgs), strings.Join(kids, " "))))

	for i, img := range imgs {
		var jb bytes.Buffer
		if err := jpeg.Encode(&jb, img, &jpeg.Options{Quality: 85}); err != nil {
			t.Fatal(err)
		}
		jdata := jb.Bytes()
		w, h := img.Rect.Dx(), img.Rect.Dy()

		pageObj := 3 + i*3
		imgObj := 4 + i*3
		contObj := 5 + i*3

		writeObj(pageObj, []byte(fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /XObject << /Im0 %d 0 R >> >> /Contents %d 0 R >>",
			pageW, pageH, imgObj, contObj,
		)))

		var imgBody bytes.Buffer
		fmt.Fprintf(&imgBody,
			"<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n",
			w, h, len(jdata),
		)
		imgBody.Write(jdata)
		imgBody.WriteString("\nendstream")
		writeObj(imgObj, imgBody.Bytes())

		stream := fmt.Sprintf("q\n%.2f 0 0 %.2f 0 0 cm\n/Im0 Do\nQ\n", pageW, pageH)
		writeObj(contObj, []byte(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream)))
	}

	xrefOff := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xrefOff)
	return buf.Bytes()
}

func TestInspectScannedPageFixture(t *testing.T) {
	doc := openFixture(t, "scanned")
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	info, ok := inspectScannedPage(doc, p)
	if !ok {
		t.Fatal("scanned.pdf should be detected as a single-image scan")
	}
	if info.imgW != 1240 || info.imgH != 1754 {
		t.Fatalf("img size = %dx%d, want 1240x1754", info.imgW, info.imgH)
	}
	if info.directOK {
		t.Fatal("scanned.pdf uses FlateDecode, directOK should be false")
	}
	if info.nativeScale < 2.0 || info.nativeScale > 2.2 {
		t.Fatalf("nativeScale = %v, want ~2.1", info.nativeScale)
	}
}

func TestInspectVectorPageNotScanned(t *testing.T) {
	doc := openFixture(t, "en")
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := inspectScannedPage(doc, p); ok {
		t.Fatal("en.pdf should not be classified as a single-image scan")
	}
}

func TestDirectJPEGScannedPDFCoordinatesAndOCR(t *testing.T) {
	if !ocr.Available() {
		t.Skip("native OCR unavailable")
	}
	srcDoc := openFixture(t, "en")
	p0, err := srcDoc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	pw, ph := p0.Size()
	scale := 150.0 / 72.0
	img := image.NewRGBA(image.Rect(0, 0, int(math.Ceil(pw*scale)), int(math.Ceil(ph*scale))))
	if err := p0.Render(context.Background(), img, pdf.RenderOptions{Scale: scale, SkipMarkup: true}); err != nil {
		t.Fatal(err)
	}

	pdfBytes := buildScannedJPEGPDF(t, []*image.RGBA{img}, pw, ph)
	scanDoc, err := pdf.OpenBytes(pdfBytes, pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer scanDoc.Close()

	sp, err := scanDoc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	info, ok := inspectScannedPage(scanDoc, sp)
	if !ok || !info.directOK {
		t.Fatalf("synthetic JPEG scan not detected for direct fast path: ok=%v info=%+v", ok, info)
	}

	// Run full real OCR using direct JPEG fast path!
	res, err := Run(context.Background(), scanDoc, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.OCRPages != 1 || res.Data == nil {
		t.Fatalf("res = %+v", res)
	}
	outDoc := reopen(t, res.Data)
	outP, err := outDoc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	tp, err := outP.TextPage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	text := tp.String()
	if !strings.Contains(text, "Attention") {
		t.Fatalf("direct JPEG OCR output missing title: %q", text[:min(len(text), 200)])
	}
	// Verify title appears in top half of the page in PDF coordinates!
	foundTop := false
	for _, w := range tp.Words {
		if w.Text == "Attention" && w.Bounds.Y0 < ph/2 {
			foundTop = true
			break
		}
	}
	if !foundTop {
		t.Fatalf("word Attention not positioned in top half of page (ph=%.1f)", ph)
	}
}
