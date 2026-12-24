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

func settleHeroBitmap(tt *ui.Tester) {
	for i := 0; i < 8; i++ {
		d, ok := tt.NextTimer()
		if !ok || d > 5*time.Millisecond {
			return
		}
		time.Sleep(15 * time.Millisecond)
		tt.Advance(d)
	}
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
		settleHeroBitmap(tt)
		if got := distinctOpaqueRGB(tt.Image()); got <= 10 {
			t.Errorf("Hero(%q) light distinct opaque colors = %d, want > 10 for Layered Soft", key, got)
		}
		tt.SetDark(true)
		tt.Frame()
		settleHeroBitmap(tt)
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
		settleHeroBitmap(tt)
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
	settleHeroBitmap(tt)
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
	settleHeroBitmap(tt)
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
	settleHeroBitmap(tt)
	if nonEmptyPixels(tt.Image()) == 0 {
		t.Fatalf("expected unknown Hero fallback to render pixels")
	}
}

func pixelLuma(img *image.RGBA, x, y int) float64 {
	c := img.RGBAAt(x, y)
	return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
}

func TestHeroCheckmarkUpperTipNotTruncated(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(120), s.Height(120), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Hero("check", HeroOptions{Size: 62, Color: s.Hex("#2f7a4b"), NoShadow: true})
		})
	}, 120, 120)
	defer tt.Close()

	tt.Frame()
	settleHeroBitmap(tt)
	img := tt.Image()
	valley := pixelLuma(img, 57, 68)
	upperTip := pixelLuma(img, 68, 56)
	discBG := pixelLuma(img, 70, 70)
	if discBG-valley < 40 {
		t.Fatalf("expected dark checkmark valley vs lighter soft disc (valley=%.1f, disc=%.1f)", valley, discBG)
	}
	if discBG-upperTip < 40 {
		t.Fatalf("checkmark upper-right arm appears truncated (upperTip=%.1f, valley=%.1f, disc=%.1f)", upperTip, valley, discBG)
	}
}
