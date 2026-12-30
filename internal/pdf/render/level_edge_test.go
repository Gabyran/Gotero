package render

import (
	"image"
	"math/rand"
	"testing"

	"gotero/internal/pdf/geom"
)

func TestNearlyLevelEdgesStayInsideTheirShape(t *testing.T) {
	rect := image.Rect(0, 0, 300, 300)
	img := image.NewRGBA(rect)
	c := NewCanvas(img, rect)
	defer c.Release()
	ink := &Draw{Color: [4]uint8{0, 0, 0, 255}, Alpha: 1}
	fill := func(pts [][2]float64) {
		p := &geom.Path{}
		p.MoveTo(pts[0][0], pts[0][1])
		for _, pt := range pts[1:] {
			p.LineTo(pt[0], pt[1])
		}
		p.Close()
		for range 4 {
			c.FillPath(p, geom.Identity, false, ink)
		}
	}
	blank := func() { c.Fill(rect, [4]uint8{255, 255, 255, 255}) }

	blank()
	fill([][2]float64{{20.5, 33.999999882}, {67.388, 34.000000682}, {44, 54}})
	if got := img.RGBAAt(44, 40).R; got != 0 {
		t.Fatalf("inside the triangle = %d, want black", got)
	}

	rng := rand.New(rand.NewSource(1))
	for range 4000 {
		x := 20 + float64(rng.Intn(100)) + 0.5
		w := 10 + float64(rng.Intn(90)) + 0.388
		y := 40 + float64(rng.Intn(200))
		noise := func() float64 { return float64(rng.Intn(21)-10) * 1e-6 }
		blank()
		fill([][2]float64{{x, y + noise()}, {x + w, y + noise()}, {x + w, y + 20}, {x, y + 20}})
		midY := int(y) + 10
		if got := img.RGBAAt(int(x+w/2), midY).R; got != 0 {
			t.Fatalf("inside the box at y=%v = %d, want black", y, got)
		}
		for _, px := range []image.Point{{int(x) - 3, midY}, {int(x+w) + 3, midY}, {int(x) - 3, int(y)}, {int(x+w) + 3, int(y)}} {
			if got := img.RGBAAt(px.X, px.Y).R; got != 255 {
				t.Fatalf("outside the box at %v = %d, want white", px, got)
			}
		}
	}
}
