package app

import (
	"context"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/store"
)

func addBareBook(t *testing.T, a *App, title string) connector.Item {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "book",
		Title:    title,
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.load()
	return saved[0]
}

func addStandalonePDF(t *testing.T, a *App, filename string) connector.Item {
	t.Helper()
	src := copyFixture(t, "plain.pdf", filename)
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		Title:       filename,
		LinkMode:    "imported_file",
		ContentType: "application/pdf",
		Filename:    filename,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SaveFile(context.Background(), saved[0].Key, connector.File{
		Data:        raw,
		ContentType: "application/pdf",
		Filename:    filename,
	}); err != nil {
		t.Fatal(err)
	}
	a.load()
	return saved[0]
}

func TestDropPDFOnEmptyCellAndRowPaddingAttachesToItem(t *testing.T) {
	a, _ := freshApp(t)
	book := addBareBook(t, a, "La ciudad invisible")
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()

	titleRect, ok := tt.Find("La ciudad invisible")
	if !ok {
		t.Fatalf("missing title row: %v", tt.Texts())
	}
	creatorsHeader, ok := tt.Find("创建者")
	if !ok {
		t.Fatalf("missing creators column header: %v", tt.Texts())
	}

	emptyCellPoint := ui.Point{
		X: creatorsHeader.X + creatorsHeader.W/2,
		Y: titleRect.Y + titleRect.H/2,
	}
	if !tt.DropFiles(emptyCellPoint, copyFixture(t, "plain.pdf", "empty-cell.pdf")) {
		t.Fatal("empty cell on item row did not accept PDF drop")
	}
	a.settle()
	tt.Frame()

	kids, err := a.st.Children(context.Background(), 1, book.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 1 {
		rows, _ := a.st.ListItems(store.CollAll, "title", false, 0)
		t.Fatalf("drop on empty cell produced %d children (list rows=%d), want 1 child", len(kids), len(rows))
	}

	paddingPoint := ui.Point{
		X: titleRect.X + titleRect.W/2,
		Y: titleRect.Y - 5,
	}
	if !tt.DropFiles(paddingPoint, copyFixture(t, "plain.pdf", "padding-edge.pdf")) {
		t.Fatal("row top padding did not accept PDF drop")
	}
	a.settle()
	tt.Frame()

	kids, err = a.st.Children(context.Background(), 1, book.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 2 {
		rows, _ := a.st.ListItems(store.CollAll, "title", false, 0)
		t.Fatalf("drop on row padding produced %d children (list rows=%d), want 2 children", len(kids), len(rows))
	}
}

func TestDropPDFOnChildRowAttachesToParentItem(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "El jardín de senderos", "Borges", "1941")
	bookID, err := a.st.ItemIDByKey(1, book.Key)
	if err != nil || bookID == 0 {
		t.Fatalf("book id: %d %v", bookID, err)
	}
	if _, err := a.attachFile(context.Background(), a.itemTarget(bookID), copyFixture(t, "plain.pdf", "first.pdf"), false); err != nil {
		t.Fatal(err)
	}
	a.load()
	a.lv().open.Add(bookID)
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()

	x, y := center(t, tt, "PDF")
	if !tt.DropFiles(ui.Point{X: x, Y: y}, copyFixture(t, "plain.pdf", "second.pdf")) {
		t.Fatal("child row did not accept PDF drop")
	}
	a.settle()
	tt.Frame()

	kids, err := a.st.Children(context.Background(), 1, book.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 2 {
		rows, _ := a.st.ListItems(store.CollAll, "title", false, 0)
		t.Fatalf("drop on child row produced %d children (list rows=%d), want 2 children", len(kids), len(rows))
	}
}

func TestDropPDFOnDetailAttachmentSectionAttachesToSelectedItem(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "Ficciones", "Borges", "1944")
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()

	if err := tt.Click("Ficciones"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("跳到附件"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if !tt.HasText("拖放文件到此处添加附件") {
		t.Fatalf("detail attachment section missing empty drop hint: %v", tt.Texts())
	}
	x, y := center(t, tt, "拖放文件到此处添加附件")
	if !tt.DropFiles(ui.Point{X: x, Y: y}, copyFixture(t, "plain.pdf", "detail-drop-1.pdf")) {
		t.Fatal("detail attachment drop zone did not accept PDF")
	}
	a.settle()
	tt.Frame()

	kids, err := a.st.Children(context.Background(), 1, book.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 1 {
		rows, _ := a.st.ListItems(store.CollAll, "title", false, 0)
		t.Fatalf("detail drop produced %d children (list rows=%d), want 1 child", len(kids), len(rows))
	}

	ax, ay := center(t, tt, "PDF")
	if !tt.DropFiles(ui.Point{X: ax, Y: ay}, copyFixture(t, "plain.pdf", "detail-drop-2.pdf")) {
		t.Fatal("detail attachment row did not accept second PDF")
	}
	a.settle()
	tt.Frame()

	kids, err = a.st.Children(context.Background(), 1, book.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 2 {
		t.Fatalf("second detail drop produced %d children, want 2", len(kids))
	}
}

func TestDragStandalonePDFOntoRegularItemRowReparents(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "El aleph", "Borges", "1949")
	addStandalonePDF(t, a, "suelto.pdf")
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()

	src, ok := tt.Find("suelto.pdf")
	if !ok {
		t.Fatalf("missing standalone pdf row: %v", tt.Texts())
	}
	dst, ok := tt.Find("El aleph")
	if !ok {
		t.Fatalf("missing parent book row: %v", tt.Texts())
	}
	sx, sy := src.X+src.W/2, src.Y+src.H/2
	tx, ty := dst.X+dst.W/2, dst.Y+dst.H/2
	tt.Press(ui.Point{X: sx, Y: sy}, 0)
	tt.MoveTo(ui.Point{X: sx + 12, Y: sy})
	for i := 1; i <= 6; i++ {
		tt.MoveTo(ui.Point{
			X: sx + (tx-sx)*float32(i)/6,
			Y: sy + (ty-sy)*float32(i)/6,
		})
	}
	tt.Release(ui.Point{X: tx, Y: ty})
	tt.Frame()

	kids, err := a.st.Children(context.Background(), 1, book.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 1 {
		rows, _ := a.st.ListItems(store.CollAll, "title", false, 0)
		t.Fatalf("dragging standalone pdf onto book row produced %d children (list rows=%d), want 1 child", len(kids), len(rows))
	}
	if rows, _ := a.st.ListItems(store.CollAll, "title", false, 0); len(rows) != 1 {
		t.Fatalf("standalone pdf still listed at top level: %+v", rows)
	}
}
