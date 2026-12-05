package pdfapi

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"io"
	"strings"
)

var (
	ErrUnsupported   = errors.New("pdfapi: not supported")
	ErrNoEngine      = errors.New("pdfapi: no pdf engine installed")
	ErrPageRange     = errors.New("pdfapi: page out of range")
	ErrClosed        = errors.New("pdfapi: document closed")
	ErrInvalidRender = errors.New("pdfapi: destination too small")
)

type Size struct {
	W float32
	H float32
}

type Rect struct {
	X0 float32
	Y0 float32
	X1 float32
	Y1 float32
}

func (r Rect) Empty() bool { return r.X1 <= r.X0 || r.Y1 <= r.Y0 }

func (r Rect) W() float32 { return r.X1 - r.X0 }

func (r Rect) H() float32 { return r.Y1 - r.Y0 }

func (r Rect) Union(o Rect) Rect {
	return Rect{
		X0: min(r.X0, o.X0),
		Y0: min(r.Y0, o.Y0),
		X1: max(r.X1, o.X1),
		Y1: max(r.Y1, o.Y1),
	}
}

type PageTheme struct {
	Background   [3]uint8
	Foreground   [3]uint8
	InvertImages bool
}

type RenderRequest struct {
	Page       int
	Scale      float32
	Rotate     int
	SkipMarkup bool
	Area       Rect
	Theme      *PageTheme
}

type Quad struct {
	Text   string
	Rects  []Rect
	Size   float32
	OCR    bool
	Hyphen bool
}

type OutlineItem struct {
	Title string
	Page  int
	Depth int
	Rect  [4]float64
	URL   string
}

type Link struct {
	Rect Rect
	Page int
	X    float32
	Y    float32
	URL  string
}

type Linker interface {
	Links(ctx context.Context, page int) ([]Link, error)
}

type OutlineEditor interface {
	WriteOutline(ctx context.Context, items []OutlineItem) ([]byte, error)
	DetectOutline(ctx context.Context) ([]OutlineItem, error)
	OutlineFromTOC(ctx context.Context, lines []string, offset *int) ([]OutlineItem, int, error)
}

type FileAnnotation struct {
	ID           string          `json:"id"`
	Type         string          `json:"type"`
	AuthorName   string          `json:"authorName,omitempty"`
	Text         string          `json:"text,omitempty"`
	Comment      string          `json:"comment,omitempty"`
	Color        string          `json:"color,omitempty"`
	PageLabel    string          `json:"pageLabel,omitempty"`
	SortIndex    string          `json:"sortIndex,omitempty"`
	Position     json.RawMessage `json:"position,omitempty"`
	DateModified string          `json:"dateModified,omitempty"`
	Tags         []string        `json:"tags"`
}

type Document interface {
	PageCount() int
	Size(page int) (Size, error)
	Label(page int) (string, error)
	Outline(ctx context.Context) ([]OutlineItem, error)
	Render(ctx context.Context, req RenderRequest, dst *image.RGBA) error
	Text(ctx context.Context, page int) ([]Quad, error)
	FileAnnotations(ctx context.Context) ([]FileAnnotation, error)
	Close() error
}

type Editor interface {
	WriteFileAnnotations(ctx context.Context, anns []FileAnnotation) ([]byte, error)
	RotatePages(ctx context.Context, pages []int, degrees int) ([]byte, error)
	DeletePages(ctx context.Context, pages []int) ([]byte, error)
}

type Engine interface {
	Open(ctx context.Context, r io.ReaderAt, size int64) (Document, error)
}

func PixelSize(doc Document, page int, scale float32) (w, h int, err error) {
	if scale <= 0 {
		scale = 1
	}
	sz, err := doc.Size(page)
	if err != nil {
		return 0, 0, err
	}
	w = int(float32(sz.W)*scale + 0.5)
	h = int(float32(sz.H)*scale + 0.5)
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return w, h, nil
}

func RenderTo(ctx context.Context, doc Document, req RenderRequest) (*image.RGBA, error) {
	w, h, err := PixelSize(doc, req.Page, req.Scale)
	if err != nil {
		return nil, err
	}
	if !req.Area.Empty() {
		w = int(req.Area.W()*req.Scale + 0.5)
		h = int(req.Area.H()*req.Scale + 0.5)
		if w < 1 {
			w = 1
		}
		if h < 1 {
			h = 1
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := doc.Render(ctx, req, dst); err != nil {
		return nil, err
	}
	return dst, nil
}

func NormalizeRotate(r int) int {
	r %= 360
	if r < 0 {
		r += 360
	}
	switch {
	case r < 45 || r >= 315:
		return 0
	case r < 135:
		return 90
	case r < 225:
		return 180
	default:
		return 270
	}
}

func ContentSize(s Size, rotate int) Size {
	if NormalizeRotate(rotate)%180 == 90 {
		return Size{W: s.H, H: s.W}
	}
	return s
}

func ExtractText(ctx context.Context, doc Document) (string, int, error) {
	var b strings.Builder
	pages := doc.PageCount()
	extracted := 0
	for i := 0; i < pages; i++ {
		if err := ctx.Err(); err != nil {
			return "", extracted, err
		}
		quads, err := doc.Text(ctx, i)
		if err != nil {
			continue
		}
		var line strings.Builder
		for _, q := range quads {
			if line.Len() > 0 {
				line.WriteByte(' ')
			}
			line.WriteString(q.Text)
		}
		text := strings.TrimSpace(line.String())
		if text == "" {
			continue
		}
		extracted++
		b.WriteString(text)
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String()), extracted, nil
}
