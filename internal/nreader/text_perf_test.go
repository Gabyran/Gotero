package nreader

import (
	"context"
	"image"
	"sync/atomic"
	"testing"

	"gotero/internal/pdfapi"
)

type countingTextDoc struct {
	quads [][]pdfapi.Quad
	calls atomic.Int64
}

func (d *countingTextDoc) PageCount() int                                                { return len(d.quads) }
func (d *countingTextDoc) Size(int) (pdfapi.Size, error)                                 { return pdfapi.Size{W: 612, H: 792}, nil }
func (d *countingTextDoc) Label(int) (string, error)                                     { return "1", nil }
func (d *countingTextDoc) Outline(context.Context) ([]pdfapi.OutlineItem, error)         { return nil, nil }
func (d *countingTextDoc) Render(context.Context, pdfapi.RenderRequest, *image.RGBA) error { return nil }
func (d *countingTextDoc) FileAnnotations(context.Context) ([]pdfapi.FileAnnotation, error) {
	return nil, nil
}
func (d *countingTextDoc) Close() error { return nil }
func (d *countingTextDoc) Text(_ context.Context, page int) ([]pdfapi.Quad, error) {
	d.calls.Add(1)
	return d.quads[page], nil
}

func TestTextLayerColumnsMatchesDetectPageColumnsAndParsesOnce(t *testing.T) {
	var quads []pdfapi.Quad
	for i := 0; i < 6; i++ {
		y0 := float32(100 + i*18)
		y1 := y0 + 11
		quads = append(quads,
			pdfapi.Quad{Text: "Left column academic prose line", Rects: []pdfapi.Rect{{X0: 60, Y0: y0, X1: 270, Y1: y1}}},
			pdfapi.Quad{Text: "Right column academic prose line", Rects: []pdfapi.Rect{{X0: 320, Y0: y0, X1: 530, Y1: y1}}},
		)
	}
	wantCols := DetectPageColumns(quads)
	if len(wantCols) != 2 {
		t.Fatalf("fixture expected 2 columns, got %d", len(wantCols))
	}
	doc := &countingTextDoc{quads: [][]pdfapi.Quad{quads}}
	tl := NewTextLayer(doc)
	if !tl.HasTextAt(context.Background(), 0, 80, 105, 2) {
		t.Fatal("HasTextAt missed left column text")
	}
	gotCols := tl.Columns(context.Background(), 0)
	if len(gotCols) != len(wantCols) {
		t.Fatalf("Columns len = %d, want %d", len(gotCols), len(wantCols))
	}
	for i := range wantCols {
		if gotCols[i] != wantCols[i] {
			t.Fatalf("Columns[%d] = %+v, want %+v", i, gotCols[i], wantCols[i])
		}
	}
	pt, err := tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if pt.BodyFontPt != 11 {
		t.Fatalf("BodyFontPt = %.2f, want 11", pt.BodyFontPt)
	}
	if got := doc.calls.Load(); got != 1 {
		t.Fatalf("doc.Text called %d times, want 1", got)
	}
}

func TestPageTextContainsPointMatchesBruteForce(t *testing.T) {
	quads := []pdfapi.Quad{
		{Text: "First line of text", Rects: []pdfapi.Rect{{X0: 72, Y0: 100, X1: 220, Y1: 112}}},
		{Text: "Second line below", Rects: []pdfapi.Rect{{X0: 72, Y0: 130, X1: 210, Y1: 142}}},
		{Text: "Third line further down", Rects: []pdfapi.Rect{{X0: 72, Y0: 180, X1: 260, Y1: 192}}},
	}
	pt := buildPageText(0, quads)
	brute := func(x, y, pad float32) bool {
		for _, ch := range pt.Chars {
			r := ch.Rect
			if x >= r.X0-pad && x <= r.X1+pad && y >= r.Y0-pad && y <= r.Y1+pad {
				return true
			}
		}
		return false
	}
	for y := float32(90); y <= 210; y += 3 {
		for x := float32(60); x <= 275; x += 5 {
			want := brute(x, y, 2)
			got := pt.ContainsPoint(x, y, 2)
			if got != want {
				t.Fatalf("ContainsPoint(%.1f, %.1f, 2) = %v, want %v", x, y, got, want)
			}
		}
	}
}
