//go:build !darwin && !windows

package ocr

import (
	"context"
	"image"
)

func Available() bool { return false }

func Recognize(ctx context.Context, img *image.RGBA, languages []string) ([]Line, error) {
	return nil, ErrUnavailable
}

func RecognizeWithOptions(ctx context.Context, img *image.RGBA, opt Options) ([]Line, error) {
	return nil, ErrUnavailable
}

func RecognizeEncoded(ctx context.Context, data []byte, imgW, imgH int, opt Options) ([]Line, error) {
	return nil, ErrUnavailable
}

func SetWorkerCommand(exe string, args ...string) {}

func RunWorkerMain() {}

func Prewarm(level Level) {}

func ShutdownWarmPools() {}

func acquireSystemBackend(opt PoolOptions) (Backend, error) {
	return NewPool(opt)
}

func DefaultPoolWorkers(level Level) int { return 1 }

type Pool struct{}

func NewPool(opt PoolOptions) (*Pool, error) {
	return nil, ErrUnavailable
}

func (p *Pool) Workers() int { return 0 }

func (p *Pool) Recognize(ctx context.Context, img *image.RGBA, opt Options) ([]Line, error) {
	return nil, ErrUnavailable
}

func (p *Pool) RecognizeEncoded(ctx context.Context, data []byte, imgW, imgH int, opt Options) ([]Line, error) {
	return nil, ErrUnavailable
}

func (p *Pool) Close() error { return nil }
