//go:build mygo_v0_pending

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
		wantText := clipText(a.Text, 320)
		if !tt.HasText(wantText) {
			t.Fatalf("sidebar misses %q", wantText)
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

func TestHighlightSelectionCoversWordSpaces(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	doc, done := openReal(t, path)
	defer done()
	size, err := doc.Size(0)
	if err != nil {
		t.Fatal(err)
	}
	st := reader.NewMemoryAnnotations()
	r := newNativeReader(doc, nativeOptions{Key: "ENWORD01", Title: "en.pdf", Store: st})
	defer r.close()
	p0, err := r.tl.Page(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Find a line with at least 3 words (2 spaces) so we can verify continuous coverage across word gaps.
	start, end := -1, -1
	var spaceChars []nreader.Char
	for i := 0; i < len(p0.Chars); {
		line := p0.Chars[i].Line
		j := i
		var spaces []nreader.Char
		for j < len(p0.Chars) && p0.Chars[j].Line == line {
			if p0.Chars[j].R == ' ' {
				spaces = append(spaces, p0.Chars[j])
			}
			j++
		}
		if len(spaces) >= 2 {
			start, end = i, j
			spaceChars = spaces
			break
		}
		i = j
	}
	if start < 0 {
		t.Fatal("no multi-word line found on page 0 of en.pdf")
	}
	sel, err := r.tl.Select(ctx, nreader.Locator{Page: 0, Offset: start}, nreader.Locator{Page: 0, Offset: end})
	if err != nil {
		t.Fatal(err)
	}
	if len(sel.Rects[0]) != 1 {
		t.Fatalf("same-line multi-word selection produced %d rects, want 1: %+v", len(sel.Rects[0]), sel.Rects[0])
	}
	if sel.Text == "" || !containsRune(sel.Text, ' ') || containsRune(sel.Text, '\n') {
		t.Fatalf("same-line selection text = %q, want spaces without newline", sel.Text)
	}
	r.sel = sel
	r.pen = "#ffd400"
	if !r.addAnnotationComment(nreader.TypeHighlight, "") {
		t.Fatalf("addAnnotation failed: %s", r.status)
	}
	if len(r.annots) != 1 || len(r.annots[0].Rects) != 1 {
		t.Fatalf("saved highlight rects = %+v", r.annots)
	}
	// Verify pixel continuity across every inter-word space on a blank canvas.
	const scale = 2
	w, h := int(size.W*scale+0.5), int(size.H*scale+0.5)
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			canvas.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	if n := nreader.MultiplyMarkup(canvas, 0, size, 0, scale, r.annots, nil); n != 1 {
		t.Fatalf("MultiplyMarkup painted %d rects, want 1", n)
	}
	for _, sc := range spaceChars {
		mx := int(((sc.Rect.X0 + sc.Rect.X1) / 2) * scale)
		my := int(((sc.Rect.Y0 + sc.Rect.Y1) / 2) * scale)
		c := canvas.RGBAAt(mx, my)
		if c.R == 255 && c.G == 255 && c.B == 255 {
			t.Fatalf("inter-word space at (%d,%d) was not highlighted: %+v", mx, my, c)
		}
	}
}

func containsRune(s string, target rune) bool {
	for _, r := range s {
		if r == target {
			return true
		}
	}
	return false
}
