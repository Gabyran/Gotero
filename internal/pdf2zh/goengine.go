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

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

type translatedBlock struct {
	Block      layoutBlock
	Translated string
	BgColor    [3]float64 // RGB in [0, 1]
}

// runGoEngine executes the zero-dependency pure-Go layout-preserving PDF translator.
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

	// Optionally open pure-Go ONNX DocLayout-YOLO engine when both the verified
	// model and ONNX Runtime shared library are available.
	detector := opts.LayoutDetector
	ownsDetector := false
	if detector == nil {
		st := NewEnvManager(opts.DataDir).Status()
		if st.ONNXActive {
			if eng, oErr := OpenDocLayoutEngine(st.RuntimePath, st.LayoutModelPath, 0); oErr == nil {
				detector = eng
				ownsDetector = true
			}
		}
	}
	if ownsDetector && detector != nil {
		defer detector.Close()
	}

	report("parse", 0, len(pageIndices), "Extracting layout and formulas")

	// Phase 1: Extract layout blocks & classify protected math/headers per page.
	type pagePlan struct {
		idx    int
		page   *pdf.Page
		width  float64
		height float64
		blocks []layoutBlock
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
		blocks := extractPageBlocks(tp, pageIdx)
		if detector != nil {
			if boxes, dErr := detectPageDocLayout(ctx, p, w, h, detector); dErr == nil && len(boxes) > 0 {
				applyDocLayoutGuidance(blocks, boxes, opts.TranslateTables)
			}
		}
		plans[i] = pagePlan{idx: pageIdx, page: p, width: w, height: h, blocks: blocks}

		for bi := range blocks {
			b := &blocks[bi]
			if b.IsRefHeader {
				inReferences = true
			}
			if opts.SkipReferences && inReferences && !b.IsRefHeader {
				b.Protected = true
				b.ProtectWhy = "references"
				continue
			}
			if b.Protected {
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
		report("parse", i+1, len(pageIndices), fmt.Sprintf("Parsed page %d/%d", i+1, len(pageIndices)))
	}

	// Phase 2: Translate all prose paragraphs concurrently with dedup cache.
	conc := opts.Concurrency
	if conc <= 0 {
		conc = 4
	}
	if conc > 12 {
		conc = 12
	}
	results := make([]string, len(queue))
	if len(queue) > 0 {
		report("translate", 0, len(queue), "Translating paragraphs")
		var (
			nextIdx  atomic.Int64
			doneCnt  atomic.Int64
			cacheMu  sync.Mutex
			cache    = make(map[string]string, len(queue))
			firstErr error
			errOnce  sync.Once
		)
		trCtx, cancel := context.WithCancel(ctx)
		defer cancel()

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
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					idx := int(nextIdx.Add(1) - 1)
					if idx >= len(queue) {
						return
					}
					if trCtx.Err() != nil {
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
						for attempt := 0; attempt < 2; attempt++ {
							translated, trErr = opts.Translator(trCtx, applyTermHints(item.text, opts.Terms), fromLang, toLang)
							if trErr == nil && strings.TrimSpace(translated) != "" {
								break
							}
							if trCtx.Err() != nil {
								break
							}
						}
						if trErr != nil {
							errOnce.Do(func() {
								firstErr = fmt.Errorf("pdf2zh: translate block %d: %w", idx+1, trErr)
								cancel()
							})
							return
						}
						translated = strings.TrimSpace(translated)
						if translated == "" {
							translated = item.text
						}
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
		if firstErr != nil {
			return Result{}, firstErr
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
	}

	// Map translated strings back to each page's blocks.
	pageBlocks := make(map[int][]translatedBlock, len(plans))
	for qi, item := range queue {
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

	// Sample adaptive background colors for translated pages using a low-DPI render.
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
		UsedDocLayout: detector != nil,
		PagesTotal:    totalPages,
		PagesDone:     len(pageIndices),
		BlocksDone:    len(queue),
	}

	if mode == OutputMono || mode == OutputBoth {
		monoBytes, err := writeMonoPDF(ctx, doc, pageBlocks, opts.To)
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
			dualBytes, err = writeAlternatingDualPDF(ctx, doc, pageIndices, pageBlocks, opts.To, opts.DualTranslateFirst)
		} else {
			dualBytes, err = writeSideBySideDualPDF(ctx, doc, pageIndices, pageBlocks, opts.To, opts.DualTranslateFirst)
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

func applyTermHints(text string, terms []TermEntry) string {
	// Keep source text untouched so pure translation services (Google/Edge/etc.)
	// do not echo prompt instructions; termbase overrides are applied cleanly by
	// AI translators or BabelDOC --glossary-files.
	return text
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

// detectPageDocLayout renders the page to a white-backed RGBA image (capped at
// ~1200 px long edge for fast DocLayout-YOLO inference) and runs ONNX detection.
func detectPageDocLayout(ctx context.Context, p *pdf.Page, pageW, pageH float64, det LayoutDetector) ([]LayoutBox, error) {
	if p == nil || det == nil || pageW <= 0 || pageH <= 0 {
		return nil, nil
	}
	scale := 1.5
	longSide := math.Max(pageW, pageH)
	if longSide*scale > 1200 {
		scale = 1200 / longSide
	}
	if scale < 0.5 {
		scale = 0.5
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

// samplePageBackgrounds renders a lightweight thumbnail of the page and samples
// pixels along each block's outer perimeter to match shaded boxes / colored panels.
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
	// Fill white default background.
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 255, 255, 255, 255
	}
	if err := p.Render(ctx, img, pdf.RenderOptions{Scale: scale}); err != nil {
		return
	}
	for i := range blocks {
		b := blocks[i].Block.Bounds
		blocks[i].BgColor = sampleRectBorderColor(img, b, scale)
	}
}

func sampleRectBorderColor(img *image.RGBA, r geom.Rect, scale float64) [3]float64 {
	bounds := img.Bounds()
	x0 := clampInt(int(math.Floor(r.X0*scale))-1, bounds.Min.X, bounds.Max.X-1)
	x1 := clampInt(int(math.Ceil(r.X1*scale))+1, bounds.Min.X, bounds.Max.X-1)
	y0 := clampInt(int(math.Floor(r.Y0*scale))-1, bounds.Min.Y, bounds.Max.Y-1)
	y1 := clampInt(int(math.Ceil(r.Y1*scale))+1, bounds.Min.Y, bounds.Max.Y-1)

	var rs, gs, bs []int
	sample := func(x, y int) {
		c := img.RGBAAt(x, y)
		// Ignore very dark pixels (likely text or border lines).
		if int(c.R)+int(c.G)+int(c.B) < 360 {
			return
		}
		rs = append(rs, int(c.R))
		gs = append(gs, int(c.G))
		bs = append(bs, int(c.B))
	}
	stepX := maxInt(1, (x1-x0)/8)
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
		return [3]float64{1, 1, 1}
	}
	sort.Ints(rs)
	sort.Ints(gs)
	sort.Ints(bs)
	mid := len(rs) / 2
	// Snap near-white to pure white so standard papers look razor clean.
	c := color.RGBA{R: uint8(rs[mid]), G: uint8(gs[mid]), B: uint8(bs[mid]), A: 255}
	if c.R >= 248 && c.G >= 248 && c.B >= 248 {
		return [3]float64{1, 1, 1}
	}
	return [3]float64{float64(c.R) / 255.0, float64(c.G) / 255.0, float64(c.B) / 255.0}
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

// uprightVisualToPDFMatrix returns the 6-element PDF `cm` matrix that maps
// upright visual coordinates (x in [0, W] left-to-right, y in [0, H] bottom-to-top)
// into the page's native PDF user space (handling CropBox, UserUnit, and Rotate).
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

// buildPageOverlayStream generates a PDF content stream that masks each translated
// paragraph's bounding box with its sampled background color and typesets the
// translated CJK/Latin text cleanly inside the box.
func buildPageOverlayStream(p *pdf.Page, blocks []translatedBlock, toLang string) ([]byte, [numFontFaces]bool) {
	var used [numFontFaces]bool
	if len(blocks) == 0 {
		return nil, used
	}
	w, h := p.Size()
	cm := uprightVisualToPDFMatrix(p)

	var sb strings.Builder
	sb.WriteString("q\n")
	fmt.Fprintf(&sb, "%s %s %s %s %s %s cm\n",
		cos.FormatReal(cm[0]), cos.FormatReal(cm[1]),
		cos.FormatReal(cm[2]), cos.FormatReal(cm[3]),
		cos.FormatReal(cm[4]), cos.FormatReal(cm[5]),
	)

	for _, tb := range blocks {
		b := tb.Block.Bounds
		// Slight 1.2pt padding clears descenders cleanly without touching neighbors.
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

		// 1. Paint adaptive background mask over original prose box.
		fmt.Fprintf(&sb, "q\n%s %s %s rg\n%s %s %s %s re f\nQ\n",
			cos.FormatReal(tb.BgColor[0]), cos.FormatReal(tb.BgColor[1]), cos.FormatReal(tb.BgColor[2]),
			cos.FormatReal(rx0), cos.FormatReal(pdfY), cos.FormatReal(bw), cos.FormatReal(bh),
		)

		// 2. Encode & fit translated text inside the box.
		gs := encodeGlyphs(tb.Translated, toLang)
		if len(gs) == 0 {
			continue
		}
		textX := b.X0
		textW := math.Max(8, b.Width())
		fontSize, leading, lines := fitTextToBox(gs, tb.Block.FontSize, textW, b.Height())
		if len(lines) == 0 {
			continue
		}

		// Clip strictly to the paragraph box (with tiny vertical breathing room) so
		// text can never visually spill over figures or adjacent columns.
		clipY := math.Max(0, pdfY-2)
		clipH := bh + 4
		fmt.Fprintf(&sb, "q\n%s %s %s %s re W n\n",
			cos.FormatReal(rx0), cos.FormatReal(clipY), cos.FormatReal(bw), cos.FormatReal(clipH),
		)
		// Dark ink color (slightly softer than harsh pure black for headings/body).
		sb.WriteString("0.08 0.08 0.10 rg\nBT\n")

		// Start baseline near top of box (visual Y0 + ascent).
		topUp := h - b.Y0
		ascent := fontSize * 0.86
		for li, span := range lines {
			baselineY := topUp - ascent - float64(li)*leading
			if baselineY < pdfY-fontSize*0.35 {
				break
			}
			fmt.Fprintf(&sb, "1 0 0 1 %s %s Tm\n", cos.FormatReal(textX), cos.FormatReal(baselineY))
			appendGlyphRun(&sb, gs[span[0]:span[1]], fontSize, &used)
		}
		sb.WriteString("ET\nQ\n")
	}

	sb.WriteString("Q\n")
	return []byte(sb.String()), used
}

// mergePageResources clones a page's Resources dict and injects the used CJK/Helvetica fonts.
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

func appendPageContents(doc *pdf.Document, p *pdf.Page, prefix, suffix cos.Ref) cos.Array {
	out := cos.Array{prefix}
	raw := p.Dict["Contents"]
	if raw != nil {
		if arr, ok := cos.AsArray(doc.Resolve(raw)); ok {
			out = append(out, arr...)
		} else {
			out = append(out, raw)
		}
	}
	return append(out, suffix)
}

// writeMonoPDF writes a layout-preserving translated Mono PDF as an incremental update
// on top of the original document (preserving all original fonts, images, figures, and formulas).
func writeMonoPDF(ctx context.Context, doc *pdf.Document, pageBlocks map[int][]translatedBlock, toLang string) ([]byte, error) {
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
		overlay, used := buildPageOverlayStream(p, blocks, toLang)
		if len(overlay) == 0 {
			continue
		}
		prefix := u.Alloc()
		u.Set(prefix, cos.NewStream(cos.Dict{}, []byte("q\n")))
		suffix := u.Alloc()
		u.Set(suffix, cos.NewStream(cos.Dict{}, append([]byte("Q\n"), overlay...)))

		d := p.Dict.Clone()
		d["Contents"] = appendPageContents(doc, p, prefix, suffix)
		d["Resources"] = mergePageResources(doc, u, p.Dict["Resources"], fonts, used)
		u.Set(p.Ref, d)
	}
	return u.Bytes(ctx)
}

// pageVisualFormMatrix returns the PDF `cm` matrix that maps a Form XObject whose
// BBox is the page's CropBox (in native PDF coords) into upright coordinates [0, W] x [0, H].
func pageVisualFormMatrix(p *pdf.Page) [6]float64 {
	_, h := p.Size()
	m := p.Transform(0)
	// p.Transform(0) maps PDF (x, y) -> visual top-down (vx, vy).
	// Flip Y around H to convert to upright PDF coordinates (vx, H - vy):
	//   x' = m.A*x + m.C*y + m.E
	//   y' = -m.B*x - m.D*y + (H - m.F)
	return [6]float64{m[0], -m[1], m[2], -m[3], m[4], h - m[5]}
}

// writeSideBySideDualPDF produces a double-width bilingual PDF where each page
// displays Original and Translated pages side-by-side via Form XObjects sharing
// all original PDF image/font resources without duplicating embedded binaries.
func writeSideBySideDualPDF(ctx context.Context, doc *pdf.Document, pageIndices []int, pageBlocks map[int][]translatedBlock, toLang string, translateFirst bool) ([]byte, error) {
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
		origContent, err := p.Contents()
		if err != nil {
			origContent = nil
		}
		w, h := p.Size()
		cb := p.CropBox
		bbox := cos.Array{cos.Real(cb.X0), cos.Real(cb.Y0), cos.Real(cb.X1), cos.Real(cb.Y1)}

		origRes := p.Dict["Resources"]
		if origRes == nil && p.Resources != nil {
			origRes = p.Resources
		}
		if origRes == nil {
			origRes = cos.Dict{}
		}

		// Form XObject for original page.
		origFormRef := u.Alloc()
		u.Set(origFormRef, cos.NewStream(cos.Dict{
			"Type":      cos.Name("XObject"),
			"Subtype":   cos.Name("Form"),
			"FormType":  cos.Int(1),
			"BBox":      bbox,
			"Resources": origRes,
		}, origContent))

		// Form XObject for translated page (original content + overlay).
		overlay, used := buildPageOverlayStream(p, pageBlocks[pageIdx], toLang)
		transContent := make([]byte, 0, len(origContent)+len(overlay)+8)
		transContent = append(transContent, "q\n"...)
		transContent = append(transContent, origContent...)
		transContent = append(transContent, "\nQ\n"...)
		transContent = append(transContent, overlay...)

		transFormRef := u.Alloc()
		u.Set(transFormRef, cos.NewStream(cos.Dict{
			"Type":      cos.Name("XObject"),
			"Subtype":   cos.Name("Form"),
			"FormType":  cos.Int(1),
			"BBox":      bbox,
			"Resources": mergePageResources(doc, u, origRes, fonts, used),
		}, transContent))

		fm := pageVisualFormMatrix(p)
		leftName, rightName := cos.Name("OrigPage"), cos.Name("TransPage")
		if translateFirst {
			leftName, rightName = rightName, leftName
		}

		var cs strings.Builder
		// Left half [0, W] x [0, H]
		fmt.Fprintf(&cs, "q\n0 0 %s %s re W n\n%s %s %s %s %s %s cm\n/%s Do\nQ\n",
			cos.FormatReal(w), cos.FormatReal(h),
			cos.FormatReal(fm[0]), cos.FormatReal(fm[1]), cos.FormatReal(fm[2]),
			cos.FormatReal(fm[3]), cos.FormatReal(fm[4]), cos.FormatReal(fm[5]),
			leftName,
		)
		// Right half [W, 2W] x [0, H]
		fmt.Fprintf(&cs, "q\n%s 0 %s %s re W n\n1 0 0 1 %s 0 cm\n%s %s %s %s %s %s cm\n/%s Do\nQ\n",
			cos.FormatReal(w), cos.FormatReal(w), cos.FormatReal(h),
			cos.FormatReal(w),
			cos.FormatReal(fm[0]), cos.FormatReal(fm[1]), cos.FormatReal(fm[2]),
			cos.FormatReal(fm[3]), cos.FormatReal(fm[4]), cos.FormatReal(fm[5]),
			rightName,
		)
		// Subtle center hairline divider
		fmt.Fprintf(&cs, "q\n0.85 0.85 0.85 RG\n0.5 w\n%s 0 m %s %s l S\nQ\n",
			cos.FormatReal(w), cos.FormatReal(w), cos.FormatReal(h),
		)

		contentRef := u.Alloc()
		u.Set(contentRef, cos.NewStream(cos.Dict{}, []byte(cs.String())))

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

// writeAlternatingDualPDF interleaves original and translated pages one after another.
func writeAlternatingDualPDF(ctx context.Context, doc *pdf.Document, pageIndices []int, pageBlocks map[int][]translatedBlock, toLang string, translateFirst bool) ([]byte, error) {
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
		// Original page copy pointing to new parent.
		origRef := u.Alloc()
		origDict := p.Dict.Clone()
		origDict["Parent"] = pagesRef
		if origDict["MediaBox"] == nil {
			cb := p.MediaBox
			origDict["MediaBox"] = cos.Array{cos.Real(cb.X0), cos.Real(cb.Y0), cos.Real(cb.X1), cos.Real(cb.Y1)}
		}
		if origDict["Resources"] == nil && p.Resources != nil {
			origDict["Resources"] = p.Resources
		}
		u.Set(origRef, origDict)

		// Translated page copy with overlay stream.
		transRef := u.Alloc()
		transDict := origDict.Clone()
		overlay, used := buildPageOverlayStream(p, pageBlocks[pageIdx], toLang)
		if len(overlay) > 0 {
			prefix := u.Alloc()
			u.Set(prefix, cos.NewStream(cos.Dict{}, []byte("q\n")))
			suffix := u.Alloc()
			u.Set(suffix, cos.NewStream(cos.Dict{}, append([]byte("Q\n"), overlay...)))
			transDict["Contents"] = appendPageContents(doc, p, prefix, suffix)
			transDict["Resources"] = mergePageResources(doc, u, origDict["Resources"], fonts, used)
		}
		u.Set(transRef, transDict)

		if translateFirst {
			kids = append(kids, transRef, origRef)
		} else {
			kids = append(kids, origRef, transRef)
		}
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
