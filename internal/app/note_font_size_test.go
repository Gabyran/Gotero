package app

import (
	"image"
	"testing"
)

func noteFontItem(t *testing.T, a *App, label string) bool {
	t.Helper()
	return viewMenuItem(t, a, "笔记字体大小", label).Checked
}

func noteInkPixels(img *image.RGBA) int {
	if img == nil {
		return 0
	}
	n := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		for x := b.Min.X; x < b.Max.X; x += 2 {
			c := img.RGBAAt(x, y)
			if c.R < 90 && c.G < 90 && c.B < 90 {
				n++
			}
		}
	}
	return n
}

func TestNoteEditorUsesFontSizePref(t *testing.T) {
	a, _ := noteTestApp(t)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1600, 900)
	book := itemIDByKey(t, a, "BOOK0001")
	a.expandItem(book)
	frames(tt, 2)
	if err := tt.Click("第一条笔记"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 4)
	if a.ned == nil {
		t.Fatal("no note editor")
	}
	if got := a.ned.textSize(); got != float32(noteFontSizeDefault) {
		t.Fatalf("editor size %v, want %v", got, noteFontSizeDefault)
	}
	small := noteInkPixels(tt.Image())

	hasViewMenu := false
	for _, it := range a.viewMenu() {
		if it.Label == "笔记字体大小" {
			hasViewMenu = true
			break
		}
	}
	if hasViewMenu {
		chooseViewItem(t, a, tt, "笔记字体大小", "24")
	} else {
		a.setNoteFontSize(24)
		frames(tt, 2)
	}
	if got := a.ned.textSize(); got != 24 {
		t.Fatalf("editor size after choosing 24 = %v", got)
	}
	big := noteInkPixels(tt.Image())
	if big < small*3/2 {
		t.Fatalf("note text ink %d at 24, %d at 14: the editor kept its size", big, small)
	}

	if hasViewMenu {
		chooseViewItem(t, a, tt, "笔记字体大小", "11")
	} else {
		a.setNoteFontSize(11)
		frames(tt, 2)
	}
	smaller := noteInkPixels(tt.Image())
	if smaller >= small {
		t.Fatalf("note text ink %d at 11, %d at 14: the editor kept its size", smaller, small)
	}

	if !hasViewMenu {
		t.Run("viewMenu", func(t *testing.T) {
			needsWP(t, "WP-3b", "viewMenu / 笔记字体大小")
		})
	}
}
