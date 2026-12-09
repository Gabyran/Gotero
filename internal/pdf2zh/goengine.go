package pdf2zh

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

type translatedBlock struct {
	Block      layoutBlock
	Translated string
	BgColor    [3]float64
	DarkBg     bool
	Erased     bool
}

func runGoEngine(ctx context.Context, opts Options) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.Translator == nil {
		return Result{}, errors.New("pdf2zh: translator is required for pure-Go engine")
	}
	doc, err := pdf.OpenFile(opts.InputPath, pdf.Options{})
	if err != nil {
		return Result{}, fmt.Errorf("pdf2zh: open input PDF: %w", err)
	}
	defer doc.Close()

	totalPages := doc.NumPages()
	pageIndices, err := ParsePageSpec(opts.Pages, totalPages)
	if err != nil {
		return Result{}, err
	}
	report := func(stage string, done, total int, msg string) {
		if opts.Progress != nil {
			opts.Progress(Progress{Stage: stage, Done: done, Total: total, Message: msg})
		}
	}

	var cache *diskCache
	if !opts.IgnoreCache && opts.DataDir != "" {
		cache = openDiskCache(opts.DataDir)
		defer cache.Save()
	}

	report("parse", 0, len(pageIndices), "Extracting layout and formulas")

	type pagePlan struct {
		idx       int
		page      *pdf.Page
		width     float64
		height    float64
		tp        *pdf.TextPage
		boxes     []LayoutBox
		needDL    bool
		dlImg     *image.RGBA
		blocks    []layoutBlock
		protected []geom.Rect
	}
	plans := make([]pagePlan, len(pageIndices))
	st := NewEnvManager(opts.DataDir).Status()
	canUseONNX := opts.LayoutDetector != nil || st.ONNXActive

	var (
		workerReadyCh chan *WorkerLayoutDetector
		workerStarted bool
	)
	if opts.LayoutDetector == nil && st.ONNXActive {

		needAny := false
		for _, pageIdx := range pageIndices {
			ck := layoutCacheKey(opts.InputPath, pageIdx)
			if ck == "" {
				needAny = true
				break
			}
			if _, ok := cache.GetLayout(ck); !ok {
				needAny = true
				break
			}
		}
		if needAny {
			workerStarted = true
			workerReadyCh = make(chan *WorkerLayoutDetector, 1)
			go func() {
				wd, err := NewWorkerLayoutDetector(st.RuntimePath, st.LayoutModelPath)
				if err != nil {
					workerReadyCh <- nil
					return
				}
				workerReadyCh <- wd
			}()
		}
	}

	parseWorkers := runtime.NumCPU()
	if parseWorkers > 8 {
		parseWorkers = 8
	}
	if parseWorkers > len(pageIndices) {
		parseWorkers = len(pageIndices)
	}
	if parseWorkers < 1 {
		parseWorkers = 1
	}

	var parseErr error
	var parseErrOnce sync.Once
	var nextPage atomic.Int64
	var anyNeedDL atomic.Bool
	var usedDocLayout atomic.Bool

	var pwg sync.WaitGroup
	for w := 0; w < parseWorkers; w++ {
		pwg.Add(1)
		go func() {
			defer pwg.Done()
			for {
				i := int(nextPage.Add(1) - 1)
				if i >= len(pageIndices) || ctx.Err() != nil {
					return
				}
				pageIdx := pageIndices[i]
				p, err := doc.Page(pageIdx)
				if err != nil {
					parseErrOnce.Do(func() { parseErr = err })
					return
				}
				pw, ph := p.Size()
				tp, err := p.TextPage(ctx)
				if err != nil {
					parseErrOnce.Do(func() { parseErr = fmt.Errorf("pdf2zh: extract text page %d: %w", pageIdx+1, err) })
					return
				}
				pl := pagePlan{idx: pageIdx, page: p, width: pw, height: ph, tp: tp}
				if canUseONNX {
					if ck := layoutCacheKey(opts.InputPath, pageIdx); ck != "" {
						if cachedBoxes, ok := cache.GetLayout(ck); ok {
							pl.boxes = cachedBoxes
							if len(cachedBoxes) > 0 {
								usedDocLayout.Store(true)
							}
						} else {
							pl.needDL = true
							pl.dlImg = renderPageForDocLayout(ctx, p, pw, ph)
							anyNeedDL.Store(true)
						}
					} else {
						pl.needDL = true
						pl.dlImg = renderPageForDocLayout(ctx, p, pw, ph)
						anyNeedDL.Store(true)
					}
				}
				plans[i] = pl
			}
		}()
	}
	pwg.Wait()
	if parseErr != nil {
		return Result{}, parseErr
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	var bgWorker *WorkerLayoutDetector
	if workerStarted {
		bgWorker = <-workerReadyCh
		if bgWorker != nil {
			defer bgWorker.Close()
		}
	}
	if anyNeedDL.Load() {
		detector := opts.LayoutDetector
		if detector == nil && bgWorker != nil {
			detector = bgWorker
		}
		if detector != nil {

			var needIdx []int
			for i := range plans {
				if plans[i].needDL && plans[i].dlImg != nil {
					needIdx = append(needIdx, i)
				}
			}
			if wd, ok := detector.(*WorkerLayoutDetector); ok && len(needIdx) > 1 {
				imgs := make([]*image.RGBA, len(needIdx))
				pws := make([]float64, len(needIdx))
				phs := make([]float64, len(needIdx))
				for k, i := range needIdx {
					imgs[k] = plans[i].dlImg
					pws[k] = plans[i].width
					phs[k] = plans[i].height
				}
				if allBoxes, dErr := wd.DetectBatch(imgs, pws, phs); dErr == nil && len(allBoxes) == len(needIdx) {
					for k, i := range needIdx {
						plans[i].boxes = allBoxes[k]
						if len(allBoxes[k]) > 0 {
							usedDocLayout.Store(true)
						}
						if ck := layoutCacheKey(opts.InputPath, plans[i].idx); ck != "" {
							cache.PutLayout(ck, allBoxes[k])
						}
						plans[i].dlImg = nil
					}
					needIdx = nil
				}
			}
			for _, i := range needIdx {
				if err := ctx.Err(); err != nil {
					return Result{}, err
				}
				if b, dErr := detector.Detect(plans[i].dlImg, plans[i].width, plans[i].height); dErr == nil {
					plans[i].boxes = b
					if len(b) > 0 {
						usedDocLayout.Store(true)
					}
					if ck := layoutCacheKey(opts.InputPath, plans[i].idx); ck != "" {
						cache.PutLayout(ck, b)
					}
				}
				plans[i].dlImg = nil
				report("parse", i+1, len(pageIndices), fmt.Sprintf("Parsed page %d/%d", i+1, len(pageIndices)))
			}
		}
	}

	inReferences := false
	type translateItem struct {
		planIdx  int
		blockIdx int
		text     string
		rawText  string
		spans    []placeholderSpan
		cacheKey string
	}
	var queue []translateItem
	fromLang := opts.From
	if strings.TrimSpace(fromLang) == "" {
		fromLang = "auto"
	}
	toLang := opts.To
	if strings.TrimSpace(toLang) == "" {
		toLang = "zh-CN"
	}

	for i := range plans {
		pl := &plans[i]
		blocks := extractPageBlocksWithLayout(pl.tp, pl.idx, pl.boxes, opts.TranslateTables)
		pl.tp = nil
		var protRects []geom.Rect
		for _, bx := range pl.boxes {
			if bx.Class.Protected(opts.TranslateTables) {
				protRects = append(protRects, bx.Bounds)
			}
		}
		for bi := range blocks {
			b := &blocks[bi]
			if b.IsRefHeader {
				inReferences = true
			}
			if opts.SkipReferences && inReferences && !b.IsRefHeader {
				b.Protected = true
				b.ProtectWhy = "references"
			}
			if b.Protected {
				protRects = append(protRects, b.Bounds)
				continue
			}
			src := b.MaskedText
			if src == "" {
				src = b.Text
			}
			queue = append(queue, translateItem{
				planIdx:  i,
				blockIdx: bi,
				text:     src,
				rawText:  b.Text,
				spans:    b.Placeholders,
				cacheKey: trCacheKey(src, fromLang, toLang, opts.Terms),
			})
		}
		pl.blocks = blocks
		pl.protected = protRects
	}
	report("parse", len(pageIndices), len(pageIndices), fmt.Sprintf("Parsed %d pages", len(pageIndices)))

	conc := opts.Concurrency
	if conc <= 0 {
		conc = 8
	}
	if conc > 16 {
		conc = 16
	}
	results := make([]string, len(queue))
	failedFlags := make([]bool, len(queue))
	var blocksFailed int
	var lastErr error

	if len(queue) > 0 {
		report("translate", 0, len(queue), "Translating paragraphs")

		type uniqueEntry struct {
			text     string
			cacheKey string
			qIndices []int
		}
		uniqMap := make(map[string]int, len(queue))
		var uncached []uniqueEntry
		var doneCnt atomic.Int64

		for qi, item := range queue {
			if cached, hit := cache.GetTranslation(item.cacheKey); hit {
				results[qi] = restorePlaceholders(cached, item.spans)
				doneCnt.Add(1)
				continue
			}

			if !opts.IgnoreCache && len(item.spans) == 0 && len(opts.Terms) == 0 {
				if cached, hit := cache.GetNormTranslation(item.rawText, toLang); hit && strings.TrimSpace(cached) != "" {
					results[qi] = cached
					doneCnt.Add(1)
					continue
				}
				if opts.ExternalCacheGet != nil {
					if cached, hit := opts.ExternalCacheGet(item.rawText, toLang); hit && strings.TrimSpace(cached) != "" {
						results[qi] = strings.TrimSpace(cached)
						cache.PutNormTranslation(item.rawText, toLang, results[qi])
						doneCnt.Add(1)
						continue
					}
				}
			}
			if ui, ok := uniqMap[item.text]; ok {
				uncached[ui].qIndices = append(uncached[ui].qIndices, qi)
				continue
			}
			uniqMap[item.text] = len(uncached)
			uncached = append(uncached, uniqueEntry{
				text:     item.text,
				cacheKey: item.cacheKey,
				qIndices: []int{qi},
			})
		}

		if len(uncached) > 0 {
			rawTexts := make([]string, len(uncached))
			for i, u := range uncached {
				rawTexts[i] = u.text
			}
			batches := packTextBatches(rawTexts, defaultBatchMaxItems, defaultBatchMaxChars)

			var (
				nextBatch atomic.Int64
				failCnt   atomic.Int64
				errMu     sync.Mutex
			)
			backoff := []time.Duration{120 * time.Millisecond, 350 * time.Millisecond, 800 * time.Millisecond}

			translateSingle := func(uIdx int) {
				u := uncached[uIdx]
				var tr string
				var trErr error
				for attempt := 0; attempt < 3; attempt++ {
					tr, trErr = opts.Translator(ctx, u.text, fromLang, toLang)
					if trErr == nil && strings.TrimSpace(tr) != "" {
						break
					}
					if ctx.Err() != nil {
						return
					}
					if attempt < len(backoff) {
						select {
						case <-ctx.Done():
							return
						case <-time.After(backoff[attempt]):
						}
					}
				}
				if trErr != nil || strings.TrimSpace(tr) == "" {
					for _, qi := range u.qIndices {
						failedFlags[qi] = true
						failCnt.Add(1)
						doneCnt.Add(1)
					}
					errMu.Lock()
					if trErr != nil {
						lastErr = trErr
					}
					errMu.Unlock()
					return
				}
				tr = applyTermbaseReplacements(strings.TrimSpace(tr), u.text, opts.Terms)
				cache.PutTranslation(u.cacheKey, tr)
				for _, qi := range u.qIndices {
					restored := restorePlaceholders(tr, queue[qi].spans)
					results[qi] = restored
					cache.PutNormTranslation(queue[qi].rawText, toLang, restored)
					if opts.ExternalCachePut != nil {
						opts.ExternalCachePut(queue[qi].rawText, toLang, restored)
					}
					doneCnt.Add(1)
				}
			}

			workers := conc
			if workers > len(batches) {
				workers = len(batches)
			}
			var wg sync.WaitGroup
			for w := 0; w < workers; w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for {
						bi := int(nextBatch.Add(1) - 1)
						if bi >= len(batches) || ctx.Err() != nil {
							return
						}
						b := batches[bi]
						if len(b.indices) == 1 {
							translateSingle(b.indices[0])
							d := int(doneCnt.Load())
							report("translate", d, len(queue), fmt.Sprintf("Translated %d/%d blocks", d, len(queue)))
							continue
						}

						var parts []string
						batchOK := false
						for attempt := 0; attempt < 2; attempt++ {
							resp, bErr := opts.Translator(ctx, b.joined, fromLang, toLang)
							if bErr == nil {
								if parsed, ok := parseBatchTranslation(resp, len(b.indices)); ok {
									parts = parsed
									batchOK = true
									break
								}

								break
							}
							if ctx.Err() != nil {
								return
							}
							select {
							case <-ctx.Done():
								return
							case <-time.After(backoff[attempt]):
							}
						}
						if batchOK {
							for k, uIdx := range b.indices {
								u := uncached[uIdx]
								tr := applyTermbaseReplacements(strings.TrimSpace(parts[k]), u.text, opts.Terms)
								cache.PutTranslation(u.cacheKey, tr)
								for _, qi := range u.qIndices {
									restored := restorePlaceholders(tr, queue[qi].spans)
									results[qi] = restored
									cache.PutNormTranslation(queue[qi].rawText, toLang, restored)
									if opts.ExternalCachePut != nil {
										opts.ExternalCachePut(queue[qi].rawText, toLang, restored)
									}
									doneCnt.Add(1)
								}
							}
						} else {
							for _, uIdx := range b.indices {
								if ctx.Err() != nil {
									return
								}
								translateSingle(uIdx)
							}
						}
						d := int(doneCnt.Load())
						report("translate", d, len(queue), fmt.Sprintf("Translated %d/%d blocks", d, len(queue)))
					}
				}()
			}
			wg.Wait()
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
			blocksFailed = int(failCnt.Load())
			if blocksFailed == len(queue) && lastErr != nil {
				return Result{}, fmt.Errorf("pdf2zh: all %d blocks failed to translate: %w", len(queue), lastErr)
			}
		}
		report("translate", len(queue), len(queue), fmt.Sprintf("Translated %d/%d blocks", len(queue)-blocksFailed, len(queue)))
	}

	pageBlocks := make(map[int][]translatedBlock, len(plans))
	pageProtected := make(map[int][]geom.Rect, len(plans))
	for _, pl := range plans {
		pageProtected[pl.idx] = pl.protected
	}
	for qi, item := range queue {
		if failedFlags[qi] {
			continue
		}
		b := plans[item.planIdx].blocks[item.blockIdx]
		trText := strings.TrimSpace(results[qi])
		if trText == "" {
			continue
		}
		pageIdx := plans[item.planIdx].idx
		pageBlocks[pageIdx] = append(pageBlocks[pageIdx], translatedBlock{
			Block:      b,
			Translated: trText,
			BgColor:    [3]float64{1, 1, 1},
		})
	}

	report("write", 0, len(pageIndices), "Typesetting translated PDF")
	for i, pl := range plans {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		tbs := pageBlocks[pl.idx]
		if len(tbs) == 0 {
			continue
		}
		origContent, _ := pl.page.Contents()
		_, erasedFlags, _ := eraseBlocksFromContentStream(pl.page, origContent, tbs, pl.protected)
		needSample := false
		for bi := range tbs {
			if bi < len(erasedFlags) && erasedFlags[bi] {
				tbs[bi].Erased = true
			} else {
				needSample = true
			}
		}
		if needSample {
			samplePageBackgrounds(ctx, pl.page, pl.width, pl.height, tbs)
		}
		pageBlocks[pl.idx] = tbs
		report("write", i+1, len(pageIndices), fmt.Sprintf("Prepared page %d/%d", i+1, len(pageIndices)))
	}

	if err := os.MkdirAll(opts.OutputDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("pdf2zh: create output dir: %w", err)
	}
	baseName := strings.TrimSuffix(filepath.Base(opts.InputPath), filepath.Ext(opts.InputPath))
	langTag := BabelDOCLang(opts.To)
	if langTag == "" {
		langTag = "zh"
	}

	mode := NormalizeOutputMode(string(opts.Mode))
	dualLayout := NormalizeDualLayout(string(opts.DualLayout))
	res := Result{
		Engine:        EngineGo,
		UsedDocLayout: usedDocLayout.Load(),
		PagesTotal:    totalPages,
		PagesDone:     len(pageIndices),
		BlocksDone:    len(queue) - blocksFailed,
		BlocksFailed:  blocksFailed,
	}

	if mode == OutputMono || mode == OutputBoth {
		monoBytes, err := writeMonoPDF(ctx, doc, pageBlocks, pageProtected, opts.To)
		if err != nil {
			return Result{}, fmt.Errorf("pdf2zh: write mono PDF: %w", err)
		}
		monoPath := filepath.Join(opts.OutputDir, fmt.Sprintf("%s.%s.mono.pdf", baseName, langTag))
		if err := writeFileAtomic(monoPath, monoBytes); err != nil {
			return Result{}, err
		}
		res.MonoPath = monoPath
	}

	if mode == OutputDual || mode == OutputBoth {
		var dualBytes []byte
		if dualLayout == DualAlternating {
			dualBytes, err = writeAlternatingDualPDF(ctx, doc, pageIndices, pageBlocks, pageProtected, opts.To, opts.DualTranslateFirst)
		} else {
			dualBytes, err = writeSideBySideDualPDF(ctx, doc, pageIndices, pageBlocks, pageProtected, opts.To, opts.DualTranslateFirst)
		}
		if err != nil {
			return Result{}, fmt.Errorf("pdf2zh: write dual PDF: %w", err)
		}
		dualPath := filepath.Join(opts.OutputDir, fmt.Sprintf("%s.%s.dual.pdf", baseName, langTag))
		if err := writeFileAtomic(dualPath, dualBytes); err != nil {
			return Result{}, err
		}
		res.DualPath = dualPath
	}

	return res, nil
}

func applyTermbaseReplacements(translated, source string, terms []TermEntry) string {
	if len(terms) == 0 || translated == "" {
		return translated
	}
	srcLow := strings.ToLower(source)
	out := translated
	for _, t := range terms {
		src := strings.TrimSpace(t.Src)
		dst := strings.TrimSpace(t.Dst)
		if src == "" || dst == "" {
			continue
		}
		if !strings.Contains(srcLow, strings.ToLower(src)) {
			continue
		}
		if strings.Contains(out, src) && !strings.Contains(out, dst) {
			out = strings.ReplaceAll(out, src, dst)
		}
	}
	return out
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func renderPageForDocLayout(ctx context.Context, p *pdf.Page, pageW, pageH float64) *image.RGBA {
	if p == nil || pageW <= 0 || pageH <= 0 {
		return nil
	}
	longSide := math.Max(pageW, pageH)
	scale := float64(docLayoutImgSize) / longSide
	if scale < 0.5 {
		scale = 0.5
	}
	if scale > 2.5 {
		scale = 2.5
	}
	pw := maxInt(32, int(math.Round(pageW*scale)))
	ph := maxInt(32, int(math.Round(pageH*scale)))
	img := image.NewRGBA(image.Rect(0, 0, pw, ph))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 255, 255, 255, 255
	}
	if err := p.Render(ctx, img, pdf.RenderOptions{Scale: scale}); err != nil {
		return nil
	}
	return img
}

func detectPageDocLayout(ctx context.Context, p *pdf.Page, pageW, pageH float64, det LayoutDetector) ([]LayoutBox, error) {
	if p == nil || det == nil {
		return nil, nil
	}
	img := renderPageForDocLayout(ctx, p, pageW, pageH)
	if img == nil {
		return nil, nil
	}
	return det.Detect(img, pageW, pageH)
}

func samplePageBackgrounds(ctx context.Context, p *pdf.Page, pageW, pageH float64, blocks []translatedBlock) {
	if p == nil || pageW <= 0 || pageH <= 0 {
		return
	}
	scale := 0.5
	pw := int(math.Round(pageW * scale))
	ph := int(math.Round(pageH * scale))
	if pw < 32 || ph < 32 || pw > 2000 || ph > 2000 {
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, pw, ph))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 255, 255, 255, 255
	}
	if err := p.Render(ctx, img, pdf.RenderOptions{Scale: scale}); err != nil {
		return
	}
	for i := range blocks {
		bg, dark := sampleRectBorderColor(img, blocks[i].Block.Bounds, scale)
		blocks[i].BgColor = bg
		blocks[i].DarkBg = dark
	}
}

func sampleRectBorderColor(img *image.RGBA, r geom.Rect, scale float64) ([3]float64, bool) {
	bounds := img.Bounds()
	x0 := clampInt(int(math.Floor(r.X0*scale))-1, bounds.Min.X, bounds.Max.X-1)
	x1 := clampInt(int(math.Ceil(r.X1*scale))+1, bounds.Min.X, bounds.Max.X-1)
	y0 := clampInt(int(math.Floor(r.Y0*scale))-1, bounds.Min.Y, bounds.Max.Y-1)
	y1 := clampInt(int(math.Ceil(r.Y1*scale))+1, bounds.Min.Y, bounds.Max.Y-1)

	var rs, gs, bs []int
	sample := func(x, y int) {
		c := img.RGBAAt(x, y)
		rs = append(rs, int(c.R))
		gs = append(gs, int(c.G))
		bs = append(bs, int(c.B))
	}
	stepX := maxInt(1, (x1-x0)/10)
	for x := x0; x <= x1; x += stepX {
		sample(x, y0)
		sample(x, y1)
	}
	stepY := maxInt(1, (y1-y0)/6)
	for y := y0; y <= y1; y += stepY {
		sample(x0, y)
		sample(x1, y)
	}
	if len(rs) < 3 {
		return [3]float64{1, 1, 1}, false
	}
	sort.Ints(rs)
	sort.Ints(gs)
	sort.Ints(bs)
	mid := len(rs) / 2
	c := color.RGBA{R: uint8(rs[mid]), G: uint8(gs[mid]), B: uint8(bs[mid]), A: 255}
	if c.R >= 248 && c.G >= 248 && c.B >= 248 {
		return [3]float64{1, 1, 1}, false
	}
	luma := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
	return [3]float64{float64(c.R) / 255.0, float64(c.G) / 255.0, float64(c.B) / 255.0}, luma < 115
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func uprightVisualToPDFMatrix(p *pdf.Page) [6]float64 {
	_, h := p.Size()
	inv, ok := p.Transform(0).Invert()
	if !ok {
		return [6]float64{1, 0, 0, 1, 0, 0}
	}
	o := inv.Apply(geom.Point{X: 0, Y: h})
	px := inv.Apply(geom.Point{X: 1, Y: h})
	py := inv.Apply(geom.Point{X: 0, Y: h - 1})
	return [6]float64{px.X - o.X, px.Y - o.Y, py.X - o.X, py.Y - o.Y, o.X, o.Y}
}

func computePageBodyScale(blocks []translatedBlock, toLang string, pool *pdfFontPool) float64 {
	scale := 0.94
	for _, tb := range blocks {
		if tb.Block.IsHeading || tb.Block.Bounds.Height() <= 0 || tb.Block.FontSize <= 0 {
			continue
		}
		gs := encodeGlyphs(tb.Translated, toLang, pool)
		if len(gs) == 0 {
			continue
		}
		fs, _, _ := fitTextToBox(gs, tb.Block.FontSize, 0.94, math.Max(8, tb.Block.Bounds.Width()), tb.Block.Bounds.Height())
		r := fs / tb.Block.FontSize
		if r < scale {
			scale = r
		}
	}

	if scale < 0.78 {
		scale = 0.78
	}
	return scale
}

func buildPageOverlayStream(p *pdf.Page, blocks []translatedBlock, toLang string, pool *pdfFontPool) ([]byte, [numFontFaces]bool) {
	var used [numFontFaces]bool
	if len(blocks) == 0 {
		return nil, used
	}
	w, h := p.Size()
	cm := uprightVisualToPDFMatrix(p)
	pageScale := computePageBodyScale(blocks, toLang, pool)

	var sb strings.Builder
	sb.WriteString("q\n")
	fmt.Fprintf(&sb, "%s %s %s %s %s %s cm\n",
		cos.FormatReal(cm[0]), cos.FormatReal(cm[1]),
		cos.FormatReal(cm[2]), cos.FormatReal(cm[3]),
		cos.FormatReal(cm[4]), cos.FormatReal(cm[5]),
	)

	for _, tb := range blocks {
		b := tb.Block.Bounds
		pad := 1.2
		rx0 := math.Max(0, b.X0-pad)
		ry0 := math.Max(0, b.Y0-pad)
		rx1 := math.Min(w, b.X1+pad)
		ry1 := math.Min(h, b.Y1+pad)
		bw := rx1 - rx0
		bh := ry1 - ry0
		if bw <= 4 || bh <= 4 {
			continue
		}
		pdfY := h - ry1

		if !tb.Erased {
			fmt.Fprintf(&sb, "q\n%s %s %s rg\n%s %s %s %s re f\nQ\n",
				cos.FormatReal(tb.BgColor[0]), cos.FormatReal(tb.BgColor[1]), cos.FormatReal(tb.BgColor[2]),
				cos.FormatReal(rx0), cos.FormatReal(pdfY), cos.FormatReal(bw), cos.FormatReal(bh),
			)
		}

		gs := encodeGlyphs(tb.Translated, toLang, pool)
		if len(gs) == 0 {
			continue
		}
		boxW := math.Max(8, b.Width())
		targetScale := pageScale
		if tb.Block.IsHeading {
			targetScale = 0.96
		}
		fontSize, leading, lines := fitTextToBox(gs, tb.Block.FontSize, targetScale, boxW, b.Height())
		if len(lines) == 0 {
			continue
		}

		needH := float64(len(lines)) * leading
		extraH := math.Max(4, needH-bh+4)
		clipY := math.Max(0, pdfY-extraH)
		clipH := bh + extraH + 2
		fmt.Fprintf(&sb, "q\n%s %s %s %s re W n\n",
			cos.FormatReal(rx0), cos.FormatReal(clipY), cos.FormatReal(bw), cos.FormatReal(clipH),
		)

		if tb.DarkBg {
			sb.WriteString("0.96 0.96 0.98 rg\n0.96 0.96 0.98 RG\n")
		} else {
			sb.WriteString("0.08 0.08 0.10 rg\n0.08 0.08 0.10 RG\n")
		}
		sb.WriteString("BT\n")
		if tb.Block.Bold || tb.Block.IsHeading {

			fmt.Fprintf(&sb, "2 Tr %s w\n", cos.FormatReal(math.Max(0.18, fontSize*0.024)))
		}

		topUp := h - b.Y0
		ascent := fontSize * 0.86
		for li, span := range lines {
			baselineY := topUp - ascent - float64(li)*leading
			lineX := b.X0
			if tb.Block.Align == alignCenter {
				lw := lineWidthPt(gs[span[0]:span[1]], fontSize)
				if lw < boxW {
					lineX = b.X0 + (boxW-lw)*0.5
				}
			}
			fmt.Fprintf(&sb, "1 0 0 1 %s %s Tm\n", cos.FormatReal(lineX), cos.FormatReal(baselineY))
			appendGlyphRun(&sb, gs[span[0]:span[1]], fontSize, &used)
		}
		sb.WriteString("0 Tr\nET\nQ\n")
	}

	sb.WriteString("Q\n")
	return []byte(sb.String()), used
}

func effectivePageResources(p *pdf.Page) cos.Object {
	if p.Dict["Resources"] != nil {
		return p.Dict["Resources"]
	}
	if p.Resources != nil {
		return p.Resources
	}
	return cos.Dict{}
}

func mergePageResources(doc *pdf.Document, u *cos.Update, origRes cos.Object, fonts *pdfFontPool, used [numFontFaces]bool) cos.Dict {
	var res cos.Dict
	if d, ok := cos.AsDict(doc.Resolve(origRes)); ok {
		res = d.Clone()
	} else {
		res = cos.Dict{}
	}
	var fd cos.Dict
	if cur, ok := cos.AsDict(doc.Resolve(res["Font"])); ok {
		fd = cur.Clone()
	} else {
		fd = cos.Dict{}
	}
	for f := fontFace(0); f < numFontFaces; f++ {
		if !used[f] {
			continue
		}
		fd[fontFaceSpecs[f].resName] = fonts.fontRef(f)
	}
	res["Font"] = fd
	return res
}

func materializePageStream(p *pdf.Page, blocks []translatedBlock, protected []geom.Rect, toLang string, fonts *pdfFontPool) (origContent, transContent []byte, used [numFontFaces]bool, erasedAny bool) {
	origContent, _ = p.Contents()
	workBlocks := append([]translatedBlock(nil), blocks...)
	rewritten, erasedFlags, erasedOps := eraseBlocksFromContentStream(p, origContent, workBlocks, protected)
	for i := range workBlocks {
		if i < len(erasedFlags) && erasedFlags[i] {
			workBlocks[i].Erased = true
		}
	}
	overlay, used := buildPageOverlayStream(p, workBlocks, toLang, fonts)
	baseStream := origContent
	if erasedOps > 0 {
		baseStream = rewritten
		erasedAny = true
	}
	transContent = make([]byte, 0, len(baseStream)+len(overlay)+8)
	transContent = append(transContent, "q\n"...)
	transContent = append(transContent, baseStream...)
	transContent = append(transContent, "\nQ\n"...)
	transContent = append(transContent, overlay...)
	return origContent, transContent, used, erasedAny
}

func writeMonoPDF(ctx context.Context, doc *pdf.Document, pageBlocks map[int][]translatedBlock, pageProtected map[int][]geom.Rect, toLang string) ([]byte, error) {
	u := doc.COS().NewUpdate()
	fonts := newPDFFontPool(u)

	for i := 0; i < doc.NumPages(); i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		blocks := pageBlocks[i]
		if len(blocks) == 0 {
			continue
		}
		p, err := doc.Page(i)
		if err != nil || p.Ref.Num == 0 {
			continue
		}
		_, transContent, used, _ := materializePageStream(p, blocks, pageProtected[i], toLang, fonts)
		if len(transContent) == 0 {
			continue
		}
		streamRef := u.Alloc()
		if z, zErr := flateCompress(transContent); zErr == nil {
			u.Set(streamRef, cos.NewStream(cos.Dict{"Filter": cos.Name("FlateDecode")}, z))
		} else {
			u.Set(streamRef, cos.NewStream(cos.Dict{}, transContent))
		}
		d := p.Dict.Clone()
		d["Contents"] = streamRef
		d["Resources"] = mergePageResources(doc, u, effectivePageResources(p), fonts, used)
		u.Set(p.Ref, d)
	}
	if err := fonts.Finalize(); err != nil {
		return nil, err
	}
	return u.Bytes(ctx)
}

func pageVisualFormMatrix(p *pdf.Page) [6]float64 {
	_, h := p.Size()
	m := p.Transform(0)
	return [6]float64{m[0], -m[1], m[2], -m[3], m[4], h - m[5]}
}

func newCompressedStream(dict cos.Dict, data []byte) *cos.Stream {
	if z, err := flateCompress(data); err == nil {
		d := dict.Clone()
		d["Filter"] = cos.Name("FlateDecode")
		return cos.NewStream(d, z)
	}
	return cos.NewStream(dict, data)
}

func writeSideBySideDualPDF(ctx context.Context, doc *pdf.Document, pageIndices []int, pageBlocks map[int][]translatedBlock, pageProtected map[int][]geom.Rect, toLang string, translateFirst bool) ([]byte, error) {
	u := doc.COS().NewUpdate()
	fonts := newPDFFontPool(u)

	rootRef, ok := doc.COS().Trailer()["Root"].(cos.Ref)
	if !ok || rootRef.Num == 0 {
		return nil, errors.New("pdf2zh: document missing catalog root")
	}
	cat, ok := cos.AsDict(doc.Resolve(rootRef))
	if !ok {
		return nil, errors.New("pdf2zh: invalid catalog")
	}
	pagesRef := u.Alloc()
	kids := make(cos.Array, 0, len(pageIndices))

	for _, pageIdx := range pageIndices {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p, err := doc.Page(pageIdx)
		if err != nil {
			continue
		}
		w, h := p.Size()
		cb := p.CropBox
		bbox := cos.Array{cos.Real(cb.X0), cos.Real(cb.Y0), cos.Real(cb.X1), cos.Real(cb.Y1)}
		origRes := effectivePageResources(p)

		blocks := pageBlocks[pageIdx]
		origContent, transContent, used, erasedAny := materializePageStream(p, blocks, pageProtected[pageIdx], toLang, fonts)

		origFormRef := u.Alloc()
		u.Set(origFormRef, newCompressedStream(cos.Dict{
			"Type":      cos.Name("XObject"),
			"Subtype":   cos.Name("Form"),
			"FormType":  cos.Int(1),
			"BBox":      bbox,
			"Resources": origRes,
		}, origContent))

		var transFormRef cos.Ref
		if len(blocks) == 0 {

			transFormRef = origFormRef
		} else if !erasedAny {

			overlay, ovUsed := buildPageOverlayStream(p, blocks, toLang, fonts)
			used = ovUsed
			refStream := append([]byte("q\n/OrigRef Do\nQ\n"), overlay...)
			res := mergePageResources(doc, u, origRes, fonts, used)
			var xobj cos.Dict
			if cur, ok := cos.AsDict(doc.Resolve(res["XObject"])); ok {
				xobj = cur.Clone()
			} else {
				xobj = cos.Dict{}
			}
			xobj["OrigRef"] = origFormRef
			res["XObject"] = xobj
			transFormRef = u.Alloc()
			u.Set(transFormRef, newCompressedStream(cos.Dict{
				"Type":      cos.Name("XObject"),
				"Subtype":   cos.Name("Form"),
				"FormType":  cos.Int(1),
				"BBox":      bbox,
				"Resources": res,
			}, refStream))
		} else {
			transFormRef = u.Alloc()
			u.Set(transFormRef, newCompressedStream(cos.Dict{
				"Type":      cos.Name("XObject"),
				"Subtype":   cos.Name("Form"),
				"FormType":  cos.Int(1),
				"BBox":      bbox,
				"Resources": mergePageResources(doc, u, origRes, fonts, used),
			}, transContent))
		}

		fm := pageVisualFormMatrix(p)
		leftName, rightName := cos.Name("OrigPage"), cos.Name("TransPage")
		if translateFirst {
			leftName, rightName = rightName, leftName
		}

		var cs strings.Builder
		fmt.Fprintf(&cs, "q\n0 0 %s %s re W n\n%s %s %s %s %s %s cm\n/%s Do\nQ\n",
			cos.FormatReal(w), cos.FormatReal(h),
			cos.FormatReal(fm[0]), cos.FormatReal(fm[1]), cos.FormatReal(fm[2]),
			cos.FormatReal(fm[3]), cos.FormatReal(fm[4]), cos.FormatReal(fm[5]),
			leftName,
		)
		fmt.Fprintf(&cs, "q\n%s 0 %s %s re W n\n1 0 0 1 %s 0 cm\n%s %s %s %s %s %s cm\n/%s Do\nQ\n",
			cos.FormatReal(w), cos.FormatReal(w), cos.FormatReal(h),
			cos.FormatReal(w),
			cos.FormatReal(fm[0]), cos.FormatReal(fm[1]), cos.FormatReal(fm[2]),
			cos.FormatReal(fm[3]), cos.FormatReal(fm[4]), cos.FormatReal(fm[5]),
			rightName,
		)
		fmt.Fprintf(&cs, "q\n0.85 0.85 0.85 RG\n0.5 w\n%s 0 m %s %s l S\nQ\n",
			cos.FormatReal(w), cos.FormatReal(w), cos.FormatReal(h),
		)

		contentRef := u.Alloc()
		u.Set(contentRef, newCompressedStream(cos.Dict{}, []byte(cs.String())))

		dualBox := cos.Array{cos.Int(0), cos.Int(0), cos.Real(w * 2), cos.Real(h)}
		pageRef := u.Alloc()
		u.Set(pageRef, cos.Dict{
			"Type":     cos.Name("Page"),
			"Parent":   pagesRef,
			"MediaBox": dualBox,
			"CropBox":  dualBox,
			"Rotate":   cos.Int(0),
			"Contents": contentRef,
			"Resources": cos.Dict{
				"XObject": cos.Dict{
					"OrigPage":  origFormRef,
					"TransPage": transFormRef,
				},
			},
		})
		kids = append(kids, pageRef)
	}

	if err := fonts.Finalize(); err != nil {
		return nil, err
	}

	u.Set(pagesRef, cos.Dict{
		"Type":  cos.Name("Pages"),
		"Kids":  kids,
		"Count": cos.Int(len(kids)),
	})
	newCat := cat.Clone()
	newCat["Pages"] = pagesRef
	u.Set(rootRef, newCat)
	return u.Bytes(ctx)
}

func writeAlternatingDualPDF(ctx context.Context, doc *pdf.Document, pageIndices []int, pageBlocks map[int][]translatedBlock, pageProtected map[int][]geom.Rect, toLang string, translateFirst bool) ([]byte, error) {
	u := doc.COS().NewUpdate()
	fonts := newPDFFontPool(u)

	rootRef, ok := doc.COS().Trailer()["Root"].(cos.Ref)
	if !ok || rootRef.Num == 0 {
		return nil, errors.New("pdf2zh: document missing catalog root")
	}
	cat, ok := cos.AsDict(doc.Resolve(rootRef))
	if !ok {
		return nil, errors.New("pdf2zh: invalid catalog")
	}
	pagesRef := u.Alloc()
	kids := make(cos.Array, 0, len(pageIndices)*2)

	for _, pageIdx := range pageIndices {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p, err := doc.Page(pageIdx)
		if err != nil {
			continue
		}
		origRef := u.Alloc()
		origDict := p.Dict.Clone()
		origDict["Parent"] = pagesRef

		mb := p.MediaBox
		cb := p.CropBox
		origDict["MediaBox"] = cos.Array{cos.Real(mb.X0), cos.Real(mb.Y0), cos.Real(mb.X1), cos.Real(mb.Y1)}
		origDict["CropBox"] = cos.Array{cos.Real(cb.X0), cos.Real(cb.Y0), cos.Real(cb.X1), cos.Real(cb.Y1)}
		origDict["Rotate"] = cos.Int(p.Rotate)
		origDict["Resources"] = effectivePageResources(p)
		u.Set(origRef, origDict)

		transRef := u.Alloc()
		transDict := origDict.Clone()
		blocks := pageBlocks[pageIdx]
		if len(blocks) > 0 {
			_, transContent, used, _ := materializePageStream(p, blocks, pageProtected[pageIdx], toLang, fonts)
			streamRef := u.Alloc()
			u.Set(streamRef, newCompressedStream(cos.Dict{}, transContent))
			transDict["Contents"] = streamRef
			transDict["Resources"] = mergePageResources(doc, u, origDict["Resources"], fonts, used)
		}
		u.Set(transRef, transDict)

		if translateFirst {
			kids = append(kids, transRef, origRef)
		} else {
			kids = append(kids, origRef, transRef)
		}
	}

	if err := fonts.Finalize(); err != nil {
		return nil, err
	}

	u.Set(pagesRef, cos.Dict{
		"Type":  cos.Name("Pages"),
		"Kids":  kids,
		"Count": cos.Int(len(kids)),
	})
	newCat := cat.Clone()
	newCat["Pages"] = pagesRef
	u.Set(rootRef, newCat)
	return u.Bytes(ctx)
}
