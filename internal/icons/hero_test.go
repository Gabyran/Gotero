package icons

import (
	"image"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func distinctOpaqueRGB(img *image.RGBA) int {
	seen := map[[3]uint8]struct{}{}
	for i := 0; i+3 < len(img.Pix); i += 4 {
		if img.Pix[i+3] >= 200 {
			seen[[3]uint8{img.Pix[i], img.Pix[i+1], img.Pix[i+2]}] = struct{}{}
		}
	}
	return len(seen)
}

func TestHeroResolvesAllEmptyAndAttachmentIcons(t *testing.T) {
	keys := []string{
		"library-big", "folder", "trash-2", "search", "inbox", "check",
		"file-text", "book-open", "globe", "image", "paperclip", "lock",
	}
	for _, key := range keys {
		tt := ui.NewTester(func() {
			Hero(key, HeroOptions{Size: 32, Color: s.Hex("#1d3557")})
		}, 64, 64)
		tt.Frame()
		if got := distinctOpaqueRGB(tt.Image()); got <= 10 {
			t.Errorf("Hero(%q) light distinct opaque colors = %d, want > 10 for Layered Soft", key, got)
		}
		tt.SetDark(true)
		tt.Frame()
		if nonEmptyPixels(tt.Image()) == 0 {
			t.Errorf("Hero(%q) dark rendered zero pixels", key)
		}
		tt.Close()
	}

	for _, ct := range []string{"application/pdf", "application/epub+zip", "text/html", "image/png", "application/octet-stream"} {
		tt := ui.NewTester(func() {
			AttachmentHero(ct, HeroOptions{Size: 52})
		}, 80, 80)
		tt.Frame()
		if got := distinctOpaqueRGB(tt.Image()); got <= 10 {
			t.Errorf("AttachmentHero(%q) distinct opaque colors = %d, want > 10", ct, got)
		}
		tt.Close()
	}
}

func TestHeroHoverMotionAndReduceMotion(t *testing.T) {
	var hovered *ui.Signal[bool]
	tt := ui.NewTester(func() {
		hovered = ui.NewSignal(false)
		Hero("folder", HeroOptions{
			Size:    32,
			Color:   s.Hex("#1d3557"),
			Hovered: hovered.Get,
		})
	}, 64, 64)
	defer tt.Close()

	tt.Frame()
	if tt.FrameRequested() {
		t.Fatalf("expected Hero at rest not to request animation frame")
	}
	restImg := cloneRGBA(tt.Image())

	hovered.Set(true)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatalf("expected hovering Hero to start Layered motion")
	}
	tt.Advance(140 * time.Millisecond)
	midImg := cloneRGBA(tt.Image())
	if !imagesDiffer(restImg, midImg) {
		t.Fatalf("expected Hero mid-motion frame to differ from rest")
	}
	for i := 0; i < 30 && tt.FrameRequested(); i++ {
		tt.Advance(50 * time.Millisecond)
	}
	if tt.FrameRequested() {
		t.Fatalf("expected Hero hover motion to settle")
	}

	hovered.Set(false)
	tt.Frame()
	for i := 0; i < 30 && tt.FrameRequested(); i++ {
		tt.Advance(50 * time.Millisecond)
	}
	tt.SetReduceMotion(true)
	hovered.Set(true)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatalf("expected ReduceMotion to suppress Hero motion")
	}
}

func TestHeroUnknownFallsBack(t *testing.T) {
	tt := ui.NewTester(func() {
		Hero("unknown-hero-xyz", HeroOptions{Size: 28})
	}, 64, 64)
	defer tt.Close()
	tt.Frame()
	if nonEmptyPixels(tt.Image()) == 0 {
		t.Fatalf("expected unknown Hero fallback to render pixels")
	}
}
