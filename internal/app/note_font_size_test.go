package app

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

func noteFontItem(t *testing.T, a *App, label string) bool {
	t.Helper()
	return viewMenuItem(t, a, "笔记字体大小", label).Checked
}

func noteEditorInk(img *image.RGBA, r ui.Rect) int64 {
	if img == nil {
		return 0
	}
	b := img.Bounds()
	x0 := max(b.Min.X, int(r.X))
	y0 := max(b.Min.Y, int(r.Y))
	x1 := min(b.Max.X, int(r.X+r.W))
	y1 := min(b.Max.Y, int(r.Y+r.H))
	var sum int64
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			avg := (int(c.R) + int(c.G) + int(c.B)) / 3
			if avg < 230 {
				sum += int64(255 - avg)
			}
		}
	}
	return sum
}

func noteParaHeights(t *testing.T, a *App) (float32, float32) {
	t.Helper()
	boxes := a.ned.doc.VisibleParagraphs()
	if len(boxes) < 2 {
		t.Fatalf("expected at least 2 note paragraphs, got %d", len(boxes))
	}
	return boxes[0].Height, boxes[1].Height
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
	editor, ok := tt.AccessByRole(ui.RoleTextField, tr("笔记"))
	if !ok {
		t.Fatal("note editor access bounds missing")
	}
	small := noteEditorInk(tt.Image(), editor.Bounds)
	h1Small, pSmall := noteParaHeights(t, a)

	hasViewMenu := false
	for _, it := range a.viewMenu() {
		if it.Label == "笔记字体大小" {
			hasViewMenu = true
			break
		}
	}
	if hasViewMenu {
		chooseViewItem(t, a, tt, "笔记字体大小", "24")
		tt.Frame()
	} else {
		a.setNoteFontSize(24)
		frames(tt, 2)
	}
	if got := a.ned.textSize(); got != 24 {
		t.Fatalf("editor size after choosing 24 = %v", got)
	}
	big := noteEditorInk(tt.Image(), editor.Bounds)
	h1Big, pBig := noteParaHeights(t, a)
	if big < small*3/2 {
		t.Fatalf("note text ink %d at 24, %d at 14: the editor kept its size", big, small)
	}
	if h1Big <= h1Small || pBig <= pSmall {
		t.Fatalf("paragraph heights at 24 (%.2f, %.2f) did not grow over 14 (%.2f, %.2f)", h1Big, pBig, h1Small, pSmall)
	}

	if hasViewMenu {
		chooseViewItem(t, a, tt, "笔记字体大小", "11")
		tt.Frame()
	} else {
		a.setNoteFontSize(11)
		frames(tt, 2)
	}
	if got := a.ned.textSize(); got != 11 {
		t.Fatalf("editor size after choosing 11 = %v", got)
	}
	smaller := noteEditorInk(tt.Image(), editor.Bounds)
	h1Smaller, pSmaller := noteParaHeights(t, a)
	if smaller >= small {
		t.Fatalf("note text ink %d at 11, %d at 14: the editor kept its size", smaller, small)
	}
	if h1Smaller >= h1Small || pSmaller >= pSmall {
		t.Fatalf("paragraph heights at 11 (%.2f, %.2f) did not shrink below 14 (%.2f, %.2f)", h1Smaller, pSmaller, h1Small, pSmall)
	}

	if !hasViewMenu {
		t.Fatal("viewMenu missing 笔记字体大小")
	}
}
