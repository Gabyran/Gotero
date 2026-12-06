package pdf2zh

import (
	"context"
	"image"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"gotero/internal/pdf"
)

// DetectPageLayouts returns DocLayout-YOLO regions for the requested 0-based
// page indices, reusing the persistent disk cache under <datadir>/cache/pdf2zh/cache.json.
//
// When all requested pages are already cached, it returns immediately without
// spawning an ONNX worker. When uncached pages remain and DocLayout-YOLO ONNX
// is active, it renders only the missing pages, runs the isolated worker
// subprocess, and persists the detections for both immersive bilingual reading
// and full-PDF export.
//
// If DocLayout-YOLO ONNX is not active and no cached boxes exist, it returns
// (nil, false, nil) with zero overhead.
func DetectPageLayouts(ctx context.Context, dataDir, pdfPath string, pageIndices []int) (map[int][]LayoutBox, bool, error) {
	if len(pageIndices) == 0 || strings.TrimSpace(pdfPath) == "" || strings.TrimSpace(dataDir) == "" {
		return nil, false, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}

	cache := openDiskCache(dataDir)
	defer cache.Save()

	out := make(map[int][]LayoutBox, len(pageIndices))
	var missing []int
	anyHit := false
	for _, pi := range pageIndices {
		ck := layoutCacheKey(pdfPath, pi)
		if ck != "" {
			if boxes, ok := cache.GetLayout(ck); ok {
				out[pi] = boxes
				anyHit = true
				continue
			}
		}
		missing = append(missing, pi)
	}
	if len(missing) == 0 {
		return out, anyHit, nil
	}

	st := NewEnvManager(dataDir).Status()
	if !st.ONNXActive {
		if anyHit {
			return out, true, nil
		}
		return nil, false, nil
	}

	// Overlap worker startup with PDF open + page rasterization.
	workerCh := make(chan *WorkerLayoutDetector, 1)
	go func() {
		wd, err := NewWorkerLayoutDetector(st.RuntimePath, st.LayoutModelPath)
		if err != nil {
			workerCh <- nil
			return
		}
		workerCh <- wd
	}()

	doc, err := pdf.OpenFile(pdfPath, pdf.Options{})
	if err != nil {
		go func() {
			if wd := <-workerCh; wd != nil {
				wd.Close()
			}
		}()
		return out, anyHit, err
	}
	defer doc.Close()

	type item struct {
		pageIdx int
		img     *image.RGBA
		w, h    float64
	}
	items := make([]item, len(missing))
	workers := runtime.NumCPU()
	if workers > 6 {
		workers = 6
	}
	if workers > len(missing) {
		workers = len(missing)
	}
	if workers < 1 {
		workers = 1
	}

	var next atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= len(missing) || ctx.Err() != nil {
					return
				}
				pi := missing[i]
				p, err := doc.Page(pi)
				if err != nil {
					continue
				}
				pw, ph := p.Size()
				img := renderPageForDocLayout(ctx, p, pw, ph)
				if img != nil {
					items[i] = item{pageIdx: pi, img: img, w: pw, h: ph}
				}
			}
		}()
	}
	wg.Wait()

	wd := <-workerCh
	if wd == nil {
		return out, anyHit, nil
	}
	defer wd.Close()

	if err := ctx.Err(); err != nil {
		return out, anyHit, err
	}

	var (
		imgs         []*image.RGBA
		pws, phs     []float64
		batchIndices []int
	)
	for _, it := range items {
		if it.img == nil {
			continue
		}
		imgs = append(imgs, it.img)
		pws = append(pws, it.w)
		phs = append(phs, it.h)
		batchIndices = append(batchIndices, it.pageIdx)
	}
	if len(imgs) == 0 {
		return out, anyHit, nil
	}

	batchBoxes, err := wd.DetectBatch(imgs, pws, phs)
	if err != nil {
		return out, anyHit, err
	}
	for i, pi := range batchIndices {
		if i < len(batchBoxes) {
			out[pi] = batchBoxes[i]
			if ck := layoutCacheKey(pdfPath, pi); ck != "" {
				cache.PutLayout(ck, batchBoxes[i])
			}
		}
	}
	return out, true, nil
}
