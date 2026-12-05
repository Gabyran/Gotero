package pdfengine

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/pdf"
	"gotero/internal/pdf/zotero"
	"gotero/internal/pdfapi"
)

func open(t *testing.T, path string) (pdfapi.Document, []byte) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Skip(err)
	}
	doc, err := Engine{}.Open(context.Background(), bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc, b
}

func reopen(t *testing.T, b []byte) pdfapi.Document {
	t.Helper()
	doc, err := Engine{}.Open(context.Background(), bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc
}

var enPDF = filepath.Join("..", "..", "reader", "testdata", "en.pdf")
var annotsPDF = filepath.Join("..", "zotero", "testdata", "annots.pdf")

func ink(img *image.RGBA) int {
	n := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] < 128 {
			n++
		}
	}
	return n
}

func TestFileAnnotations(t *testing.T) {
	doc, _ := open(t, annotsPDF)
	anns, err := doc.FileAnnotations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(anns) != 20 {
		t.Fatalf("%d annotations", len(anns))
	}
	var pos struct {
		PageIndex int         `json:"pageIndex"`
		Rects     [][]float64 `json:"rects"`
	}
	if err := json.Unmarshal(anns[0].Position, &pos); err != nil || len(pos.Rects) != 2 {
		t.Fatalf("position %s %v", anns[0].Position, err)
	}
	if anns[0].Text == "" || anns[0].SortIndex != "00000|000088|00101" || anns[0].PageLabel != "i" {
		t.Fatalf("annotation %+v", anns[0])
	}
}

func TestEditor(t *testing.T) {
	ctx := context.Background()
	doc, raw := open(t, enPDF)
	ed := doc.(pdfapi.Editor)
	out, err := ed.WriteFileAnnotations(ctx, []pdfapi.FileAnnotation{{
		ID:           "ABCD2345",
		Type:         "highlight",
		Comment:      "round trip",
		Color:        "#ffd400",
		Position:     json.RawMessage(`{"pageIndex":0,"rects":[[107.5,676.3,505.2,688.1]]}`),
		DateModified: "2024-01-02T03:04:05.000Z",
		Tags:         []string{"t1"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, raw) {
		t.Error("annotation export is not an incremental update")
	}
	anns, err := reopen(t, out).FileAnnotations(ctx)
	if err != nil || len(anns) != 1 {
		t.Fatalf("reimport %d %v", len(anns), err)
	}
	a := anns[0]
	if a.ID != "ABCD2345" || a.Comment != "round trip" || a.Color != "#ffd400" || a.DateModified != "2024-01-02T03:04:05.000Z" || len(a.Tags) != 1 || a.Text == "" {
		t.Fatalf("reimported %+v", a)
	}
	out, err = ed.RotatePages(ctx, []int{1}, 90)
	if err != nil {
		t.Fatal(err)
	}
	if sz, _ := reopen(t, out).Size(1); sz.W != 792 || sz.H != 612 {
		t.Fatalf("rotated size %v", sz)
	}
	out, err = ed.DeletePages(ctx, []int{0, 2})
	if err != nil {
		t.Fatal(err)
	}
	if n := reopen(t, out).PageCount(); n != 13 {
		t.Fatalf("pages after delete %d", n)
	}
}

func TestTextLinesIncludeWordSpacesAndExactRects(t *testing.T) {
	ctx := context.Background()
	doc, _ := open(t, enPDF)
	quads, err := doc.Text(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(quads) == 0 {
		t.Fatal("no text quads on page 0")
	}
	multiWord := 0
	for qi, q := range quads {
		runes := []rune(q.Text)
		if len(runes) != len(q.Rects) {
			t.Fatalf("quad %d %q: %d runes vs %d rects", qi, q.Text, len(runes), len(q.Rects))
		}
		hasSpace := false
		for i, r := range runes {
			if r != ' ' {
				continue
			}
			hasSpace = true
			if i == 0 || i == len(runes)-1 {
				t.Fatalf("quad %d %q has leading/trailing space", qi, q.Text)
			}
			prev, sp, next := q.Rects[i-1], q.Rects[i], q.Rects[i+1]
			if sp.Empty() {
				t.Fatalf("quad %d space rect at %d is empty: %+v", qi, i, sp)
			}
			// Horizontal line: space rect bridges X and line shares uniform Y.
			// Vertical line (e.g. rotated margin stamp): space rect bridges Y and line shares uniform X.
			switch {
			case prev.X1 < next.X0:
				if sp.X0 > prev.X1+0.5 || sp.X1 < next.X0-0.5 {
					t.Fatalf("quad %d space rect %+v does not bridge prev=%+v and next=%+v", qi, sp, prev, next)
				}
				if prev.Y0 != next.Y0 || prev.Y1 != next.Y1 {
					t.Fatalf("quad %d non-uniform horizontal line vertical bounds: prev=%+v next=%+v", qi, prev, next)
				}
			case next.Y1 < prev.Y0:
				if sp.Y0 > next.Y1+0.5 || sp.Y1 < prev.Y0-0.5 {
					t.Fatalf("quad %d vertical space rect %+v does not bridge prev=%+v and next=%+v", qi, sp, prev, next)
				}
				if prev.X0 != next.X0 || prev.X1 != next.X1 {
					t.Fatalf("quad %d non-uniform vertical line horizontal bounds: prev=%+v next=%+v", qi, prev, next)
				}
			case prev.Y1 < next.Y0:
				if sp.Y0 > prev.Y1+0.5 || sp.Y1 < next.Y0-0.5 {
					t.Fatalf("quad %d vertical space rect %+v does not bridge prev=%+v and next=%+v", qi, sp, prev, next)
				}
				if prev.X0 != next.X0 || prev.X1 != next.X1 {
					t.Fatalf("quad %d non-uniform vertical line horizontal bounds: prev=%+v next=%+v", qi, prev, next)
				}
			}
		}
		if hasSpace {
			multiWord++
		}
	}
	if multiWord < 5 {
		t.Fatalf("expected multi-word line quads on page 0 of en.pdf, got %d", multiWord)
	}
	for qi, q := range quads {
		if q.OCR {
			t.Fatalf("digital pdf quad %d %q unexpectedly marked OCR", qi, q.Text)
		}
	}
}

func TestTextMedianFontSizeAndOCRFlag(t *testing.T) {
	ctx := context.Background()
	rawDoc, err := pdf.OpenFile("../../reader/testdata/scanned.pdf", pdf.Options{})
	if err != nil {
		t.Skip(err)
	}
	defer rawDoc.Close()

	// Write a line whose first word is short (7.5pt) while the rest of the line is 12pt.
	out, err := zotero.WriteTextLayer(ctx, rawDoc, []zotero.OCRPage{{
		PageIndex: 0,
		Words: []zotero.OCRWord{
			{Text: "no", Rect: [4]float64{72, 680, 90, 687.5}},
			{Text: "ha", Rect: [4]float64{96, 680, 114, 692}},
			{Text: "de", Rect: [4]float64{120, 680, 138, 692}},
			{Text: "acertar", Rect: [4]float64{144, 680, 200, 692}},
			{Text: "la", Rect: [4]float64{206, 680, 220, 692}},
			{Text: "poesía", Rect: [4]float64{226, 680, 276, 692}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	doc := reopen(t, out)
	quads, err := doc.Text(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(quads) != 1 {
		t.Fatalf("expected 1 line quad, got %+v", quads)
	}
	if !quads[0].OCR {
		t.Fatalf("expected OCR flag on invisible OCR text layer: %+v", quads[0])
	}
	if quads[0].Size < 11.5 || quads[0].Size > 12.5 {
		t.Fatalf("expected median size ~12, got %v (first word was 7.5)", quads[0].Size)
	}
}
