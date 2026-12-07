//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func attachTestFile(t *testing.T, a *App, parentKey, name string, data []byte) int64 {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	it, err := a.attachFile(context.Background(), dropTarget{lib: 1, parent: parentKey}, path, false)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return savedItemID(t, a, it.Key)
}

func attachTestPDF(t *testing.T, a *App, parentKey, name string) int64 {
	t.Helper()
	return attachTestFile(t, a, parentKey, name, []byte("%PDF-1.4"))
}

func TestItemMenuViewAttachmentSubmenu(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "Cartas del muelle", "Ibarra", "1976")
	pdf := attachTestPDF(t, a, book.Key, "muelle.pdf")
	image := attachTestFile(t, a, book.Key, "faro.png", []byte("\x89PNG\r\n\x1a\n"))
	var opened int64
	var paths []string
	a.openNative = func(id int64) { opened = id }
	a.openPath = func(p string) error { paths = append(paths, p); return nil }
	tt := ui.NewTester(a.view, 1240, 780)
	if err := tt.RightClick("Cartas del muelle"); err != nil {
		t.Fatal(err)
	}
	a.detail = nil
	tt.Frame()
	menu := tt.Texts()
	if !slices.Contains(menu, "查看附件") || slices.Contains(menu, "查看 PDF") || slices.Contains(menu, "查看图片") {
		t.Fatalf("menu should only offer the attachment submenu: %v", menu)
	}
	if err := tt.Click("查看附件"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"PDF", "faro.png"} {
		if !slices.Contains(tt.Texts(), want) {
			t.Fatalf("submenu lacks %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("PDF"); err != nil {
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
	a.detail = nil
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
	a, _ := freshApp(t)
	book := addBook(t, a, "Crónica del alba", "Sender", "1942")
	id := savedItemID(t, a, book.Key)
	coll, err := a.st.CreateCollection("Cuadernos", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.AddToCollection(coll, []int64{id}); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	a.goNav(navKey(coll))
	tt := ui.NewTester(a.view, 1240, 780)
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
	if a.cur.kind != "lib" || a.cur.id != store.CollAll {
		t.Fatalf("scope %+v, want My Library", a.cur)
	}
	if a.selID != id {
		t.Fatalf("selected %d, want %d", a.selID, id)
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
