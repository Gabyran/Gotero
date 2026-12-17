package app

import (
	"image"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func iconFrameClone(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

func iconFramesDiffer(a, b *image.RGBA) bool {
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

func TestChromeButtonsDriveKubaiHoverMotion(t *testing.T) {
	t.Run("libTool", func(t *testing.T) {
		tt := ui.NewTester(func() {
			ui.Row().Style(s.Padding(12)).Children(func() {
				libTool("folder-plus", "新建分类…", s.Palette.TextMuted)
			})
		}, 120, 64)
		defer tt.Close()

		tt.Frame()
		if err := tt.Hover(tr("新建分类…")); err != nil {
			t.Fatalf("hover libTool: %v", err)
		}
		tt.Frame()
		if !tt.FrameRequested() {
			t.Fatalf("expected hovering libTool to trigger Kubai icon animation")
		}
		tt.Advance(90 * time.Millisecond)
		mid := iconFrameClone(tt.Image())
		for i := 0; i < 40 && tt.FrameRequested(); i++ {
			tt.Advance(50 * time.Millisecond)
		}
		end := iconFrameClone(tt.Image())
		if !iconFramesDiffer(mid, end) {
			t.Fatalf("expected libTool icon pixels to move between 90ms and rest")
		}
	})

	t.Run("toolbarIconBtn", func(t *testing.T) {
		var active *ui.Signal[bool]
		tt := ui.NewTester(func() {
			active = ui.NewSignal(false)
			ui.Row().Style(s.Padding(12)).Children(func() {
				toolbarIconBtn("reader-side", "panel-left", tr("侧栏"), active.Get, nil)
			})
		}, 120, 64)
		defer tt.Close()

		tt.Frame()
		if err := tt.Hover(tr("侧栏")); err != nil {
			t.Fatalf("hover toolbarIconBtn: %v", err)
		}
		tt.Frame()
		if !tt.FrameRequested() {
			t.Fatalf("expected hovering reader toolbarIconBtn to trigger Kubai icon animation")
		}
		active.Set(true)
		tt.Frame()
	})
}
