package app

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func esShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	img := tt.Image()
	if img == nil {
		t.Fatalf("no frame for %s", name)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if esColors(img) < 12 {
		t.Fatalf("%s looks blank: %d colors", name, esColors(img))
	}
}

func esColors(img *image.RGBA) int {
	seen := map[uint32]bool{}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 3 {
		for x := b.Min.X; x < b.Max.X; x += 3 {
			p := img.RGBAAt(x, y)
			seen[uint32(p.R)<<16|uint32(p.G)<<8|uint32(p.B)] = true
		}
	}
	return len(seen)
}

func TestESScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_ES_SHOTS") == "" {
		t.Skip("set GOTERO_ES_SHOTS=1 to write screenshots")
	}
	needsWP(t, "WP-4a", "graphFixture、关系图与设置页")
}
