//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
	"gotero/internal/reader"
)

func copyExportFixture(t *testing.T, name string) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "pdf", "zotero", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func exportPDFFixture(t *testing.T) (*App, int64, int64) {
	t.Helper()
	a, _ := freshApp(t)
	book := addBook(t, a, "Libro exportado", "Autora", "2001")
	bookID, err := a.st.ItemIDByKey(1, book.Key)
	if err != nil || bookID == 0 {
		t.Fatalf("book id %d %v", bookID, err)
	}
	att, err := a.st.AddAttachment(bookID, copyExportFixture(t, "annots.pdf"), false)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return a, bookID, att
}

func seedExportPDFAnnotation(t *testing.T, a *App, att int64, key, comment string, external bool) {
	t.Helper()
	attKey, err := a.st.ItemKey(att)
	if err != nil {
		t.Fatal(err)
	}
	err = a.st.SaveAnnotation(context.Background(), reader.Annotation{
		Key:     key,
		Version: 1,
		Data: reader.AnnotationData{
			ParentItem:           attKey,
			AnnotationType:       "highlight",
			AnnotationText:       "texto marcado",
			AnnotationComment:    comment,
			AnnotationColor:      "#ffd400",
			AnnotationPageLabel:  "1",
			AnnotationSortIndex:  "00000|000000|00700",
			AnnotationPosition:   `{"pageIndex":0,"rects":[[72,700,300,712]]}`,
			AnnotationIsExternal: external,
			Tags:                 []reader.Tag{{Tag: "uno"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func exportPDFContents(t *testing.T, data []byte) []string {
	t.Helper()
	doc, err := pdf.OpenBytes(data, pdf.Options{})
	if err != nil {
		t.Fatalf("reopen exported PDF: %v", err)
	}
	defer doc.Close()
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	arr, _ := cos.AsArray(doc.Resolve(p.Dict["Annots"]))
	var out []string
	for _, o := range arr {
		d, ok := cos.AsDict(doc.Resolve(o))
		if !ok {
			continue
		}
		if s, ok := cos.AsString(doc.Resolve(d["Contents"])); ok {
			out = append(out, s)
		}
	}
	return out
}

func mustExportTargets(t *testing.T, a *App, ids []int64) []exportPDFTarget {
	t.Helper()
	targets := a.pdfExportTargets(context.Background(), ids)
	if len(targets) == 0 {
		t.Fatal("no export targets")
	}
	return targets
}

func TestExportPDFWritesAnnotations(t *testing.T) {
	a, _, att := exportPDFFixture(t)
	ctx := context.Background()
	seedExportPDFAnnotation(t, a, att, "ANNOT001", "<b>nota</b> y <i>cursiva</i>", false)

	targets := mustExportTargets(t, a, []int64{att})
	if len(targets) != 1 {
		t.Fatalf("targets = %d, want 1", len(targets))
	}
	src, err := a.filePathOf(att)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "salida.pdf")
	n, err := a.exportPDFToPath(ctx, targets[0], out)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if n != 1 {
		t.Fatalf("annotations written = %d, want 1", n)
	}
	after, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("the original PDF was modified")
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, before) {
		t.Fatal("export is not an incremental update of the original")
	}
	got := exportPDFContents(t, data)
	if !slices.Contains(got, "nota y cursiva") {
		t.Fatalf("exported annotations = %q", got)
	}
}

func TestExportPDFExpandsRegularItemAndDedupes(t *testing.T) {
	a, bookID, att := exportPDFFixture(t)
	second, err := a.st.AddAttachment(bookID, copyExportFixture(t, "annots.pdf"), false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	targets := a.pdfExportTargets(ctx, []int64{bookID})
	if len(targets) != 2 {
		t.Fatalf("targets = %d, want 2", len(targets))
	}
	ids := []int64{targets[0].id, targets[1].id}
	if !slices.Contains(ids, att) || !slices.Contains(ids, second) {
		t.Fatalf("targets = %v, want %d and %d", ids, att, second)
	}
	mixed := a.pdfExportTargets(ctx, []int64{bookID, att, att, second})
	if len(mixed) != 2 {
		t.Fatalf("deduplicated targets = %d, want 2", len(mixed))
	}
}

func TestExportPDFBatchAvoidsNameClash(t *testing.T) {
	a, _, att := exportPDFFixture(t)
	book := addBook(t, a, "Otro libro", "Autor", "2002")
	bookID, err := a.st.ItemIDByKey(1, book.Key)
	if err != nil || bookID == 0 {
		t.Fatalf("book id %d %v", bookID, err)
	}
	second, err := a.st.AddAttachment(bookID, copyExportFixture(t, "annots.pdf"), false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	targets := mustExportTargets(t, a, []int64{att, second})
	if len(targets) != 2 || targets[0].name != "annots.pdf" || targets[1].name != "annots.pdf" {
		t.Fatalf("targets = %+v", targets)
	}
	dir := t.TempDir()
	res := a.exportPDFBatch(ctx, targets, dir)
	if res.written != 2 || len(res.failed) != 0 {
		t.Fatalf("written = %d, failed = %v", res.written, res.failed)
	}
	for _, name := range []string{"annots.pdf", "annots-2.pdf"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s missing: %v", name, err)
		}
	}
}

func TestExportPDFRefusesSamePath(t *testing.T) {
	a, _, att := exportPDFFixture(t)
	targets := mustExportTargets(t, a, []int64{att})
	before, err := os.ReadFile(targets[0].path)
	if err != nil {
		t.Fatal(err)
	}
	same := filepath.Join(filepath.Dir(targets[0].path), ".", filepath.Base(targets[0].path))
	_, err = a.exportPDFToPath(context.Background(), targets[0], same)
	if err == nil || !strings.Contains(err.Error(), "原文件") {
		t.Fatalf("error = %v, want a refusal", err)
	}
	after, err := os.ReadFile(targets[0].path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("the original PDF was overwritten")
	}
}
