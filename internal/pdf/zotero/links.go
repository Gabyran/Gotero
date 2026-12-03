package zotero

import (
	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

type Link struct {
	Rect [4]float64
	Page int
	X    float64
	Y    float64
	URL  string
}

func Links(doc *pdf.Document, index int) []Link {
	if doc == nil {
		return nil
	}
	p, err := doc.Page(index)
	if err != nil {
		return nil
	}
	d := doc.COS()
	annots, ok := d.Resolve(p.Dict["Annots"]).(cos.Array)
	if !ok || len(annots) == 0 {
		return nil
	}
	r := newResolver(doc)
	m := p.Transform(0)
	out := make([]Link, 0, len(annots))
	for _, o := range annots {
		ad, ok := d.Resolve(o).(cos.Dict)
		if !ok {
			continue
		}
		if sub, _ := d.Resolve(ad["Subtype"]).(cos.Name); sub != "Link" {
			continue
		}
		if f, ok := num(d, ad["F"]); ok && int(f)&2 != 0 {
			continue
		}
		rect, ok := linkRect(d, ad["Rect"])
		if !ok {
			continue
		}
		info := r.parseDest(ad)
		link := Link{Page: -1, Rect: linkRectDisplay(m, rect)}
		switch {
		case info.hasURL:
			if info.unsafeURL == "" {
				continue
			}
			link.URL = info.unsafeURL
		case info.isNamed || info.dest != nil:
			pos, ok := r.resolve(info)
			if !ok {
				continue
			}
			pt := m.Apply(geom.Point{X: pos.Rect[0], Y: pos.Rect[1]})
			link.Page = pos.PageIndex
			link.X, link.Y = pt.X, pt.Y
		default:
			continue
		}
		out = append(out, link)
	}
	return out
}

func linkRect(d *cos.Doc, o cos.Object) (geom.Rect, bool) {
	v, ok := numArray(d, o)
	if !ok || len(v) < 4 {
		return geom.Rect{}, false
	}
	r := geom.Rect{X0: v[0], Y0: v[1], X1: v[2], Y1: v[3]}.Normalize()
	return r, !r.Empty()
}

func linkRectDisplay(m geom.Matrix, r geom.Rect) [4]float64 {
	d := m.TransformRect(r)
	return [4]float64{d.X0, d.Y0, d.X1, d.Y1}
}
