package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/reader"
)

func TestReaderSplitSelectionPopupStaysInItsView(t *testing.T) {
	needsAnnotCore(t)
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	chooseSplit(t, tt, "竖向拆分")
	first, second := r.panes[0], r.panes[1]
	r.usePane(second)
	second.scroll += 40
	r.clampScroll()
	r.syncPane()
	settle(tt, 4)
	page, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(page.Chars) == 0 {
		t.Skipf("no text on page 0: %v", err)
	}
	line := page.Chars[0].Line
	rect := page.Chars[0].Rect
	for _, ch := range page.Chars {
		if ch.Line == line {
			rect = rect.Union(ch.Rect)
		}
	}
	box := first.layout.Pages[0]
	dr := first.layout.DisplayRect(box, rect)
	y := first.canvasY + box.Y - first.scroll + dr.Y0 + dr.H()/2
	x0 := first.canvasX + box.X - first.scrollX + dr.X0 + 2
	x1 := x0 + dr.W() - 4
	tt.Press(ui.Point{X: x0, Y: y}, 0)
	settle(tt, 1)
	for _, f := range []float32{0.3, 0.6, 1} {
		tt.MoveTo(ui.Point{X: x0 + (x1-x0)*f, Y: y})
	}
	settle(tt, 2)
	tt.Release(ui.Point{X: x1, Y: y})
	settle(tt, 3)
	if r.sel.Empty() {
		t.Fatalf("the drag did not select text at %v,%v", x0, y)
	}
	if r.selView != 0 || r.selectionPane() != first {
		t.Fatalf("the selection belongs to view %d, want the first view", r.selView)
	}
	want, ok := r.popupRect()
	if !ok {
		t.Fatal("no selection popup")
	}
	r.selView = 1
	wrong, ok := r.popupRect()
	r.selView = 0
	if ok && wrong == want {
		t.Fatalf("the second view would place the popup at %+v like the first", wrong)
	}
	r.activatePane(second)
	settle(tt, 4)
	if r.activeIndex() != 1 {
		t.Fatalf("the second view is not active: %d", r.activeIndex())
	}
	got, ok := r.popupRect()
	if !ok {
		t.Fatal("the popup disappeared after switching views")
	}
	if got != want {
		t.Fatalf("popup moved to %+v, want %+v", got, want)
	}
	if got.X < 0 || got.X+got.W > first.viewW || got.Y < 0 || got.Y > first.viewH {
		t.Fatalf("popup %+v is outside the first view (%vx%v)", got, first.viewW, first.viewH)
	}
}
