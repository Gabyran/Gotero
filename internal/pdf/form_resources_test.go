package pdf

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"strings"
	"testing"
)

const inheritingForm = "/Type /XObject /Subtype /Form /BBox [0 0 200 200]"

func pdfFromObjects(bodies ...string) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.7\n")
	offs := make([]int, len(bodies))
	for i, body := range bodies {
		offs[i] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(bodies)+1)
	for _, off := range offs {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(bodies)+1, xref)
	return buf.Bytes()
}

func pdfStream(dict, data string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data)
}

func pdfPage(resources string) string {
	return "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 5 0 R /Resources " + resources + " >>"
}

func solidForm(rgb string) string {
	return pdfStream(inheritingForm+" /Resources << >>", rgb+" rg 0 0 200 200 re f")
}

func heavyInheritingForm(tail string) string {
	return pdfStream(inheritingForm, string(wp3BuildHeavyFormStream(900, ""))+tail)
}

func openObjects(t *testing.T, bodies ...string) *Document {
	t.Helper()
	doc, err := OpenBytes(pdfFromObjects(bodies...), Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc
}

func pageCenter(t *testing.T, doc *Document, page int) [3]uint8 {
	t.Helper()
	p, err := doc.Page(page)
	if err != nil {
		t.Fatal(err)
	}
	dst := image.NewRGBA(image.Rect(0, 0, 200, 200))
	if err := p.Render(context.Background(), dst, RenderOptions{Scale: 1}); err != nil {
		t.Fatal(err)
	}
	px := dst.RGBAAt(100, 100)
	return [3]uint8{px.R, px.G, px.B}
}

func TestFormsBorrowingResourcesFollowWhoeverDrawsThem(t *testing.T) {
	const catalog = "<< /Type /Catalog /Pages 2 0 R >>"
	const pages = "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>"
	green := [3]uint8{0, 255, 0}
	tests := []struct {
		name   string
		page   int
		warm   bool
		bodies []string
	}{
		{"page then nested form", 0, false, []string{
			catalog, pages,
			pdfPage("<< /XObject << /F 6 0 R /W 9 0 R /X 7 0 R >> >>"), pdfPage("<< >>"),
			pdfStream("", "/F Do /W Do"), heavyInheritingForm("/X Do\n"), solidForm("1 0 0"), solidForm("0 1 0"),
			pdfStream(inheritingForm+" /Resources << /XObject << /F 6 0 R /X 8 0 R >> >>", "/F Do"),
		}},
		{"other page has another one", 1, true, []string{
			catalog, pages,
			pdfPage("<< /XObject << /F 6 0 R /X 7 0 R >> >>"), pdfPage("<< /XObject << /F 6 0 R /X 8 0 R >> >>"),
			pdfStream("", "/F Do"), heavyInheritingForm("/X Do\n"), solidForm("1 0 0"), solidForm("0 1 0"),
		}},
		{"first page lacks it", 1, true, []string{
			catalog, pages,
			pdfPage("<< /XObject << /F 6 0 R >> >>"), pdfPage("<< /XObject << /F 6 0 R /X 8 0 R >> >>"),
			pdfStream("", "/F Do"), heavyInheritingForm("/X Do\n"), solidForm("1 0 0"), solidForm("0 1 0"),
		}},
		{"first page lacks it inside a pattern", 1, true, []string{
			catalog, pages,
			pdfPage("<< /XObject << /F 6 0 R >> >>"), pdfPage("<< /XObject << /F 6 0 R /X 8 0 R >> >>"),
			pdfStream("", "/F Do"),
			pdfStream(inheritingForm+" /Resources << /Pattern << /P 7 0 R >> >>", string(wp3BuildHeavyFormStream(900, ""))+"/Pattern cs /P scn 0 0 200 200 re f\n"),
			pdfStream("/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 200 200] /XStep 200 /YStep 200 /Resources << >>", "/X Do"),
			solidForm("0 1 0"),
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc := openObjects(t, tc.bodies...)
			if tc.warm {
				pageCenter(t, doc, 0)
			}
			for pass := range 2 {
				if got := pageCenter(t, doc, tc.page); got != green {
					t.Fatalf("pass %d: center = %v, want the green form of the drawing context", pass, got)
				}
			}
		})
	}
}

func TestTextInBorrowedResourcesIsFoundOnTheNextPage(t *testing.T) {
	const helvetica = " /Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >>"
	doc := openObjects(t,
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		pdfPage("<< /XObject << /F 6 0 R >> >>"),
		pdfPage("<< /XObject << /F 6 0 R /X 7 0 R >> >>"),
		pdfStream("", "/F Do"),
		pdfStream(inheritingForm, "/X Do"),
		pdfStream(inheritingForm+helvetica, "BT /F1 12 Tf 20 20 Td (hello) Tj ET"),
	)
	read := func(page int) string {
		p, err := doc.Page(page)
		if err != nil {
			t.Fatal(err)
		}
		chars, err := p.Chars(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(wp4JoinCharSlice(chars))
	}
	if got := read(0); got != "" {
		t.Fatalf("first page text = %q, want none", got)
	}
	if got := read(1); got != "hello" {
		t.Fatalf("second page text = %q, want hello", got)
	}
}
