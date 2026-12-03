package app

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdf"
	"gotero/internal/pdf/zotero"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func highlightRects(t *testing.T, page int, pageH float32, rects []pdfapi.Rect) []byte {
	t.Helper()
	out := make([][4]float64, 0, len(rects))
	for _, r := range rects {
		out = append(out, [4]float64{float64(r.X0), float64(pageH - r.Y1), float64(r.X1), float64(pageH - r.Y0)})
	}
	pos, err := json.Marshal(map[string]any{"pageIndex": page, "rects": out})
	if err != nil {
		t.Fatal(err)
	}
	return pos
}

func TestImportEmbeddedKeepsEveryAnnotation(t *testing.T) {
	ctx := context.Background()
	src := filepath.Join("..", "reader", "testdata", "zh.pdf")
	doc, done := openReal(t, src)
	defer done()
	size, err := doc.Size(0)
	if err != nil {
		t.Fatal(err)
	}
	quads, err := doc.Text(ctx, 0)
	if err != nil || len(quads) < 5 {
		t.Fatalf("text quads = %d, %v", len(quads), err)
	}
	want := []string{}
	list := []pdfapi.FileAnnotation{}
	for i, qi := range []int{0, 2, 4} {
		q := quads[qi]
		rects := append([]pdfapi.Rect(nil), q.Rects...)
		list = append(list, pdfapi.FileAnnotation{
			ID:        "ANN0000" + string(rune('1'+i)),
			Type:      "highlight",
			Color:     "#ffd400",
			PageLabel: "1",
			SortIndex: nreader.SortIndex(0, 0, rects),
			Position:  highlightRects(t, 0, size.H, rects),
			Tags:      []string{},
		})
		want = append(want, q.Text)
	}
	editor := doc.(pdfapi.Editor)
	out, err := editor.WriteFileAnnotations(ctx, list)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "marked.pdf")
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}

	doc2, done2 := openReal(t, path)
	defer done2()
	embedded, err := doc2.FileAnnotations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(embedded) != 3 {
		t.Fatalf("embedded = %d", len(embedded))
	}
	for i, a := range embedded {
		if a.ID == "" {
			t.Fatalf("annotation %d has no id", i)
		}
		if a.Text == "" {
			t.Fatalf("annotation %d has no text: %+v", i, a)
		}
	}

	st := reader.NewMemoryAnnotations()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	pdfDoc, err := pdf.Open(f, info.Size(), pdf.Options{})
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	current, _, err := zotero.ImportAnnotations(ctx, pdfDoc, nil)
	pdfDoc.Close()
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(current) != 3 {
		t.Fatalf("imported = %d", len(current))
	}
	for i := range current {
		if err := st.SaveAnnotation(ctx, externalAnnotationFromPDF(&current[i], "ATTACH01")); err != nil {
			t.Fatal(err)
		}
	}
	stored, _ := st.Annotations(ctx, "ATTACH01")
	if len(stored) != 3 {
		t.Fatalf("stored = %d", len(stored))
	}
	keys := map[string]bool{}
	for _, a := range stored {
		if keys[a.Key] {
			t.Fatalf("duplicate key %q", a.Key)
		}
		keys[a.Key] = true
		if a.Data.AnnotationText == "" {
			t.Fatalf("stored annotation lost its text: %+v", a.Data)
		}
	}
	for _, w := range want {
		found := false
		for _, a := range stored {
			if a.Data.AnnotationText == w {
				found = true
			}
		}
		if !found {
			t.Fatalf("text %q missing from %+v", w, stored)
		}
	}

	r := newNativeReader(doc2, nativeOptions{Key: "ATTACH01", Title: "marked.pdf", Store: st})
	defer r.close()
	r.loadAnnotations()
	if len(r.annots) != 3 {
		t.Fatalf("reader annotations = %d", len(r.annots))
	}
	r.sideTab = 2
	tt := ui.NewTester(r.view, 1200, 800)
	for i := 0; i < 10; i++ {
		tt.Frame()
	}
	for _, a := range r.annots {
		if !tt.HasText(clipText(a.Text, 20)) {
			t.Fatalf("sidebar misses %q", clipText(a.Text, 20))
		}
	}
}

func TestAnnotatedTileIsMarkedOnce(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join("..", "reader", "testdata", "annotated.pdf")
	doc, done := openReal(t, path)
	defer done()
	size, err := doc.Size(0)
	if err != nil {
		t.Fatal(err)
	}
	fileAnns, err := doc.FileAnnotations(ctx)
	if err != nil || len(fileAnns) == 0 {
		t.Fatalf("annotations = %d, %v", len(fileAnns), err)
	}
	var anns []nreader.Annotation
	for _, a := range fileAnns {
		page, rects, err := nreader.ParsePosition(string(a.Position), size.H)
		if err != nil || page != 0 || len(rects) == 0 {
			continue
		}
		anns = append(anns, nreader.Annotation{Type: a.Type, Color: a.Color, Page: page, Rects: rects})
	}
	if len(anns) == 0 {
		t.Fatal("no markup annotation on page 0")
	}
	const scale = 2
	img, err := pdfapi.RenderTo(ctx, doc, pdfapi.RenderRequest{Page: 0, Scale: scale, SkipMarkup: true})
	if err != nil {
		t.Fatal(err)
	}
	if n := countMarkupPixels(img); n != 0 {
		t.Fatalf("the engine still painted %d markup pixels", n)
	}
	if n := nreader.MultiplyMarkup(img, 0, size, 0, scale, anns, nil); n == 0 {
		t.Fatal("no markup painted by the reader")
	}
	rect := anns[0].Rects[0]
	x0 := int(rect.X0 * scale)
	y0 := int(rect.Y0 * scale)
	x1 := int(rect.X1 * scale)
	y1 := int(rect.Y1 * scale)
	yellow := 0
	dark := 0
	doubled := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			switch {
			case c.R > 235 && c.G >= 215 && c.G <= 235 && c.B > 135 && c.B < 160:
				yellow++
			case c.R < 80 && c.G < 80 && c.B < 80:
				dark++
			case c.R > 235 && c.G < 205 && c.B < 120:
				doubled++
			}
		}
	}
	if yellow == 0 {
		t.Fatal("highlight background is not the expected yellow")
	}
	if dark == 0 {
		t.Fatal("text under the highlight is not dark")
	}
	if doubled > 0 {
		t.Fatalf("%d pixels look multiplied twice", doubled)
	}
}

func countMarkupPixels(img interface {
	Bounds() image.Rectangle
	RGBAAt(int, int) color.RGBA
}) int {
	n := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.R > 200 && c.G > 170 && c.B < 200 {
				n++
			}
		}
	}
	return n
}
