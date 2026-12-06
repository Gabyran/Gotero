package pdf2zh

import (
	"errors"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"runtime"
	"sync"

	"gotero/internal/ocr/modelmgr"
	"gotero/internal/ocr/onnx"
	"gotero/internal/pdf/geom"
)

const (
	// PackDocLayoutYOLO is the compiled-in trusted model pack ID for BabelDOC's
	// DocLayout-YOLO DocStructBench ONNX layout & formula detector.
	PackDocLayoutYOLO = "doclayout-yolo-docstructbench"

	docLayoutFileName = "doclayout_yolo_docstructbench_imgsz1024.onnx"
	docLayoutBytes    = 75324598
	docLayoutSHA256   = "fece9af02f618b603ff7921ccec6861d13e7e1f9830e091dfb7e8ad9311e5b21"

	docLayoutImgSize   = 1024
	docLayoutConfMin   = 0.25
	docLayoutPadColor  = 114.0 / 255.0
)

// DocLayoutClass matches the 10-class DocLayout-YOLO-DocStructBench taxonomy
// used by BabelDOC / PDFMathTranslate.
type DocLayoutClass int

const (
	ClassTitle          DocLayoutClass = 0
	ClassPlainText      DocLayoutClass = 1
	ClassAbandon        DocLayoutClass = 2 // headers, footers, page numbers
	ClassFigure         DocLayoutClass = 3
	ClassFigureCaption  DocLayoutClass = 4
	ClassTable          DocLayoutClass = 5
	ClassTableCaption   DocLayoutClass = 6
	ClassTableFootnote  DocLayoutClass = 7
	ClassIsolateFormula DocLayoutClass = 8
	ClassFormulaCaption DocLayoutClass = 9
)

func (c DocLayoutClass) Name() string {
	switch c {
	case ClassTitle:
		return "title"
	case ClassPlainText:
		return "plain text"
	case ClassAbandon:
		return "abandon"
	case ClassFigure:
		return "figure"
	case ClassFigureCaption:
		return "figure_caption"
	case ClassTable:
		return "table"
	case ClassTableCaption:
		return "table_caption"
	case ClassTableFootnote:
		return "table_footnote"
	case ClassIsolateFormula:
		return "isolate_formula"
	case ClassFormulaCaption:
		return "formula_caption"
	default:
		return "unknown"
	}
}

// Protected reports whether text inside this detected layout region must be
// left untouched (never overwritten) during translation.
func (c DocLayoutClass) Protected(translateTables bool) bool {
	switch c {
	case ClassAbandon, ClassFigure, ClassIsolateFormula, ClassFormulaCaption:
		return true
	case ClassTable:
		return !translateTables
	default:
		return false
	}
}

// LayoutBox is a single detected document region in visual PDF page coordinates.
type LayoutBox struct {
	Bounds geom.Rect
	Conf   float32
	Class  DocLayoutClass
}

// DocLayoutPacks returns the compiled-in trusted manifest for DocLayout-YOLO ONNX.
// Hashes are baked into the signed Gotero binary per ADR-0007 / ADR-0009.
func DocLayoutPacks() []modelmgr.Pack {
	return []modelmgr.Pack{
		{
			ID:              PackDocLayoutYOLO,
			Version:         "1.0.0",
			Kind:            modelmgr.KindModel,
			License:         "AGPL-3.0",
			RequiresRuntime: "onnxruntime>=1.20",
			Description:     "DocLayout-YOLO DocStructBench（BabelDOC 同款 10 类版面与数学公式识别模型，71.8 MB）",
			Files: []modelmgr.FileSpec{
				{
					Path:   docLayoutFileName,
					Bytes:  docLayoutBytes,
					SHA256: docLayoutSHA256,
					URLs: []string{
						"https://www.modelscope.cn/models/AI-ModelScope/DocLayout-YOLO-DocStructBench-onnx/resolve/master/doclayout_yolo_docstructbench_imgsz1024.onnx",
						"https://hf-mirror.com/wybxc/DocLayout-YOLO-DocStructBench-onnx/resolve/main/doclayout_yolo_docstructbench_imgsz1024.onnx?download=true",
						"https://huggingface.co/wybxc/DocLayout-YOLO-DocStructBench-onnx/resolve/main/doclayout_yolo_docstructbench_imgsz1024.onnx?download=true",
					},
				},
			},
		},
	}
}

// DefaultLayoutModelRoot returns <datadir>/models/pdf2zh for storing DocLayout-YOLO.
func DefaultLayoutModelRoot(dataDir string) string {
	if dataDir != "" {
		return filepath.Join(filepath.Clean(dataDir), "models", "pdf2zh")
	}
	return filepath.Join(filepath.Dir(modelmgr.DefaultRoot("")), "pdf2zh")
}

// LayoutDetector detects academic page layout regions from a rendered page RGBA image.
type LayoutDetector interface {
	Detect(img *image.RGBA, pageW, pageH float64) ([]LayoutBox, error)
	Close()
}

// DocLayoutEngine runs DocLayout-YOLO ONNX inference in pure Go via Gotero's
// existing purego ONNX Runtime wrapper (zero CGO, zero Python).
type DocLayoutEngine struct {
	rt        *onnx.Runtime
	sess      *onnx.Session
	closeOnce sync.Once
}

// OpenDocLayoutEngine loads the verified ONNX Runtime shared library and
// DocLayout-YOLO model into an inference session.
func OpenDocLayoutEngine(runtimePath, modelPath string, threads int) (*DocLayoutEngine, error) {
	if runtimePath == "" || modelPath == "" {
		return nil, errors.New("pdf2zh: runtime and doclayout model paths are required")
	}
	if threads <= 0 {
		threads = runtime.NumCPU() / 2
		if threads < 2 {
			threads = 2
		}
		if threads > 4 {
			threads = 4
		}
	}
	rt, err := onnx.OpenRuntime(runtimePath)
	if err != nil {
		return nil, fmt.Errorf("pdf2zh: load onnx runtime: %w", err)
	}
	sess, err := rt.NewSessionFromFileOptions(modelPath, threads, false)
	if err != nil {
		rt.Close()
		return nil, fmt.Errorf("pdf2zh: load doclayout onnx model: %w", err)
	}
	return &DocLayoutEngine{rt: rt, sess: sess}, nil
}

func (e *DocLayoutEngine) Close() {
	if e == nil {
		return
	}
	e.closeOnce.Do(func() {
		if e.sess != nil {
			e.sess.Close()
		}
		if e.rt != nil {
			e.rt.Close()
		}
	})
}

// DetectBatch runs DocLayout-YOLO across multiple page images concurrently using
// thread-safe OrtSession.Run calls inside a single shared model instance.
func (e *DocLayoutEngine) DetectBatch(imgs []*image.RGBA, pageWs, pageHs []float64) ([][]LayoutBox, error) {
	n := len(imgs)
	if n == 0 {
		return nil, nil
	}
	if n == 1 {
		b, err := e.Detect(imgs[0], pageWs[0], pageHs[0])
		if err != nil {
			return nil, err
		}
		return [][]LayoutBox{b}, nil
	}
	out := make([][]LayoutBox, n)
	workers := 2
	if runtime.NumCPU() >= 8 {
		workers = 4
	}
	if workers > n {
		workers = n
	}
	var (
		mu       sync.Mutex
		nextIdx  int
		firstErr error
		wg       sync.WaitGroup
	)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				idx := nextIdx
				nextIdx++
				failed := firstErr != nil
				mu.Unlock()
				if idx >= n || failed {
					return
				}
				boxes, err := e.Detect(imgs[idx], pageWs[idx], pageHs[idx])
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					return
				}
				out[idx] = boxes
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}
// PDF page visual coordinates [0, pageW] x [0, pageH].
func (e *DocLayoutEngine) Detect(img *image.RGBA, pageW, pageH float64) ([]LayoutBox, error) {
	if e == nil || e.sess == nil || img == nil {
		return nil, errors.New("pdf2zh: invalid doclayout engine or image")
	}
	b := img.Bounds()
	origW, origH := b.Dx(), b.Dy()
	if origW <= 0 || origH <= 0 || pageW <= 0 || pageH <= 0 {
		return nil, nil
	}

	input, gain, padX, padY := preprocessDocLayout(img, docLayoutImgSize)
	out, outShape, err := e.sess.RunFloat32(input, []int64{1, 3, docLayoutImgSize, docLayoutImgSize})
	if err != nil {
		return nil, fmt.Errorf("pdf2zh: doclayout inference: %w", err)
	}
	return decodeDocLayoutOutput(out, outShape, origW, origH, pageW, pageH, gain, padX, padY, docLayoutConfMin), nil
}

// preprocessDocLayout performs bilinear letterbox resize + center padding with
// RGB(114, 114, 114) into NCHW float32 [1, 3, target, target] normalized to [0, 1],
// matching BabelDOC's OnnxModel.resize_and_pad_image exactly.
func preprocessDocLayout(img *image.RGBA, target int) (tensor []float32, gain, padX, padY float64) {
	b := img.Bounds()
	origW, origH := b.Dx(), b.Dy()
	gain = math.Min(float64(target)/float64(origW), float64(target)/float64(origH))
	newW := int(math.Round(float64(origW) * gain))
	newH := int(math.Round(float64(origH) * gain))
	if newW < 1 {
		newW = 1
	}
	if newH < 1 {
		newH = 1
	}
	if newW > target {
		newW = target
	}
	if newH > target {
		newH = target
	}
	left := (target - newW) / 2
	top := (target - newH) / 2
	padX = float64(left)
	padY = float64(top)

	plane := target * target
	tensor = make([]float32, 3*plane)
	for i := range tensor {
		tensor[i] = docLayoutPadColor
	}

	scaleX := float64(origW) / float64(newW)
	scaleY := float64(origH) / float64(newH)
	inv255 := float32(1.0 / 255.0)

	for dy := 0; dy < newH; dy++ {
		sy := (float64(dy)+0.5)*scaleY - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y0 >= origH-1 {
			y0 = origH - 1
			y1 = origH - 1
		}
		fy := float32(sy - float64(y0))
		wy0 := 1 - fy
		row0 := (y0 + b.Min.Y - img.Rect.Min.Y) * img.Stride
		row1 := (y1 + b.Min.Y - img.Rect.Min.Y) * img.Stride
		dstRow := (top + dy) * target

		for dx := 0; dx < newW; dx++ {
			sx := (float64(dx)+0.5)*scaleX - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(sx)
			x1 := x0 + 1
			if x0 >= origW-1 {
				x0 = origW - 1
				x1 = origW - 1
			}
			fx := float32(sx - float64(x0))
			wx0 := 1 - fx

			off00 := row0 + (x0+b.Min.X-img.Rect.Min.X)*4
			off01 := row0 + (x1+b.Min.X-img.Rect.Min.X)*4
			off10 := row1 + (x0+b.Min.X-img.Rect.Min.X)*4
			off11 := row1 + (x1+b.Min.X-img.Rect.Min.X)*4

			w00 := wx0 * wy0
			w01 := fx * wy0
			w10 := wx0 * fy
			w11 := fx * fy

			r := (float32(img.Pix[off00])*w00 + float32(img.Pix[off01])*w01 + float32(img.Pix[off10])*w10 + float32(img.Pix[off11])*w11) * inv255
			g := (float32(img.Pix[off00+1])*w00 + float32(img.Pix[off01+1])*w01 + float32(img.Pix[off10+1])*w10 + float32(img.Pix[off11+1])*w11) * inv255
			bl := (float32(img.Pix[off00+2])*w00 + float32(img.Pix[off01+2])*w01 + float32(img.Pix[off10+2])*w10 + float32(img.Pix[off11+2])*w11) * inv255

			idx := dstRow + left + dx
			tensor[idx] = r
			tensor[plane+idx] = g
			tensor[2*plane+idx] = bl
		}
	}
	return tensor, gain, padX, padY
}

// decodeDocLayoutOutput parses YOLOv10 output tensor [1, N, 6] (x1, y1, x2, y2, conf, class_id)
// into visual PDF page coordinates [0, pageW] x [0, pageH].
func decodeDocLayoutOutput(out []float32, shape []int64, origW, origH int, pageW, pageH, gain, padX, padY float64, confMin float32) []LayoutBox {
	if len(out) < 6 || gain <= 0 || origW <= 0 || origH <= 0 {
		return nil
	}
	n := len(out) / 6
	if len(shape) == 3 && shape[2] == 6 && int(shape[1]) <= n {
		n = int(shape[1])
	}
	pxToPtX := pageW / float64(origW)
	pxToPtY := pageH / float64(origH)

	var boxes []LayoutBox
	for i := 0; i < n; i++ {
		off := i * 6
		conf := out[off+4]
		if conf < confMin {
			continue
		}
		x0 := ((float64(out[off+0]) - padX) / gain) * pxToPtX
		y0 := ((float64(out[off+1]) - padY) / gain) * pxToPtY
		x1 := ((float64(out[off+2]) - padX) / gain) * pxToPtX
		y1 := ((float64(out[off+3]) - padY) / gain) * pxToPtY

		x0 = math.Max(0, math.Min(pageW, x0))
		y0 = math.Max(0, math.Min(pageH, y0))
		x1 = math.Max(0, math.Min(pageW, x1))
		y1 = math.Max(0, math.Min(pageH, y1))
		if x1-x0 < 2 || y1-y0 < 2 {
			continue
		}
		cls := DocLayoutClass(int(math.Round(float64(out[off+5]))))
		boxes = append(boxes, LayoutBox{
			Bounds: geom.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1},
			Conf:   conf,
			Class:  cls,
		})
	}
	return boxes
}

// applyDocLayoutGuidance refines extracted blocks using DocLayout-YOLO detections:
// any block whose area significantly overlaps a protected DocLayout region
// (isolate_formula, formula_caption, figure, abandon, or table) is marked Protected.
func applyDocLayoutGuidance(blocks []layoutBlock, boxes []LayoutBox, translateTables bool) {
	if len(blocks) == 0 || len(boxes) == 0 {
		return
	}
	for i := range blocks {
		b := &blocks[i]
		bArea := b.Bounds.Width() * b.Bounds.Height()
		if bArea <= 0 {
			continue
		}
		var bestCls DocLayoutClass = -1
		bestOverlap := 0.0
		for _, lb := range boxes {
			inter := b.Bounds.Intersect(lb.Bounds)
			if inter.Empty() {
				continue
			}
			ratio := (inter.Width() * inter.Height()) / bArea
			if ratio > bestOverlap {
				bestOverlap = ratio
				bestCls = lb.Class
			}
		}
		if bestCls < 0 || bestOverlap < 0.35 {
			continue
		}
		if bestCls.Protected(translateTables) {
			b.Protected = true
			b.ProtectWhy = "doclayout:" + bestCls.Name()
		} else if bestCls == ClassTitle {
			b.IsHeading = true
		}
	}
}
