package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

type noteCase struct {
	r    *nativeReader
	st   *reader.MemoryAnnotations
	tt   *ui.Tester
	path string
}

func newNoteReader(t *testing.T, st *reader.MemoryAnnotations) (*nativeReader, *ui.Tester, string) {
	t.Helper()
	if !wp3aActive() {
		needsWP(t, "WP-3a", "nativeReader 画布输入与渲染")
	}
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("missing test pdf")
	}
	doc, done := wp3bOpenReal(t, path)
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
	return r, tt, path
}

func noteFixture(t *testing.T) noteCase {
	t.Helper()
	st := reader.NewMemoryAnnotations()
	r, tt, path := newNoteReader(t, st)
	r.addNoteAt(0, nreader.Point{X: 200, Y: 300})
	wp3bSettle(tt, 3)
	if len(r.annots) != 1 || r.annots[0].Type != nreader.TypeNote {
		t.Fatalf("note missing: %+v", r.annots)
	}
	return noteCase{r: r, st: st, tt: tt, path: path}
}

func (f noteCase) screen(pageX, pageY float32) (float32, float32) {
	pane := f.r.mainPane()
	box := pane.layout.Pages[0]
	z := pane.layout.Zoom
	return pane.canvasX + box.X - pane.scrollX + pageX*z, pane.canvasY + box.Y - pane.scroll + pageY*z
}

func storedNoteRect(t *testing.T, st *reader.MemoryAnnotations, pageH float32) (pdfapi.Rect, string) {
	t.Helper()
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("stored annotations = %d", len(list))
	}
	_, rects, err := nreader.ParsePosition(list[0].Data.AnnotationPosition, pageH)
	if err != nil || len(rects) != 1 {
		t.Fatalf("position = %s (%v)", list[0].Data.AnnotationPosition, err)
	}
	return rects[0], list[0].Data.AnnotationSortIndex
}

func TestNativeReaderNoteDragMoves(t *testing.T) {
	f := noteFixture(t)
	pageH := f.r.pageH(0)
	x, y := f.screen(200, 300)
	z := f.r.mainPane().layout.Zoom
	f.tt.Press(ui.Point{X: x, Y: y}, 0)
	f.tt.MoveTo(ui.Point{X: x + 60*z, Y: y + 80*z})
	wp3bSettle(f.tt, 2)
	if !f.r.noteDrag.active || !f.r.noteDrag.moved {
		t.Fatalf("drag = %+v", f.r.noteDrag)
	}
	if rect, _ := storedNoteRect(t, f.st, pageH); rect.X0 != 189 {
		t.Fatalf("stored during drag = %+v", rect)
	}
	if f.r.noteDrag.rect.X0 != 249 {
		t.Fatalf("live rect = %+v", f.r.noteDrag.rect)
	}
	f.tt.Release(ui.Point{X: x + 60*z, Y: y + 80*z})
	wp3bSettle(f.tt, 3)
	rect, sortIndex := storedNoteRect(t, f.st, pageH)
	if wp3bAbsDiff(rect.X0, 249) > 0.02 || wp3bAbsDiff(rect.Y0, 369) > 0.02 {
		t.Fatalf("stored rect = %+v", rect)
	}
	if sortIndex == "" || sortIndex == "00000|000000|00289" {
		t.Fatalf("sortIndex = %q", sortIndex)
	}
	if f.r.noteDrag.active {
		t.Fatal("drag not cleared")
	}

	r2, _, _ := newNoteReader(t, f.st)
	r2.loadAnnotations()
	if len(r2.annots) != 1 || wp3bAbsDiff(r2.annots[0].Rects[0].Y0, 369) > 0.02 {
		t.Fatalf("reloaded note = %+v", r2.annots)
	}
}

func TestNativeReaderNoteDragSkipsExternal(t *testing.T) {
	f := noteFixture(t)
	pageH := f.r.pageH(0)
	list, _ := f.st.Annotations(context.Background(), "ATT00001")
	a := list[0]
	a.Data.AnnotationIsExternal = true
	if err := f.st.SaveAnnotation(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	f.r.loadAnnotations()
	x, y := f.screen(200, 300)
	z := f.r.mainPane().layout.Zoom
	f.tt.Press(ui.Point{X: x, Y: y}, 0)
	f.tt.MoveTo(ui.Point{X: x + 80*z, Y: y + 80*z})
	f.tt.Release(ui.Point{X: x + 80*z, Y: y + 80*z})
	wp3bSettle(f.tt, 3)
	if f.r.noteDrag.active {
		t.Fatal("external note started dragging")
	}
	if f.r.active == "" {
		t.Fatal("external note not selected")
	}
	rect, sortIndex := storedNoteRect(t, f.st, pageH)
	if rect.X0 != 189 || sortIndex != "00000|000000|00289" {
		t.Fatalf("external note moved: %+v %q", rect, sortIndex)
	}
}

func TestNoteDragUnit(t *testing.T) {
	st := reader.NewMemoryAnnotations()
	pane := &readerPane{
		layout: &nreader.Layout{
			Zoom:  1,
			Pages: []nreader.PageBox{{Index: 0, Points: pdfapi.Size{W: 612, H: 792}, W: 612, H: 792}},
		},
	}
	r := &nativeReader{
		opts:       nativeOptions{Key: "ATT00001", Store: st, LibraryID: 1, LibraryType: "user"},
		readerPane: pane,
		panes:      [2]*readerPane{pane, &readerPane{}},
		pages:      1,
		labels:     []string{"1"},
	}
	r.addNoteAt(0, nreader.Point{X: 200, Y: 300})
	a, ok := noteAt(r.annots, 0, nreader.Point{X: 200, Y: 300})
	if !ok {
		t.Fatal("noteAt missed")
	}
	r.noteDragStart(a, nreader.Point{X: 200, Y: 300})
	r.noteDragMove(nreader.Point{X: 260, Y: 380})
	r.noteDragCommit()
	rect, _ := storedNoteRect(t, st, 792)
	if wp3bAbsDiff(rect.X0, 249) > 0.02 || wp3bAbsDiff(rect.Y0, 369) > 0.02 {
		t.Fatalf("stored rect = %+v", rect)
	}
}
