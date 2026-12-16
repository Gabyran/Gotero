package app

import (
	"context"
	"image"
	"image/color"
	"math"
	"strings"
	"sync/atomic"
	"testing"

	"gotero/internal/pdfapi"
	"gotero/internal/pdfreflow"
)

type inkMockPage struct {
	w, h  float32
	quads []pdfapi.Quad
	paint func(dst *image.RGBA, scale float32)
}

type inkMockDoc struct {
	pages   []inkMockPage
	renders []atomic.Int64
}

func newInkMockDoc(pages []inkMockPage) *inkMockDoc {
	return &inkMockDoc{
		pages:   pages,
		renders: make([]atomic.Int64, len(pages)),
	}
}

func (m *inkMockDoc) PageCount() int { return len(m.pages) }

func (m *inkMockDoc) Size(page int) (pdfapi.Size, error) {
	if page < 0 || page >= len(m.pages) {
		return pdfapi.Size{}, pdfapi.ErrPageRange
	}
	return pdfapi.Size{W: m.pages[page].w, H: m.pages[page].h}, nil
}

func (m *inkMockDoc) Label(page int) (string, error) { return "", nil }

func (m *inkMockDoc) Outline(ctx context.Context) ([]pdfapi.OutlineItem, error) { return nil, nil }

func (m *inkMockDoc) Render(ctx context.Context, req pdfapi.RenderRequest, dst *image.RGBA) error {
	if req.Page < 0 || req.Page >= len(m.pages) {
		return pdfapi.ErrPageRange
	}
	m.renders[req.Page].Add(1)
	p := m.pages[req.Page]
	if p.paint != nil {
		p.paint(dst, req.Scale)
	}
	return nil
}

func (m *inkMockDoc) Text(ctx context.Context, page int) ([]pdfapi.Quad, error) {
	if page < 0 || page >= len(m.pages) {
		return nil, pdfapi.ErrPageRange
	}
	return m.pages[page].quads, nil
}

func (m *inkMockDoc) FileAnnotations(ctx context.Context) ([]pdfapi.FileAnnotation, error) {
	return nil, nil
}

func (m *inkMockDoc) Close() error { return nil }

func mkOCRQuad(x0, y0, x1, size float32, text string) pdfapi.Quad {
	return pdfapi.Quad{
		Text:  text,
		Rects: []pdfapi.Rect{{X0: x0, Y0: y0, X1: x1, Y1: y0 + size}},
		Size:  size,
		OCR:   true,
	}
}

func fillRGBA(dst *image.RGBA, c color.RGBA) {
	b := dst.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			dst.SetRGBA(x, y, c)
		}
	}
}

func fillRectPt(dst *image.RGBA, scale, x0, y0, x1, y1 float32, c color.RGBA) {
	b := dst.Bounds()
	px0 := max(b.Min.X, int(math.Floor(float64(x0*scale))))
	py0 := max(b.Min.Y, int(math.Floor(float64(y0*scale))))
	px1 := min(b.Max.X, int(math.Ceil(float64(x1*scale))))
	py1 := min(b.Max.Y, int(math.Ceil(float64(y1*scale))))
	for y := py0; y < py1; y++ {
		for x := px0; x < px1; x++ {
			dst.SetRGBA(x, y, c)
		}
	}
}

func drawCardOutlinePt(dst *image.RGBA, scale, x0, y0, x1, y1 float32, stroke color.RGBA) {
	fillRectPt(dst, scale, x0, y0, x1, y0+3, stroke)
	fillRectPt(dst, scale, x0, y1-3, x1, y1, stroke)
	fillRectPt(dst, scale, x0, y0, x0+3, y1, stroke)
	fillRectPt(dst, scale, x1-3, y0, x1, y1, stroke)
	cx := (x0 + x1) * 0.5
	cy := (y0 + y1) * 0.5
	fillRectPt(dst, scale, cx-16, cy-20, cx+16, cy+20, stroke)
}

func denseOCRProseQuads() []pdfapi.Quad {
	var qs []pdfapi.Quad
	for i := 0; i < 36; i++ {
		y := float32(82 + i*18)
		qs = append(qs, mkOCRQuad(72, y, 535, 11.0, "Ordinary scanned prose filling the page cleanly from top to bottom margin."))
	}
	return qs
}

func gapOCRPageQuads(withNoise bool) []pdfapi.Quad {
	qs := []pdfapi.Quad{
		mkOCRQuad(72, 100, 535, 11.0, "Hold the deck gently in the left palm while preparing the turnover."),
		mkOCRQuad(72, 118, 520, 10.8, "Keep the outer corners aligned so the double card looks natural."),
		mkOCRQuad(72, 350, 535, 11.0, "Rotate the wrist smoothly once the fingertips clear the front edge."),
		mkOCRQuad(72, 368, 510, 10.9, "Let the card settle flush on top of the squared packet below."),
	}
	if withNoise {
		qs = append(qs,
			mkOCRQuad(240, 220, 262, 9.5, "KS"),
			mkOCRQuad(310, 265, 336, 9.8, "있."),
		)
	}
	return qs
}

func assertRectClose(t *testing.T, got, want pdfapi.Rect, tol float32) {
	t.Helper()
	if float32(math.Abs(float64(got.X0-want.X0))) > tol ||
		float32(math.Abs(float64(got.Y0-want.Y0))) > tol ||
		float32(math.Abs(float64(got.X1-want.X1))) > tol ||
		float32(math.Abs(float64(got.Y1-want.Y1))) > tol {
		t.Fatalf("rect = %+v, want close to %+v (tol=%.1f)", got, want, tol)
	}
}

func TestBilingualInkWhiteBgBlackLineAndLazyCache(t *testing.T) {
	doc := newInkMockDoc([]inkMockPage{
		{
			w:     612,
			h:     792,
			quads: gapOCRPageQuads(true),
			paint: func(dst *image.RGBA, scale float32) {
				fillRGBA(dst, color.RGBA{250, 250, 250, 255})
				drawCardOutlinePt(dst, scale, 150, 190, 440, 320, color.RGBA{18, 18, 18, 255})
				fillRectPt(dst, scale, 82, 160, 86, 164, color.RGBA{20, 20, 20, 255})
			},
		},
		{
			w:     612,
			h:     792,
			quads: denseOCRProseQuads(),
			paint: func(dst *image.RGBA, scale float32) {
				fillRGBA(dst, color.RGBA{250, 250, 250, 255})
			},
		},
	})

	ctx := context.Background()
	pages, err := pdfreflow.Extract(ctx, doc)
	if err != nil {
		t.Fatal(err)
	}
	d := &biDoc{doc: doc, ctx: ctx}
	d.enrichPagesWithDocLayout(ctx, pages, 0)
	res := pdfreflow.Build(pages)

	var figs []pdfreflow.Block
	for _, blk := range res.Blocks {
		if blk.Kind == pdfreflow.Figure {
			figs = append(figs, blk)
		}
		if strings.Contains(blk.Text, "KS") || strings.Contains(blk.Text, "있.") {
			t.Errorf("card noise leaked into block %+v", blk)
		}
	}
	if len(figs) != 1 {
		t.Fatalf("expected 1 Figure on page 0, got %d (blocks=%+v)", len(figs), res.Blocks)
	}
	assertRectClose(t, figs[0].Rect, pdfapi.Rect{X0: 150, Y0: 190, X1: 440, Y1: 320}, 12)

	if got := doc.renders[0].Load(); got != 1 {
		t.Fatalf("page 0 render count = %d, want 1 (lazy single-render cache)", got)
	}
	if got := doc.renders[1].Load(); got != 0 {
		t.Fatalf("page 1 (no candidate gaps) render count = %d, want 0", got)
	}
}

func TestBilingualInkDarkBgWhiteLineAndInvertedBox(t *testing.T) {
	t.Run("whitePageDarkBoxWithWhiteLines", func(t *testing.T) {
		doc := newInkMockDoc([]inkMockPage{
			{
				w:     612,
				h:     792,
				quads: gapOCRPageQuads(false),
				paint: func(dst *image.RGBA, scale float32) {
					fillRGBA(dst, color.RGBA{250, 250, 250, 255})
					fillRectPt(dst, scale, 155, 192, 435, 316, color.RGBA{20, 20, 20, 255})
					drawCardOutlinePt(dst, scale, 175, 208, 415, 300, color.RGBA{242, 242, 242, 255})
				},
			},
		})
		ctx := context.Background()
		pages, err := pdfreflow.Extract(ctx, doc)
		if err != nil {
			t.Fatal(err)
		}
		d := &biDoc{doc: doc, ctx: ctx}
		d.enrichPagesWithDocLayout(ctx, pages, 0)
		res := pdfreflow.Build(pages)

		var figs []pdfreflow.Block
		for _, blk := range res.Blocks {
			if blk.Kind == pdfreflow.Figure {
				figs = append(figs, blk)
			}
		}
		if len(figs) != 1 {
			t.Fatalf("expected 1 inverted-box Figure, got %d", len(figs))
		}
		assertRectClose(t, figs[0].Rect, pdfapi.Rect{X0: 155, Y0: 192, X1: 435, Y1: 316}, 12)
	})

	t.Run("darkPageWhiteLineArt", func(t *testing.T) {
		doc := newInkMockDoc([]inkMockPage{
			{
				w:     612,
				h:     792,
				quads: gapOCRPageQuads(false),
				paint: func(dst *image.RGBA, scale float32) {
					fillRGBA(dst, color.RGBA{18, 18, 18, 255})
					drawCardOutlinePt(dst, scale, 160, 195, 420, 315, color.RGBA{240, 240, 240, 255})
				},
			},
		})
		ctx := context.Background()
		pages, err := pdfreflow.Extract(ctx, doc)
		if err != nil {
			t.Fatal(err)
		}
		d := &biDoc{doc: doc, ctx: ctx}
		d.enrichPagesWithDocLayout(ctx, pages, 0)
		res := pdfreflow.Build(pages)

		var figs []pdfreflow.Block
		for _, blk := range res.Blocks {
			if blk.Kind == pdfreflow.Figure {
				figs = append(figs, blk)
			}
		}
		if len(figs) != 1 {
			t.Fatalf("expected 1 white-on-dark Figure, got %d", len(figs))
		}
		assertRectClose(t, figs[0].Rect, pdfapi.Rect{X0: 160, Y0: 195, X1: 420, Y1: 315}, 12)
	})
}

func TestBilingualInkRejectsBlankWatermarkThinRuleAndDust(t *testing.T) {
	doc := newInkMockDoc([]inkMockPage{
		{
			w:     612,
			h:     792,
			quads: gapOCRPageQuads(false),
			paint: func(dst *image.RGBA, scale float32) {
				fillRGBA(dst, color.RGBA{252, 252, 252, 255})
			},
		},
		{
			w:     612,
			h:     792,
			quads: gapOCRPageQuads(false),
			paint: func(dst *image.RGBA, scale float32) {
				fillRGBA(dst, color.RGBA{252, 252, 252, 255})
				fillRectPt(dst, scale, 140, 200, 460, 300, color.RGBA{224, 224, 224, 255})
			},
		},
		{
			w:     612,
			h:     792,
			quads: gapOCRPageQuads(false),
			paint: func(dst *image.RGBA, scale float32) {
				fillRGBA(dst, color.RGBA{252, 252, 252, 255})
				fillRectPt(dst, scale, 80, 250, 520, 253, color.RGBA{15, 15, 15, 255})
			},
		},
		{
			w:     612,
			h:     792,
			quads: gapOCRPageQuads(false),
			paint: func(dst *image.RGBA, scale float32) {
				fillRGBA(dst, color.RGBA{252, 252, 252, 255})
				fillRectPt(dst, scale, 120, 190, 124, 194, color.RGBA{15, 15, 15, 255})
				fillRectPt(dst, scale, 310, 250, 314, 254, color.RGBA{15, 15, 15, 255})
				fillRectPt(dst, scale, 450, 310, 454, 314, color.RGBA{15, 15, 15, 255})
			},
		},
	})

	ctx := context.Background()
	pages, err := pdfreflow.Extract(ctx, doc)
	if err != nil {
		t.Fatal(err)
	}
	d := &biDoc{doc: doc, ctx: ctx}
	d.enrichPagesWithDocLayout(ctx, pages, 0)
	res := pdfreflow.Build(pages)

	for _, blk := range res.Blocks {
		if blk.Kind == pdfreflow.Figure {
			t.Fatalf("unexpected false-positive Figure on page %d: %+v", blk.Page, blk)
		}
	}
}

func TestBilingualInkProgressiveLargeBookBuildPath(t *testing.T) {
	total := biProgressiveThreshold + 6
	figPages := map[int]bool{1: true, 6: true, total - 3: true}
	mockPages := make([]inkMockPage, total)
	for i := 0; i < total; i++ {
		if figPages[i] {
			mockPages[i] = inkMockPage{
				w:     612,
				h:     792,
				quads: gapOCRPageQuads(true),
				paint: func(dst *image.RGBA, scale float32) {
					fillRGBA(dst, color.RGBA{250, 250, 250, 255})
					drawCardOutlinePt(dst, scale, 150, 190, 440, 320, color.RGBA{18, 18, 18, 255})
				},
			}
		} else {
			mockPages[i] = inkMockPage{
				w:     612,
				h:     792,
				quads: denseOCRProseQuads(),
				paint: func(dst *image.RGBA, scale float32) {
					fillRGBA(dst, color.RGBA{250, 250, 250, 255})
				},
			}
		}
	}

	doc := newInkMockDoc(mockPages)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := &biDoc{
		doc:      doc,
		ctx:      ctx,
		cancel:   cancel,
		syncPage: 5,
		refHead:  -1,
		vpFirst:  -1,
		vpLast:   -1,
	}
	d.build()
	d.wg.Wait()

	d.mu.Lock()
	winRes := d.res
	fullRes := d.fullRes
	fullReady := d.fullReady
	d.mu.Unlock()

	if !fullReady {
		t.Fatal("expected progressive build to finish fullRes")
	}

	winFigPages := map[int]int{}
	for _, blk := range winRes.Blocks {
		if blk.Kind == pdfreflow.Figure {
			winFigPages[blk.Page]++
		}
	}
	if winFigPages[6] != 1 {
		t.Fatalf("winRes missing Figure on page 6: %v", winFigPages)
	}

	fullFigPages := map[int]int{}
	for _, blk := range fullRes.Blocks {
		if blk.Kind == pdfreflow.Figure {
			fullFigPages[blk.Page]++
		}
	}
	for p := range figPages {
		if fullFigPages[p] != 1 {
			t.Fatalf("fullRes missing Figure on page %d: %v", p, fullFigPages)
		}
	}
	if len(fullFigPages) != len(figPages) {
		t.Fatalf("unexpected extra figures in fullRes: %v", fullFigPages)
	}
	if got := doc.renders[6].Load(); got != 1 {
		t.Fatalf("window figure page 6 rendered %d times across win+full, want 1", got)
	}
	for _, prosePage := range []int{0, 10, total - 1} {
		if got := doc.renders[prosePage].Load(); got != 0 {
			t.Fatalf("text-only page %d rendered %d times, want 0", prosePage, got)
		}
	}
}
