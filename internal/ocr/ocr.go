package ocr

import (
	"context"
	"errors"
	"image"
)

var ErrUnavailable = errors.New("ocr: not available on this platform")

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
