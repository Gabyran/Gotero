package pdf

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"testing"
)

type tobj struct {
	dict   string
	stream []byte
}

func buildPDF(content []byte, resources string, extra ...tobj) []byte {
	return buildPDFPage("/MediaBox [0 0 100 100]", content, resources, extra...)
}

func buildPDFPage(page string, content []byte, resources string, extra ...tobj) []byte {
	objs := []tobj{
		{dict: "<< /Type /Catalog /Pages 2 0 R >>"},
		{dict: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"},
		{dict: "<< /Type /Page /Parent 2 0 R " + page + " /Contents 4 0 R /Resources " + resources + " >>"},
		{dict: "<< >>", stream: content},
	}
	objs = append(objs, extra...)
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		if o.stream != nil {
			d := o.dict[:len(o.dict)-2] + fmt.Sprintf(" /Length %d >>", len(o.stream))
			fmt.Fprintf(&b, "%d 0 obj\n%s\nstream\n", i+1, d)
			b.Write(o.stream)
			b.WriteString("\nendstream\nendobj\n")
		} else {
			fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o.dict)
		}
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return b.Bytes()
}

func renderTest(t *testing.T, data []byte, scale float64) *image.RGBA {
	t.Helper()
	doc, err := OpenBytes(data, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	w, h := p.Size()
	img := image.NewRGBA(image.Rect(0, 0, int(w*scale), int(h*scale)))
	if err := p.Render(context.Background(), img, RenderOptions{Scale: scale}); err != nil {
		t.Fatal(err)
	}
	return img
}

func px(img *image.RGBA, x, y int) [3]int {
	o := img.PixOffset(x, y)
	return [3]int{int(img.Pix[o]), int(img.Pix[o+1]), int(img.Pix[o+2])}
}

func closeTo(a, b [3]int, tol int) bool {
	for i := range a {
		d := a[i] - b[i]
		if d < -tol || d > tol {
			return false
		}
	}
	return true
}

func expectPx(t *testing.T, img *image.RGBA, x, y int, want [3]int, tol int) {
	t.Helper()
	if got := px(img, x, y); !closeTo(got, want, tol) {
		t.Errorf("pixel (%d,%d) = %v, want %v", x, y, got, want)
	}
}
