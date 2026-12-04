package ocr

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
)

// DefaultMaxEncodedPixels caps encoded image dimensions before allocating pixel
// memory to prevent decompression bombs (e.g. forged PDF Width/Height vs JPEG).
const DefaultMaxEncodedPixels int64 = 24_000_000

// CheckEncodedImageBounds parses only the image header via image.DecodeConfig
// and verifies its true pixel count does not exceed maxPixels.
func CheckEncodedImageBounds(data []byte, maxPixels int64) (int, int, error) {
	if maxPixels <= 0 {
		maxPixels = DefaultMaxEncodedPixels
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, fmt.Errorf("ocr: decode image header: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, fmt.Errorf("ocr: invalid image dimensions %dx%d", cfg.Width, cfg.Height)
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return 0, 0, fmt.Errorf("ocr: image %dx%d exceeds pixel limit %d", cfg.Width, cfg.Height, maxPixels)
	}
	return cfg.Width, cfg.Height, nil
}

// DecodeImageBounded validates encoded image dimensions with DecodeConfig
// before decoding into *image.RGBA.
func DecodeImageBounded(data []byte, maxPixels int64) (*image.RGBA, error) {
	if _, _, err := CheckEncodedImageBounds(data, maxPixels); err != nil {
		return nil, err
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("ocr: decode image: %w", err)
	}
	if rgba, ok := decoded.(*image.RGBA); ok {
		return rgba, nil
	}
	b := decoded.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), decoded, b.Min, draw.Src)
	return rgba, nil
}
