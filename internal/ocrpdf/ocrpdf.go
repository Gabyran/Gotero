package ocrpdf

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	"math"
	"strings"
	"unicode/utf8"

	"gotero/internal/ocr"
	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/zotero"
)

type Options struct {
	Pages     []int
	DPI       int
	MaxSide   int
	Languages []string
	Recognize func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error)
	Progress  func(done, total int)
}

type Result struct {
	Data         []byte
	OCRPages     int
	SkippedPages int
}

const ocrFontName = "GoteroOCR"

func Run(ctx context.Context, doc *pdf.Document, opt Options) (Result, error) {
	var res Result
	if ctx == nil {
		ctx = context.Background()
	}
	recognize := opt.Recognize
	if recognize == nil {
		if !ocr.Available() {
			return res, ocr.ErrUnavailable
		}
		recognize = ocr.Recognize
	}
	dpi := opt.DPI
	if dpi <= 0 {
		dpi = 300
	}
	maxSide := opt.MaxSide
	if maxSide <= 0 {
		maxSide = 4000
	}
	n := doc.NumPages()
	var list []int
	if opt.Pages != nil {
		for _, i := range opt.Pages {
			if i >= 0 && i < n {
				list = append(list, i)
			}
		}
	} else {
		for i := 0; i < n; i++ {
			list = append(list, i)
		}
	}
	total := len(list)
	done := 0
	var pages []zotero.OCRPage
	for _, idx := range list {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		p, err := doc.Page(idx)
		if err != nil {
			return res, fmt.Errorf("ocrpdf: page %d: %w", idx, err)
		}
		words, skipped, err := page(ctx, doc, p, idx, recognize, opt.Languages, dpi, maxSide)
		if err != nil {
			return res, err
		}
		if skipped {
			res.SkippedPages++
		} else if len(words) > 0 {
			pages = append(pages, zotero.OCRPage{PageIndex: idx, Rotate: p.Rotate, Words: words})
			res.OCRPages++
		}
		done++
		if opt.Progress != nil {
			opt.Progress(done, total)
		}
	}
	if res.OCRPages > 0 {
		data, err := zotero.WriteTextLayer(ctx, doc, pages)
		if err != nil {
			return res, err
		}
		res.Data = data
	}
	return res, nil
}

func page(ctx context.Context, doc *pdf.Document, p *pdf.Page, idx int, recognize func(context.Context, *image.RGBA, []string) ([]ocr.Line, error), languages []string, dpi, maxSide int) ([]zotero.OCRWord, bool, error) {
	skip, err := alreadyDone(ctx, doc, p)
	if err != nil {
		return nil, false, fmt.Errorf("ocrpdf: page %d: %w", idx, err)
	}
	if skip {
		return nil, true, nil
	}
	w, h := p.Size()
	scale := float64(dpi) / 72
	if m := math.Max(w, h); m*scale > float64(maxSide) {
		scale = float64(maxSide) / m
	}
	iw := int(math.Ceil(w * scale))
	ih := int(math.Ceil(h * scale))
	if iw <= 0 || ih <= 0 {
		return nil, false, nil
	}
	img := image.NewRGBA(image.Rect(0, 0, iw, ih))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	if err := p.Render(ctx, img, pdf.RenderOptions{Scale: scale, SkipMarkup: true}); err != nil {
		return nil, false, fmt.Errorf("ocrpdf: page %d: %w", idx, err)
	}
	lines, err := recognize(ctx, img, languages)
	if err != nil {
		return nil, false, fmt.Errorf("ocrpdf: page %d: %w", idx, err)
	}
	m, ok := p.Transform(0).Mul(geom.Scale(scale, scale)).Invert()
	if !ok {
		return nil, false, nil
	}
	var words []zotero.OCRWord
	for _, line := range lines {
		ws := line.Words
		if len(ws) == 0 {
			ws = []ocr.Word{{Text: line.Text, Bounds: line.Bounds}}
		}
		for _, word := range ws {
			if word.Text == "" || word.Bounds.Empty() {
				continue
			}
			r := m.TransformRect(geom.Rect{
				X0: float64(word.Bounds.Min.X),
				Y0: float64(word.Bounds.Min.Y),
				X1: float64(word.Bounds.Max.X),
				Y1: float64(word.Bounds.Max.Y),
			})
			words = append(words, zotero.OCRWord{Text: word.Text, Rect: [4]float64{r.X0, r.Y0, r.X1, r.Y1}})
		}
	}
	return words, false, nil
}

func alreadyDone(ctx context.Context, doc *pdf.Document, p *pdf.Page) (bool, error) {
	if p.Resources != nil {
		fonts, _ := cos.AsDict(doc.COS().Resolve(p.Resources["Font"]))
		if fonts != nil {
			if _, ok := fonts[ocrFontName]; ok {
				return true, nil
			}
		}
	}
	t, err := p.TextPage(ctx)
	if err != nil {
		return false, err
	}
	runes := 0
	for _, c := range t.Chars {
		if c.Ignorable || strings.TrimSpace(c.Text) == "" {
			continue
		}
		runes += utf8.RuneCountInString(c.Text)
		if runes >= 200 {
			return true, nil
		}
	}
	return false, nil
}
