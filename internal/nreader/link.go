package nreader

import "gotero/internal/pdfapi"

func (l *Layout) LinkAt(box PageBox, links []pdfapi.Link, dx, dy float32) (pdfapi.Link, bool) {
	if len(links) == 0 {
		return pdfapi.Link{}, false
	}
	x, y := l.PagePoint(box, dx, dy)
	for _, link := range links {
		if x >= link.Rect.X0 && x <= link.Rect.X1 && y >= link.Rect.Y0 && y <= link.Rect.Y1 {
			return link, true
		}
	}
	return pdfapi.Link{}, false
}
