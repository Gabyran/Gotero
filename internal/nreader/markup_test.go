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
