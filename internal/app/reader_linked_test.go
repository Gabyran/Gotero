//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/reader"
)

func copyReaderPDF(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "reader", "testdata", "en.pdf"))
	if err != nil {
		t.Skipf("missing test pdf: %v", err)
	}
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func waitFirstPage(t *testing.T, a *App, att int64) {
	t.Helper()
	tt := ui.NewTester(a.rootView, 1240, 900)
	tt.Frame()
	a.openTab(att)
	if !waitActivePage(tt, a, 20*time.Second) {
		t.Fatalf("first page never rendered, status = %q", a.status)
	}
	r := a.activeReader()
	if r == nil || r.pages < 1 {
		t.Fatalf("reader = %+v", r)
	}
	if got := r.currentPage(); got != 0 {
		t.Fatalf("page %d, want first page", got)
	}
}

func TestReaderOpensLinkedAbsolutePDF(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "Libro enlazado", "Autora", "2003")
	src := copyReaderPDF(t, t.TempDir(), "enlazado.pdf")
	att := addRelativeAttachment(t, a, book, "application/pdf", src)
	t.Cleanup(a.closeAllTabs)
	waitFirstPage(t, a, att)
	if raw, _, err := a.st.AttachmentPath(att); err != nil || raw != src {
		t.Fatalf("path = %q %v", raw, err)
	}
}

func TestReaderOpensLinkedBaseDirPDF(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "Libro relativo", "Autora", "2005")
	base := t.TempDir()
	file := copyReaderPDF(t, base, "papeles/relativo.pdf")
	if err := a.st.SetPref(prefBaseDir, base); err != nil {
		t.Fatal(err)
	}
	att := addRelativeAttachment(t, a, book, "application/pdf", "attachments:papeles/relativo.pdf")
	t.Cleanup(a.closeAllTabs)
	waitFirstPage(t, a, att)
	if got, err := a.st.AttachmentLocalPath(att); err != nil || got != file {
		t.Fatalf("local path = %q %v, want %q", got, err, file)
	}
}

func saveLinkedHighlight(t *testing.T, a *App, key string) string {
	t.Helper()
	hl := reader.Annotation{
		Key: "LINKHL01",
		Data: reader.AnnotationData{
			Key:                  "LINKHL01",
			ItemType:             "annotation",
			ParentItem:           key,
			AnnotationType:       "highlight",
			AnnotationText:       "texto enlazado",
			AnnotationColor:      "#ffd400",
			AnnotationPageLabel:  "1",
			AnnotationSortIndex:  "00001|000000|00001",
			AnnotationPosition:   `{"pageIndex":0,"rects":[[100,600,300,620]]}`,
			AnnotationAuthorName: "Prueba",
			DateAdded:            "2024-01-01T00:00:00Z",
			DateModified:         "2024-01-01T00:00:00Z",
		},
	}
	if err := a.st.SaveAnnotation(context.Background(), hl); err != nil {
		t.Fatal(err)
	}
	return hl.Key
}

func TestReaderLinkedHighlightSurvivesReopen(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "Libro con resalte", "Autora", "2007")
	src := copyReaderPDF(t, t.TempDir(), "resaltado.pdf")
	att := addRelativeAttachment(t, a, book, "application/pdf", src)
	t.Cleanup(a.closeAllTabs)
	key, err := a.st.ItemKey(att)
	if err != nil {
		t.Fatal(err)
	}
	waitFirstPage(t, a, att)
	hlKey := saveLinkedHighlight(t, a, key)
	a.closeAllTabs()
	waitFirstPage(t, a, att)
	r := a.activeReader()
	if r == nil || len(r.annots) != 1 {
		t.Fatalf("annotations after reopen = %+v", r)
	}
	if r.annots[0].Key != hlKey || r.annots[0].Type != "highlight" || r.annots[0].Page != 0 {
		t.Fatalf("annotation = %+v", r.annots[0])
	}
}
