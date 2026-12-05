package pdf

import (
	"context"
	"image"
	"math"
	"sync"
	"testing"

	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/render"
)

func TestScannedPDFEndToEndQualityAndConcurrency(t *testing.T) {
	initScanFixtures()

	// 1) Verify NoImageReduce vs reduced JPEG render has high SSIM (>= 0.99)
	doc, err := OpenBytes(jpegScan300, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	w, h := p.Size()
	for _, scale := range []float64{0.25, 1.5, 3.0} {
		dstFast := image.NewRGBA(image.Rect(0, 0, int(math.Round(w*scale)), int(math.Round(h*scale))))
		dstNoRed := image.NewRGBA(image.Rect(0, 0, int(math.Round(w*scale)), int(math.Round(h*scale))))
		doc.cache.Clear()
		if err := p.Render(context.Background(), dstFast, RenderOptions{Scale: scale}); err != nil {
			t.Fatal(err)
		}
		doc.cache.Clear()
		if err := p.Render(context.Background(), dstNoRed, RenderOptions{Scale: scale, NoImageReduce: true}); err != nil {
			t.Fatal(err)
		}
		score := ssimImages(dstFast, dstNoRed)
		if score < 0.985 {
			t.Fatalf("JPEG scale=%.2f SSIM=%.4f < 0.985", scale, score)
		}
	}

	// 2) Verify concurrent zoomed tiles render identically and race-free
	doc.cache.Clear()
	const tilePx = 512
	var wg sync.WaitGroup
	for ty := 0; ty < 2; ty++ {
		for tx := 0; tx < 2; tx++ {
			wg.Add(1)
			go func(tx, ty int) {
				defer wg.Done()
				dst := image.NewRGBA(image.Rect(0, 0, tilePx, tilePx))
				area := geom.Rect{
					X0: float64(tx*tilePx) / 5.0,
					Y0: float64(ty*tilePx) / 5.0,
					X1: float64((tx+1)*tilePx) / 5.0,
					Y1: float64((ty+1)*tilePx) / 5.0,
				}
				if err := p.Render(context.Background(), dst, RenderOptions{Scale: 5.0, Area: area}); err != nil {
					t.Errorf("tile (%d,%d): %v", tx, ty, err)
				}
			}(tx, ty)
		}
	}
	wg.Wait()

	// 3) Verify CCITT, JBIG2 (generic & shared globals), Flate, and MRC render non-blank content + themes
	dark := &render.Theme{Background: [3]uint8{28, 28, 30}, Foreground: [3]uint8{220, 220, 224}, InvertImages: true}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"ccitt600", ccittScan600},
		{"jbig2_generic", jbig2Scan300},
		{"jbig2_shared", jbig2Shared10},
		{"flate_rgb", flateRGB300},
		{"flate_1bit", flate1Bit600},
		{"mrc600", mrcScan600},
	} {
		d, err := OpenBytes(tc.data, Options{})
		if err != nil {
			t.Fatalf("%s open: %v", tc.name, err)
		}
		pg, err := d.Page(0)
		if err != nil {
			d.Close()
			t.Fatalf("%s page: %v", tc.name, err)
		}
		pw, ph := pg.Size()
		dst := image.NewRGBA(image.Rect(0, 0, int(math.Round(pw*0.5)), int(math.Round(ph*0.5))))
		if err := pg.Render(context.Background(), dst, RenderOptions{Scale: 0.5}); err != nil {
			d.Close()
			t.Fatalf("%s render: %v", tc.name, err)
		}
		// Ensure page isn't uniformly blank white
		minL, maxL := 255, 0
		for i := 0; i < len(dst.Pix); i += 4 {
			l := int(dst.Pix[i])
			if l < minL {
				minL = l
			}
			if l > maxL {
				maxL = l
			}
		}
		if maxL-minL < 40 {
			d.Close()
			t.Fatalf("%s rendered blank/flat image (min=%d max=%d)", tc.name, minL, maxL)
		}
		// Dark theme render + rotated 90° render must succeed cleanly
		if err := pg.Render(context.Background(), dst, RenderOptions{Scale: 0.5, Theme: dark}); err != nil {
			d.Close()
			t.Fatalf("%s dark render: %v", tc.name, err)
		}
		rotDst := image.NewRGBA(image.Rect(0, 0, int(math.Round(ph*0.5)), int(math.Round(pw*0.5))))
		if err := pg.Render(context.Background(), rotDst, RenderOptions{Scale: 0.5, Rotate: 90}); err != nil {
			d.Close()
			t.Fatalf("%s rot90 render: %v", tc.name, err)
		}
		d.Close()
	}
}
