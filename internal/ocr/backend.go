package ocr

import (
	"context"
	"image"
	"sync"
)

const (
	EngineAuto   = "auto"
	EngineSystem = "system"
	EngineONNX   = "onnx"
)

// Backend is the unified OCR execution pool implemented by both native OS
// engines (*Pool) and the optional purego ONNX Runtime subprocess backend.
type Backend interface {
	Workers() int
	Recognize(ctx context.Context, img *image.RGBA, opt Options) ([]Line, error)
	RecognizeEncoded(ctx context.Context, data []byte, imgW, imgH int, opt Options) ([]Line, error)
	Close() error
}

// ONNXBackendFactory creates an ONNX Runtime subprocess backend for the given
// model root directory and requested languages.
type ONNXBackendFactory func(modelRoot string, languages []string, opt PoolOptions) (Backend, error)

var (
	onnxMu        sync.RWMutex
	onnxFactory   ONNXBackendFactory
	onnxAvailable func(modelRoot string) bool
)

// RegisterONNXBackend registers the optional ONNX Runtime backend (wired by
// main/cli/app) without creating a circular dependency on internal/ocr/onnx.
func RegisterONNXBackend(avail func(modelRoot string) bool, factory ONNXBackendFactory) {
	onnxMu.Lock()
	onnxAvailable = avail
	onnxFactory = factory
	onnxMu.Unlock()
}

// ONNXAvailable reports whether a verified local ONNX model + runtime is ready
// under modelRoot.
func ONNXAvailable(modelRoot string) bool {
	onnxMu.RLock()
	fn := onnxAvailable
	onnxMu.RUnlock()
	if fn == nil {
		return false
	}
	return fn(modelRoot)
}

// OpenBackend selects and opens an OCR backend according to engine ("auto",
// "system", or "onnx"), platform availability, and configured local models.
func OpenBackend(engine, modelRoot string, languages []string, opt PoolOptions) (Backend, error) {
	onnxMu.RLock()
	factory := onnxFactory
	onnxMu.RUnlock()

	switch engine {
	case EngineONNX:
		if factory == nil {
			return nil, ErrUnavailable
		}
		return factory(modelRoot, languages, opt)
	case EngineSystem:
		return NewPool(opt)
	default: // "auto" or ""
		// On platforms with a native OS OCR engine (macOS Vision / Windows WinRT),
		// prefer the native engine by default (ADR-0006 Section 4.3). On Linux
		// where Available() is false, seamlessly fall back to the local ONNX backend.
		if Available() {
			return NewPool(opt)
		}
		if factory != nil && modelRoot != "" {
			if b, err := factory(modelRoot, languages, opt); err == nil {
				return b, nil
			}
		}
		return nil, ErrUnavailable
	}
}
