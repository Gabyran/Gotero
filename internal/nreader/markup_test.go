package nreader

import (
	"image"
	"image/color"
	"testing"

	"gotero/internal/pdfapi"
)

func tileWithText(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	for y := 20; y < 40; y++ {
		for x := 20; x < 80; x++ {
			img.Set(x, y, color.RGBA{0, 0, 0, 255})
		}
	}
	return img
}

func TestMultiplyMarkupKeepsTextDark(t *testing.T) {
	img := tileWithText(200, 100)
	annots := []Annotation{{
		Type:  TypeHighlight,
		Color: "#ffd400",
		Page:  0,
		Rects: []pdfapi.Rect{{X0: 10, Y0: 15, X1: 90, Y1: 45}},
	}}
	n := MultiplyMarkup(img, 0, pdfapi.Size{W: 200, H: 100}, 0, 1, annots, nil)
	if n != 1 {
		t.Fatalf("painted %d rects", n)
	}
	if c := img.RGBAAt(50, 30); c.R > 40 || c.G > 40 || c.B > 40 {
		t.Fatalf("text went pale: %+v", c)
	}
	if c := img.RGBAAt(15, 18); c.R != 255 || c.G != 238 || c.B != 153 {
		t.Fatalf("highlight background = %+v", c)
	}
	if c := img.RGBAAt(150, 15); c.R != 255 || c.G != 255 || c.B != 255 {
		t.Fatalf("painted outside the rect: %+v", c)
	}
}

func darkPageTheme() *pdfapi.PageTheme {
	return &pdfapi.PageTheme{Background: [3]uint8{0x2E, 0x34, 0x40}, Foreground: [3]uint8{0xD8, 0xDE, 0xE9}}
}

func lightPageTheme() *pdfapi.PageTheme {
	return &pdfapi.PageTheme{Background: [3]uint8{0xEC, 0xEF, 0xF4}, Foreground: [3]uint8{0x3B, 0x42, 0x52}}
}

func filledPage(w, h int, bg, ink color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, bg)
		}
	}
	for y := 20; y < 40; y++ {
		for x := 20; x < 80; x++ {
			img.Set(x, y, ink)
		}
	}
	return img
}

func brightness(c color.RGBA) int { return int(c.R) + int(c.G) + int(c.B) }

func TestMergeLineRects(t *testing.T) {
	// Same-line word rects with slightly varying glyph heights + overlap + justified gap.
	rects := []pdfapi.Rect{
		{X0: 10, Y0: 20, X1: 40, Y1: 32},  // "Hello"
		{X0: 44, Y0: 22, X1: 54, Y1: 30},  // "a" (shorter box, same line)
		{X0: 53, Y0: 20, X1: 80, Y1: 32},  // overlapping fragment
		{X0: 92, Y0: 20, X1: 120, Y1: 32}, // justified space (gap=12 <= 12*1.25=15)
		// Second column on the same Y (wide gutter=30 > 15): must stay separate.
		{X0: 150, Y0: 20, X1: 200, Y1: 32},
		// Next line with slight descender/ascender overlap (Y0=31 < 32, ov=1 < 6): must stay separate.
		{X0: 10, Y0: 31, X1: 80, Y1: 43},
	}
	got := MergeLineRects(rects)
	if len(got) != 3 {
		t.Fatalf("merged = %d rects: %+v", len(got), got)
	}
	if got[0] != (pdfapi.Rect{X0: 10, Y0: 20, X1: 120, Y1: 32}) {
		t.Fatalf("line 1 col 1 = %+v", got[0])
	}
	if got[1] != (pdfapi.Rect{X0: 150, Y0: 20, X1: 200, Y1: 32}) {
		t.Fatalf("line 1 col 2 = %+v", got[1])
	}
	if got[2] != (pdfapi.Rect{X0: 10, Y0: 31, X1: 80, Y1: 43}) {
		t.Fatalf("line 2 = %+v", got[2])
	}

	// Vertical CJK strips must not merge horizontally across adjacent vertical columns.
	vert := []pdfapi.Rect{
		{X0: 100, Y0: 20, X1: 112, Y1: 220},
		{X0: 120, Y0: 20, X1: 132, Y1: 220},
	}
	if gotV := MergeLineRects(vert); len(gotV) != 2 {
		t.Fatalf("vertical strips merged: %+v", gotV)
	}
}

func TestMultiplyMarkupCoversWordGapsForHighlightAndUnderline(t *testing.T) {
	wordRects := []pdfapi.Rect{
		{X0: 10, Y0: 20, X1: 40, Y1: 32},
		{X0: 45, Y0: 20, X1: 80, Y1: 32},
		{X0: 85, Y0: 20, X1: 120, Y1: 32},
	}
	// Highlight: spaces at x=42 and x=82 must be highlighted seamlessly.
	img := filledPage(160, 60, color.RGBA{255, 255, 255, 255}, color.RGBA{255, 255, 255, 255})
	n := MultiplyMarkup(img, 0, pdfapi.Size{W: 160, H: 60}, 0, 1, []Annotation{{
		Type:  TypeHighlight,
		Color: "#ffd400",
		Page:  0,
		Rects: wordRects,
	}}, nil)
	if n != 1 {
		t.Fatalf("highlight painted %d rects, want 1 merged line rect", n)
	}
	want := img.RGBAAt(25, 26)
	for _, x := range []int{42, 60, 82, 100} {
		if got := img.RGBAAt(x, 26); got != want {
			t.Fatalf("highlight pixel at x=%d = %+v, want %+v (gap not covered)", x, got, want)
		}
	}

	// Underline: spaces at x=42 and x=82 along y=32 must be underlined continuously.
	uimg := filledPage(160, 60, color.RGBA{255, 255, 255, 255}, color.RGBA{255, 255, 255, 255})
	un := MultiplyMarkup(uimg, 0, pdfapi.Size{W: 160, H: 60}, 0, 1, []Annotation{{
		Type:  TypeUnderline,
		Color: "#ff6666",
		Page:  0,
		Rects: wordRects,
	}}, nil)
	if un != 1 {
		t.Fatalf("underline painted %d rects, want 1 merged line rect", un)
	}
	for _, x := range []int{25, 42, 60, 82, 100} {
		if c := uimg.RGBAAt(x, 32); c.R == 255 && c.G == 255 && c.B == 255 {
			t.Fatalf("underline has white gap at x=%d: %+v", x, c)
		}
	}
}

func TestMultiplyMarkupUnderlineScalesWithZoomAndClipsToTile(t *testing.T) {
	annot := []Annotation{{
		Type:  TypeUnderline,
		Color: "#ff6666",
		Page:  0,
		Rects: []pdfapi.Rect{{X0: 20, Y0: 20, X1: 100, Y1: 36}},
	}}
	countPaintedRows := func(scale float32) int {
		w, h := int(160*scale), int(60*scale)
		img := filledPage(w, h, color.RGBA{255, 255, 255, 255}, color.RGBA{255, 255, 255, 255})
		MultiplyMarkup(img, 0, pdfapi.Size{W: 160, H: 60}, 0, scale, annot, nil)
		// Top and mid rows of the text rect must stay white (underline only at bottom).
		for _, py := range []float32{20, 28} {
			if c := img.RGBAAt(int(60*scale), int(py*scale)); c.R != 255 || c.G != 255 || c.B != 255 {
				t.Fatalf("scale=%v painted non-bottom row y=%v: %+v", scale, py, c)
			}
		}
		rows := 0
		x := int(60 * scale)
		for y := 0; y < h; y++ {
			if c := img.RGBAAt(x, y); c.R != 255 || c.G != 255 || c.B != 255 {
				rows++
			}
		}
		return rows
	}

	rows1 := countPaintedRows(1)
	rows2 := countPaintedRows(2)
	rows4 := countPaintedRows(4)
	if rows1 < 1 || rows2 <= rows1 || rows4 <= rows2 {
		t.Fatalf("underline thickness did not scale with zoom: scale1=%dpx scale2=%dpx scale4=%dpx", rows1, rows2, rows4)
	}

	// Off-tile underline must not paint spurious edge pixels into a disjoint tile.
	tile := image.NewRGBA(image.Rect(200, 0, 300, 120))
	for y := tile.Rect.Min.Y; y < tile.Rect.Max.Y; y++ {
		for x := tile.Rect.Min.X; x < tile.Rect.Max.X; x++ {
			tile.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	MultiplyMarkup(tile, 0, pdfapi.Size{W: 160, H: 60}, 0, 1, annot, nil)
	for y := tile.Rect.Min.Y; y < tile.Rect.Max.Y; y++ {
		for x := tile.Rect.Min.X; x < tile.Rect.Max.X; x++ {
			if c := tile.RGBAAt(x, y); c.R != 255 || c.G != 255 || c.B != 255 {
				t.Fatalf("disjoint tile painted at (%d,%d): %+v", x, y, c)
			}
		}
	}
}

