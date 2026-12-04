//go:build windows

package ocr

import (
	"context"
	"image"
	"sort"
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
	scores       []int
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

func (p *Pool) medianScoreLocked() int {
	if len(p.scores) == 0 {
		return 0
	}
	cp := append([]int(nil), p.scores...)
	sort.Ints(cp)
	return cp[len(cp)/2]
}

func (p *Pool) Recognize(ctx context.Context, img *image.RGBA, opt Options) ([]Line, error) {
	p.mu.RLock()
	hint := p.detectedLang
	baseline := p.medianScoreLocked()
	p.mu.RUnlock()

	lines, winner, err := recognizeWithHint(ctx, img, opt.Languages, hint, baseline)
	if err != nil {
		return nil, err
	}
	if len(opt.Languages) == 0 && winner != "" && stickyQualityOK(lines, 0) {
		sc := textScore(lines)
		p.mu.Lock()
		p.detectedLang = winner
		if len(p.scores) < 16 {
			p.scores = append(p.scores, sc)
		}
		p.mu.Unlock()
	}
	return lines, nil
}

func (p *Pool) RecognizeEncoded(ctx context.Context, data []byte, imgW, imgH int, opt Options) ([]Line, error) {
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	rgba, err := DecodeImageBounded(data, DefaultMaxEncodedPixels)
	if err != nil {
		return nil, err
	}
	return p.Recognize(ctx, rgba, opt)
}
