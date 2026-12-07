//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

type failingSaveStore struct {
	*reader.MemoryAnnotations
	saveErr error
}

func (s *failingSaveStore) SaveAnnotation(ctx context.Context, a reader.Annotation) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	return s.MemoryAnnotations.SaveAnnotation(ctx, a)
}

type slowThumbStore struct {
	*reader.MemoryAnnotations
	delay func()
}

func (s *slowThumbStore) AnnotationImage(ctx context.Context, key string) ([]byte, error) {
	if s.delay != nil {
		s.delay()
	}
	return s.MemoryAnnotations.AnnotationImage(ctx, key)
}

func TestThumbReleaseWhileLoadingNoRace(t *testing.T) {
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("missing test pdf")
	}
	doc, done := openReal(t, path)
	entered := make(chan struct{}, 6)
	gate := make(chan struct{})
	st := &slowThumbStore{
		MemoryAnnotations: reader.NewMemoryAnnotations(),
		delay: func() {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-gate
		},
	}
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "en.pdf",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
	})
	t.Cleanup(func() {
		if r.doc != nil {
			r.close()
		}
		done()
	})
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 6)
	r.relayout(r.viewW)

	var annots []nreader.Annotation
	for i := 0; i < 6; i++ {
		y0 := float32(100 + i*60)
		a := nreader.Annotation{
			Key:          "IMGTHM0" + string(rune('1'+i)),
			Type:         nreader.TypeImage,
			Color:        "#ffd400",
			Page:         0,
			PageLabel:    "1",
			Rects:        []pdfapi.Rect{{X0: 100, Y0: y0, X1: 280, Y1: y0 + 50}},
			DateAdded:    isoNow(),
			DateModified: isoNow(),
		}
		a.SortIndex = nreader.SortIndex(0, i, a.Rects)
		if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
			t.Fatal(err)
		}
		annots = append(annots, a)
	}
	r.loadAnnotations()
	for _, a := range annots {
		r.thumbVisible(a)
	}
	// Wait until at least one thumbnail goroutine is in flight, then unblock and release immediately.
	<-entered
	close(gate)
	r.releaseDocument()

	// Calling thumbVisible or loadThumb after release must not panic or touch r.doc.
	after := nreader.Annotation{
		Key:   "IMGAFTER",
		Type:  nreader.TypeImage,
		Page:  0,
		Rects: []pdfapi.Rect{{X0: 100, Y0: 100, X1: 200, Y1: 200}},
	}
	r.thumbVisible(after)
	if got := cap(r.imgThumbs.semaphore()); got != 4 {
		t.Fatalf("thumb semaphore cap = %d, want 4", got)
	}
	r.imgThumbs.wg.Add(1)
	r.loadThumb(thumbKey{key: after.Key, sig: thumbSig(after.Rects)}, after.Page, after.Rects[0])
}

func TestThumbCloseWhileLoadingNoRace(t *testing.T) {
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("missing test pdf")
	}
	doc, done := openReal(t, path)
	entered := make(chan struct{}, 6)
	gate := make(chan struct{})
	st := &slowThumbStore{
		MemoryAnnotations: reader.NewMemoryAnnotations(),
		delay: func() {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-gate
		},
	}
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
	settle(tt, 6)
	r.relayout(r.viewW)

	var annots []nreader.Annotation
	for i := 0; i < 6; i++ {
		y0 := float32(100 + i*60)
		a := nreader.Annotation{
			Key:          "IMGCLS0" + string(rune('1'+i)),
			Type:         nreader.TypeImage,
			Color:        "#ffd400",
			Page:         0,
			PageLabel:    "1",
			Rects:        []pdfapi.Rect{{X0: 100, Y0: y0, X1: 280, Y1: y0 + 50}},
			DateAdded:    isoNow(),
			DateModified: isoNow(),
		}
		a.SortIndex = nreader.SortIndex(0, i, a.Rects)
		if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
			t.Fatal(err)
		}
		annots = append(annots, a)
	}
	r.loadAnnotations()
	for _, a := range annots {
		r.thumbVisible(a)
	}
	// Wait until thumbnail goroutine is in flight, then unblock and immediately close via r.close().
	<-entered
	close(gate)
	r.close()

	// Calling close() when r.doc is already nil (e.g. after releaseDocument) must not panic.
	doc2, done2 := openReal(t, path)
	r2 := newNativeReader(doc2, nativeOptions{
		Key:         "ATT00002",
		Title:       "en.pdf",
		Author:      "Gabi",
		Store:       reader.NewMemoryAnnotations(),
		LibraryID:   1,
		LibraryType: "user",
	})
	t.Cleanup(done2)
	r2.releaseDocument()
	r2.close()
}

func TestAnnotColorAndTagSaveErrorRollback(t *testing.T) {
	doc, err := pdfapi.Demo{Pages: 2, Title: "test.pdf"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	mem := reader.NewMemoryAnnotations()
	st := &failingSaveStore{MemoryAnnotations: mem}
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "test.pdf",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
	})
	t.Cleanup(r.close)

	origMod := "2026-01-01T00:00:00Z"
	a := nreader.Annotation{
		Key:          "ANN00001",
		Type:         nreader.TypeHighlight,
		Text:         "hola",
		Color:        "#ffd400",
		Tags:         []string{"keep"},
		Page:         0,
		PageLabel:    "1",
		Rects:        []pdfapi.Rect{{X0: 50, Y0: 50, X1: 120, Y1: 70}},
		DateAdded:    origMod,
		DateModified: origMod,
	}
	if err := mem.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	if len(r.annots) != 1 {
		t.Fatalf("annots = %d", len(r.annots))
	}

	st.saveErr = errors.New("disk full")

	r.setColor("ANN00001", "#ff6666")
	if r.annots[0].Color != "#ffd400" {
		t.Fatalf("color not rolled back: got %q, want #ffd400", r.annots[0].Color)
	}
	if r.annots[0].DateModified != origMod {
		t.Fatalf("DateModified not rolled back: got %q, want %q", r.annots[0].DateModified, origMod)
	}
	if !strings.Contains(r.status, "保存失败") {
		t.Fatalf("status = %q, want 保存失败", r.status)
	}
	saved, err := mem.Annotation(context.Background(), "ANN00001")
	if err != nil || saved.Data.AnnotationColor != "#ffd400" {
		t.Fatalf("store color = %q, err = %v", saved.Data.AnnotationColor, err)
	}

	r.status = ""
	r.setTags("ANN00001", []string{"newtag"})
	if len(r.annots[0].Tags) != 1 || r.annots[0].Tags[0] != "keep" {
		t.Fatalf("tags not rolled back: got %v, want [keep]", r.annots[0].Tags)
	}
	if r.annots[0].DateModified != origMod {
		t.Fatalf("DateModified after tag err = %q, want %q", r.annots[0].DateModified, origMod)
	}
	if !strings.Contains(r.status, "保存失败") {
		t.Fatalf("status = %q, want 保存失败", r.status)
	}
	saved, err = mem.Annotation(context.Background(), "ANN00001")
	if err != nil || len(saved.Data.Tags) != 1 || saved.Data.Tags[0].Tag != "keep" {
		t.Fatalf("store tags = %+v, err = %v", saved.Data.Tags, err)
	}
}

func TestOCRDoneRunsIOInBackgroundAndUpdatesUI(t *testing.T) {
	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	r := ocrTestReader(t, a, att, key, path)
	tt := ui.NewTester(r.view, 1200, 900)
	settle(tt, 2)

	orig, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	job := &ocrJob{
		attID: att,
		key:   key,
		path:  path,
		state: ocrRunning,
		sum:   sha256.Sum256(orig),
	}
	if a.ocrJobs == nil {
		a.ocrJobs = map[string]*ocrJob{}
	}
	a.ocrJobs[key] = job

	out := ocrOutcome{
		state:    ocrFinished,
		ocrPages: 1,
		data:     orig,
		fulltext: "hola mundo bg safety",
	}

	a.ocrDone(job, out)
	if job.written {
		t.Fatal("ocrDone wrote file synchronously on UI thread instead of using a.bg")
	}
	if job.state != ocrRunning {
		t.Fatalf("ocrDone mutated job.state synchronously: got %d, want %d", job.state, ocrRunning)
	}

	// Render frames while background finish is in flight to verify no data race with ocrStrip.
	tt.Frame()
	a.settle()
	tt.Frame()

	if job.state != ocrFinished || !job.written {
		t.Fatalf("after settle job = %+v", job)
	}
	if r.ocrScanned {
		t.Fatal("reader still marked as scanned")
	}
}

func TestOCRDoneChangedFileInBackground(t *testing.T) {
	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	_ = ocrTestReader(t, a, att, key, path)

	orig, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := []byte("%PDF-1.4 changed-on-disk")
	if err := os.WriteFile(path, changed, 0o644); err != nil {
		t.Fatal(err)
	}

	job := &ocrJob{
		attID: att,
		key:   key,
		path:  path,
		state: ocrRunning,
		sum:   sha256.Sum256(orig),
	}
	if a.ocrJobs == nil {
		a.ocrJobs = map[string]*ocrJob{}
	}
	a.ocrJobs[key] = job

	a.ocrDone(job, ocrOutcome{
		state:    ocrFinished,
		ocrPages: 1,
		data:     orig,
	})
	a.settle()

	if job.state != ocrFailed || job.msg != ocrChangedMsg || job.written {
		t.Fatalf("job = %+v", job)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(changed) {
		t.Fatal("file overwritten despite hash mismatch")
	}
}
