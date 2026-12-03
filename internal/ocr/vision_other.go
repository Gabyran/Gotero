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
