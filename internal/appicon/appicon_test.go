package appicon

import (
	"bytes"
	"image/png"
	"testing"
)

func TestICO(t *testing.T) {
	raw, err := ICO()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := ParseICO(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(IcoSizes) {
		t.Fatalf("%d entries, want %d", len(entries), len(IcoSizes))
	}
	for i, e := range entries {
		if e.Width != IcoSizes[i] || e.Height != IcoSizes[i] {
			t.Errorf("entry %d is %dx%d, want %d", i, e.Width, e.Height, IcoSizes[i])
		}
		img, err := png.Decode(bytes.NewReader(raw[e.Offset : e.Offset+e.Size]))
		if err != nil {
			t.Fatalf("entry %d: %v", i, err)
		}
		if b := img.Bounds(); b.Dx() != IcoSizes[i] || b.Dy() != IcoSizes[i] {
			t.Errorf("entry %d decodes to %v", i, b)
		}
	}
}

func TestRenderOpaqueCorners(t *testing.T) {
	img := Render(64)
	if img.Bounds().Dx() != 64 {
		t.Fatalf("size %v", img.Bounds())
	}
	if a := img.NRGBAAt(0, 0).A; a != 0 {
		t.Errorf("corner alpha %d, want 0", a)
	}
	if a := img.NRGBAAt(32, 32).A; a != 255 {
		t.Errorf("center alpha %d, want 255", a)
	}
}
