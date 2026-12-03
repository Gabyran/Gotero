package pdfapi

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"
)

type Demo struct {
	Pages int
	Paper Size
	Title string
}

func (d Demo) Open(ctx context.Context, r io.ReaderAt, size int64) (Document, error) {
	pages := d.Pages
	if pages <= 0 {
		pages = 12
	}
	paper := d.Paper
	if paper.W <= 0 || paper.H <= 0 {
		paper = Size{W: 612, H: 792}
	}
	title := d.Title
	if title == "" {
		title = "The native reader"
	}
	doc := &demoDoc{paper: paper, title: title, pages: make([]demoPage, pages)}
	for i := range doc.pages {
		doc.pages[i] = demoPage{doc: doc, index: i}
	}
	return doc, nil
}

type demoDoc struct {
	paper Size
	title string
	pages []demoPage
	shut  bool
}

type demoPage struct {
	doc   *demoDoc
	index int
}

var demoWords = strings.Fields(`the of and to in a is that for it as was with be by on not he this are or his from at which but have an they you were her all she there would their we him been has when who will more no if out so said what up its about into than them can only other new some could time these two may then do first any my now such like our over man me even most made after also did many before must through back years where much your way well down should because each just those people mr how too little state good very make world still own see men work long get here between both life being under never day same another know while last might us great old year off come since against go came right used take three`)

func (d *demoDoc) PageCount() int { return len(d.pages) }

func (d *demoDoc) Size(page int) (Size, error) {
	if page < 0 || page >= len(d.pages) {
		return Size{}, ErrPageRange
	}
	return d.paper, nil
}

func (d *demoDoc) Label(page int) (string, error) {
	if page < 0 || page >= len(d.pages) {
		return "", ErrPageRange
	}
	return strconv.Itoa(page + 1), nil
}

func (d *demoDoc) Outline(ctx context.Context) ([]OutlineItem, error) {
	out := []OutlineItem{{Title: d.title, Page: 0, Depth: 0}}
	if len(d.pages) > 2 {
		out = append(out,
			OutlineItem{Title: "Rendering off the main thread", Page: 1, Depth: 1},
			OutlineItem{Title: "Tiles and budget", Page: 2, Depth: 1},
		)
	}
	if len(d.pages) > 5 {
		out = append(out,
			OutlineItem{Title: "Annotations", Page: 5, Depth: 0},
			OutlineItem{Title: "Sort order and Zotero", Page: 6, Depth: 1},
		)
	}
	if len(d.pages) > 8 {
		out = append(out, OutlineItem{Title: "Measurements", Page: 8, Depth: 0})
	}
	return out, nil
}

type demoLine struct {
	text  string
	size  float32
	rects []Rect
}

const demoMargin = 72

func (d *demoDoc) lines(page int) ([]demoLine, error) {
	if page < 0 || page >= len(d.pages) {
		return nil, ErrPageRange
	}
	width := d.paper.W - 2*demoMargin
	var out []demoLine
	y := float32(demoMargin)
	if page == 0 {
		out = append(out, demoLine{
			text:  d.title,
			size:  22,
			rects: []Rect{{demoMargin, y, demoMargin + advance(d.title, 22), y + 26}},
		})
		y += 46
		out = append(out, demoLine{
			text:  "A renderer in Go, a view drawn by the window",
			size:  11,
			rects: []Rect{{demoMargin, y, demoMargin + advance("A renderer in Go, a view drawn by the window", 11), y + 14}},
		})
		y += 34
	} else {
		heading := fmt.Sprintf("Chapter %d", page/4+1)
		out = append(out, demoLine{
			text:  heading,
			size:  16,
			rects: []Rect{{demoMargin, y, demoMargin + advance(heading, 16), y + 20}},
		})
		y += 34
	}
	line := 0
	for y < d.paper.H-demoMargin-30 {
		size := float32(10.5)
		x := float32(demoMargin)
		var rects []Rect
		var kept []string
		for _, w := range strings.Fields(d.sentence(page, line)) {
			ww := advance(w+" ", size)
			if x+ww > demoMargin+width && len(kept) > 0 {
				break
			}
			rects = append(rects, Rect{x, y, x + advance(w, size), y + size + 2.4})
			kept = append(kept, w)
			x += ww
		}
		if len(kept) > 0 {
			out = append(out, demoLine{text: strings.Join(kept, " "), size: size, rects: rects})
		}
		y += size * 1.62
		line++
	}
	return out, nil
}

func (d *demoDoc) sentence(page, line int) string {
	n := len(demoWords)
	start := (page*37 + line*11) % n
	var b strings.Builder
	count := 7 + (page+line)%6
	for i := 0; i < count; i++ {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(demoWords[(start+i*3)%n])
	}
	s := b.String()
	s = strings.ToUpper(s[:1]) + s[1:]
	return s + "."
}

func advance(s string, size float32) float32 {
	var w float32
	for _, r := range s {
		switch {
		case r == ' ':
			w += size * 0.28
		case r == 'i' || r == 'l' || r == 'j' || r == 't' || r == 'f' || r == 'r':
			w += size * 0.32
		case r == 'm' || r == 'w' || r == 'M' || r == 'W':
			w += size * 0.82
		case r >= 'A' && r <= 'Z':
			w += size * 0.62
		default:
			w += size * 0.52
		}
	}
	return w
}

func (d *demoDoc) Text(ctx context.Context, page int) ([]Quad, error) {
	lines, err := d.lines(page)
	if err != nil {
		return nil, err
	}
	out := make([]Quad, 0, len(lines))
	for _, ln := range lines {
		out = append(out, Quad{Text: ln.text, Rects: ln.rects, Size: ln.size})
	}
	return out, nil
}

func (d *demoDoc) FileAnnotations(ctx context.Context) ([]FileAnnotation, error) {
	return nil, nil
}

func (d *demoDoc) Close() error {
	if d.shut {
		return ErrClosed
	}
	d.shut = true
	return nil
}

func (d *demoDoc) Render(ctx context.Context, req RenderRequest, dst *image.RGBA) error {
	if d.shut {
		return ErrClosed
	}
	if req.Page < 0 || req.Page >= len(d.pages) {
		return ErrPageRange
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	scale := req.Scale
	if scale <= 0 {
		scale = 1
	}
	b := dst.Bounds()
	if b.Dx() < 1 || b.Dy() < 1 {
		return ErrInvalidRender
	}
	ox, oy := float32(0), float32(0)
	if !req.Area.Empty() {
		ox, oy = req.Area.X0, req.Area.Y0
	}
	page := color.RGBA{255, 255, 255, 255}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := dst.Pix[y*dst.Stride : y*dst.Stride+b.Dx()*4]
		for x := 0; x < b.Dx(); x++ {
			row[x*4] = page.R
			row[x*4+1] = page.G
			row[x*4+2] = page.B
			row[x*4+3] = 255
		}
	}
	lines, err := d.lines(req.Page)
	if err != nil {
		return err
	}
	ink := color.RGBA{38, 38, 40, 255}
	soft := color.RGBA{120, 120, 126, 255}
	rot := NormalizeRotate(req.Rotate)
	mapPt := func(x, y float32) (float32, float32) {
		px := x - ox
		py := y - oy
		switch rot {
		case 90:
			return (d.paper.H - py) * scale, px * scale
		case 180:
			return (d.paper.W - px) * scale, (d.paper.H - py) * scale
		case 270:
			return py * scale, (d.paper.W - px) * scale
		}
		return px * scale, py * scale
	}
	for _, ln := range lines {
		if err := ctx.Err(); err != nil {
			return err
		}
		thick := ln.size * 0.55
		c := ink
		if ln.size < 10 {
			c = color.RGBA{60, 60, 64, 255}
		}
		for _, r := range ln.rects {
			ax, ay := mapPt(r.X0, r.Y0)
			bx, by := mapPt(r.X1, r.Y0+thick)
			fillRect(dst, min(ax, bx), min(ay, by), max(ax, bx), max(ay, by), c)
		}
	}
	footer := strconv.Itoa(req.Page + 1)
	fw := digitWidth(footer, 9)
	fx := (d.paper.W - fw) / 2
	fy := d.paper.H - demoMargin + 18
	drawDigitsAt(dst, footer, fx, fy, 9, scale, rot, d.paper, ox, oy, soft)
	return nil
}

func fillRect(dst *image.RGBA, x0, y0, x1, y1 float32, c color.RGBA) {
	b := dst.Bounds()
	ix0 := int(math.Floor(float64(x0)))
	iy0 := int(math.Floor(float64(y0)))
	ix1 := int(math.Ceil(float64(x1)))
	iy1 := int(math.Ceil(float64(y1)))
	ix0 = max(ix0, b.Min.X)
	iy0 = max(iy0, b.Min.Y)
	ix1 = min(ix1, b.Max.X)
	iy1 = min(iy1, b.Max.Y)
	for y := iy0; y < iy1; y++ {
		for x := ix0; x < ix1; x++ {
			i := y*dst.Stride + x*4
			dst.Pix[i] = c.R
			dst.Pix[i+1] = c.G
			dst.Pix[i+2] = c.B
			dst.Pix[i+3] = c.A
		}
	}
}
