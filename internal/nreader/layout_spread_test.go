package nreader

import (
	"context"
	"image"
	"testing"

	"gotero/internal/pdfapi"
)

type sizeDoc struct {
	sizes []pdfapi.Size
}

func (d *sizeDoc) PageCount() int { return len(d.sizes) }

func (d *sizeDoc) Size(page int) (pdfapi.Size, error) {
	if page < 0 || page >= len(d.sizes) {
		return pdfapi.Size{}, pdfapi.ErrPageRange
	}
	return d.sizes[page], nil
}

func (d *sizeDoc) Label(page int) (string, error) { return "1", nil }

func (d *sizeDoc) Outline(ctx context.Context) ([]pdfapi.OutlineItem, error) { return nil, nil }

func (d *sizeDoc) Render(ctx context.Context, req pdfapi.RenderRequest, dst *image.RGBA) error {
	return nil
}

func (d *sizeDoc) Text(ctx context.Context, page int) ([]pdfapi.Quad, error) { return nil, nil }

func (d *sizeDoc) FileAnnotations(context.Context) ([]pdfapi.FileAnnotation, error) {
	return nil, nil
}

func (d *sizeDoc) Close() error { return nil }

func spreadDoc(pages int, w, h float32) *sizeDoc {
	d := &sizeDoc{}
	for i := 0; i < pages; i++ {
		d.sizes = append(d.sizes, pdfapi.Size{W: w, H: h})
	}
	return d
}

func buildSpread(t *testing.T, doc pdfapi.Document, spread int) *Layout {
	t.Helper()
	l, err := BuildLayout(doc, LayoutOptions{Zoom: 1, Width: 1600, Gap: 16, Margin: 16, Spread: spread})
	if err != nil {
		t.Fatal(err)
	}
	return l
}
