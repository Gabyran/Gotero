package ocrpdf

import (
	"context"
	"fmt"
	"image"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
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
	MaxPixels int // Max rendered pixels per page (0 = default 12 MP) to bound peak memory
	Languages []string
	Fast      bool
	Workers   int
	Engine    string // "auto" (default), "system", or "onnx"
	ModelDir  string // Optional OCR model root directory for ONNX backend
	Recognize func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error)
	Progress  func(done, total int)
}

type Result struct {
	Data         []byte
	OCRPages     int
	SkippedPages int
}

const (
	ocrFontName        = "GoteroOCR"
	defaultMaxPixels   = 12_000_000 // Covers 300 DPI A4 (8.7 MP) & Letter (8.4 MP) while capping huge 600 DPI scans
	maxPooledRGBABytes = 16 << 20   // 16 MiB; do not pin giant page buffers in sync.Pool
)

var rgbaBufPool = sync.Pool{
	New: func() any { return new([]byte) },
}

func borrowRGBA(w, h int) (*image.RGBA, *[]byte) {
	need := w * h * 4
	bp := rgbaBufPool.Get().(*[]byte)
	buf := *bp
	if cap(buf) < need {
		buf = make([]byte, need)
	} else {
		buf = buf[:need]
	}
	*bp = buf
	return &image.RGBA{
		Pix:    buf,
		Stride: w * 4,
		Rect:   image.Rect(0, 0, w, h),
	}, bp
}

func releaseRGBA(bp *[]byte) {
	if bp == nil {
		return
	}
	// Avoid retaining large page buffers in sync.Pool under memory pressure.
	if cap(*bp) > maxPooledRGBABytes {
		return
	}
	rgbaBufPool.Put(bp)
}

type pageSlot struct {
	idx     int
	p       *pdf.Page
	skipped bool
	words   []zotero.OCRWord
}

func Run(ctx context.Context, doc *pdf.Document, opt Options) (Result, error) {
	var res Result
	if ctx == nil {
		ctx = context.Background()
	}
	customRecognize := opt.Recognize
	if customRecognize == nil {
		if opt.Engine == ocr.EngineSystem && !ocr.Available() {
			return res, ocr.ErrUnavailable
		}
		if opt.Engine == "" || opt.Engine == ocr.EngineAuto {
			if !ocr.Available() && !ocr.ONNXAvailable(opt.ModelDir) {
				return res, ocr.ErrUnavailable
			}
		}
	}
	explicitDPI := opt.DPI > 0
	dpi := opt.DPI
	if dpi <= 0 {
		dpi = 300
	}
	maxSide := opt.MaxSide
	if maxSide <= 0 {
		maxSide = 4000
	}
	maxPixels := opt.MaxPixels
	if maxPixels <= 0 {
		maxPixels = defaultMaxPixels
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
		list = make([]int, n)
		for i := 0; i < n; i++ {
			list[i] = i
		}
	}
	total := len(list)
	if total == 0 {
		return res, nil
	}

	// Phase 1: check which pages already have a text layer in parallel.
	slots := make([]pageSlot, total)
	for i, idx := range list {
		slots[i].idx = idx
	}

	var progMu sync.Mutex
	doneCount := 0
	reportProgress := func() {
		if opt.Progress == nil {
			return
		}
		progMu.Lock()
		doneCount++
		d := doneCount
		progMu.Unlock()
		opt.Progress(d, total)
	}

	if err := checkAlreadyDoneParallel(ctx, doc, slots, reportProgress); err != nil {
		return res, err
	}

	var todo []int
	for i := range slots {
		if slots[i].skipped {
			res.SkippedPages++
		} else {
			todo = append(todo, i)
		}
	}

	// Phase 2: OCR pages that need text recognition.
	if len(todo) > 0 {
		level := ocr.LevelAccurate
		if opt.Fast {
			level = ocr.LevelFast
		}

		var pool ocr.Backend
		workers := opt.Workers
		if customRecognize == nil {
			poolWorkers := workers
			if poolWorkers <= 0 {
				poolWorkers = ocr.DefaultPoolWorkers(level)
			}
			if poolWorkers > len(todo) {
				poolWorkers = len(todo)
			}
			var err error
			pool, err = ocr.OpenBackend(opt.Engine, opt.ModelDir, opt.Languages, ocr.PoolOptions{Workers: poolWorkers, Level: level})
			if err != nil {
				return res, err
			}
			defer pool.Close()
			workers = pool.Workers()
		} else {
			if workers <= 0 {
				workers = runtime.NumCPU()
				if workers > 4 {
					workers = 4
				}
			}
			if workers > len(todo) {
				workers = len(todo)
			}
		}
		if workers < 1 {
			workers = 1
		}

		ocrOpt := ocr.Options{
			Languages: opt.Languages,
			Level:     level,
		}

		runCtx, cancel := context.WithCancel(ctx)
		defer cancel()

		var customMu sync.Mutex
		jobs := make(chan int, len(todo))
		for _, slotIdx := range todo {
			jobs <- slotIdx
		}
		close(jobs)

		var errMu sync.Mutex
		var firstErr error
		setErr := func(err error) {
			errMu.Lock()
			if firstErr == nil {
				firstErr = err
				cancel()
			}
			errMu.Unlock()
		}

		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for slotIdx := range jobs {
					if runCtx.Err() != nil {
						return
					}
					s := &slots[slotIdx]
					words, err := processPage(runCtx, doc, s.p, s.idx, pool, customRecognize, &customMu, ocrOpt, dpi, explicitDPI, maxSide, maxPixels)
					if err != nil {
						setErr(err)
						return
					}
					s.words = words
					reportProgress()
				}
			}()
		}
		wg.Wait()

		if firstErr != nil {
			return res, firstErr
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
	}

	var pages []zotero.OCRPage
	for i := range slots {
		if !slots[i].skipped && len(slots[i].words) > 0 {
			pages = append(pages, zotero.OCRPage{
				PageIndex: slots[i].idx,
				Rotate:    slots[i].p.Rotate,
				Words:     slots[i].words,
			})
			res.OCRPages++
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

func checkAlreadyDoneParallel(ctx context.Context, doc *pdf.Document, slots []pageSlot, onSkip func()) error {
	n := len(slots)
	workers := runtime.NumCPU()
	if workers > n {
		workers = n
	}
	if workers < 1 {
		workers = 1
	}

	if workers == 1 {
		for i := range slots {
			if err := ctx.Err(); err != nil {
				return err
			}
			s := &slots[i]
			p, err := doc.Page(s.idx)
			if err != nil {
				return fmt.Errorf("ocrpdf: page %d: %w", s.idx, err)
			}
			s.p = p
			skip, err := alreadyDone(ctx, doc, p)
			if err != nil {
				return fmt.Errorf("ocrpdf: page %d: %w", s.idx, err)
			}
			s.skipped = skip
			if skip {
				onSkip()
			}
		}
		return nil
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan int, n)
	for i := 0; i < n; i++ {
		jobs <- i
	}
	close(jobs)

	var errMu sync.Mutex
	var firstErr error
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if runCtx.Err() != nil {
					return
				}
				s := &slots[i]
				p, err := doc.Page(s.idx)
				if err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("ocrpdf: page %d: %w", s.idx, err)
						cancel()
					}
					errMu.Unlock()
					return
				}
				s.p = p
				skip, err := alreadyDone(runCtx, doc, p)
				if err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("ocrpdf: page %d: %w", s.idx, err)
						cancel()
					}
					errMu.Unlock()
					return
				}
				s.skipped = skip
				if skip {
					onSkip()
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

func processPage(
	ctx context.Context,
	doc *pdf.Document,
	p *pdf.Page,
	idx int,
	pool ocr.Backend,
	customRecognize func(context.Context, *image.RGBA, []string) ([]ocr.Line, error),
	customMu *sync.Mutex,
	ocrOpt ocr.Options,
	dpi int,
	explicitDPI bool,
	maxSide int,
	maxPixels int,
) ([]zotero.OCRWord, error) {
	scanInfo, isScan := inspectScannedPage(doc, p)

	// Fast path: single upright JPEG/JP2 scan page -> pass raw compressed stream
	// bytes directly to native OCR without Go decoding or software resampling.
	if customRecognize == nil && pool != nil && isScan && scanInfo.directOK &&
		scanInfo.imgW <= maxSide && scanInfo.imgH <= maxSide &&
		int64(scanInfo.imgW)*int64(scanInfo.imgH) <= int64(maxPixels)*2 {
		if raw, imgFilter, ok := extractDirectImageData(ctx, doc, scanInfo); ok {
			// Guard against decompression bombs where PDF Width/Height lies about
			// the real compressed JPEG dimensions (P1-3).
			boundsOK := true
			if imgFilter == "DCTDecode" {
				rw, rh, herr := ocr.CheckEncodedImageBounds(raw, int64(maxPixels)*2)
				if herr != nil || rw != scanInfo.imgW || rh != scanInfo.imgH || rw > maxSide || rh > maxSide {
					boundsOK = false
				}
			}
			if boundsOK {
				lines, err := pool.RecognizeEncoded(ctx, raw, scanInfo.imgW, scanInfo.imgH, ocrOpt)
				if err == nil {
					return linesToOCRWords(lines, imageToPDFMatrix(scanInfo)), nil
				}
				if ctx.Err() != nil {
					return nil, fmt.Errorf("ocrpdf: page %d: %w", idx, ctx.Err())
				}
			}
			// Fall back to bounded rendering if header check or direct decode fails.
		}
	}

	w, h := p.Size()
	scale := float64(dpi) / 72
	// For single-image scanned pages when DPI wasn't explicitly forced, avoid
	// wasting time and memory upsampling beyond the scan's native pixels.
	if !explicitDPI && isScan && scanInfo.nativeScale > 0 && scanInfo.nativeScale < scale {
		scale = math.Max(scanInfo.nativeScale, 1.0)
	}
	if m := math.Max(w, h); m*scale > float64(maxSide) {
		scale = float64(maxSide) / m
	}
	if maxPixels > 0 && w*h*scale*scale > float64(maxPixels) {
		scale = math.Sqrt(float64(maxPixels) / (w * h))
	}
	iw := int(math.Ceil(w * scale))
	ih := int(math.Ceil(h * scale))
	if iw <= 0 || ih <= 0 {
		return nil, nil
	}

	img, bp := borrowRGBA(iw, ih)
	defer releaseRGBA(bp)

	// p.Render with Transparent=false already fills the canvas white.
	if err := p.Render(ctx, img, pdf.RenderOptions{Scale: scale, SkipMarkup: true}); err != nil {
		return nil, fmt.Errorf("ocrpdf: page %d: %w", idx, err)
	}

	var lines []ocr.Line
	var err error
	if customRecognize != nil {
		customMu.Lock()
		lines, err = customRecognize(ctx, img, ocrOpt.Languages)
		customMu.Unlock()
	} else {
		lines, err = pool.Recognize(ctx, img, ocrOpt)
	}
	if err != nil {
		return nil, fmt.Errorf("ocrpdf: page %d: %w", idx, err)
	}

	m, ok := p.Transform(0).Mul(geom.Scale(scale, scale)).Invert()
	if !ok {
		return nil, nil
	}
	return linesToOCRWords(lines, m), nil
}

func linesToOCRWords(lines []ocr.Line, m geom.Matrix) []zotero.OCRWord {
	var words []zotero.OCRWord
	for _, line := range lines {
		ws := line.Words
		if len(ws) == 0 {
			ws = []ocr.Word{{Text: line.Text, Bounds: line.Bounds}}
		}
		lb := line.Bounds
		var hs []int
		minMidY, maxMidY := math.MaxInt, math.MinInt
		for _, word := range ws {
			if word.Text == "" || word.Bounds.Empty() {
				continue
			}
			if lb.Empty() {
				lb = word.Bounds
			} else if line.Bounds.Empty() {
				lb = lb.Union(word.Bounds)
			}
			midY := (word.Bounds.Min.Y + word.Bounds.Max.Y) / 2
			if midY < minMidY {
				minMidY = midY
			}
			if midY > maxMidY {
				maxMidY = midY
			}
			hs = append(hs, word.Bounds.Dy())
		}
		useLineY := false
		uniformH := 0
		if len(hs) > 1 && lb.Dx() > lb.Dy() && lb.Dy() > 0 {
			lineH := lb.Dy()
			if maxMidY-minMidY <= max(lineH/2, 4) {
				useLineY = true
			} else {
				slices.Sort(hs)
				uniformH = min(max(hs[(len(hs)*3)/4], 1), lineH)
			}
		}
		for _, word := range ws {
			if word.Text == "" || word.Bounds.Empty() {
				continue
			}
			y0, y1 := float64(word.Bounds.Min.Y), float64(word.Bounds.Max.Y)
			if useLineY {
				y0, y1 = float64(lb.Min.Y), float64(lb.Max.Y)
			} else if uniformH > 0 {
				mid := float64(word.Bounds.Min.Y+word.Bounds.Max.Y) / 2
				y0, y1 = mid-float64(uniformH)/2, mid+float64(uniformH)/2
			}
			r := m.TransformRect(geom.Rect{
				X0: float64(word.Bounds.Min.X),
				Y0: y0,
				X1: float64(word.Bounds.Max.X),
				Y1: y1,
			})
			words = append(words, zotero.OCRWord{Text: word.Text, Rect: [4]float64{r.X0, r.Y0, r.X1, r.Y1}})
		}
	}
	return words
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
