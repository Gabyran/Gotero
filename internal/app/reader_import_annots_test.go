package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gotero/internal/pdf"
	"gotero/internal/pdf/zotero"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
	"gotero/internal/store"
)

func wp3bCopyExportFixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("testdata", "export", name)
	if _, err := os.Stat(src); err != nil {
		src = filepath.Join("..", "pdf", "zotero", "testdata", name)
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	dst := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(dst, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

func wp3bImportApp(t *testing.T) *App {
	t.Helper()
	a := newV1App(t)
	if err := a.st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	a.load()
	return a
}

func importPDFFixture(t *testing.T) (*App, int64, string) {
	t.Helper()
	a := wp3bImportApp(t)
	book := wp3bAddBook(t, a, "Libro importado", "Autora", "2010")
	bookID, err := a.st.ItemIDByKey(1, book.Key)
	if err != nil || bookID == 0 {
		t.Fatalf("book id %d %v", bookID, err)
	}
	src := wp3bCopyExportFixture(t, "annots.pdf")
	att, err := a.st.AddAttachment(bookID, src, false)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	path := wp3bAttachmentStoragePath(t, a, att)
	return a, att, path
}

func importPDFKey(t *testing.T, a *App, att int64) string {
	t.Helper()
	key, err := a.st.ItemKey(att)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestImportPDFAnnotationsMarksExternalReadOnly(t *testing.T) {
	a, att, path := importPDFFixture(t)
	if _, err := a.filePathOf(att); err != nil || path == "" {
		// When WP-4b filePathOf is stubbed, importPDFAnnotations returns early; verify via WP-4b guard if needed.
		if f, ferr := a.filePathOf(att); ferr == nil && f == "" {
			needsWP(t, "WP-4b", "filePathOf")
		}
	}
	ctx := context.Background()
	key := importPDFKey(t, a, att)
	res, err := a.importPDFAnnotations(ctx, att, key)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.imported == 0 {
		t.Fatal("no annotations were imported")
	}
	list, err := a.st.Annotations(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != res.imported {
		t.Fatalf("stored = %d, imported = %d", len(list), res.imported)
	}
	for _, x := range list {
		if !x.Data.AnnotationIsExternal {
			t.Fatalf("annotation %s is not external", x.Key)
		}
		if x.Data.AnnotationPosition == "" {
			t.Fatalf("annotation %s has no position", x.Key)
		}
	}
	doc, err := pdfapi.Demo{Pages: 2, Title: "t"}.Open(ctx, bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	r := wp3bNewReader(t, doc, nativeOptions{Key: key, Store: a.st})
	defer r.close()
	r.loadAnnotations()
	if len(r.annots) != len(list) {
		t.Fatalf("reader annotations = %d, want %d", len(r.annots), len(list))
	}
	for _, x := range r.annots {
		if !x.External {
			t.Fatalf("reader annotation %s is not external", x.Key)
		}
		r.active = x.Key
		if r.wp3bEditable(x) {
			t.Fatalf("reader annotation %s is editable", x.Key)
		}
	}
}

func TestImportPDFAnnotationsPicksUpFileChanges(t *testing.T) {
	a, att, path := importPDFFixture(t)
	ctx := context.Background()
	key := importPDFKey(t, a, att)
	first, err := a.importPDFAnnotations(ctx, att, key)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdf.OpenBytes(raw, pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := zotero.WriteAnnotations(ctx, doc, []zotero.Annotation{{
		ID:           "NUEVA001",
		Type:         "highlight",
		Color:        "#ffd400",
		Comment:      "nueva nota",
		DateModified: "2024-05-06T07:08:09Z",
		Position:     zotero.Position{PageIndex: 0, Rects: [][]float64{{100, 100, 220, 118}}},
	}})
	doc.Close()
	if err != nil {
		t.Fatalf("write annotation: %v", err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Minute)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
	res, err := a.importPDFAnnotations(ctx, att, key)
	if err != nil {
		t.Fatal(err)
	}
	if res.imported != 1 {
		t.Fatalf("imported = %d, want 1", res.imported)
	}
	list, err := a.st.Annotations(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != first.imported+1 {
		t.Fatalf("stored = %d, want %d", len(list), first.imported+1)
	}
	var found bool
	for _, x := range list {
		if x.Data.AnnotationComment == "nueva nota" {
			found = true
			if !x.Data.AnnotationIsExternal {
				t.Fatal("new annotation is not external")
			}
		}
	}
	if !found {
		t.Fatal("new annotation was not imported")
	}
}

func importPDFFixtureBytes(t *testing.T, name string, data []byte) (*App, int64, string) {
	t.Helper()
	a := wp3bImportApp(t)
	book := wp3bAddBook(t, a, "Libro nuevo", "Autora", "2011")
	bookID, err := a.st.ItemIDByKey(1, book.Key)
	if err != nil || bookID == 0 {
		t.Fatalf("book id %d %v", bookID, err)
	}
	src := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	att, err := a.st.AddAttachment(bookID, src, false)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	path := wp3bAttachmentStoragePath(t, a, att)
	return a, att, path
}

func minimalPlainPDF() []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] >>",
	}
	offs := make([]int, len(objs)+1)
	for i, o := range objs {
		offs[i+1] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offs[1:] {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

func seedExternalPDFAnnotation(t *testing.T, a *App, att int64, key, comment string) {
	t.Helper()
	parent, err := a.st.ItemKey(att)
	if err != nil {
		t.Fatal(err)
	}
	err = a.st.SaveAnnotation(context.Background(), reader.Annotation{
		Key:     key,
		Version: 1,
		Data: reader.AnnotationData{
			ParentItem:           parent,
			AnnotationType:       "highlight",
			AnnotationText:       "texto de fuera",
			AnnotationComment:    comment,
			AnnotationColor:      "#ffd400",
			AnnotationPageLabel:  "1",
			AnnotationSortIndex:  "00000|000000|00010",
			AnnotationPosition:   `{"pageIndex":0,"rects":[[10,10,60,22]]}`,
			AnnotationIsExternal: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestImportPDFAnnotationsLeavesMigratedAnnotations(t *testing.T) {
	a, att, path := importPDFFixture(t)
	ctx := context.Background()
	key := importPDFKey(t, a, att)
	first, err := a.importPDFAnnotations(ctx, att, key)
	if err != nil {
		t.Fatal(err)
	}
	before, err := a.st.Annotations(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, len(before))
	for i, x := range before {
		keys[i] = x.Key
	}
	marker := store.ImportedAnnotationsMarker(key)
	if err := a.st.Exec(`DELETE FROM prefs WHERE k=?`, marker); err != nil {
		t.Fatal(err)
	}
	res, err := a.importPDFAnnotations(ctx, att, key)
	if err != nil {
		t.Fatal(err)
	}
	if res.imported != 0 || res.deleted != 0 {
		t.Fatalf("migrated library was re-imported: %+v", res)
	}
	after, err := a.st.Annotations(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("annotations = %d, want %d", len(after), len(before))
	}
	for i, x := range after {
		if x.Key != keys[i] {
			t.Fatalf("annotation keys changed: %s != %s", x.Key, keys[i])
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := a.st.Pref(marker, ""); got != fmt.Sprint(info.ModTime().UnixMilli()) {
		t.Fatalf("marker = %q, want %d", got, info.ModTime().UnixMilli())
	}
	if first.imported == 0 {
		t.Fatal("first import wrote nothing")
	}
}

func TestImportPDFAnnotationsDeletesMissingAnnotations(t *testing.T) {
	a, att, _ := importPDFFixtureBytes(t, "limpio.pdf", minimalPlainPDF())
	ctx := context.Background()
	key := importPDFKey(t, a, att)
	seedExternalPDFAnnotation(t, a, att, "EXTERN01", "ya no está")
	marker := store.ImportedAnnotationsMarker(key)
	if err := a.st.SetPref(marker, "1"); err != nil {
		t.Fatal(err)
	}
	res, err := a.importPDFAnnotations(ctx, att, key)
	if err != nil {
		t.Fatal(err)
	}
	if res.deleted != 1 || res.imported != 0 {
		t.Fatalf("import = %+v, want one deletion", res)
	}
	if list, err := a.st.Annotations(ctx, key); err != nil || len(list) != 0 {
		t.Fatalf("annotations left = %d %v", len(list), err)
	}
}

func TestImportPDFAnnotationsKeepsAnnotationsOnParseFailure(t *testing.T) {
	a, att, _ := importPDFFixtureBytes(t, "roto.pdf", []byte("esto no es un PDF"))
	ctx := context.Background()
	key := importPDFKey(t, a, att)
	seedExternalPDFAnnotation(t, a, att, "EXTERN02", "sigue aquí")
	marker := store.ImportedAnnotationsMarker(key)
	if err := a.st.SetPref(marker, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.importPDFAnnotations(ctx, att, key); err == nil {
		t.Fatal("broken PDF was accepted")
	}
	if list, err := a.st.Annotations(ctx, key); err != nil || len(list) != 1 {
		t.Fatalf("annotations left = %d %v", len(list), err)
	}
	if got := a.st.Pref(marker, ""); got != "1" {
		t.Fatalf("marker advanced on failure: %q", got)
	}
}

func TestMatchPDFAnnotationsUnit(t *testing.T) {
	cur := []zotero.Annotation{
		{ID: "A1", Type: "highlight", Comment: "same", Position: zotero.Position{PageIndex: 0, Rects: [][]float64{{10, 10, 50, 20}}}},
		{ID: "A2", Type: "highlight", Comment: "new", Position: zotero.Position{PageIndex: 0, Rects: [][]float64{{10, 40, 50, 50}}}},
	}
	stored := []reader.Annotation{
		{
			Key: "S1",
			Data: reader.AnnotationData{
				AnnotationType:       "highlight",
				AnnotationComment:    "same",
				AnnotationPosition:   `{"pageIndex":0,"rects":[[10,10,50,20]]}`,
				AnnotationIsExternal: true,
			},
		},
		{
			Key: "S2",
			Data: reader.AnnotationData{
				AnnotationType:       "highlight",
				AnnotationComment:    "gone",
				AnnotationPosition:   `{"pageIndex":0,"rects":[[10,80,50,90]]}`,
				AnnotationIsExternal: true,
			},
		},
	}
	save, del := matchPDFAnnotations(cur, stored)
	if len(save) != 1 || save[0].Comment != "new" {
		t.Fatalf("save = %+v", save)
	}
	if len(del) != 1 || del[0] != "S2" {
		t.Fatalf("del = %v", del)
	}
}
