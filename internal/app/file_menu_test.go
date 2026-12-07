package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

func fileMenuItem(t *testing.T, items []*mygo.MenuItem, label string) *mygo.MenuItem {
	t.Helper()
	it := menuByLabel(items, label)
	if it == nil {
		t.Fatalf("文件菜单缺少“%s”：%v", label, menuLabels(items))
	}
	return it
}

func fileMenuSubItem(t *testing.T, items []*mygo.MenuItem, parent, label string) *mygo.MenuItem {
	t.Helper()
	sub := fileMenuItem(t, items, parent).Submenu
	it := menuByLabel(sub, label)
	if it == nil {
		t.Fatalf("“%s”下缺少“%s”：%v", parent, label, menuLabels(sub))
	}
	return it
}

func TestFileMenuAttachItemsRunTheirAction(t *testing.T) {
	a := emptyApp(t)
	book := putBook(t, a, "Libro de acciones", "Autora", "2005")
	bookID, err := a.st.ItemIDByKey(1, book.Key)
	if err != nil {
		t.Fatal(err)
	}
	a.choose(bookID)
	a.syncFileMenu()
	items := a.fileMenuItems()

	for _, label := range []string{"添加文件…", "添加文件链接…", "附加文件…", "附加文件链接…", "添加网页链接…"} {
		if it := fileMenuSubItem(t, items, "添加附件", label); !it.IsEnabled() {
			t.Fatalf("选中一个普通条目时“%s”应可点", label)
		}
	}
	needsWP(t, "WP-4b", "addFiles / openLinkURI")

	url := fileMenuSubItem(t, items, "添加附件", "添加网页链接…")
	url.Click(url, nil)
	if a.imp.uri == nil || a.imp.uri.target.parent != book.Key {
		t.Fatalf("添加网页链接没有打开挂到该条目的对话框：%+v", a.imp.uri)
	}
	a.imp.uri = nil

	src := filepath.Join(t.TempDir(), "nota.txt")
	if err := os.WriteFile(src, []byte("hola"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return []string{src}, nil }
	file := fileMenuSubItem(t, items, "添加附件", "附加文件…")
	file.Click(file, nil)
	settleApp(a)
	kids, err := a.st.Children(context.Background(), 1, book.Key)
	if err != nil || len(kids) != 1 {
		t.Fatalf("附加文件没有添加子附件：%v %v", kids, err)
	}
	if kids[0].Data.Title != "nota.txt" || kids[0].Data.ParentItem != book.Key {
		t.Fatalf("子附件 %+v", kids[0].Data)
	}

	src2 := filepath.Join(t.TempDir(), "suelto.txt")
	if err := os.WriteFile(src2, []byte("suelto"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return []string{src2}, nil }
	add := fileMenuSubItem(t, items, "添加附件", "添加文件…")
	add.Click(add, nil)
	settleApp(a)
	addItem := findItem(t, a.st, "suelto.txt")
	if addItem.Data.ParentItem != "" || addItem.Data.LinkMode != "imported_file" {
		t.Fatalf("添加文件 %+v", addItem.Data)
	}

	src3 := filepath.Join(t.TempDir(), "enlace.txt")
	if err := os.WriteFile(src3, []byte("enlace"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return []string{src3}, nil }
	link := fileMenuSubItem(t, items, "添加附件", "添加文件链接…")
	link.Click(link, nil)
	settleApp(a)
	linkItem := findItem(t, a.st, "enlace.txt")
	if linkItem.Data.ParentItem != "" || linkItem.Data.LinkMode != "linked_file" {
		t.Fatalf("添加文件链接 %+v", linkItem.Data)
	}
}

func TestFileMenuShowInFinderRevealsSelection(t *testing.T) {
	a := emptyApp(t)
	book := putBook(t, a, "Libro revelado", "Autora", "2006")
	bookID, err := a.st.ItemIDByKey(1, book.Key)
	if err != nil {
		t.Fatal(err)
	}
	pdf := filepath.Join(t.TempDir(), "revelado.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	attID, err := a.st.AddAttachment(bookID, pdf, false)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(bookID)
	a.choose(bookID)
	a.syncFileMenu()
	var shown []string
	a.imp.reveal = func(p string) { shown = append(shown, p) }
	items := a.fileMenuItems()
	it := fileMenuItem(t, items, revealLabel())
	if !it.IsEnabled() {
		t.Fatal("在有文件的条目上「显示所在位置」应启用")
	}
	if p, _ := a.filePathOf(attID); p == "" {
		needsWP(t, "WP-4b", "filePathOf")
	}
	it.Click(it, nil)
	if len(shown) != 1 || filepath.Base(shown[0]) != "revelado.pdf" {
		t.Fatalf("revealed %v", shown)
	}
}

func TestFileMenuSaveAsWritesCopy(t *testing.T) {
	needsWP(t, "WP-3a", "阅读器标签页与 importPDFFixture 夹具")
}

func TestFileMenuImportAnnotations(t *testing.T) {
	needsWP(t, "WP-3a", "阅读器标签页与 importPDFFixture 夹具")
}

func TestFileMenuShowInLibrarySelectsParent(t *testing.T) {
	needsWP(t, "WP-3a", "阅读器标签页与 importPDFFixture 夹具")
}
