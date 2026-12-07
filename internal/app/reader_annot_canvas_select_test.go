package app

import (
	"context"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func canvasSelectReader(t *testing.T, n int) (*nativeReader, *reader.MemoryAnnotations, *ui.Tester) {
	t.Helper()
	r, st, tt := eraserReader(t)
	waitTile(t, r, tt, 0)
	for i := 0; i < n; i++ {
		y := float32(80 + i*20)
		rects := []pdfapi.Rect{{X0: 100, Y0: y, X1: 300, Y1: y + 12}}
		a := nreader.Annotation{
			Key: fmt.Sprintf("CSEL%04d", i), Type: nreader.TypeHighlight, Text: fmt.Sprintf("canvas select %d", i),
			Page: 0, PageLabel: "1", Rects: rects, Color: "#ffd400",
		}
		a.SortIndex = nreader.SortIndex(0, 0, rects)
		if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
			t.Fatal(err)
		}
	}
	r.loadAnnotations()
	r.wp3bBump()
	settle(tt, 3)
	return r, st, tt
}

func canvasPointOf(r *nativeReader, key string) ui.Point {
	a, _ := r.annotationByKey(key)
	ox, oy := textPageOrigin(r)
	z := r.layout.Zoom
	rr := a.Rects[0]
	return ui.Point{X: ox + (rr.X0+rr.X1)/2*z, Y: oy + (rr.Y0+rr.Y1)/2*z}
}

func cardShown(tt *ui.Tester, key string) bool {
	card, ok := tt.Find("批注 " + key)
	view, ok2 := tt.Find("阅读区")
	if !ok || !ok2 {
		return false
	}
	return card.Y >= view.Y-1 && card.Y+card.H <= view.Y+view.H+1
}

func TestCanvasClickRevealsCardInSidebar(t *testing.T) {
	r, _, tt := canvasSelectReader(t, 30)
	const key = "CSEL0025"
	if cardShown(tt, key) {
		t.Fatal("card already on screen; the list is too short to prove scrolling")
	}
	p := canvasPointOf(r, key)
	tt.Press(p, 0)
	tt.Release(p)
	settle(tt, 4)
	if r.active != key || len(r.annotSel.keys) != 1 || r.annotSel.keys[0] != key {
		t.Fatalf("active=%q sel=%v", r.active, r.annotSel.keys)
	}
	if !cardShown(tt, key) {
		card, _ := tt.Find("批注 " + key)
		view, _ := tt.Find("阅读区")
		t.Fatalf("card not scrolled into view: card=%+v view=%+v", card, view)
	}
}

func TestCanvasClickSwitchesSidebarTabButKeepsItClosed(t *testing.T) {
	r, _, tt := canvasSelectReader(t, 30)
	const key = "CSEL0025"
	r.sideTab = 0
	r.wp3bBump()
	settle(tt, 3)
	p := canvasPointOf(r, key)
	tt.Press(p, 0)
	tt.Release(p)
	settle(tt, 4)
	if r.sideTab != 2 {
		t.Fatalf("sideTab=%d, want the annotation tab", r.sideTab)
	}
	if !cardShown(tt, key) {
		t.Fatal("card not visible after switching to the annotation tab")
	}

	r.clearAnnotSelection()
	r.sideOpen, r.sideTab = false, 0
	r.wp3bBump()
	settle(tt, 3)
	p = canvasPointOf(r, key)
	tt.Press(p, 0)
	tt.Release(p)
	settle(tt, 4)
	if r.active != key {
		t.Fatalf("active=%q", r.active)
	}
	if r.sideOpen {
		t.Fatal("clicking an annotation opened a sidebar the user had closed")
	}
}

func TestCanvasRightClickAnnotationMenuDeletes(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	const key = "CSEL0001"
	scroll0 := r.scroll
	tt.RightClickAt(canvasPointOf(r, key))
	settle(tt, 3)
	if r.active != key {
		t.Fatalf("right click did not select the annotation: active=%q", r.active)
	}
	if r.scroll != scroll0 {
		t.Fatalf("right click scrolled the page: %v -> %v", scroll0, r.scroll)
	}
	if tt.HasText("适应页面高度") {
		t.Fatal("got the page menu instead of the annotation menu")
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if _, ok := r.annotationByKey(key); ok || len(r.annots) != 2 {
		t.Fatalf("annotation survived: %d left", len(r.annots))
	}
	if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 2 {
		t.Fatalf("stored = %d, want 2", len(list))
	}

	x, y := r.canvasX+r.viewW/2, r.canvasY+r.viewH-60
	tt.RightClickAt(ui.Point{X: x, Y: y})
	settle(tt, 2)
	if !tt.HasText("适应页面高度") {
		t.Fatal("empty page area lost its view menu")
	}
}

func TestCanvasRightClickKeepsMultiSelection(t *testing.T) {
	r, _, tt := canvasSelectReader(t, 4)
	r.annotSel = annotSelection{keys: []string{"CSEL0000", "CSEL0002"}, anchor: "CSEL0000"}
	r.active = "CSEL0002"
	r.wp3bBump()
	settle(tt, 2)
	tt.RightClickAt(canvasPointOf(r, "CSEL0000"))
	settle(tt, 3)
	if len(r.annotSel.keys) != 2 {
		t.Fatalf("right click inside the selection dropped it: %v", r.annotSel.keys)
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if !r.annotMenu.delAsk || len(r.annotMenu.delKeys) != 2 {
		t.Fatalf("multi delete should ask first: ask=%v keys=%v", r.annotMenu.delAsk, r.annotMenu.delKeys)
	}

	r.annotMenu.delAsk, r.annotMenu.delKeys = false, nil
	r.wp3bSigs().delAsk.Set(false)
	r.wp3bBump()
	settle(tt, 2)
	tt.RightClickAt(canvasPointOf(r, "CSEL0003"))
	settle(tt, 3)
	if len(r.annotSel.keys) != 1 || r.active != "CSEL0003" {
		t.Fatalf("right click outside the selection should select only that one: %v active=%q", r.annotSel.keys, r.active)
	}
}

func TestCanvasCmdClickTogglesAndEscapeClears(t *testing.T) {
	r, _, tt := canvasSelectReader(t, 12)
	p := canvasPointOf(r, "CSEL0000")
	tt.Press(p, 0)
	tt.Release(p)
	settle(tt, 2)
	p = canvasPointOf(r, "CSEL0010")
	tt.Press(p, ui.Cmd)
	tt.Release(p)
	settle(tt, 2)
	if len(r.annotSel.keys) != 2 || r.active != "CSEL0010" {
		t.Fatalf("cmd click: sel=%v active=%q", r.annotSel.keys, r.active)
	}
	if sel := r.selectedMembers(); !sel["CSEL0000"] || !sel["CSEL0010"] || sel["CSEL0001"] {
		t.Fatalf("canvas outline set = %v", sel)
	}
	if !r.cancelAction() {
		t.Fatal("escape reported nothing to cancel")
	}
	if r.active != "" || len(r.annotSel.keys) != 0 {
		t.Fatalf("escape left active=%q sel=%v", r.active, r.annotSel.keys)
	}
}
