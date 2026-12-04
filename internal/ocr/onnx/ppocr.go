package onnx

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"runtime"
	"sort"
	"sync"

	"gotero/internal/ocr"
)

const (
	defaultMaxDetSide = 1280
	defaultRecHeight  = 48
	defaultRecBatch   = 16
	maxRecWidth       = 2048
	recWidthBucket    = 64

	defaultDetThresh   float32 = 0.3
	defaultBoxThresh   float32 = 0.5
	defaultUnclipRatio float32 = 1.6
)

type EngineOptions struct {
	RuntimePath string
	DetPath     string
	RecPath     string
	DictPath    string
	Threads     int
	MaxDetSide  int
}

// Engine runs PP-OCRv4/v5 detection + width-bucketed batched recognition in pure
// Go on top of dynamically loaded ONNX Runtime (via purego, zero CGO).
type Engine struct {
	rt         *Runtime
	det        *Session
	rec        *Session
	vocab      []string
	maxDetSide int
	closeOnce  sync.Once
}

func OpenEngine(opt EngineOptions) (*Engine, error) {
	if opt.RuntimePath == "" || opt.DetPath == "" || opt.RecPath == "" {
		return nil, errors.New("onnx: runtime, det, and rec paths are required")
	}
	threads := opt.Threads
	if threads <= 0 {
		threads = runtime.NumCPU()
		if threads > 4 {
			threads = 4
		}
	}
	rt, err := OpenRuntime(opt.RuntimePath)
	if err != nil {
		return nil, err
	}
	det, err := rt.NewSessionFromFile(opt.DetPath, threads)
	if err != nil {
		rt.Close()
		return nil, fmt.Errorf("onnx: load det model: %w", err)
	}
	rec, err := rt.NewSessionFromFile(opt.RecPath, threads)
	if err != nil {
		det.Close()
		rt.Close()
		return nil, fmt.Errorf("onnx: load rec model: %w", err)
	}
	vocab, err := loadVocab(opt.DictPath, rec)
	if err != nil {
		rec.Close()
		det.Close()
		rt.Close()
		return nil, fmt.Errorf("onnx: load vocab: %w", err)
	}
	if len(vocab) <= 1 {
		rec.Close()
		det.Close()
		rt.Close()
		return nil, errors.New("onnx: recognition model has no character dictionary (provide dict.txt or RapidOCR model with embedded character metadata)")
	}
	maxDet := opt.MaxDetSide
	if maxDet <= 0 {
		maxDet = defaultMaxDetSide
	}
	return &Engine{
		rt:         rt,
		det:        det,
		rec:        rec,
		vocab:      vocab,
		maxDetSide: maxDet,
	}, nil
}

func (e *Engine) Close() {
	e.closeOnce.Do(func() {
		if e.rec != nil {
			e.rec.Close()
		}
		if e.det != nil {
			e.det.Close()
		}
		if e.rt != nil {
			e.rt.Close()
		}
	})
}

func (e *Engine) Recognize(ctx context.Context, img *image.RGBA) ([]ocr.Line, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if img == nil || img.Rect.Empty() {
		return nil, errors.New("onnx: empty image")
	}

	origW, origH := img.Rect.Dx(), img.Rect.Dy()
	detIn, detW, detH := preprocessDet(img, e.maxDetSide)
	prob, outShape, err := e.det.RunFloat32(detIn, []int64{1, 3, int64(detH), int64(detW)})
	if err != nil {
		return nil, fmt.Errorf("onnx: det inference: %w", err)
	}
	if len(outShape) == 4 {
		detH, detW = int(outShape[2]), int(outShape[3])
	}

	boxes := extractTextBoxes(prob, detW, detH, origW, origH, defaultDetThresh, defaultBoxThresh, defaultUnclipRatio)
	if len(boxes) == 0 {
		return nil, nil
	}

	// Prepare crops and group by quantized width bucket so each batch has
	// minimal right-padding and avoids unbounded arena growth.
	type recItem struct {
		origIdx int
		box     image.Rectangle
		actualW int
		bucketW int
	}
	buckets := map[int][]recItem{}
	var bucketKeys []int
	for i, b := range boxes {
		aw := int(math.Ceil(float64(b.Dx()) * float64(defaultRecHeight) / float64(max(b.Dy(), 1))))
		if aw < 8 {
			aw = 8
		}
		if aw > maxRecWidth {
			aw = maxRecWidth
		}
		bw := ((aw + recWidthBucket - 1) / recWidthBucket) * recWidthBucket
		if bw > maxRecWidth {
			bw = maxRecWidth
		}
		if _, ok := buckets[bw]; !ok {
			bucketKeys = append(bucketKeys, bw)
		}
		buckets[bw] = append(buckets[bw], recItem{
			origIdx: i,
			box:     b,
			actualW: aw,
			bucketW: bw,
		})
	}
	sort.Ints(bucketKeys)

	linesByIdx := make([]ocr.Line, len(boxes))
	validIdx := make([]bool, len(boxes))

	for _, bw := range bucketKeys {
		items := buckets[bw]
		for start := 0; start < len(items); start += defaultRecBatch {
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			end := start + defaultRecBatch
			if end > len(items) {
				end = len(items)
			}
			batch := items[start:end]
			bs := len(batch)

			planeSize := defaultRecHeight * bw
			recIn := make([]float32, bs*3*planeSize)
			for bi, it := range batch {
				fillRecCrop(recIn[bi*3*planeSize:(bi+1)*3*planeSize], img, it.box.Add(img.Rect.Min), it.actualW, bw, defaultRecHeight)
			}

			logits, recShape, err := e.rec.RunFloat32(recIn, []int64{int64(bs), 3, defaultRecHeight, int64(bw)})
			if err != nil {
				return nil, fmt.Errorf("onnx: rec inference: %w", err)
			}
			if len(recShape) != 3 {
				return nil, fmt.Errorf("onnx: unexpected rec output shape %v", recShape)
			}
			steps := int(recShape[1])
			classes := int(recShape[2])
			if classes != len(e.vocab) && classes != len(e.vocab)-1 {
				return nil, fmt.Errorf("onnx: vocab size (%d) does not match model output classes (%d)", len(e.vocab), classes)
			}
			stride := steps * classes

			for bi, it := range batch {
				ratio := float64(it.actualW) / float64(bw)
				line, ok := decodeCTCLine(logits[bi*stride:(bi+1)*stride], steps, classes, e.vocab, it.box.Add(img.Rect.Min), ratio)
				if ok {
					linesByIdx[it.origIdx] = line
					validIdx[it.origIdx] = true
				}
			}
		}
	}

	out := make([]ocr.Line, 0, len(boxes))
	for i := range boxes {
		if validIdx[i] {
			out = append(out, linesByIdx[i])
		}
	}
	return out, nil
}

// preprocessDet resizes img so its long side <= maxSide, rounds both sides to
// multiples of 32, and normalizes BGR channels with ImageNet mean/std in NCHW.
func preprocessDet(img *image.RGBA, maxSide int) ([]float32, int, int) {
	src := img.Rect
	sw, sh := src.Dx(), src.Dy()
	ratio := 1.0
	if m := max(sw, sh); m > maxSide {
		ratio = float64(maxSide) / float64(m)
	}
	dw := int(math.Round(float64(sw)*ratio/32.0)) * 32
	dh := int(math.Round(float64(sh)*ratio/32.0)) * 32
	if dw < 32 {
		dw = 32
	}
	if dh < 32 {
		dh = 32
	}

	plane := dw * dh
	out := make([]float32, 3*plane)
	const (
		mean0, std0 = 0.485, 0.229
		mean1, std1 = 0.456, 0.224
		mean2, std2 = 0.406, 0.225
	)
	inv255 := float32(1.0 / 255.0)
	fx := float64(sw) / float64(dw)
	fy := float64(sh) / float64(dh)

	for y := 0; y < dh; y++ {
		sy := (float64(y)+0.5)*fy - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		if y0 >= sh {
			y0 = sh - 1
		}
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		wy := float32(sy - float64(y0))
		wy0 := 1 - wy

		row0 := img.Pix[img.PixOffset(src.Min.X, src.Min.Y+y0):]
		row1 := img.Pix[img.PixOffset(src.Min.X, src.Min.Y+y1):]
		dstOff := y * dw

		for x := 0; x < dw; x++ {
			sx := (float64(x)+0.5)*fx - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(sx)
			if x0 >= sw {
				x0 = sw - 1
			}
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			wx := float32(sx - float64(x0))
			wx0 := 1 - wx

			i00, i01 := x0*4, x1*4
			w00, w01 := wx0*wy0, wx*wy0
			w10, w11 := wx0*wy, wx*wy

			r := float32(row0[i00])*w00 + float32(row0[i01])*w01 + float32(row1[i00])*w10 + float32(row1[i01])*w11
			g := float32(row0[i00+1])*w00 + float32(row0[i01+1])*w01 + float32(row1[i00+1])*w10 + float32(row1[i01+1])*w11
			b := float32(row0[i00+2])*w00 + float32(row0[i01+2])*w01 + float32(row1[i00+2])*w10 + float32(row1[i01+2])*w11

			idx := dstOff + x
			// PP-OCR models are trained on OpenCV BGR channel ordering.
			out[idx] = (b*inv255 - mean0) / std0
			out[plane+idx] = (g*inv255 - mean1) / std1
			out[2*plane+idx] = (r*inv255 - mean2) / std2
		}
	}
	return out, dw, dh
}

// fillRecCrop bilinearly resizes box from img into (actualW x dstH) inside a
// zero-padded [3 x dstH x bucketW] BGR float32 tensor normalized to [-1, 1].
func fillRecCrop(dst []float32, img *image.RGBA, box image.Rectangle, actualW, bucketW, dstH int) {
	box = box.Intersect(img.Rect)
	if box.Empty() || actualW <= 0 || dstH <= 0 {
		return
	}
	sw, sh := box.Dx(), box.Dy()
	plane := dstH * bucketW
	fx := float64(sw) / float64(actualW)
	fy := float64(sh) / float64(dstH)
	scale := float32(2.0 / 255.0)

	for y := 0; y < dstH; y++ {
		sy := (float64(y)+0.5)*fy - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		if y0 >= sh {
			y0 = sh - 1
		}
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		wy := float32(sy - float64(y0))
		wy0 := 1 - wy

		row0 := img.Pix[img.PixOffset(box.Min.X, box.Min.Y+y0):]
		row1 := img.Pix[img.PixOffset(box.Min.X, box.Min.Y+y1):]
		dstOff := y * bucketW

		for x := 0; x < actualW; x++ {
			sx := (float64(x)+0.5)*fx - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(sx)
			if x0 >= sw {
				x0 = sw - 1
			}
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			wx := float32(sx - float64(x0))
			wx0 := 1 - wx

			i00, i01 := x0*4, x1*4
			w00, w01 := wx0*wy0, wx*wy0
			w10, w11 := wx0*wy, wx*wy

			r := float32(row0[i00])*w00 + float32(row0[i01])*w01 + float32(row1[i00])*w10 + float32(row1[i01])*w11
			g := float32(row0[i00+1])*w00 + float32(row0[i01+1])*w01 + float32(row1[i00+1])*w10 + float32(row1[i01+1])*w11
			b := float32(row0[i00+2])*w00 + float32(row0[i01+2])*w01 + float32(row1[i00+2])*w10 + float32(row1[i01+2])*w11

			idx := dstOff + x
			dst[idx] = b*scale - 1.0
			dst[plane+idx] = g*scale - 1.0
			dst[2*plane+idx] = r*scale - 1.0
		}
	}
}
