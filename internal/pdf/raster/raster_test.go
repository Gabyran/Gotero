package raster

import (
	"image"

	"gotero/internal/pdf/geom"
)

func rect(p *geom.Path, x0, y0, x1, y1 float64) {
	p.MoveTo(x0, y0)
	p.LineTo(x1, y0)
	p.LineTo(x1, y1)
	p.LineTo(x0, y1)
	p.Close()
}

func fill(p *geom.Path, m geom.Matrix, eo bool, b image.Rectangle) *Mask {
	z := NewRasterizer()
	z.Reset(b)
	z.AddPath(p, m, 0.1)
	mk := NewMask(b)
	z.Rasterize(eo, mk)
	return mk
}

func sum(m *Mask) float64 {
	s := 0.0
	for _, v := range m.Pix {
		s += float64(v) / 255
	}
	return s
}

func strokeMask(p *geom.Path, m geom.Matrix, st StrokeStyle, b image.Rectangle) *Mask {
	z := NewRasterizer()
	z.Reset(b)
	Stroke(p, m, st, 0.1, z)
	mk := NewMask(b)
	z.Rasterize(false, mk)
	return mk
}
