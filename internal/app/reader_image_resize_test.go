//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"image"
	_ "image/png"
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
	settle(tt, 3)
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
	z := r.layout.Zoom
	tt.Press(dr.X+dr.W, dr.Y+dr.H)
	tt.Move(dr.X+dr.W+40*z, dr.Y+dr.H+30*z)
	settle(tt, 2)
	if !r.imgResize.active {
		t.Fatal("resize did not start")
	}
	if absDiff(r.imgResize.rect.W(), 240) > 0.02 || absDiff(r.imgResize.rect.H(), 190) > 0.02 {
		t.Fatalf("live rect = %+v", r.imgResize.rect)
	}
	if rect, _ := imageStored(t, st, pageH); absDiff(rect.W(), 200) > 0.02 {
		t.Fatalf("stored during drag = %+v", rect)
	}
	tt.Release(dr.X+dr.W+40*z, dr.Y+dr.H+30*z)
	settle(tt, 3)
	rect, sortIndex := imageStored(t, st, pageH)
	if absDiff(rect.X1, 340) > 0.02 || absDiff(rect.Y1, 390) > 0.02 {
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
	if absDiff(float32(cfg.Width), 480) > 2 || absDiff(float32(cfg.Height), 380) > 2 {
		t.Fatalf("image size = %dx%d", cfg.Width, cfg.Height)
	}

	r2, _, _ := newNoteReader(t, st)
	r2.loadAnnotations()
	if len(r2.annots) != 1 || absDiff(r2.annots[0].Rects[0].X1, 340) > 0.02 {
		t.Fatalf("reloaded image = %+v", r2.annots)
	}
}

func TestNativeReaderImageResizeEdgeAndMin(t *testing.T) {
	r, st, tt, _ := imageFixture(t)
	pageH := r.pageH(0)
	dr, _ := r.imageDisplayRect(r.annots[0])
	z := r.layout.Zoom
	tt.Press(dr.X, dr.Y+dr.H)
	tt.Move(dr.X+500*z, dr.Y+dr.H-500*z)
	tt.Release(dr.X+500*z, dr.Y+dr.H-500*z)
	settle(tt, 3)
	rect, _ := imageStored(t, st, pageH)
	if absDiff(rect.W(), 10) > 0.02 || absDiff(rect.H(), 10) > 0.02 {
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
	settle(tt, 2)
	tt.Press(dr.X+dr.W, dr.Y+dr.H)
	tt.Move(dr.X+dr.W+40, dr.Y+dr.H+40)
	tt.Release(dr.X+dr.W+40, dr.Y+dr.H+40)
	settle(tt, 2)
	if r.imgResize.active {
		t.Fatal("resize started on a read-only document")
	}
	if rect, _ := imageStored(t, st, pageH); absDiff(rect.W(), 200) > 0.02 {
		t.Fatalf("rect changed = %+v", rect)
	}
}

func TestNativeReaderImageSelectAndEscape(t *testing.T) {
	r, st, tt, key := imageFixture(t)
	pageH := r.pageH(0)
	r.active = ""
	dr, _ := r.imageDisplayRect(r.annots[0])
	tt.ClickAt(dr.X+dr.W/2, dr.Y+dr.H/2)
	settle(tt, 2)
	if r.active != key {
		t.Fatalf("active = %q", r.active)
	}
	dr, _ = r.imageDisplayRect(r.annots[0])
	z := r.layout.Zoom
	tt.Press(dr.X+dr.W, dr.Y+dr.H)
	tt.Move(dr.X+dr.W+60*z, dr.Y+dr.H+60*z)
	settle(tt, 2)
	tt.Key(0, ui.KeyEscape)
	tt.Release(dr.X+dr.W+60*z, dr.Y+dr.H+60*z)
	settle(tt, 2)
	if r.imgResize.active {
		t.Fatal("resize not cancelled")
	}
	if rect, _ := imageStored(t, st, pageH); absDiff(rect.W(), 200) > 0.02 {
		t.Fatalf("rect changed after Esc = %+v", rect)
	}
	if f := r.annots[0].Rects[0]; absDiff(f.W(), 200) > 0.02 {
		t.Fatalf("in-memory rect changed after Esc = %+v", f)
	}
}
