package pdf2zh

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// TranslatePDF executes layout-preserving PDF translation:
//   - EngineAuto / EngineGo: runs Gotero's pure-Go engine, automatically using
//     the DocLayout-YOLO ONNX model via purego ONNX Runtime when downloaded.
//   - EngineBabelDOC: invokes a user-installed external babeldoc binary if present.
func TranslatePDF(ctx context.Context, opts Options, bopts ...BabelDOCOptions) (Result, error) {
	if strings.TrimSpace(opts.InputPath) == "" {
		return Result{}, errors.New("pdf2zh: input PDF path is required")
	}
	if _, err := os.Stat(opts.InputPath); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(opts.OutputDir) == "" {
		opts.OutputDir = filepath.Dir(opts.InputPath)
	}
	var bo BabelDOCOptions
	if len(bopts) > 0 {
		bo = bopts[0]
	}

	engine := NormalizeEngine(string(opts.Engine))
	if engine == EngineAuto {
		if bo.BinaryPath != "" {
			engine = EngineBabelDOC
		} else {
			engine = EngineGo
		}
	}

	switch engine {
	case EngineBabelDOC:
		return runBabelDOCEngine(ctx, opts, bo)
	default:
		return runGoEngine(ctx, opts)
	}
}
