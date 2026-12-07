package app

import (
	"bytes"
	"context"
	"image"
	_ "image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func imageFixture(t *testing.T) (*nativeReader, *reader.MemoryAnnotations, *ui.Tester, string) {
	t.Helper()
	r, st, tt := eraserReader(t)
	r.saveImageRegion(0, pdfapi.Rect{X0: 100, Y0: 200, X1: 300, Y1: 360})
	wp3bSettle(tt, 3)
	if len(r.annots) != 1 || r.annots[0].Type != nreader.TypeImage {
		t.Fatalf("image annotation missing: %+v", r.annots)
	}
	return r, st, tt, r.annots[0].Key
}

func imageStored(t *testing.T, st *reader.MemoryAnnotations, pageH float32) (pdfapi.Rect, string) {
	t.Helper()
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if a.Data.AnnotationType != nreader.TypeImage {
			continue
		}
		_, rects, err := nreader.ParsePosition(a.Data.AnnotationPosition, pageH)
		if err != nil || len(rects) != 1 {
			t.Fatalf("position = %s (%v)", a.Data.AnnotationPosition, err)
		}
		return rects[0], a.Data.AnnotationSortIndex
	}
	t.Fatal("stored image annotation missing")
	return pdfapi.Rect{}, ""
}

func TestNativeReaderImageResizeCorner(t *testing.T) {
	r, st, tt, key := imageFixture(t)
	pageH := r.pageH(0)
	dr, ok := r.imageDisplayRect(r.annots[0])
	if !ok {
		t.Fatal("no display rect")
	}
	before, _ := st.AnnotationImage(context.Background(), key)
	z := r.mainPane().layout.Zoom
	tt.Press(ui.Point{X: dr.X + dr.W, Y: dr.Y + dr.H}, 0)
	tt.MoveTo(ui.Point{X: dr.X + dr.W + 40*z, Y: dr.Y + dr.H + 30*z})
	wp3bSettle(tt, 2)
	if !r.imgResize.active {
		t.Fatal("resize did not start")
	}
	if wp3bAbsDiff(r.imgResize.rect.W(), 240) > 0.02 || wp3bAbsDiff(r.imgResize.rect.H(), 190) > 0.02 {
		t.Fatalf("live rect = %+v", r.imgResize.rect)
	}
	if rect, _ := imageStored(t, st, pageH); wp3bAbsDiff(rect.W(), 200) > 0.02 {
		t.Fatalf("stored during drag = %+v", rect)
	}
	tt.Release(ui.Point{X: dr.X + dr.W + 40*z, Y: dr.Y + dr.H + 30*z})
	wp3bSettle(tt, 3)
	rect, sortIndex := imageStored(t, st, pageH)
	if wp3bAbsDiff(rect.X1, 340) > 0.02 || wp3bAbsDiff(rect.Y1, 390) > 0.02 {
		t.Fatalf("stored rect = %+v", rect)
	}
	if sortIndex == "" {
		t.Fatal("sortIndex empty")
	}
	after, err := st.AnnotationImage(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before, after) {
		t.Fatal("stored image not updated")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(after))
	if err != nil {
		t.Fatal(err)
	}
	if wp3bAbsDiff(float32(cfg.Width), 480) > 2 || wp3bAbsDiff(float32(cfg.Height), 380) > 2 {
		t.Fatalf("image size = %dx%d", cfg.Width, cfg.Height)
	}

	r2, _, _ := newNoteReader(t, st)
	r2.loadAnnotations()
	if len(r2.annots) != 1 || wp3bAbsDiff(r2.annots[0].Rects[0].X1, 340) > 0.02 {
		t.Fatalf("reloaded image = %+v", r2.annots)
	}
}

func TestNativeReaderImageResizeEdgeAndMin(t *testing.T) {
	r, st, tt, _ := imageFixture(t)
	pageH := r.pageH(0)
	dr, _ := r.imageDisplayRect(r.annots[0])
	z := r.mainPane().layout.Zoom
	tt.Press(ui.Point{X: dr.X, Y: dr.Y + dr.H}, 0)
	tt.MoveTo(ui.Point{X: dr.X + 500*z, Y: dr.Y + dr.H - 500*z})
	tt.Release(ui.Point{X: dr.X + 500*z, Y: dr.Y + dr.H - 500*z})
	wp3bSettle(tt, 3)
	rect, _ := imageStored(t, st, pageH)
	if wp3bAbsDiff(rect.W(), 10) > 0.02 || wp3bAbsDiff(rect.H(), 10) > 0.02 {
		t.Fatalf("min size = %+v", rect)
	}
	if rect.X0 < 0 || rect.Y0 < 0 {
		t.Fatalf("left the page = %+v", rect)
	}
}

func TestNativeReaderImageResizeReadOnly(t *testing.T) {
	r, st, tt, _ := imageFixture(t)
	pageH := r.pageH(0)
	dr, _ := r.imageDisplayRect(r.annots[0])
	r.opts.ReadOnly = true
	wp3bSettle(tt, 2)
	tt.Press(ui.Point{X: dr.X + dr.W, Y: dr.Y + dr.H}, 0)
	tt.MoveTo(ui.Point{X: dr.X + dr.W + 40, Y: dr.Y + dr.H + 40})
	tt.Release(ui.Point{X: dr.X + dr.W + 40, Y: dr.Y + dr.H + 40})
	wp3bSettle(tt, 2)
	if r.imgResize.active {
		t.Fatal("resize started on a read-only document")
	}
	if rect, _ := imageStored(t, st, pageH); wp3bAbsDiff(rect.W(), 200) > 0.02 {
		t.Fatalf("rect changed = %+v", rect)
	}
}

func TestNativeReaderImageSelectAndEscape(t *testing.T) {
	r, st, tt, key := imageFixture(t)
	pageH := r.pageH(0)
	r.active = ""
	dr, _ := r.imageDisplayRect(r.annots[0])
	tt.ClickAt(ui.Point{X: dr.X + dr.W/2, Y: dr.Y + dr.H/2})
	wp3bSettle(tt, 2)
	if r.active != key {
		t.Fatalf("active = %q", r.active)
	}
	dr, _ = r.imageDisplayRect(r.annots[0])
	z := r.mainPane().layout.Zoom
	tt.Press(ui.Point{X: dr.X + dr.W, Y: dr.Y + dr.H}, 0)
	tt.MoveTo(ui.Point{X: dr.X + dr.W + 60*z, Y: dr.Y + dr.H + 60*z})
	wp3bSettle(tt, 2)
	tt.Key(0, ui.KeyEscape)
	tt.Release(ui.Point{X: dr.X + dr.W + 60*z, Y: dr.Y + dr.H + 60*z})
	wp3bSettle(tt, 2)
	if r.imgResize.active {
		t.Fatal("resize not cancelled")
	}
	if rect, _ := imageStored(t, st, pageH); wp3bAbsDiff(rect.W(), 200) > 0.02 {
		t.Fatalf("rect changed after Esc = %+v", rect)
	}
	if f := r.annots[0].Rects[0]; wp3bAbsDiff(f.W(), 200) > 0.02 {
		t.Fatalf("in-memory rect changed after Esc = %+v", f)
	}
}

func TestImageResizeStateMachineUnit(t *testing.T) {
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("missing test pdf")
	}
	doc, done := wp3bOpenReal(t, path)
	defer done()
	st := reader.NewMemoryAnnotations()
	r := wp3bNewReader(t, doc, nativeOptions{Key: "ATT00001", Store: st, LibraryID: 1, LibraryType: "user"})
	sz, _ := doc.Size(0)
	r.mainPane().layout = &nreader.Layout{
		Zoom:  1,
		Pages: []nreader.PageBox{{Index: 0, Points: sz, W: sz.W, H: sz.H}},
	}
	r.saveImageRegion(0, pdfapi.Rect{X0: 100, Y0: 200, X1: 300, Y1: 360})
	a := r.annots[0]
	r.imageResizeStart(a, imgHandleSE, 0, nreader.Point{X: 300, Y: 360})
	r.imageResizeMove(nreader.Point{X: 340, Y: 390})
	r.imageResizeCommit()
	rect, _ := imageStored(t, st, sz.H)
	if wp3bAbsDiff(rect.X1, 340) > 0.02 || wp3bAbsDiff(rect.Y1, 390) > 0.02 {
		t.Fatalf("unit stored rect = %+v", rect)
	}
}
