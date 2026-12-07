//go:build mygo_v0_pending

package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

func thumbReader(t *testing.T) (*nativeReader, *ui.Tester) {
	t.Helper()
	r, st, tt := eraserReader(t)
	r.saveImageRegion(0, pdfapi.Rect{X0: 100, Y0: 200, X1: 300, Y1: 360})
	settle(tt, 3)
	if len(r.annots) != 1 {
		t.Fatalf("annots = %d", len(r.annots))
	}
	if _, err := st.AnnotationImage(context.Background(), r.annots[0].Key); err != nil {
		t.Fatalf("image not saved: %v", err)
	}
	return r, tt
}

func waitThumb(t *testing.T, r *nativeReader, tt *ui.Tester, key string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		for _, a := range r.annots {
			if a.Key != key {
				continue
			}
			if _, ok := r.thumbBitmap(a); ok {
				settle(tt, 2)
				return
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("thumbnail never decoded")
}

func TestNativeReaderImageThumbBackfills(t *testing.T) {
	r, st, tt := eraserReader(t)
	a := nreader.Annotation{
		Key:          "IMGNOBLOB",
		Type:         nreader.TypeImage,
		Color:        "#ffd400",
		Page:         0,
		PageLabel:    "1",
		Rects:        []pdfapi.Rect{{X0: 100, Y0: 200, X1: 300, Y1: 300}},
		DateAdded:    isoNow(),
		DateModified: isoNow(),
	}
	a.SortIndex = nreader.SortIndex(0, 0, a.Rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	if b, err := st.AnnotationImage(context.Background(), a.Key); err == nil && len(b) > 0 {
		t.Fatal("fixture already has an image")
	}
	r.loadAnnotations()
	settle(tt, 3)
	waitThumb(t, r, tt, a.Key)
	b, err := st.AnnotationImage(context.Background(), a.Key)
	if err != nil || len(b) == 0 {
		t.Fatalf("image not backfilled: %d bytes, %v", len(b), err)
	}
	if !tt.HasText("图片批注缩略图") {
		t.Fatal("thumbnail missing after backfill")
	}
}
