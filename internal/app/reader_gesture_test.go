package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

type gestureCountStore struct {
	*reader.MemoryAnnotations
	saves    int
	deletes  int
	imgSaves int
}

func newGestureCountStore() *gestureCountStore {
	return &gestureCountStore{MemoryAnnotations: reader.NewMemoryAnnotations()}
}

func (s *gestureCountStore) SaveAnnotation(ctx context.Context, a reader.Annotation) error {
	s.saves++
	return s.MemoryAnnotations.SaveAnnotation(ctx, a)
}

func (s *gestureCountStore) DeleteAnnotation(ctx context.Context, key string) error {
	s.deletes++
	return s.MemoryAnnotations.DeleteAnnotation(ctx, key)
}

func (s *gestureCountStore) SaveAnnotationImage(ctx context.Context, key string, png []byte) error {
	s.imgSaves++
	return s.MemoryAnnotations.SaveAnnotationImage(ctx, key, png)
}

func newGestureReader(t *testing.T) (*nativeReader, *gestureCountStore, *ui.Tester) {
	t.Helper()
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("missing test pdf")
	}
	doc, done := openReal(t, path)
	st := newGestureCountStore()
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
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 12)
	r.relayout(r.viewW)
	return r, st, tt
}

func gestureScreen(r *nativeReader, page int, pageX, pageY float32) (float32, float32) {
	box := r.layout.Pages[page]
	z := r.layout.Zoom
	return r.canvasX + box.X - r.scrollX + pageX*z, r.canvasY + box.Y - r.scroll + pageY*z
}

func clonePaths(paths [][]nreader.Point) [][]nreader.Point {
	out := make([][]nreader.Point, len(paths))
	for i, p := range paths {
		out[i] = append([]nreader.Point(nil), p...)
	}
	return out
}

func TestGestureCancelInk(t *testing.T) {
	r, st, tt := newGestureReader(t)
	x0, y0 := gestureScreen(r, 0, 120, 300)
	r.tool = toolInk
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x0 + 40, Y: y0})
	tt.MoveTo(ui.Point{X: x0 + 80, Y: y0})
	if !r.dragInk || len(r.ink) < 2 {
		t.Fatalf("ink drag did not start: dragInk=%v len=%d", r.dragInk, len(r.ink))
	}
	tt.CancelPress()
	settle(tt, 2)
	if r.dragInk || r.ink != nil {
		t.Fatalf("ink drag survived cancel: dragInk=%v ink=%v", r.dragInk, r.ink)
	}
	if st.saves != 0 {
		t.Fatalf("SaveAnnotation called %d times on cancel", st.saves)
	}
	if len(r.annots) != 0 {
		t.Fatalf("annots = %+v, want empty", r.annots)
	}
	if len(r.annotHist.undo) != 0 {
		t.Fatalf("undo len = %d, want 0", len(r.annotHist.undo))
	}
}

func TestGestureCancelNoteDrag(t *testing.T) {
	needsAnnotCore(t)
	r, st, tt := newGestureReader(t)
	r.addNoteAt(0, nreader.Point{X: 200, Y: 300})
	settle(tt, 3)
	if len(r.annots) != 1 {
		t.Fatalf("note missing: %+v", r.annots)
	}
	origRect := r.annots[0].Rects[0]
	savesBefore := st.saves
	undoBefore := len(r.annotHist.undo)

	x, y := gestureScreen(r, 0, 200, 300)
	z := r.layout.Zoom
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + 60*z, Y: y + 80*z})
	settle(tt, 2)
	if !r.noteDrag.active || !r.noteDrag.moved {
		t.Fatalf("note drag did not start: %+v", r.noteDrag)
	}
	tt.SetFocused(false)
	settle(tt, 2)
	if r.noteDrag.active {
		t.Fatalf("note drag still active after blur: %+v", r.noteDrag)
	}
	if st.saves != savesBefore {
		t.Fatalf("SaveAnnotation called on blur: got %d, want %d", st.saves, savesBefore)
	}
	if len(r.annotHist.undo) != undoBefore {
		t.Fatalf("undo len = %d, want %d", len(r.annotHist.undo), undoBefore)
	}
	if r.annots[0].Rects[0] != origRect {
		t.Fatalf("in-memory rect changed = %+v, want %+v", r.annots[0].Rects[0], origRect)
	}
}

func TestGestureCancelImageResize(t *testing.T) {
	needsAnnotCore(t)
	r, st, tt := newGestureReader(t)
	r.saveImageRegion(0, pdfapi.Rect{X0: 100, Y0: 200, X1: 300, Y1: 360})
	settle(tt, 3)
	if len(r.annots) != 1 {
		t.Fatalf("image missing: %+v", r.annots)
	}
	origRect := r.annots[0].Rects[0]
	savesBefore := st.saves
	imgSavesBefore := st.imgSaves
	undoBefore := len(r.annotHist.undo)

	dr, ok := r.imageDisplayRect(r.annots[0])
	if !ok {
		t.Fatal("no image display rect")
	}
	z := r.layout.Zoom
	tt.Press(ui.Point{X: dr.X + dr.W, Y: dr.Y + dr.H}, 0)
	tt.MoveTo(ui.Point{X: dr.X + dr.W + 40*z, Y: dr.Y + dr.H + 30*z})
	settle(tt, 2)
	if !r.imgResize.active {
		t.Fatal("image resize did not start")
	}
	tt.CancelPress()
	settle(tt, 2)
	if r.imgResize.active {
		t.Fatal("image resize still active after cancel")
	}
	if st.saves != savesBefore || st.imgSaves != imgSavesBefore {
		t.Fatalf("store modified on cancel: saves=%d/%d imgSaves=%d/%d", st.saves, savesBefore, st.imgSaves, imgSavesBefore)
	}
	if len(r.annotHist.undo) != undoBefore {
		t.Fatalf("undo len = %d, want %d", len(r.annotHist.undo), undoBefore)
	}
	if r.annots[0].Rects[0] != origRect {
		t.Fatalf("image rect changed = %+v, want %+v", r.annots[0].Rects[0], origRect)
	}
}

func TestGestureCancelHighlightSelection(t *testing.T) {
	t.Run("PDF", func(t *testing.T) {
		r, st, tt := newGestureReader(t)
		p0, err := r.tl.Page(context.Background(), 0)
		if err != nil || len(p0.Chars) < 2 {
			t.Fatalf("page text = %v", err)
		}
		var first, last nreader.Char
		found := false
		for i := 0; i < len(p0.Chars); {
			line := p0.Chars[i].Line
			j := i
			for j < len(p0.Chars) && p0.Chars[j].Line == line {
				j++
			}
			if j-i >= 5 {
				first = p0.Chars[i]
				last = p0.Chars[j-1]
				found = true
				break
			}
			i = j
		}
		if !found {
			t.Fatal("no usable text line on page 0")
		}
		x0, y0 := gestureScreen(r, 0, first.Rect.X0+1, (first.Rect.Y0+first.Rect.Y1)/2)
		x1, y1 := gestureScreen(r, 0, last.Rect.X1-1, (last.Rect.Y0+last.Rect.Y1)/2)

		r.tool = toolHighlight
		tt.Press(ui.Point{X: x0, Y: y0}, 0)
		tt.MoveTo(ui.Point{X: x1, Y: y1})
		if !r.drag || r.sel.Empty() {
			t.Fatalf("selection drag did not populate: drag=%v empty=%v", r.drag, r.sel.Empty())
		}
		tt.CancelPress()
		settle(tt, 2)
		if r.drag || !r.sel.Empty() {
			t.Fatalf("selection survived cancel: drag=%v sel=%+v", r.drag, r.sel)
		}
		if st.saves != 0 || len(r.annots) != 0 || len(r.annotHist.undo) != 0 {
			t.Fatalf("highlight saved on cancel: saves=%d annots=%d undo=%d", st.saves, len(r.annots), len(r.annotHist.undo))
		}
	})
}

func TestGestureCancelEraserRestoresPaths(t *testing.T) {
	needsAnnotCore(t)
	r, st, tt := newGestureReader(t)
	x0, y0 := gestureScreen(r, 0, 120, 300)
	rdDrawInk(t, r, tt, x0, y0)
	origPaths := clonePaths(r.annots[0].Paths)
	savesBefore := st.saves
	undoBefore := len(r.annotHist.undo)

	r.tool = toolEraser
	cx := x0 + 60
	tt.Press(ui.Point{X: cx, Y: y0 - 40}, 0)
	tt.MoveTo(ui.Point{X: cx, Y: y0})
	tt.MoveTo(ui.Point{X: cx, Y: y0 + 40})
	if !r.erase.active || len(r.annots[0].Paths) == len(origPaths) {
		t.Fatalf("eraser did not split paths mid-drag: active=%v paths=%+v", r.erase.active, r.annots[0].Paths)
	}
	tt.CancelPress()
	settle(tt, 2)
	if r.erase.active {
		t.Fatal("eraser still active after cancel")
	}
	if st.saves != savesBefore {
		t.Fatalf("SaveAnnotation called on cancel: got %d, want %d", st.saves, savesBefore)
	}
	if len(r.annotHist.undo) != undoBefore {
		t.Fatalf("undo len = %d, want %d", len(r.annotHist.undo), undoBefore)
	}
	if !reflect.DeepEqual(r.annots[0].Paths, origPaths) {
		t.Fatalf("paths not restored: got %+v, want %+v", r.annots[0].Paths, origPaths)
	}
}

func TestGestureEscapeStopsEraser(t *testing.T) {
	needsAnnotCore(t)
	r, st, tt := newGestureReader(t)
	x0, y0 := gestureScreen(r, 0, 120, 300)
	rdDrawInk(t, r, tt, x0, y0)
	origPaths := clonePaths(r.annots[0].Paths)
	savesBefore := st.saves
	undoBefore := len(r.annotHist.undo)

	r.tool = toolEraser
	cx := x0 + 60
	tt.Press(ui.Point{X: cx, Y: y0 - 40}, 0)
	tt.MoveTo(ui.Point{X: cx, Y: y0})
	tt.Key(0, ui.KeyEscape)
	tt.Release(ui.Point{X: cx, Y: y0 + 40})
	settle(tt, 2)
	if r.tool != toolSelect {
		t.Fatalf("tool after Esc = %d, want toolSelect (%d)", r.tool, toolSelect)
	}
	if r.erase.active {
		t.Fatal("eraser still active after Esc")
	}
	if st.saves != savesBefore {
		t.Fatalf("SaveAnnotation called after Esc: got %d, want %d", st.saves, savesBefore)
	}
	if len(r.annotHist.undo) != undoBefore {
		t.Fatalf("undo len = %d, want %d", len(r.annotHist.undo), undoBefore)
	}
	if !reflect.DeepEqual(r.annots[0].Paths, origPaths) {
		t.Fatalf("paths not restored on Esc: got %+v, want %+v", r.annots[0].Paths, origPaths)
	}
}

func TestGestureClickImageHandleDoesNotSave(t *testing.T) {
	needsAnnotCore(t)
	r, st, tt := newGestureReader(t)
	r.saveImageRegion(0, pdfapi.Rect{X0: 100, Y0: 200, X1: 300, Y1: 360})
	settle(tt, 3)
	savesBefore := st.saves
	imgSavesBefore := st.imgSaves
	undoBefore := len(r.annotHist.undo)

	dr, ok := r.imageDisplayRect(r.annots[0])
	if !ok {
		t.Fatal("no display rect")
	}
	tt.Press(ui.Point{X: dr.X + dr.W, Y: dr.Y + dr.H}, 0)
	tt.MoveTo(ui.Point{X: dr.X + dr.W + 2, Y: dr.Y + dr.H + 2})
	tt.Release(ui.Point{X: dr.X + dr.W + 2, Y: dr.Y + dr.H + 2})
	settle(tt, 2)
	if r.imgResize.active {
		t.Fatal("imgResize still active after click")
	}
	if st.saves != savesBefore || st.imgSaves != imgSavesBefore {
		t.Fatalf("clicking image handle wrote to store: saves=%d/%d imgSaves=%d/%d", st.saves, savesBefore, st.imgSaves, imgSavesBefore)
	}
	if len(r.annotHist.undo) != undoBefore {
		t.Fatalf("undo len = %d, want %d", len(r.annotHist.undo), undoBefore)
	}
}

func TestGestureSlopThresholdsWithZoom(t *testing.T) {
	t.Run("InkBelowSlopDoesNotSave", func(t *testing.T) {
		r, st, tt := newGestureReader(t)
		x0, y0 := gestureScreen(r, 0, 120, 300)
		r.tool = toolInk
		tt.Press(ui.Point{X: x0, Y: y0}, 0)
		tt.MoveTo(ui.Point{X: x0 + 2, Y: y0 + 2})
		tt.Release(ui.Point{X: x0 + 2, Y: y0 + 2})
		settle(tt, 2)
		if st.saves != 0 || len(r.annots) != 0 {
			t.Fatalf("short ink stroke saved: saves=%d annots=%d", st.saves, len(r.annots))
		}
	})

	t.Run("NoteDragThresholdFollowsScreenPixels", func(t *testing.T) {
		r, _, tt := newGestureReader(t)
		r.addNoteAt(0, nreader.Point{X: 200, Y: 300})
		settle(tt, 3)
		r.fit = false
		r.zoom = 0.5
		r.relayout(r.viewW)
		settle(tt, 2)
		x, y := gestureScreen(r, 0, 200, 300)
		// 3px on screen at zoom 0.5 is 6pt (> old fixed 4pt, <= 4px/0.5=8pt).
		tt.Press(ui.Point{X: x, Y: y}, 0)
		tt.MoveTo(ui.Point{X: x + 3, Y: y})
		if r.noteDrag.moved {
			t.Fatalf("note drag triggered at 3px screen move (zoom=0.5): %+v", r.noteDrag)
		}
		tt.CancelPress()
		settle(tt, 2)
	})

	t.Run("TextDragThresholdFollowsScreenPixels", func(t *testing.T) {
		r, tt, rect := rdTextDragReader(t)
		r.fit = false
		r.zoom = 0.5
		r.relayout(r.viewW)
		settle(tt, 2)
		x, y := gestureScreen(r, 0, (rect.X0+rect.X1)/2, (rect.Y0+rect.Y1)/2)
		// 3px on screen at zoom 0.5 is 6pt (> old fixed 4pt, <= 4px/0.5=8pt).
		tt.Press(ui.Point{X: x, Y: y}, 0)
		tt.MoveTo(ui.Point{X: x + 3, Y: y})
		if r.textDrag.moved {
			t.Fatalf("text drag triggered at 3px screen move (zoom=0.5): %+v", r.textDrag)
		}
		tt.CancelPress()
		settle(tt, 2)
	})

	t.Run("NilLayoutSlopPt", func(t *testing.T) {
		r := &nativeReader{readerPane: newReaderPane()}
		if got := r.gestureSlopPt(); got != gestureSlopPx {
			t.Fatalf("gestureSlopPt with nil layout = %v, want %v", got, float32(gestureSlopPx))
		}
	})
}

func rdTextDragReader(t *testing.T) (*nativeReader, *ui.Tester, pdfapi.Rect) {
	t.Helper()
	needsAnnotCore(t)
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("missing test pdf")
	}
	doc, done := openReal(t, path)
	st := reader.NewMemoryAnnotations()
	r := newNativeReader(doc, nativeOptions{Key: "ATT00001", Title: "en.pdf", Author: "Gabi", Store: st, LibraryID: 1, LibraryType: "user"})
	t.Cleanup(func() {
		r.close()
		done()
	})
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 12)
	r.relayout(r.viewW)
	rect := pdfapi.Rect{X0: 72, Y0: 120, X1: 272, Y1: 184}
	pageH := r.pageH(0)
	pos := nreader.Position{PageIndex: 0, FontSize: 14, Rects: [][4]float64{{float64(rect.X0), float64(pageH - rect.Y1), float64(rect.X1), float64(pageH - rect.Y0)}}}
	raw, err := json.Marshal(pos)
	if err != nil {
		t.Fatal(err)
	}
	err = st.SaveAnnotation(context.Background(), reader.Annotation{Key: "TXTDRAG1", Data: reader.AnnotationData{
		Key: "TXTDRAG1", ItemType: "annotation", ParentItem: "ATT00001", AnnotationType: nreader.TypeText,
		AnnotationText: "拖动的文本注释", AnnotationColor: "#2ea8e5", AnnotationPageLabel: "1",
		AnnotationSortIndex: "00001|00000100|00150", AnnotationPosition: string(raw),
	}})
	if err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.changed()
	settle(tt, 3)
	return r, tt, rect
}
