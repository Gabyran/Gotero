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
	BgColor    [3]float64 // RGB in [0, 1]
	DarkBg     bool
	Erased     bool // true when original English text operators were erased from content stream
}

// runGoEngine executes the pure-Go layout-preserving PDF translator with optional
// worker-isolated ONNX DocLayout-YOLO guidance, content-stream text erasure,
// embedded TrueType CJK subsetting, resilient retries, and Mono/Dual PDF output.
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

	// Prefer injected detector (tests) or worker-isolated ONNX DocLayout-YOLO when ready.
	detector := opts.LayoutDetector
	ownsDetector := false
	if detector == nil {
		st := NewEnvManager(opts.DataDir).Status()
		if st.ONNXActive {
			if wd, wErr := NewWorkerLayoutDetector(st.RuntimePath, st.LayoutModelPath); wErr == nil {
				detector = wd
				ownsDetector = true
			}
		}
	}
	if ownsDetector && detector != nil {
		defer detector.Close()
	}

	report("parse", 0, len(pageIndices), "Extracting layout and formulas")

	// Phase 1: Run DocLayout-YOLO FIRST (before line merging!) and extract blocks per page.
	type pagePlan struct {
		idx       int
		page      *pdf.Page
		width     float64
		height    float64
		blocks    []layoutBlock
		protected []geom.Rect
	}
	plans := make([]pagePlan, len(pageIndices))
	inReferences := false
	type translateItem struct {
		planIdx  int
		blockIdx int
		text     string
		spans    []placeholderSpan
	}
	var queue []translateItem
	usedDocLayout := false

	for i, pageIdx := range pageIndices {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		p, err := doc.Page(pageIdx)
		if err != nil {
			return Result{}, err
		}
		w, h := p.Size()
		tp, err := p.TextPage(ctx)
		if err != nil {
			return Result{}, fmt.Errorf("pdf2zh: extract text page %d: %w", pageIdx+1, err)
		}

		var boxes []LayoutBox
		if detector != nil {
			if b, dErr := detectPageDocLayout(ctx, p, w, h, detector); dErr == nil && len(b) > 0 {
				boxes = b
				usedDocLayout = true
			}
		}

		blocks := extractPageBlocksWithLayout(tp, pageIdx, boxes, opts.TranslateTables)
		var protRects []geom.Rect
		for _, bx := range boxes {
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
				spans:    b.Placeholders,
			})
		}
		plans[i] = pagePlan{idx: pageIdx, page: p, width: w, height: h, blocks: blocks, protected: protRects}
		report("parse", i+1, len(pageIndices), fmt.Sprintf("Parsed page %d/%d", i+1, len(pageIndices)))
	}

	// Phase 2: Translate all prose blocks concurrently with dedup cache, exponential
	// backoff, and per-block graceful degradation (a single rate-limited block does
	// NOT abort the whole document).
	conc := opts.Concurrency
	if conc <= 0 {
		conc = 4
	}
	if conc > 12 {
		conc = 12
	}
	results := make([]string, len(queue))
	failedFlags := make([]bool, len(queue))
	var blocksFailed int
	var lastErr error

	if len(queue) > 0 {
		report("translate", 0, len(queue), "Translating paragraphs")
		var (
			nextIdx atomic.Int64
			doneCnt atomic.Int64
			failCnt atomic.Int64
			cacheMu sync.Mutex
			cache   = make(map[string]string, len(queue))
			errMu   sync.Mutex
		)

		fromLang := opts.From
		if strings.TrimSpace(fromLang) == "" {
			fromLang = "auto"
		}
		toLang := opts.To
		if strings.TrimSpace(toLang) == "" {
			toLang = "zh-CN"
		}

		workers := conc
		if workers > len(queue) {
			workers = len(queue)
		}
		backoff := []time.Duration{150 * time.Millisecond, 450 * time.Millisecond, 1000 * time.Millisecond}

		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					idx := int(nextIdx.Add(1) - 1)
					if idx >= len(queue) || ctx.Err() != nil {
						return
					}
					item := queue[idx]
					cacheMu.Lock()
					cached, hit := cache[item.text]
					cacheMu.Unlock()

					var translated string
					if hit {
						translated = cached
					} else {
						var trErr error
						for attempt := 0; attempt < 3; attempt++ {
							translated, trErr = opts.Translator(ctx, item.text, fromLang, toLang)
							if trErr == nil && strings.TrimSpace(translated) != "" {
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
						if trErr != nil || strings.TrimSpace(translated) == "" {
							failedFlags[idx] = true
							failCnt.Add(1)
							errMu.Lock()
							if trErr != nil {
								lastErr = trErr
							}
							errMu.Unlock()
							d := int(doneCnt.Add(1))
							report("translate", d, len(queue), fmt.Sprintf("Translated %d/%d blocks", d, len(queue)))
							continue
						}
						translated = applyTermbaseReplacements(strings.TrimSpace(translated), item.text, opts.Terms)
						cacheMu.Lock()
						cache[item.text] = translated
						cacheMu.Unlock()
					}
					results[idx] = restorePlaceholders(translated, item.spans)
					d := int(doneCnt.Add(1))
					report("translate", d, len(queue), fmt.Sprintf("Translated %d/%d blocks", d, len(queue)))
				}
			}()
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		blocksFailed = int(failCnt.Load())
		// Only fail the whole run if EVERY block failed.
		if blocksFailed == len(queue) && lastErr != nil {
			return Result{}, fmt.Errorf("pdf2zh: all %d blocks failed to translate: %w", len(queue), lastErr)
		}
	}

	// Map successfully translated blocks back to each page.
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

	// Sample adaptive background colors (supports both light & dark callout boxes).
	report("write", 0, len(pageIndices), "Typesetting translated PDF")
	for i, pl := range plans {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		tbs := pageBlocks[pl.idx]
		if len(tbs) == 0 {
			continue
		}
		samplePageBackgrounds(ctx, pl.page, pl.width, pl.height, tbs)
		pageBlocks[pl.idx] = tbs
		report("write", i+1, len(pageIndices), fmt.Sprintf("Prepared page %d/%d", i+1, len(pageIndices)))
	}

	// Phase 3: Write requested PDF artifact(s) cleanly without modifying input file.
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
		UsedDocLayout: usedDocLayout,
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

// applyTermbaseReplacements enforces exact termbase hits when a source term
// appears verbatim inside the translated output (e.g. untranslated acronyms or
// loanwords) and works alongside AI prompt-level term injection.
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

// detectPageDocLayout renders the page directly at long-edge 1024 px (matching
// BabelDOC's single-scale pipeline) and runs DocLayout-YOLO detection.
func detectPageDocLayout(ctx context.Context, p *pdf.Page, pageW, pageH float64, det LayoutDetector) ([]LayoutBox, error) {
	if p == nil || det == nil || pageW <= 0 || pageH <= 0 {
		return nil, nil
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
		return nil, err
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

// computePageBodyScale calculates a unified body-paragraph font scale so adjacent
// paragraphs on the same page share consistent visual typography.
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
	// Keep page-wide uniform baseline reasonable (individual dense boxes can still shrink further).
	if scale < 0.78 {
		scale = 0.78
	}
	return scale
}

// buildPageOverlayStream generates the translated typography overlay.
// For blocks cleanly erased from the content stream (tb.Erased == true), NO
// opaque mask rectangle is painted—preserving original page shading, borders,
// watermarks, and keeping the PDF text layer 100% free of hidden English text!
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

		// Only paint adaptive background mask if original text wasn't erased cleanly at content-stream level.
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

		// Generous vertical clip headroom prevents silent truncation of final descenders.
		needH := float64(len(lines)) * leading
		extraH := math.Max(4, needH-bh+4)
		clipY := math.Max(0, pdfY-extraH)
		clipH := bh + extraH + 2
		fmt.Fprintf(&sb, "q\n%s %s %s %s re W n\n",
			cos.FormatReal(rx0), cos.FormatReal(clipY), cos.FormatReal(bw), cos.FormatReal(clipH),
		)

		// Adaptive foreground ink (light ink on dark boxes, dark ink on light pages).
		if tb.DarkBg {
			sb.WriteString("0.96 0.96 0.98 rg\n0.96 0.96 0.98 RG\n")
		} else {
			sb.WriteString("0.08 0.08 0.10 rg\n0.08 0.08 0.10 RG\n")
		}
		sb.WriteString("BT\n")
		if tb.Block.Bold || tb.Block.IsHeading {
			// Crisp synthetic bold via fill+stroke rendering mode (Tr 2) with thin stroke.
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

// writeMonoPDF writes a layout-preserving translated Mono PDF with content-stream
// English text erasure, embedded TrueType CJK subsetting, and inherited Resource safety.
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

// writeSideBySideDualPDF produces a double-width bilingual PDF displaying Original
// and Translated pages side-by-side via Flate-compressed Form XObjects sharing
// all embedded original images/fonts by indirect Ref.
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
			// Untranslated page: reuse OrigPage Form directly (zero duplication!).
			transFormRef = origFormRef
		} else if !erasedAny {
			// When fallback mask mode is active, reference OrigPage Form via /OrigRef Do
			// instead of storing origContent twice!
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

// writeAlternatingDualPDF interleaves original and translated pages while
// explicitly preserving inherited MediaBox, CropBox, Rotate, and Resources.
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
		// Always materialize inherited geometry & resources so rotated/cropped pages never break.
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
