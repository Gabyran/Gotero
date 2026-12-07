package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func eraserReader(t *testing.T) (*nativeReader, *reader.MemoryAnnotations, *ui.Tester) {
	t.Helper()
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("missing test pdf")
	}
	doc, done := wp3bOpenReal(t, path)
	st := reader.NewMemoryAnnotations()
	opts := nativeOptions{
		Key:         "ATT00001",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
	}
	setOptField(&opts, "Title", "en.pdf")
	r := newNativeReader(doc, opts)
	t.Cleanup(func() {
		r.close()
		done()
	})
	tt := newV1Tester(t, r.view, 1240, 900)
	wp3bSettle(tt, 12)
	r.relayout(r.mainPane().viewW)
	return r, st, tt
}

func drawTestInk(t *testing.T, r *nativeReader, tt *ui.Tester, x0, y0 float32) {
	t.Helper()
	r.tool = toolInk
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	for _, dx := range []float32{20, 40, 60, 80, 100, 120} {
		tt.MoveTo(ui.Point{X: x0 + dx, Y: y0})
	}
	tt.Release(ui.Point{X: x0 + 120, Y: y0})
	wp3bSettle(tt, 2)
	if len(r.annots) != 1 || r.annots[0].Type != nreader.TypeInk {
		t.Fatalf("ink missing: %+v", r.annots)
	}
}

func TestNativeReaderEraserSplitsInk(t *testing.T) {
	r, st, tt := eraserReader(t)
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	originX := pane.canvasX + box.X - pane.scrollX
	originY := pane.canvasY + box.Y - pane.scroll
	x0, y0 := originX+120, originY+300
	drawTestInk(t, r, tt, x0, y0)
	if err := tt.Click("橡皮擦"); err != nil {
		t.Fatal(err)
	}
	if r.tool != toolEraser {
		t.Fatalf("tool = %d", r.tool)
	}
	if err := tt.Click("橡皮擦选项"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if err := tt.Click("局部擦除墨迹"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if r.eraserMode != eraserModeStroke {
		t.Fatalf("eraserMode = %d, want stroke", r.eraserMode)
	}
	r.tool = toolEraser

	cx := x0 + 60
	tt.Press(ui.Point{X: cx, Y: y0 - 40}, 0)
	tt.MoveTo(ui.Point{X: cx, Y: y0})
	tt.MoveTo(ui.Point{X: cx, Y: y0 + 40})
	if len(r.annots) != 1 || len(r.annots[0].Paths) != 2 {
		t.Fatalf("live paths = %+v", r.annots)
	}
	list, _ := st.Annotations(context.Background(), "ATT00001")
	if len(list) != 1 {
		t.Fatalf("stored before release = %+v", list)
	}
	var before nreader.InkPosition
	if err := json.Unmarshal([]byte(list[0].Data.AnnotationPosition), &before); err != nil {
		t.Fatal(err)
	}
	if len(before.Paths) != 1 {
		t.Fatalf("stored during drag = %+v", before.Paths)
	}
	tt.Release(ui.Point{X: cx, Y: y0 + 40})
	wp3bSettle(tt, 3)

	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("annotations = %d", len(list))
	}
	ink := list[0]
	if ink.Data.AnnotationType != nreader.TypeInk {
		t.Fatalf("type = %s", ink.Data.AnnotationType)
	}
	var pos nreader.InkPosition
	if err := json.Unmarshal([]byte(ink.Data.AnnotationPosition), &pos); err != nil {
		t.Fatal(err)
	}
	if len(pos.Paths) != 2 || len(pos.Paths[0]) != 6 || len(pos.Paths[1]) != 6 {
		t.Fatalf("stored paths = %+v", pos.Paths)
	}
	if pos.Width != defaultInkSize {
		t.Fatalf("width = %v", pos.Width)
	}
}

func TestNativeReaderEraserRemovesInkAnnotation(t *testing.T) {
	r, st, tt := eraserReader(t)
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	originX := pane.canvasX + box.X - pane.scrollX
	originY := pane.canvasY + box.Y - pane.scroll
	x0, y0 := originX+120, originY+300
	drawTestInk(t, r, tt, x0, y0)
	r.tool = toolEraser
	tt.Press(ui.Point{X: x0 - 10, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x0 + 130, Y: y0})
	tt.Release(ui.Point{X: x0 + 130, Y: y0})
	wp3bSettle(tt, 3)
	if len(r.annots) != 0 {
		t.Fatalf("annotation survived: %+v", r.annots)
	}
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("stored annotations = %d", len(list))
	}
}

func TestNativeReaderEraserElementDeletesHighlightAndSelectiveKeepsIt(t *testing.T) {
	r, st, tt := eraserReader(t)
	rects := []pdfapi.Rect{{X0: 72, Y0: 200, X1: 400, Y1: 212}}
	a := nreader.Annotation{Key: "HIGH0001", Type: nreader.TypeHighlight, Page: 0, PageLabel: "1", Rects: rects, Color: "#ffd400"}
	a.SortIndex = nreader.SortIndex(0, 0, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	originX := pane.canvasX + box.X - pane.scrollX
	originY := pane.canvasY + box.Y - pane.scroll

	if err := tt.Click("橡皮擦选项"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if err := tt.Click("擦除高亮"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if r.eraserAllows(nreader.TypeHighlight) {
		t.Fatal("highlight target still enabled after toggle")
	}
	r.tool = toolEraser
	tt.Press(ui.Point{X: originX + 72, Y: originY + 206}, 0)
	tt.MoveTo(ui.Point{X: originX + 300, Y: originY + 206})
	tt.Release(ui.Point{X: originX + 300, Y: originY + 206})
	wp3bSettle(tt, 3)
	if len(r.annots) != 1 {
		t.Fatalf("highlight should be kept when filtered out: %+v", r.annots)
	}
	if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 1 {
		t.Fatalf("stored = %d", len(list))
	}

	if err := tt.Click("橡皮擦选项"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if err := tt.Click("擦除高亮"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	tt.Press(ui.Point{X: originX + 120, Y: originY + 206}, 0)
	tt.Release(ui.Point{X: originX + 120, Y: originY + 206})
	wp3bSettle(tt, 3)
	if len(r.annots) != 0 {
		t.Fatalf("highlight survived element erase: %+v", r.annots)
	}
	if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 0 {
		t.Fatalf("stored = %d, want 0", len(list))
	}
}

func TestNativeReaderEraserElementDeletesWholeInkOnClick(t *testing.T) {
	r, st, tt := eraserReader(t)
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	originX := pane.canvasX + box.X - pane.scrollX
	originY := pane.canvasY + box.Y - pane.scroll
	x0, y0 := originX+120, originY+300
	drawTestInk(t, r, tt, x0, y0)
	r.tool = toolEraser
	tt.Press(ui.Point{X: x0 + 60, Y: y0}, 0)
	tt.Release(ui.Point{X: x0 + 60, Y: y0})
	wp3bSettle(tt, 3)
	if len(r.annots) != 0 {
		t.Fatalf("ink survived element click erase: %+v", r.annots)
	}
	if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 0 {
		t.Fatalf("stored = %d, want 0", len(list))
	}
}

func TestEraserLogicAndCancelUnit(t *testing.T) {
	st := reader.NewMemoryAnnotations()
	r := &nativeReader{
		opts: nativeOptions{
			Key:         "ATT00001",
			Store:       st,
			LibraryID:   1,
			LibraryType: "user",
		},
		pages:  1,
		labels: []string{"1"},
	}
	r.loadToolSizes()
	r.eraserMode = eraserModeStroke
	r.saveInk(0, [][]nreader.Point{{{X: 100, Y: 200}, {X: 120, Y: 200}, {X: 140, Y: 200}, {X: 160, Y: 200}, {X: 180, Y: 200}, {X: 200, Y: 200}, {X: 220, Y: 200}}})
	if len(r.annots) != 1 {
		t.Fatalf("saveInk failed: %+v", r.annots)
	}
	r.eraserStart(0, nreader.Point{X: 160, Y: 180})
	r.eraserMove(0, nreader.Point{X: 160, Y: 220})
	if len(r.annots[0].Paths) != 2 {
		t.Fatalf("expected split into 2 paths, got %+v", r.annots[0].Paths)
	}
	r.eraserCancel()
	if len(r.annots[0].Paths) != 1 || len(r.annots[0].Paths[0]) != 7 {
		t.Fatalf("cancel did not restore original path: %+v", r.annots[0].Paths)
	}
	r.eraserStart(0, nreader.Point{X: 160, Y: 180})
	r.eraserMove(0, nreader.Point{X: 160, Y: 220})
	r.eraserCommit()
	list, _ := st.Annotations(context.Background(), "ATT00001")
	if len(list) != 1 {
		t.Fatalf("stored = %d", len(list))
	}
}
