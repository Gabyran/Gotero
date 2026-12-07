//go:build mygo_v0_pending

package app

import (
	"encoding/json"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

const defaultInkWidth = 1.5

func inkWidthPoints(a nreader.Annotation) float32 {
	var ip nreader.InkPosition
	if a.Position == "" || json.Unmarshal([]byte(a.Position), &ip) != nil || ip.Width <= 0 {
		return defaultInkWidth
	}
	return float32(ip.Width)
}

func inkStrokeWidth(a nreader.Annotation, zoom float32) float32 {
	return max(1, inkWidthPoints(a)*zoom)
}

func inkHitThreshold(widthPDF float32) float32 {
	return max(widthPDF/2, 4)
}

func inkPathHit(paths [][]nreader.Point, pt nreader.Point, widthPDF float32) bool {
	th := inkHitThreshold(widthPDF)
	for _, path := range paths {
		if len(path) == 1 {
			if inkPointTouched(pt, path[0], path[0], th) {
				return true
			}
			continue
		}
		for i := 0; i+1 < len(path); i++ {
			if inkPointTouched(pt, path[i], path[i+1], th) {
				return true
			}
		}
	}
	return false
}

func (r *nativeReader) inkAt(page int, pt nreader.Point) (nreader.Annotation, bool) {
	for _, a := range r.annots {
		if a.Page != page || a.Type != nreader.TypeInk || len(a.Paths) == 0 {
			continue
		}
		if inkPathHit(a.Paths, pt, inkWidthPoints(a)) {
			return a, true
		}
	}
	return nreader.Annotation{}, false
}

func (r *nativeReader) revealAnnotation(a nreader.Annotation) {
	if r.layout == nil || a.Page < 0 || a.Page >= len(r.layout.Pages) {
		return
	}
	r.jumpTo(a.Page)
	var rr pdfapi.Rect
	switch {
	case a.Type == nreader.TypeInk:
		rr = a.InkBounds()
	case len(a.Rects) > 0:
		rr = a.Rects[0]
	default:
		return
	}
	box := r.layout.Pages[a.Page]
	dr := r.layout.DisplayRect(box, rr)
	r.scroll = clampF(box.Y+dr.Y0+dr.H()/2-r.viewH/2, 0, r.layout.MaxScroll(r.viewH))
	if r.layout.Width > r.viewW {
		r.scrollX = clampF(box.X+dr.X0+dr.W()/2-r.viewW/2, 0, max(0, r.layout.Width-r.viewW))
	}
}

func (r *nativeReader) strokeInkSelection(p *ui.Painter, box nreader.PageBox, dst ui.Rect, a nreader.Annotation, col ui.Color) {
	b := a.InkBounds()
	if b.X1 < b.X0 || b.Y1 < b.Y0 || len(a.Paths) == 0 {
		return
	}
	dr := r.uiRect(box, dst, b)
	p.Stroke(ui.Rect{X: dr.X - 3, Y: dr.Y - 3, W: dr.W + 6, H: dr.H + 6}, col, 1, 1.2)
}
