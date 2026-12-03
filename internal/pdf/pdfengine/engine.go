package pdfengine

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"io"
	"strings"
	"sync"
	"unicode"

	"gotero/internal/pdf"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/render"
	"gotero/internal/pdf/zotero"
	"gotero/internal/pdfapi"
)

type Engine struct {
	Password string
}

func (e Engine) Open(ctx context.Context, r io.ReaderAt, size int64) (pdfapi.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	doc, err := pdf.Open(r, size, pdf.Options{Password: e.Password})
	if err != nil {
		return nil, err
	}
	return &Document{doc: doc}, nil
}

type Document struct {
	doc *pdf.Document

	mu     sync.Mutex
	closed bool
	labels []string
	links  map[int][]pdfapi.Link
	linked map[int]bool
}

var (
	_ pdfapi.Document = (*Document)(nil)
	_ pdfapi.Editor   = (*Document)(nil)
)

func (d *Document) PDF() *pdf.Document { return d.doc }

func (d *Document) live() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return pdfapi.ErrClosed
	}
	return nil
}

func (d *Document) page(i int) (*pdf.Page, error) {
	if err := d.live(); err != nil {
		return nil, err
	}
	if i < 0 || i >= d.doc.NumPages() {
		return nil, pdfapi.ErrPageRange
	}
	return d.doc.Page(i)
}

func mapErr(err error) error {
	if errors.Is(err, pdf.ErrClosed) {
		return pdfapi.ErrClosed
	}
	return err
}

func (d *Document) PageCount() int { return d.doc.NumPages() }

func (d *Document) Size(page int) (pdfapi.Size, error) {
	p, err := d.page(page)
	if err != nil {
		return pdfapi.Size{}, err
	}
	w, h := p.Size()
	return pdfapi.Size{W: float32(w), H: float32(h)}, nil
}

func (d *Document) Label(page int) (string, error) {
	if _, err := d.page(page); err != nil {
		return "", err
	}
	d.mu.Lock()
	if d.labels == nil {
		d.labels = zotero.PageLabels(d.doc)
	}
	l := d.labels
	d.mu.Unlock()
	if page < len(l) {
		return l[page], nil
	}
	return "", nil
}

func (d *Document) Outline(ctx context.Context) ([]pdfapi.OutlineItem, error) {
	if err := d.live(); err != nil {
		return nil, err
	}
	return flattenOutline(zotero.Outline(d.doc)), ctx.Err()
}

func firstPage(it zotero.OutlineItem) int {
	if it.Location != nil {
		return it.Location.Position.PageIndex
	}
	for _, c := range it.Items {
		if p := firstPage(c); p >= 0 {
			return p
		}
	}
	return -1
}

func (d *Document) Render(ctx context.Context, req pdfapi.RenderRequest, dst *image.RGBA) error {
	p, err := d.page(req.Page)
	if err != nil {
		return err
	}
	if dst == nil || dst.Rect.Empty() {
		return pdfapi.ErrInvalidRender
	}
	opt := pdf.RenderOptions{Scale: float64(req.Scale), Rotate: pdfapi.NormalizeRotate(req.Rotate), SkipMarkup: req.SkipMarkup, Theme: pdfTheme(req.Theme)}
	if opt.Scale <= 0 {
		opt.Scale = 1
	}
	if !req.Area.Empty() {
		opt.Area = geom.Rect{X0: float64(req.Area.X0), Y0: float64(req.Area.Y0), X1: float64(req.Area.X1), Y1: float64(req.Area.Y1)}
	}
	return mapErr(p.Render(ctx, dst, opt))
}

func pdfTheme(t *pdfapi.PageTheme) *render.Theme {
	if t == nil {
		return nil
	}
	return &render.Theme{Background: t.Background, Foreground: t.Foreground, InvertImages: t.InvertImages}
}

func rect(r geom.Rect) pdfapi.Rect {
	return pdfapi.Rect{X0: float32(r.X0), Y0: float32(r.Y0), X1: float32(r.X1), Y1: float32(r.Y1)}
}

func splitRect(r geom.Rect, n int, vertical bool) []pdfapi.Rect {
	out := make([]pdfapi.Rect, n)
	for i := range out {
		a, b := float64(i)/float64(n), float64(i+1)/float64(n)
		s := r
		if vertical {
			s.Y0, s.Y1 = r.Y0+a*r.Height(), r.Y0+b*r.Height()
		} else {
			s.X0, s.X1 = r.X0+a*r.Width(), r.X0+b*r.Width()
		}
		out[i] = rect(s)
	}
	return out
}

func blank(s string) bool {
	return strings.TrimFunc(s, unicode.IsSpace) == ""
}

func (d *Document) Text(ctx context.Context, page int) ([]pdfapi.Quad, error) {
	p, err := d.page(page)
	if err != nil {
		return nil, err
	}
	tp, err := p.TextPage(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	quads := make([]pdfapi.Quad, 0, len(tp.Words))
	for _, w := range tp.Words {
		var q pdfapi.Quad
		var b strings.Builder
		for i := w.Start; i < w.End; i++ {
			c := &tp.Chars[i]
			if c.Ignorable || blank(c.Text) {
				continue
			}
			n := len([]rune(c.Text))
			b.WriteString(c.Text)
			q.Rects = append(q.Rects, splitRect(c.Bounds, n, c.Vertical)...)
			if q.Size == 0 {
				q.Size = float32(c.FontSize)
			}
		}
		if len(q.Rects) == 0 {
			continue
		}
		q.Text = b.String()
		quads = append(quads, q)
	}
	return quads, nil
}

func (d *Document) FileAnnotations(ctx context.Context) ([]pdfapi.FileAnnotation, error) {
	if err := d.live(); err != nil {
		return nil, err
	}
	anns, _, err := zotero.ImportAnnotations(ctx, d.doc, nil)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]pdfapi.FileAnnotation, 0, len(anns))
	for _, a := range anns {
		pos, err := json.Marshal(a.Position)
		if err != nil {
			return nil, err
		}
		tags := a.Tags
		if tags == nil {
			tags = []string{}
		}
		out = append(out, pdfapi.FileAnnotation{
			ID:           a.ID,
			Type:         a.Type,
			AuthorName:   a.AuthorName,
			Text:         a.Text,
			Comment:      a.Comment,
			Color:        a.Color,
			PageLabel:    a.PageLabel,
			SortIndex:    a.SortIndex,
			Position:     pos,
			DateModified: a.DateModified,
			Tags:         tags,
		})
	}
	return out, nil
}

func (d *Document) WriteFileAnnotations(ctx context.Context, anns []pdfapi.FileAnnotation) ([]byte, error) {
	if err := d.live(); err != nil {
		return nil, err
	}
	list := make([]zotero.Annotation, 0, len(anns))
	for _, a := range anns {
		var pos zotero.Position
		if len(a.Position) > 0 {
			if err := json.Unmarshal(a.Position, &pos); err != nil {
				continue
			}
		}
		list = append(list, zotero.Annotation{
			ID:           a.ID,
			Type:         a.Type,
			Position:     pos,
			DateModified: a.DateModified,
			AuthorName:   a.AuthorName,
			Comment:      a.Comment,
			Color:        a.Color,
			Tags:         a.Tags,
			PageLabel:    a.PageLabel,
			Text:         a.Text,
			SortIndex:    a.SortIndex,
		})
	}
	out, err := zotero.WriteAnnotations(ctx, d.doc, list)
	return out, mapErr(err)
}

func (d *Document) RotatePages(ctx context.Context, pages []int, degrees int) ([]byte, error) {
	if err := d.live(); err != nil {
		return nil, err
	}
	out, err := zotero.RotatePages(ctx, d.doc, pages, degrees)
	return out, mapErr(err)
}

func (d *Document) DeletePages(ctx context.Context, pages []int) ([]byte, error) {
	if err := d.live(); err != nil {
		return nil, err
	}
	out, err := zotero.DeletePages(ctx, d.doc, pages)
	return out, mapErr(err)
}

func (d *Document) Close() error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	d.mu.Unlock()
	return d.doc.Close()
}
