package app

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func openReaderTestSQLiteStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	userLib := sync.Library{Type: "user", ID: 1}
	parent := map[string]any{"itemType": "book", "title": "Libro"}
	if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: "ITEM0001", Version: 1, Data: parent}); err != nil {
		t.Fatal(err)
	}
	att := map[string]any{
		"itemType":    "attachment",
		"parentItem":  "ITEM0001",
		"linkMode":    "imported_file",
		"contentType": "application/pdf",
		"filename":    "demo.pdf",
	}
	if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: "ATT00001", Version: 1, Data: att}); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestNativeReaderImageRegionSavesToSQLiteStore(t *testing.T) {
	st := openReaderTestSQLiteStore(t)
	doc, err := pdfapi.Demo{Pages: 2, Title: "Image region SQLite"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "demo.pdf",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
	})
	t.Cleanup(r.close)

	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 12)
	r.relayout(r.viewW)
	if err := tt.Click("图片区域"); err != nil {
		t.Fatalf("click image tool: %v", err)
	}
	settle(tt, 2)

	box := r.layout.Pages[0]
	x1 := r.canvasX + box.X - r.scrollX + 100
	y1 := r.canvasY + box.Y - r.scroll + 160
	tt.Press(ui.Point{X: x1, Y: y1}, 0)
	tt.MoveTo(ui.Point{X: x1 + 160, Y: y1 + 90})
	tt.Release(ui.Point{X: x1 + 160, Y: y1 + 90})
	settle(tt, 4)

	if len(r.annots) != 1 {
		t.Fatalf("annots = %d, status = %q", len(r.annots), r.status)
	}
	img := r.annots[0]
	if img.Type != nreader.TypeImage || len(img.Rects) == 0 || img.Rects[0].W() < 100 {
		t.Fatalf("image annotation = %+v", img)
	}
	ctx := context.Background()
	list, err := st.Annotations(ctx, "ATT00001")
	if err != nil || len(list) != 1 || list[0].Key != img.Key {
		t.Fatalf("stored annotations = %+v, err = %v", list, err)
	}
	raw, err := st.AnnotationImage(ctx, img.Key)
	if err != nil {
		t.Fatalf("AnnotationImage(%q): %v", img.Key, err)
	}
	decoded, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode(%d bytes): %v", len(raw), err)
	}
	if decoded.Bounds().Dx() < 100 || decoded.Bounds().Dy() < 50 {
		t.Fatalf("decoded bounds = %v", decoded.Bounds())
	}
}

type failingImageSQLiteStore struct {
	*store.Store
	err error
}

func (s *failingImageSQLiteStore) SaveAnnotationImage(ctx context.Context, key string, data []byte) error {
	if _, err := s.Store.Annotation(ctx, key); err != nil {
		return err
	}
	return s.err
}

func TestNativeReaderImageRegionRollsBackOnImageSaveError(t *testing.T) {
	base := openReaderTestSQLiteStore(t)
	st := &failingImageSQLiteStore{Store: base, err: errors.New("disk full")}
	doc, err := pdfapi.Demo{Pages: 2, Title: "Image region rollback"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "demo.pdf",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
	})
	t.Cleanup(r.close)

	r.saveImageRegion(0, pdfapi.Rect{X0: 100, Y0: 200, X1: 260, Y1: 320})

	if !strings.Contains(r.status, "图片保存失败") || !strings.Contains(r.status, "disk full") {
		t.Fatalf("status = %q, want 图片保存失败 with disk full", r.status)
	}
	if len(r.annots) != 0 {
		t.Fatalf("annots = %+v, want empty", r.annots)
	}
	list, err := base.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("orphaned annotations left in store: %+v", list)
	}
}
