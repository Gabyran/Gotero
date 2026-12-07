package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func thumbReader(t *testing.T) (*nativeReader, *reader.MemoryAnnotations, *ui.Tester) {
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
	r := wp3bNewReader(t, doc, opts)
	t.Cleanup(func() {
		r.imgThumbs.setClosed(true)
		r.imgThumbs.wait()
		r.close()
		done()
	})
	tt := newV1Tester(t, wp3bSidebarHarness(r), 1240, 900)
	wp3bSettle(tt, 4)
	return r, st, tt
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
				wp3bSettle(tt, 3)
				return
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("thumbnail never decoded")
}

func TestNativeReaderImageThumbBackfills(t *testing.T) {
	r, st, tt := thumbReader(t)
	a := nreader.Annotation{
		Key:          "IMGNOBLOB",
		Type:         nreader.TypeImage,
		Color:        "#ffd400",
		Page:         0,
		PageLabel:    "1",
		Rects:        []pdfapi.Rect{{X0: 100, Y0: 200, X1: 300, Y1: 300}},
		DateAdded:    wp3bIsoNow(),
		DateModified: wp3bIsoNow(),
	}
	a.SortIndex = nreader.SortIndex(0, 0, a.Rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	if b, err := st.AnnotationImage(context.Background(), a.Key); err == nil && len(b) > 0 {
		t.Fatal("fixture already has an image")
	}
	r.loadAnnotations()
	wp3bSettle(tt, 3)
	waitThumb(t, r, tt, a.Key)
	b, err := st.AnnotationImage(context.Background(), a.Key)
	if err != nil || len(b) == 0 {
		t.Fatalf("image not backfilled: %d bytes, %v", len(b), err)
	}
	if _, ok := tt.Find("图片批注缩略图"); !ok && !tt.HasText("图片批注缩略图") {
		t.Fatal("thumbnail missing after backfill")
	}
}
