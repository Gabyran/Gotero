package pdf

import (
	"context"
	"image"
	"math"
	"path/filepath"
	"testing"
)

var testFiles = []string{"annotated", "big", "en", "rotated", "scanned", "zh"}

func testPath(name string) string {
	return filepath.Join("..", "reader", "testdata", name+".pdf")
}

func TestRenderTilesMatchPage(t *testing.T) {
	for _, name := range testFiles {
		doc, err := OpenFile(testPath(name), Options{})
		if err != nil {
			t.Fatal(err)
		}
		p, _ := doc.Page(0)
		full := pageImage(p, 2)
		if err := p.Render(context.Background(), full, RenderOptions{Scale: 2}); err != nil {
			t.Fatal(err)
		}
		dst := image.NewRGBA(image.Rect(0, 0, benchTile, benchTile))
		var diff, worst, total int
		for _, tl := range pageTiles(p, 2) {
			if err := p.Render(context.Background(), dst, RenderOptions{Scale: 2, Area: tl.area}); err != nil {
				t.Fatal(err)
			}
			x0, y0 := int(math.Round(tl.area.X0*2)), int(math.Round(tl.area.Y0*2))
			for y := 0; y < benchTile && y0+y < full.Rect.Dy(); y++ {
				for x := 0; x < benchTile && x0+x < full.Rect.Dx(); x++ {
					a := dst.Pix[dst.PixOffset(x, y):][:4]
					b := full.Pix[full.PixOffset(x0+x, y0+y):][:4]
					d := 0
					for i := range 4 {
						d = max(d, abs(int(a[i])-int(b[i])))
					}
					total++
					worst = max(worst, d)
					if d > 2 {
						diff++
					}
				}
			}
		}
		doc.Close()
		t.Logf("%s: %d of %d pixels differ by more than 2, worst %d", name, diff, total, worst)
		if diff*1000 > total {
			t.Errorf("%s: tiles differ from full render in %d of %d pixels", name, diff, total)
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
