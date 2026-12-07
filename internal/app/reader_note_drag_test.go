//go:build mygo_v0_pending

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
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("missing test pdf")
	}
	doc, done := openReal(t, path)
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "en.pdf",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
	})
	t.Cleanup(func() {
		r.close()
		done()
	})
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 12)
	r.relayout(r.viewW)
	return r, tt, path
}

func noteFixture(t *testing.T) noteCase {
	t.Helper()
	st := reader.NewMemoryAnnotations()
	r, tt, path := newNoteReader(t, st)
	r.addNoteAt(0, nreader.Point{X: 200, Y: 300})
	settle(tt, 3)
	if len(r.annots) != 1 || r.annots[0].Type != nreader.TypeNote {
		t.Fatalf("note missing: %+v", r.annots)
	}
	return noteCase{r: r, st: st, tt: tt, path: path}
}

func (f noteCase) screen(pageX, pageY float32) (float32, float32) {
	box := f.r.layout.Pages[0]
	z := f.r.layout.Zoom
	return f.r.canvasX + box.X - f.r.scrollX + pageX*z, f.r.canvasY + box.Y - f.r.scroll + pageY*z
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
	z := f.r.layout.Zoom
	f.tt.Press(x, y)
	f.tt.Move(x+60*z, y+80*z)
	settle(f.tt, 2)
	if !f.r.noteDrag.active || !f.r.noteDrag.moved {
		t.Fatalf("drag = %+v", f.r.noteDrag)
	}
	if rect, _ := storedNoteRect(t, f.st, pageH); rect.X0 != 189 {
		t.Fatalf("stored during drag = %+v", rect)
	}
	if f.r.noteDrag.rect.X0 != 249 {
		t.Fatalf("live rect = %+v", f.r.noteDrag.rect)
	}
	f.tt.Release(x+60*z, y+80*z)
	settle(f.tt, 3)
	rect, sortIndex := storedNoteRect(t, f.st, pageH)
	if absDiff(rect.X0, 249) > 0.02 || absDiff(rect.Y0, 369) > 0.02 {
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
	if len(r2.annots) != 1 || absDiff(r2.annots[0].Rects[0].Y0, 369) > 0.02 {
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
	z := f.r.layout.Zoom
	f.tt.Press(x, y)
	f.tt.Move(x+80*z, y+80*z)
	f.tt.Release(x+80*z, y+80*z)
	settle(f.tt, 3)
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
