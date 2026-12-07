//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func undoReader(t *testing.T) (*nativeReader, *reader.MemoryAnnotations, *ui.Tester, string) {
	t.Helper()
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("missing test pdf")
	}
	doc, done := openReal(t, path)
	st := reader.NewMemoryAnnotations()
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
	return r, st, tt, path
}

func seedUndoAnnotation(t *testing.T, r *nativeReader, st *reader.MemoryAnnotations, tt *ui.Tester, kind, color, comment string) nreader.Annotation {
	t.Helper()
	rects := []pdfapi.Rect{{X0: 72, Y0: 200, X1: 400, Y1: 212}}
	a := nreader.Annotation{Key: "UNDO0001", Type: kind, Page: 0, PageLabel: "1", Rects: rects, Color: color, Comment: comment}
	if kind == nreader.TypeText {
		a.FontSize = textToolFontSize
		a.Position = string(nreader.TextPositionJSON(0, rects, 792, textToolFontSize, 0))
	}
	a.SortIndex = nreader.SortIndex(0, 0, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.active = a.Key
	settle(tt, 3)
	return a
}

func storedAnnotations(t *testing.T, st *reader.MemoryAnnotations) []reader.Annotation {
	t.Helper()
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func annotSignature(annots []nreader.Annotation) []string {
	out := make([]string, 0, len(annots))
	for _, a := range annots {
		out = append(out, strings.Join([]string{a.Key, a.Type, a.Color, a.Comment, a.PageLabel, a.SortIndex, a.Position}, "|"))
	}
	return out
}

func wantSignature(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("annots =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestNativeReaderUndoDelete(t *testing.T) {
	r, st, tt, _ := undoReader(t)
	seed := seedUndoAnnotation(t, r, st, tt, nreader.TypeHighlight, "#ff6666", "评论")
	if !r.deleteAnnotation(seed.Key) {
		t.Fatal("delete failed")
	}
	settle(tt, 2)
	if len(r.annots) != 0 || len(storedAnnotations(t, st)) != 0 {
		t.Fatalf("delete left annots=%+v", r.annots)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	settle(tt, 2)
	if len(r.annots) != 1 || r.annots[0].Comment != "评论" || r.annots[0].Color != "#ff6666" {
		t.Fatalf("undo delete = %+v", r.annots)
	}
	list := storedAnnotations(t, st)
	if len(list) != 1 || list[0].Key != seed.Key || list[0].Data.AnnotationComment != "评论" {
		t.Fatalf("undo delete stored = %+v", list)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	settle(tt, 2)
	if len(r.annots) != 0 || len(storedAnnotations(t, st)) != 0 {
		t.Fatalf("redo delete = %+v", r.annots)
	}
}
