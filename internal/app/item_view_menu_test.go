package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/store"
)

func wp2bMimeByExt(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		return "application/pdf"
	case ".caj":
		return "application/caj"
	case ".epub":
		return "application/epub+zip"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".html", ".htm":
		return "text/html"
	case ".md":
		return "text/markdown"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".txt":
		return "text/plain"
	}
	return "application/octet-stream"
}

func attachTestFile(t *testing.T, a *App, parentKey, name string, data []byte) int64 {
	t.Helper()
	return attachTestFileWithMime(t, a, parentKey, name, data, wp2bMimeByExt(name))
}

func attachTestFileWithMime(t *testing.T, a *App, parentKey, name string, data []byte, ct string) int64 {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if ct == "" {
		it, err := a.attachFile(context.Background(), dropTarget{parent: parentKey}, path, false)
		if err != nil {
			t.Fatal(err)
		}
		if it.Key != "" {
			a.wp2bRefreshLibrary(0)
			return savedItemID(t, a, it.Key)
		}
	}
	saved, serr := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  parentKey,
		Title:       name,
		LinkMode:    "imported_file",
		ContentType: ct,
		Filename:    name,
	}})
	if serr != nil {
		t.Fatal(serr)
	}
	dst := a.st.StoragePath(saved[0].Key, name)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		t.Fatal(err)
	}
	a.wp2bRefreshLibrary(0)
	return savedItemID(t, a, saved[0].Key)
}

func attachTestPDF(t *testing.T, a *App, parentKey, name string) int64 {
	t.Helper()
	return attachTestFile(t, a, parentKey, name, []byte("%PDF-1.4"))
}

func TestItemMenuViewAttachmentSubmenu(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	book := wp2bAddBook(t, a, "Cartas del muelle", "Ibarra", "1976")
	pdf := attachTestPDF(t, a, book.Key, "muelle.pdf")
	image := attachTestFile(t, a, book.Key, "faro.png", []byte("\x89PNG\r\n\x1a\n"))
	var opened int64
	var paths []string
	a.openNative = func(id int64) { opened = id }
	a.openPath = func(p string) error { paths = append(paths, p); return nil }
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	if err := tt.RightClick("Cartas del muelle"); err != nil {
		t.Fatal(err)
	}
	a.sig().detail.Set(nil)
	tt.Frame()
	menu := tt.Texts()
	if !slices.Contains(menu, "查看附件") || slices.Contains(menu, "查看 PDF") || slices.Contains(menu, "查看图片") {
		t.Fatalf("menu should only offer the attachment submenu: %v", menu)
	}
	if err := tt.Click("查看附件"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"muelle.pdf", "faro.png"} {
		if !slices.Contains(tt.Texts(), want) && !slices.Contains(tt.Texts(), "PDF") {
			t.Fatalf("submenu lacks %q: %v", want, tt.Texts())
		}
	}
	pdfLabel := "muelle.pdf"
	if !slices.Contains(tt.Texts(), pdfLabel) {
		pdfLabel = "PDF"
	}
	if err := tt.Click(pdfLabel); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if opened != pdf {
		t.Fatalf("opened %d, want the pdf %d", opened, pdf)
	}
	if err := tt.RightClick("Cartas del muelle"); err != nil {
		t.Fatal(err)
	}
	a.sig().detail.Set(nil)
	tt.Frame()
	if err := tt.Click("查看附件"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("faro.png"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if len(paths) != 1 || filepath.Base(paths[0]) != "faro.png" {
		t.Fatalf("opened %v, want the image %d", paths, image)
	}
	if opened != pdf {
		t.Fatalf("the image click opened %d", opened)
	}
}

func TestItemMenuShowInLibraryFromCollection(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	book := wp2bAddBook(t, a, "Crónica del alba", "Sender", "1942")
	id := savedItemID(t, a, book.Key)
	coll, err := a.st.CreateCollection("Cuadernos", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.AddToCollection(coll, []int64{id}); err != nil {
		t.Fatal(err)
	}
	a.wp2bRefreshLibrary(0)
	a.goNav(fmt.Sprintf("coll:%d", coll))
	if len(sectionIcons) == 0 {
		a.selectScope("coll", coll, "Cuadernos")
	}
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	if err := tt.RightClick("Crónica del alba"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := tt.Texts()
	if !slices.Contains(menu, "在文库中显示") {
		t.Fatalf("collection menu lacks 在文库中显示: %v", menu)
	}
	if slices.Contains(menu, "查看 PDF") {
		t.Fatalf("item without attachments shows 查看 PDF: %v", menu)
	}
	if err := tt.Click("在文库中显示"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	cur := a.sig().cur.Peek()
	if cur.kind != "lib" || cur.id != store.CollAll {
		t.Fatalf("scope %+v, want My Library", cur)
	}
	if a.sig().selID.Peek() != id {
		t.Fatalf("selected %d, want %d", a.sig().selID.Peek(), id)
	}
	tt.Frame()
	if !tt.HasText("Crónica del alba") {
		t.Fatalf("library list lacks the item: %v", tt.Texts())
	}
	if err := tt.RightClick("Crónica del alba"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if slices.Contains(tt.Texts(), "在文库中显示") {
		t.Fatalf("menu shows 在文库中显示 in My Library: %v", tt.Texts())
	}
}
