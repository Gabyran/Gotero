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

type Backend interface {
	Workers() int
	Recognize(ctx context.Context, img *image.RGBA, opt Options) ([]Line, error)
	RecognizeEncoded(ctx context.Context, data []byte, imgW, imgH int, opt Options) ([]Line, error)
	Close() error
}

type ONNXBackendFactory func(modelRoot string, languages []string, opt PoolOptions) (Backend, error)

var (
	onnxMu        sync.RWMutex
	onnxFactory   ONNXBackendFactory
	onnxAvailable func(modelRoot string) bool
)

func RegisterONNXBackend(avail func(modelRoot string) bool, factory ONNXBackendFactory) {
	onnxMu.Lock()
	onnxAvailable = avail
	onnxFactory = factory
	onnxMu.Unlock()
}

func ONNXAvailable(modelRoot string) bool {
	onnxMu.RLock()
	fn := onnxAvailable
	onnxMu.RUnlock()
	if fn == nil {
		return false
	}
	return fn(modelRoot)
}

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
		return acquireSystemBackend(opt)
	default:

		if Available() {
			return acquireSystemBackend(opt)
		}
		if factory != nil && modelRoot != "" {
			if b, err := factory(modelRoot, languages, opt); err == nil {
				return b, nil
			}
		}
		return nil, ErrUnavailable
	}
}
