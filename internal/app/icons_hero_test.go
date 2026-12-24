package app

import (
	"image"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func distinctOpaqueColors(img *image.RGBA) int {
	seen := map[[3]uint8]struct{}{}
	for i := 0; i+3 < len(img.Pix); i += 4 {
		if img.Pix[i+3] >= 200 {
			seen[[3]uint8{img.Pix[i], img.Pix[i+1], img.Pix[i+2]}] = struct{}{}
		}
	}
	return len(seen)
}

func TestEmptyBadgeUsesLayeredSoftHero(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Row().Style(s.Padding(12)).Children(func() {
			emptyBadge("library-big", s.Palette.Accent)
		})
	}, 96, 96)
	defer tt.Close()

	tt.Frame()
	for i := 0; i < 8; i++ {
		d, ok := tt.NextTimer()
		if !ok || d > 5*time.Millisecond {
			break
		}
		time.Sleep(15 * time.Millisecond)
		tt.Advance(d)
	}
	if got := distinctOpaqueColors(tt.Image()); got <= 10 {
		t.Fatalf("emptyBadge distinct opaque colors = %d, want > 10 for Layered Soft", got)
	}
	tt.MoveTo(ui.Point{X: 34, Y: 34})
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatalf("expected hovering emptyBadge to animate Layered Soft hero icon")
	}
}
