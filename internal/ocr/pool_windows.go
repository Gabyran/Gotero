//go:build windows

package ocr

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"sync"
)

// SetWorkerCommand is a no-op on Windows because WinRT MTA natively runs
// concurrent OCR calls across multiple threads within the same process.
func SetWorkerCommand(exe string, args ...string) {}

// RunWorkerMain is a no-op on Windows.
func RunWorkerMain() {}

type Pool struct {
	workers      int
	mu           sync.RWMutex
	detectedLang string
}

// DefaultPoolWorkers returns the recommended concurrent worker count on Windows.
func DefaultPoolWorkers(level Level) int {
	n := mtaWorkerCount()
	if n > 6 {
		n = 6
	}
	return n
}

func NewPool(opt PoolOptions) (*Pool, error) {
	if err := loadEngine(); err != nil {
		return nil, err
	}
	n := opt.Workers
	if n <= 0 {
		n = DefaultPoolWorkers(opt.Level)
	}
	if n > mtaWorkers {
		n = mtaWorkers
	}
	if n < 1 {
		n = 1
	}
	return &Pool{workers: n}, nil
}

func (p *Pool) Workers() int { return p.workers }

func (p *Pool) Close() error { return nil }

func (p *Pool) Recognize(ctx context.Context, img *image.RGBA, opt Options) ([]Line, error) {
	p.mu.RLock()
	hint := p.detectedLang
	p.mu.RUnlock()

	lines, winner, err := recognizeWithHint(ctx, img, opt.Languages, hint)
	if err != nil {
		return nil, err
	}
	if len(opt.Languages) == 0 && hint == "" && winner != "" && textScore(lines) >= 20 {
		p.mu.Lock()
		if p.detectedLang == "" {
			p.detectedLang = winner
		}
		p.mu.Unlock()
	}
	return lines, nil
}

func (p *Pool) RecognizeEncoded(ctx context.Context, data []byte, imgW, imgH int, opt Options) ([]Line, error) {
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("ocr: decode image: %w", err)
	}
	rgba, ok := decoded.(*image.RGBA)
	if !ok {
		b := decoded.Bounds()
		rgba = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Bounds(), decoded, b.Min, draw.Src)
	}
	return p.Recognize(ctx, rgba, opt)
}
