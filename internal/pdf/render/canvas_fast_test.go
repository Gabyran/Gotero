package render

import (
	"bytes"
	"image"
	"testing"

	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/raster"
)

func TestCanvasCompositeAndFillRectExact(t *testing.T) {
	rect := image.Rect(0, 0, 64, 64)
	cases := []struct {
		name  string
		color [4]uint8
		alpha float64
		clip  *Clip
	}{
		{"black-opaque", [4]uint8{0, 0, 0, 255}, 1.0, nil},
		{"red-opaque", [4]uint8{200, 40, 20, 255}, 1.0, nil},
		{"blue-translucent", [4]uint8{30, 80, 220, 180}, 0.7, nil},
		{"black-with-opaque-clip", [4]uint8{0, 0, 0, 255}, 1.0, &Clip{
			Rect:       rect,
			Mask:       rectMask(rect, geom.Rect{X0: 0.4, Y0: 0.4, X1: 63.6, Y1: 63.6}),
			OpaqueRect: image.Rect(1, 1, 63, 63),
		}},
	}

	cov := raster.NewMask(image.Rect(8, 8, 56, 56))
	for y := 0; y < 48; y++ {
		for x := 0; x < 48; x++ {
			v := (x*7 + y*13) % 256
			if (x+y)%5 == 0 {
				v = 0
			} else if (x+y)%7 == 0 {
				v = 255
			}
			cov.Pix[y*cov.Stride+x] = uint8(v)
		}
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			imgFast := image.NewRGBA(rect)
			imgRef := image.NewRGBA(rect)
			cFast := NewCanvas(imgFast, rect)
			cRef := NewCanvas(imgRef, rect)
			bg := &Draw{Color: [4]uint8{240, 235, 220, 255}, Alpha: 1, Blend: BlendNormal}
			cFast.FillRect(rect, bg)
			fullCov := raster.NewMask(rect)
			fullCov.Fill(255)
			cRef.compositeGeneric(fullCov, rect, bg)

			if !bytes.Equal(imgFast.Pix, imgRef.Pix) {
				t.Fatalf("FillRect pixel mismatch")
			}

			d := &Draw{Color: tc.color, Alpha: tc.alpha, Blend: BlendNormal, Clip: tc.clip}
			cFast.composite(cov, cov.Rect, d)
			cRef.compositeGeneric(cov, cov.Rect, d)

			if !bytes.Equal(imgFast.Pix, imgRef.Pix) {
				t.Fatalf("composite pixel mismatch for %s", tc.name)
			}
		})
	}
}
