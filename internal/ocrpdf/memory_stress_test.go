package ocrpdf

import (
	"context"
	"image"
	"testing"

	"gotero/internal/ocr"
)

func TestMaxPixelsCapPreventsMemorySpike(t *testing.T) {
	doc := openFixture(t, "scanned")
	var gotW, gotH int
	res, err := Run(context.Background(), doc, Options{
		DPI:       600,
		MaxSide:   8000,
		MaxPixels: 2_000_000,
		Recognize: func(_ context.Context, img *image.RGBA, _ []string) ([]ocr.Line, error) {
			gotW, gotH = img.Rect.Dx(), img.Rect.Dy()
			b := wordBox(img)
			return []ocr.Line{{Text: "Capped", Bounds: b, Words: []ocr.Word{{Text: "Capped", Bounds: b}}}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.OCRPages != 1 {
		t.Fatalf("ocrPages = %d", res.OCRPages)
	}
	pixels := gotW * gotH

	if pixels > 2_050_000 {
		t.Fatalf("rendered %dx%d = %d pixels, exceeded MaxPixels cap", gotW, gotH, pixels)
	}
}
