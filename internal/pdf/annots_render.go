package pdf

import (
	"context"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/render"
)

func (p *Page) renderAnnotations(ctx context.Context, r *render.Renderer, opt RenderOptions) error {
	d := p.doc
	annots, _ := cos.AsArray(d.Resolve(p.Dict["Annots"]))
	vis := d.visibleFunc(opt.Print)
	for _, a := range annots {
		if err := ctx.Err(); err != nil {
			return err
		}
		ad := d.dict(a)
		if ad == nil {
			continue
		}
		sub, _ := cos.AsName(d.Resolve(ad["Subtype"]))
		if sub == "Popup" || sub == "Link" {
			continue
		}
		if opt.SkipMarkup && markupSubtype(string(sub)) {
			continue
		}
		flags, _ := cos.AsInt(d.Resolve(ad["F"]))
		if flags&2 != 0 || flags&1 != 0 && sub != "Widget" {
			continue
		}
		if opt.Print && flags&4 == 0 {
			continue
		}
		if !opt.Print && flags&32 != 0 {
			continue
		}
		if oc := ad["OC"]; oc != nil && !vis(oc) {
			continue
		}
		ap := d.appearance(ad)
		if ap == nil {
			continue
		}
		rect, ok := d.rect(ad["Rect"])
		if !ok {
			continue
		}
		bbox, ok := d.rect(ap.Dict["BBox"])
		if !ok {
			continue
		}
		fm := geom.Identity
		if arr, ok := cos.AsArray(d.Resolve(ap.Dict["Matrix"])); ok && len(arr) == 6 {
			for i := range 6 {
				fm[i], _ = cos.AsFloat(d.Resolve(arr[i]))
			}
		}
		tb := fm.TransformRect(bbox)
		if tb.Width() == 0 || tb.Height() == 0 {
			continue
		}
		sx := rect.Width() / tb.Width()
		sy := rect.Height() / tb.Height()
		am := geom.Translate(-tb.X0, -tb.Y0).Mul(geom.Scale(sx, sy)).Mul(geom.Translate(rect.X0, rect.Y0))
		r.DrawAnnotation(ap, am)
	}
	return nil
}

func markupSubtype(sub string) bool {
	switch sub {
	case "Highlight", "Underline", "Text", "Square", "Ink", "FreeText", "StrikeOut", "Squiggly", "Caret":
		return true
	}
	return false
}

func (d *Document) appearance(ad cos.Dict) *cos.Stream {
	apd := d.dict(ad["AP"])
	if apd == nil {
		return nil
	}
	n := d.Resolve(apd["N"])
	if s, ok := n.(*cos.Stream); ok {
		return s
	}
	states, ok := cos.AsDict(n)
	if !ok {
		return nil
	}
	as, _ := cos.AsName(d.Resolve(ad["AS"]))
	if as == "" {
		if len(states) == 1 {
			for _, v := range states {
				s, _ := d.Resolve(v).(*cos.Stream)
				return s
			}
		}
		return nil
	}
	s, _ := d.Resolve(states[as]).(*cos.Stream)
	return s
}
