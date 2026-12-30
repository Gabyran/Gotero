package render

import (
	"bytes"
	"fmt"
	"image"
	"testing"

	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/raster"
)

func TestPathsJustOutsideCanvasPaintNothing(t *testing.T) {
	rect := image.Rect(100, 100, 164, 164)
	stroke := raster.StrokeStyle{Width: 4, MiterLimit: 10}
	line := func(x0, y0, x1, y1 float64) *geom.Path {
		p := &geom.Path{}
		p.MoveTo(x0, y0)
		p.LineTo(x1, y1)
		return p
	}
	curve := func(x0, y0, cx, cy, x1, y1 float64) *geom.Path {
		p := &geom.Path{}
		p.MoveTo(x0, y0)
		p.QuadTo(cx, cy, x1, y1)
		p.Close()
		return p
	}
	cases := []struct {
		name string
		draw func(c *Canvas, d *Draw)
	}{
		{"stroke left", func(c *Canvas, d *Draw) { c.StrokePath(line(85, 110, 85, 150), geom.Identity, stroke, d) }},
		{"stroke right", func(c *Canvas, d *Draw) { c.StrokePath(line(179, 110, 179, 150), geom.Identity, stroke, d) }},
		{"stroke above", func(c *Canvas, d *Draw) { c.StrokePath(line(110, 85, 150, 85), geom.Identity, stroke, d) }},
		{"stroke below", func(c *Canvas, d *Draw) { c.StrokePath(line(110, 179, 150, 179), geom.Identity, stroke, d) }},
		{"fill left", func(c *Canvas, d *Draw) { c.FillPath(curve(70, 110, 110, 130, 70, 150), geom.Identity, false, d) }},
		{"fill right", func(c *Canvas, d *Draw) { c.FillPath(curve(194, 110, 154, 130, 194, 150), geom.Identity, false, d) }},
		{"fill above", func(c *Canvas, d *Draw) { c.FillPath(curve(110, 70, 130, 110, 150, 70), geom.Identity, true, d) }},
		{"fill below", func(c *Canvas, d *Draw) { c.FillPath(curve(110, 194, 130, 154, 150, 194), geom.Identity, true, d) }},
	}
	paints := []Draw{
		{Color: [4]uint8{0, 0, 0, 255}, Alpha: 1},
		{Color: [4]uint8{200, 30, 60, 255}, Alpha: 1},
		{Color: [4]uint8{200, 30, 60, 255}, Alpha: 0.5},
	}
	for _, tc := range cases {
		for i, paint := range paints {
			t.Run(fmt.Sprintf("%s/%d", tc.name, i), func(t *testing.T) {
				img := image.NewRGBA(rect)
				c := NewCanvas(img, rect)
				c.Fill(rect, [4]uint8{255, 255, 255, 255})
				blank := bytes.Clone(img.Pix)
				for range 3 {
					tc.draw(c, &paint)
				}
				if !bytes.Equal(img.Pix, blank) {
					t.Fatal("a path outside the canvas changed pixels inside it")
				}
				box := &geom.Path{}
				box.MoveTo(110, 110)
				box.LineTo(150, 110)
				box.LineTo(150, 150)
				box.LineTo(110, 150)
				box.Close()
				c.FillPath(box, geom.Identity, false, &Draw{Color: [4]uint8{0, 0, 0, 255}, Alpha: 1})
				for y := rect.Min.Y; y < rect.Max.Y; y++ {
					for x := rect.Min.X; x < rect.Max.X; x++ {
						want := uint8(255)
						if x >= 110 && x < 150 && y >= 110 && y < 150 {
							want = 0
						}
						if got := img.RGBAAt(x, y).R; got != want {
							t.Fatalf("pixel (%d,%d) = %d, want %d after an off-canvas path", x, y, got, want)
						}
					}
				}
			})
		}
	}
}
