package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/reader"
	"gotero/internal/store"
)

func addBookHidden(t *testing.T, a *App, title string) connector.Item {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{ItemType: "book", Title: title}})
	if err != nil {
		t.Fatal(err)
	}
	return saved[0]
}

func TestChangeParentMovesAttachmentAndKeepsFileAndAnnotations(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	oldBook := wp2bAddBook(t, a, "Libro viejo", "Pizarnik", "1954")
	pdf := attachTestPDF(t, a, oldBook.Key, "mapa.pdf")
	_, pdfKey, err := a.st.ItemLibrary(pdf)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SaveAnnotation(context.Background(), reader.Annotation{
		Key: "ANN00001", Version: 1,
		Data: reader.AnnotationData{
			ParentItem: pdfKey, AnnotationType: "highlight", AnnotationText: "aire",
			AnnotationComment: "nota", AnnotationColor: "#ffd400", AnnotationPageLabel: "1",
			AnnotationSortIndex: "00000|000100|00000", DateAdded: "2024-01-01T00:00:00Z",
			DateModified: "2024-01-01T00:00:00Z",
		},
	}); err != nil {
		t.Fatal(err)
	}
	path := a.st.StoragePath(pdfKey, "mapa.pdf")
	oldID := savedItemID(t, a, oldBook.Key)
	wp2bExpandParent(a, oldID)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	if err := tt.RightClick("mapa.pdf"); err != nil {
		if err2 := tt.RightClick("PDF"); err2 != nil {
			t.Fatal(err)
		}
	}
	tt.Frame()
	if err := tt.Click("改变上级条目…"); err != nil {
		t.Fatalf("click menu: %v; texts %v", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("选择条目") || !tt.HasText("转为独立附件") {
		t.Fatalf("no picker: %v", tt.Texts())
	}
	newBook := addBookHidden(t, a, "Casa tomada")
	newID := savedItemID(t, a, newBook.Key)
	tt.Type("tomada")
	tt.Frame()
	if err := tt.Click("Casa tomada"); err != nil {
		t.Fatalf("click candidate: %v; texts %v", err, tt.Texts())
	}
	tt.Frame()
	if !slices.Contains(a.kids[newID], pdf) || slices.Contains(a.kids[oldID], pdf) {
		t.Fatalf("kids old %v new %v", a.kids[oldID], a.kids[newID])
	}
	ctx := context.Background()
	if kids, err := a.st.Children(ctx, 1, newBook.Key); err != nil || len(kids) != 1 || kids[0].Key != pdfKey {
		t.Fatalf("new parent children %+v %v", kids, err)
	}
	if kids, err := a.st.Children(ctx, 1, oldBook.Key); err != nil || len(kids) != 0 {
		t.Fatalf("old parent children %+v %v", kids, err)
	}
	if list, err := a.st.Annotations(ctx, pdfKey); err != nil || len(list) != 1 {
		t.Fatalf("annotations %+v %v", list, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("stored file: %v", err)
	}
	if !strings.Contains(a.status, "改变上级条目") {
		t.Fatalf("status %q", a.status)
	}
	if a.cpar.open {
		t.Fatal("dialog left open")
	}
	assertTesterClean(t, tt)
	a.st.Close()
	re, err := store.Open(filepath.Join(a.dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { re.Close() })
	a.st = re
	if kids, err := re.Children(ctx, 1, newBook.Key); err != nil || len(kids) != 1 || kids[0].Key != pdfKey {
		t.Fatalf("after reopen new parent children %+v %v", kids, err)
	}
	if kids, err := re.Children(ctx, 1, oldBook.Key); err != nil || len(kids) != 0 {
		t.Fatalf("after reopen old parent children %+v %v", kids, err)
	}
	if list, err := re.Annotations(ctx, pdfKey); err != nil || len(list) != 1 {
		t.Fatalf("after reopen annotations %+v %v", list, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("after reopen stored file: %v", err)
	}
}

func TestChangeParentConvertsNoteToStandalone(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	book := wp2bAddBook(t, a, "Libro con notas", "Pizarnik", "1954")
	coll, err := a.st.CreateCollection("Cuadernos", 0)
	if err != nil {
		t.Fatal(err)
	}
	bookID := savedItemID(t, a, book.Key)
	if _, err := a.st.AddToCollection(coll, []int64{bookID}); err != nil {
		t.Fatal(err)
	}
	_, collKey, err := a.st.CollectionRef(coll)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "note", ParentItem: book.Key, Note: "<p>Marginalia</p>",
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.wp2bRefreshLibrary(0)
	noteID := savedItemID(t, a, saved[0].Key)
	wp2bExpandParent(a, bookID)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	if err := tt.RightClick("Marginalia"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("改变上级条目…"); err != nil {
		t.Fatalf("click menu: %v; texts %v", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("转为独立笔记") {
		t.Fatalf("no standalone button: %v", tt.Texts())
	}
	if err := tt.Click("转为独立笔记"); err != nil {
		t.Fatalf("click standalone: %v; texts %v", err, tt.Texts())
	}
	tt.Frame()
	data, err := a.st.ItemData(noteID)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := data["parentItem"]; ok && v != "" {
		t.Fatalf("note still has parent %v", v)
	}
	colls, ok := data["collections"].([]any)
	if !ok || !slices.Contains(colls, any(collKey)) {
		t.Fatalf("note collections %v want %q", data["collections"], collKey)
	}
	if note, _ := data["note"].(string); !strings.Contains(note, "Marginalia") {
		t.Fatalf("note body %q", data["note"])
	}
	if _, ok := a.kid[noteID]; ok {
		t.Fatal("note still listed as a child")
	}
	rows, err := a.st.ListItems(store.CollAll, "title", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r.ID == noteID {
			found = true
		}
	}
	if !found {
		t.Fatalf("standalone note not listed: %+v", rows)
	}
	if kids, err := a.st.Children(context.Background(), 1, book.Key); err != nil || len(kids) != 0 {
		t.Fatalf("book children %+v %v", kids, err)
	}
	if !strings.Contains(a.status, "转换为独立条目") {
		t.Fatalf("status %q", a.status)
	}
	if a.cpar.open {
		t.Fatal("dialog left open")
	}
}
