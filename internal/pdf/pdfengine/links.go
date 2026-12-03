package pdfengine

import (
	"context"

	"gotero/internal/pdf/zotero"
	"gotero/internal/pdfapi"
)

var _ pdfapi.Linker = (*Document)(nil)

func (d *Document) Links(ctx context.Context, page int) ([]pdfapi.Link, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := d.live(); err != nil {
		return nil, err
	}
	if page < 0 || page >= d.doc.NumPages() {
		return nil, pdfapi.ErrPageRange
	}
	d.mu.Lock()
	if d.linked[page] {
		links := d.links[page]
		d.mu.Unlock()
		return links, nil
	}
	d.mu.Unlock()
	found := zotero.Links(d.doc, page)
	var out []pdfapi.Link
	for _, l := range found {
		out = append(out, pdfapi.Link{
			Rect: pdfapi.Rect{
				X0: float32(l.Rect[0]),
				Y0: float32(l.Rect[1]),
				X1: float32(l.Rect[2]),
				Y1: float32(l.Rect[3]),
			},
			Page: l.Page,
			X:    float32(l.X),
			Y:    float32(l.Y),
			URL:  l.URL,
		})
	}
	d.mu.Lock()
	if d.links == nil {
		d.links = map[int][]pdfapi.Link{}
		d.linked = map[int]bool{}
	}
	d.links[page] = out
	d.linked[page] = true
	d.mu.Unlock()
	return out, nil
}
