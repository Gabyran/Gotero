package ocr

import (
	"context"
	"errors"
	"image"
)

var ErrUnavailable = errors.New("ocr: not available on this platform")

// WorkerArg is the internal CLI argument used to launch headless OCR worker
// subprocesses on platforms whose native OCR framework serializes per process.
const WorkerArg = "__ocr-worker"

// Level selects the speed vs. accuracy trade-off when the underlying engine
// supports multiple recognition paths.
type Level uint8

const (
	// LevelAccurate is the default full-accuracy recognition level (supports CJK and Latin).
	LevelAccurate Level = 0
	// LevelFast uses the fast recognition path when available (Latin scripts only on macOS Vision).
	LevelFast Level = 1
)

type Options struct {
	Languages []string
	Level     Level
}

type PoolOptions struct {
	Workers int
	Level   Level
}

type Word struct {
	Text   string
	Bounds image.Rectangle
}

type Line struct {
	Text       string
	Confidence float32
	Bounds     image.Rectangle
	Words      []Word
}

var defaultLanguages = []string{"zh-Hans", "en-US", "es-ES"}

func checkContext(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}
