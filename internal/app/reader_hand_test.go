package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
)

func handDrag(tt *ui.Tester, fromX, fromY, toX, toY float32) {
	tt.Press(ui.Point{X: fromX, Y: fromY}, 0)
	for i := 1; i <= 5; i++ {
		f := float32(i) / 5
		tt.MoveTo(ui.Point{X: fromX + (toX-fromX)*f, Y: fromY + (toY-fromY)*f})
	}
	tt.Release(ui.Point{X: toX, Y: toY})
}

func TestHandToolPansVertically(t *testing.T) {
	r, tt, st := scrollReader(t)
	r.zoomBy(2, 600, 400)
	settle(tt, 3)
	r.toggleHand()
	settle(tt, 2)
	before := r.scroll
	handDrag(tt, 600, 500, 600, 380)
	settle(tt, 2)
	if r.scroll <= before {
		t.Fatalf("drag did not pan: %v -> %v", before, r.scroll)
	}
	if !r.sel.Empty() {
		t.Fatal("drag made a selection")
	}
	if list, err := st.Annotations(context.Background(), "ATT00001"); err != nil || len(list) != 0 {
		t.Fatalf("drag made an annotation: %d %v", len(list), err)
	}
	if r.scroll > r.layout.MaxScroll(r.viewH) {
		t.Fatalf("pan went past the end: %v", r.scroll)
	}
}
