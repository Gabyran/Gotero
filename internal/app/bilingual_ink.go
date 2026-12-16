package app

import (
	"context"
	"image"
	"math"
	"sync"

	"gotero/internal/pdfapi"
	"gotero/internal/pdfreflow"
)

const (
	biInkScale         float32 = 0.5
	biInkMinDimPt      float32 = 36
	biInkMarginPt      float32 = 4
	biInkBaseContrast          = 48
	biInkMaxContrast           = 85
	biInkMinTightRatio         = 0.015
	biInkMinCandRatio          = 0.005
	biInkMinPixels             = 36
)

type biPageInkProbe struct {
	ctx       context.Context
	doc       pdfapi.Document
	page      int
	pageW     float32
	pageH     float32
	once      sync.Once
	img       *image.RGBA
	bgLuma    int
	threshold int
}

func (d *biDoc) attachInkProbes(pages []pdfreflow.Page, startPage int) {
	if d == nil || d.doc == nil || len(pages) == 0 {
		return
	}
	for i := range pages {
		if pages[i].InkBox != nil {
			continue
		}
		pr := &biPageInkProbe{
			ctx:   d.ctx,
			doc:   d.doc,
			page:  startPage + i,
			pageW: pages[i].W,
			pageH: pages[i].H,
		}
		pages[i].InkBox = pr.probe
	}
}

func (p *biPageInkProbe) ensureRendered() {
	p.once.Do(func() {
		if p.doc == nil {
			return
		}
		ctx := p.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		if ctx.Err() != nil {
			return
		}
		img, err := pdfapi.RenderTo(ctx, p.doc, pdfapi.RenderRequest{
			Page:       p.page,
			Scale:      biInkScale,
			SkipMarkup: true,
		})
		if err != nil || img == nil {
			return
		}
		p.img = img
		p.bgLuma, p.threshold = pageBackgroundStats(img)
	})
}

func (p *biPageInkProbe) probe(cand pdfapi.Rect) (pdfapi.Rect, bool) {
	if cand.Empty() || p.pageW <= 0 || p.pageH <= 0 {
		return pdfapi.Rect{}, false
	}
	p.ensureRendered()
	if p.img == nil {
		return pdfapi.Rect{}, false
	}
	return probeImageInk(p.img, p.pageW, p.pageH, cand, p.bgLuma, p.threshold)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func pixelLuma(img *image.RGBA, x, y int) int {
	off := img.PixOffset(x, y)
	r := int(img.Pix[off])
	g := int(img.Pix[off+1])
	b := int(img.Pix[off+2])
	a := int(img.Pix[off+3])
	luma := (r*299 + g*587 + b*114 + 500) / 1000
	if a < 255 {
		luma = 255 - ((255-luma)*a+127)/255
	}
	return luma
}

func pageBackgroundStats(img *image.RGBA) (int, int) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 255, biInkBaseContrast
	}
	step := max(min(w, h)/64, 2)
	var hist [256]int
	total := 0
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			hist[pixelLuma(img, x, y)]++
			total++
		}
	}
	if total == 0 {
		return 255, biInkBaseContrast
	}
	bg := 255
	seen := 0
	target := (total + 1) / 2
	for v, c := range hist {
		seen += c
		if seen >= target {
			bg = v
			break
		}
	}
	var devHist [256]int
	for v, c := range hist {
		if c > 0 {
			devHist[absInt(v-bg)] += c
		}
	}
	mad := 0
	seen = 0
	for d, c := range devHist {
		seen += c
		if seen >= target {
			mad = d
			break
		}
	}
	thresh := max(biInkBaseContrast, mad*3)
	if thresh > biInkMaxContrast {
		thresh = biInkMaxContrast
	}
	return bg, thresh
}

func trimInkAxis(counts []int, total, minGap int) (int, int, bool) {
	lo, hi := 0, len(counts)-1
	for lo <= hi && counts[lo] == 0 {
		lo++
	}
	for hi >= lo && counts[hi] == 0 {
		hi--
	}
	if lo > hi {
		return 0, 0, false
	}
	dustLimit := max(total/50, 12)

	for {
		trimmed := false
		clusterSum := 0
		i := lo
		for i <= hi && counts[i] > 0 {
			clusterSum += counts[i]
			i++
		}
		gapStart := i
		for i <= hi && counts[i] == 0 {
			i++
		}
		if i <= hi && i-gapStart >= minGap && clusterSum < dustLimit {
			lo = i
			trimmed = true
		}

		clusterSum = 0
		j := hi
		for j >= lo && counts[j] > 0 {
			clusterSum += counts[j]
			j--
		}
		gapEnd := j
		for j >= lo && counts[j] == 0 {
			j--
		}
		if j >= lo && gapEnd-j >= minGap && clusterSum < dustLimit {
			hi = j
			trimmed = true
		}
		if !trimmed {
			break
		}
	}
	if lo > hi {
		return 0, 0, false
	}
	return lo, hi, true
}

func probeImageInk(img *image.RGBA, pageW, pageH float32, cand pdfapi.Rect, bgLuma, threshold int) (pdfapi.Rect, bool) {
	b := img.Bounds()
	imgW, imgH := b.Dx(), b.Dy()
	if imgW <= 0 || imgH <= 0 || pageW <= 0 || pageH <= 0 {
		return pdfapi.Rect{}, false
	}
	sx := float32(imgW) / pageW
	sy := float32(imgH) / pageH

	clamped := pdfapi.Rect{
		X0: max(0, cand.X0),
		Y0: max(0, cand.Y0),
		X1: min(pageW, cand.X1),
		Y1: min(pageH, cand.Y1),
	}
	if clamped.Empty() {
		return pdfapi.Rect{}, false
	}

	px0 := max(b.Min.X, b.Min.X+int(math.Floor(float64(clamped.X0*sx))))
	py0 := max(b.Min.Y, b.Min.Y+int(math.Floor(float64(clamped.Y0*sy))))
	px1 := min(b.Max.X, b.Min.X+int(math.Ceil(float64(clamped.X1*sx))))
	py1 := min(b.Max.Y, b.Min.Y+int(math.Ceil(float64(clamped.Y1*sy))))
	cw, ch := px1-px0, py1-py0
	if cw < 4 || ch < 4 {
		return pdfapi.Rect{}, false
	}

	raw := make([]uint8, cw*ch)
	for y := 0; y < ch; y++ {
		rowOff := y * cw
		for x := 0; x < cw; x++ {
			if absInt(pixelLuma(img, px0+x, py0+y)-bgLuma) >= threshold {
				raw[rowOff+x] = 1
			}
		}
	}

	ink := make([]uint8, cw*ch)
	rowCnt := make([]int, ch)
	colCnt := make([]int, cw)
	totalInk := 0
	for y := 0; y < ch; y++ {
		yLo := max(0, y-1)
		yHi := min(ch-1, y+1)
		rowOff := y * cw
		for x := 0; x < cw; x++ {
			if raw[rowOff+x] == 0 {
				continue
			}
			xLo := max(0, x-1)
			xHi := min(cw-1, x+1)
			supported := false
			for ny := yLo; ny <= yHi && !supported; ny++ {
				nOff := ny * cw
				for nx := xLo; nx <= xHi; nx++ {
					if nx == x && ny == y {
						continue
					}
					if raw[nOff+nx] != 0 {
						supported = true
						break
					}
				}
			}
			if supported {
				ink[rowOff+x] = 1
				rowCnt[y]++
				colCnt[x]++
				totalInk++
			}
		}
	}

	minPx := max(int(float32(biInkMinPixels)*(sx*sy)/(biInkScale*biInkScale)), 16)
	if totalInk < minPx {
		return pdfapi.Rect{}, false
	}

	minGapX := max(int(16*sx+0.5), 6)
	minGapY := max(int(16*sy+0.5), 6)
	minX, maxX, okX := trimInkAxis(colCnt, totalInk, minGapX)
	minY, maxY, okY := trimInkAxis(rowCnt, totalInk, minGapY)
	if !okX || !okY {
		return pdfapi.Rect{}, false
	}

	boxInk := 0
	for y := minY; y <= maxY; y++ {
		rowOff := y * cw
		for x := minX; x <= maxX; x++ {
			if ink[rowOff+x] != 0 {
				boxInk++
			}
		}
	}
	if boxInk < minPx {
		return pdfapi.Rect{}, false
	}

	tx0 := float32(px0+minX-b.Min.X) / sx
	ty0 := float32(py0+minY-b.Min.Y) / sy
	tx1 := float32(px0+maxX+1-b.Min.X) / sx
	ty1 := float32(py0+maxY+1-b.Min.Y) / sy
	if tx1-tx0 < biInkMinDimPt || ty1-ty0 < biInkMinDimPt {
		return pdfapi.Rect{}, false
	}

	tightPxArea := (maxX - minX + 1) * (maxY - minY + 1)
	candPxArea := cw * ch
	if float64(boxInk)/float64(tightPxArea) < biInkMinTightRatio {
		return pdfapi.Rect{}, false
	}
	if float64(boxInk)/float64(candPxArea) < biInkMinCandRatio {
		return pdfapi.Rect{}, false
	}

	out := pdfapi.Rect{
		X0: max(clamped.X0, tx0-biInkMarginPt),
		Y0: max(clamped.Y0, ty0-biInkMarginPt),
		X1: min(clamped.X1, tx1+biInkMarginPt),
		Y1: min(clamped.Y1, ty1+biInkMarginPt),
	}
	if out.Empty() {
		return pdfapi.Rect{}, false
	}
	return out, true
}
