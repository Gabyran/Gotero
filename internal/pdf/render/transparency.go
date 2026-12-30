package render

import (
	"bytes"
	"image"

	"gotero/internal/pdf/color"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/function"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/raster"
)

func (c *Canvas) PushLayer(r image.Rectangle, isolated, knockout bool) {
	r = r.Intersect(c.Bounds)
	L := &layer{img: image.NewRGBA(r), isolated: isolated, knockout: knockout}
	c.layers = append(c.layers, L)
}

func (c *Canvas) PopLayer() *image.RGBA {
	if len(c.layers) <= 1 {
		return nil
	}
	L := c.top()
	c.layers = c.layers[:len(c.layers)-1]
	return L.img
}

type rgbaPaint struct{ img *image.RGBA }

func (p rgbaPaint) Span(x0, y int, out []uint8) {
	img := p.img
	clear(out)
	if y < img.Rect.Min.Y || y >= img.Rect.Max.Y {
		return
	}
	n := len(out) / 4
	a, b := max(x0, img.Rect.Min.X), min(x0+n, img.Rect.Max.X)
	if a >= b {
		return
	}
	o := img.PixOffset(a, y)
	copy(out[4*(a-x0):4*(b-x0)], img.Pix[o:o+4*(b-a)])
}

func (r *Renderer) runGroup(group cos.Dict, data []byte) {
	if s, _ := cos.AsName(r.resolve(group["S"])); s != "Transparency" || r.opt.NoPaint {
		r.exec(data)
		return
	}
	gs := r.gs
	isolated, _ := cos.AsBool(r.resolve(group["I"]))
	knockout, _ := cos.AsBool(r.resolve(group["K"]))
	if r.formProbe {
		if knockout {
			r.markFormUnsafe()
			return
		}
		if isolated {
			r.formIsolatedDepth++
			defer func() { r.formIsolatedDepth-- }()
		}
	}
	plain := gs.fillAlpha >= 1 && gs.blend == BlendNormal && gs.softMask == nil && !knockout
	if plain && (!isolated || !bytes.Contains(data, []byte("gs"))) {
		r.exec(data)
		return
	}
	area := r.c.Bounds
	if gs.clip != nil {
		area = area.Intersect(gs.clip.Rect)
	}
	if area.Empty() {
		return
	}
	alpha, blend, sm := gs.fillAlpha, gs.blend, gs.softMask
	salpha := gs.strokeAlpha
	gs.fillAlpha, gs.strokeAlpha, gs.blend, gs.softMask = 1, 1, BlendNormal, nil
	r.c.PushLayer(area, isolated, knockout)
	r.exec(data)
	img := r.c.PopLayer()
	gs.fillAlpha, gs.strokeAlpha, gs.blend, gs.softMask = alpha, salpha, blend, sm
	if img == nil {
		return
	}
	r.c.FillRect(img.Rect, &Draw{Paint: rgbaPaint{img}, Alpha: alpha, Blend: blend, SoftMask: sm, Clip: &Clip{Rect: img.Rect}})
}

func (r *Renderer) setSoftMask(o cos.Object) {
	gs := r.gs
	if n, ok := o.(cos.Name); ok && n == "None" {
		gs.softMask = nil
		return
	}
	if r.formProbe {
		r.markFormUnsafe()
		return
	}
	d, ok := cos.AsDict(o)
	if !ok {
		return
	}
	g, ok := cos.AsStream(r.resolve(d["G"]))
	if !ok {
		gs.softMask = nil
		return
	}
	if r.opt.NoPaint || r.depth > 16 {
		return
	}
	area := r.c.Bounds
	if gs.clip != nil {
		area = area.Intersect(gs.clip.Rect)
	}
	if area.Empty() {
		gs.softMask = raster.NewMask(image.Rectangle{})
		return
	}
	lum := true
	if s, _ := cos.AsName(r.resolve(d["S"])); s == "Alpha" {
		lum = false
	}
	img := image.NewRGBA(area)
	if lum {
		bc := [4]uint8{0, 0, 0, 255}
		var gcs color.Space = color.DeviceGray
		if grp, ok := cos.AsDict(r.resolve(g.Dict["Group"])); ok {
			if cso := r.resolve(grp["CS"]); cso != nil {
				if cs, err := color.Load(r.doc, r.colorSpaceObj(cso)); err == nil && cs != nil {
					gcs = cs
				}
			}
		}
		if v := r.floats(d["BC"]); len(v) >= gcs.N() {
			bc = rgba8(gcs, v[:gcs.N()])
		} else if gcs.N() == 4 {
			bc = rgba8(gcs, []float64{0, 0, 0, 1})
		}
		for i := 0; i < len(img.Pix); i += 4 {
			copy(img.Pix[i:i+4], bc[:])
		}
	}
	sub := r.sub(img, gs.ctm)
	sub.patBase = r.patBase
	sub.drawForm(g, geom.Identity, nil)
	if sub.err != nil {
		r.err = sub.err
		return
	}
	var tr []uint8
	if tro := r.resolve(d["TR"]); tro != nil {
		if n, ok := tro.(cos.Name); !ok || n != "Identity" {
			if f, err := function.Load(r.doc, tro); err == nil && f.In() == 1 {
				tr = make([]uint8, 256)
				in, out := []float64{0}, make([]float64, max(1, f.Out()))
				for i := range tr {
					in[0] = float64(i) / 255
					f.Eval(in, out)
					tr[i] = to8(float32(clamp01(out[0])))
				}
			}
		}
	}
	mk := raster.NewMask(area)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		src := img.Pix[img.PixOffset(area.Min.X, y):]
		row := mk.Row(y)
		for x := range row {
			p := src[4*x : 4*x+4]
			var v uint8
			if lum {
				v = uint8((77*uint32(p[0]) + 151*uint32(p[1]) + 28*uint32(p[2]) + 128) >> 8)
			} else {
				v = p[3]
			}
			if tr != nil {
				v = tr[v]
			}
			row[x] = v
		}
	}
	gs.softMask = mk
}
