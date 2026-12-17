package icons

import (
	"image"
	"io/fs"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func nonEmptyPixels(img *image.RGBA) int {
	n := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] > 0 {
			n++
		}
	}
	return n
}

func imagesDiffer(a, b *image.RGBA) bool {
	if a.Bounds() != b.Bounds() {
		return true
	}
	for i := range a.Pix {
		if a.Pix[i] != b.Pix[i] {
			return true
		}
	}
	return false
}

func TestAnimatedResolvesEveryIcon(t *testing.T) {
	names, _ := fs.Glob(files, "svg/*.svg")
	if len(names) < 105 {
		t.Fatalf("only %d icons", len(names))
	}
	for _, n := range names {
		key := strings.TrimSuffix(strings.TrimPrefix(n, "svg/"), ".svg")
		tt := ui.NewTester(func() {
			Animated(key, AnimOptions{Size: 16, Color: s.Palette.Text})
		}, 32, 32)
		tt.Frame()
		if nonEmptyPixels(tt.Image()) == 0 {
			t.Errorf("Animated(%q) rendered zero opaque pixels", key)
		}
		tt.Close()
	}
}

func TestAnimatedHoverMotionAndReduceMotion(t *testing.T) {
	var hovered *ui.Signal[bool]
	tt := ui.NewTester(func() {
		hovered = ui.NewSignal(false)
		Animated("folder-plus", AnimOptions{
			Size:    24,
			Color:   s.Palette.Text,
			Hovered: hovered.Get,
		})
	}, 48, 48)
	defer tt.Close()

	tt.Frame()
	if tt.FrameRequested() {
		t.Fatalf("expected no animation frame at rest")
	}
	restImg := cloneRGBA(tt.Image())

	hovered.Set(true)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatalf("expected hover to start Kubai animation")
	}
	tt.Advance(100 * time.Millisecond)
	midImg := cloneRGBA(tt.Image())
	if !imagesDiffer(restImg, midImg) {
		t.Fatalf("expected animated frame at 100ms to differ from rest pose")
	}
	for i := 0; i < 40 && tt.FrameRequested(); i++ {
		tt.Advance(50 * time.Millisecond)
	}
	if tt.FrameRequested() {
		t.Fatalf("expected non-looping hover animation to settle")
	}

	hovered.Set(false)
	tt.Frame()
	tt.SetReduceMotion(true)
	hovered.Set(true)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatalf("expected ReduceMotion to suppress hover animation")
	}
}

func TestAnimatedColorFuncAndDarkTheme(t *testing.T) {
	var col *ui.Signal[s.Color]
	tt := ui.NewTester(func() {
		col = ui.NewSignal(s.Hex("#1d3557"))
		Animated("settings", AnimOptions{
			Size:      24,
			ColorFunc: col.Get,
			Variant:   VariantSolidTint,
		})
	}, 48, 48)
	defer tt.Close()

	tt.Frame()
	blueImg := cloneRGBA(tt.Image())

	col.Set(s.Hex("#c43c2b"))
	tt.Frame()
	redImg := cloneRGBA(tt.Image())
	if !imagesDiffer(blueImg, redImg) {
		t.Fatalf("expected ColorFunc change to repaint icon in new color")
	}

	tt.SetDark(true)
	tt.Frame()
	if nonEmptyPixels(tt.Image()) == 0 {
		t.Fatalf("expected dark theme render to be non-empty")
	}
}

func TestAnimatedUnknownFallsBack(t *testing.T) {
	tt := ui.NewTester(func() {
		Animated("does-not-exist-icon", AnimOptions{Size: 16, Color: s.Palette.Text})
	}, 32, 32)
	defer tt.Close()
	tt.Frame()
	if nonEmptyPixels(tt.Image()) == 0 {
		t.Fatalf("expected unknown icon fallback to render non-empty pixels")
	}
}

func cloneRGBA(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}
