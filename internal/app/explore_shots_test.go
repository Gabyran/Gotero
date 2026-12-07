//go:build mygo_v0_pending

package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func esShotDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func esInk(t *testing.T, tt *ui.Tester, path string) float64 {
	t.Helper()
	writeShot(t, tt, path)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	dark := 0
	total := 0
	for y := b.Min.Y; y < b.Max.Y; y += 3 {
		for x := b.Min.X; x < b.Max.X; x += 3 {
			r, g, bl, _ := img.At(x, y).RGBA()
			total++
			if r+g+bl < 3*0x9000 {
				dark++
			}
		}
	}
	if total == 0 {
		t.Fatal("empty image")
	}
	return float64(dark) / float64(total)
}

func TestExploreScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_ES_SHOTS") == "" {
		t.Skip("set GOTERO_ES_SHOTS=1 to write screenshots")
	}
	dir := esShotDir(t)

	f := newPreviewLib(t, 1240, 900, 1)
	a, tt := f.a, f.tt
	p := f.pdf[0]
	if !selectItemID(a, p.item) {
		t.Fatal("item not listed")
	}
	for range 2 {
		tt.Frame()
	}
	a.setPreviewMode(1)
	a.pv.due = time.Now().Add(-time.Second)
	a.previewTick()
	a.settle()
	for range 3 {
		tt.Frame()
	}
	ink := esInk(t, tt, filepath.Join(dir, "es-preview-pdf.png"))
	if ink < 0.005 {
		t.Fatalf("preview screenshot looks blank: %.4f", ink)
	}

	h := hubFixture(t)
	ht := ui.NewTester(h.notesHubView, 920, 700)
	for range 3 {
		ht.Frame()
	}
	if ink := esInk(t, ht, filepath.Join(dir, "es-notes-hub.png")); ink < 0.002 {
		t.Fatalf("hub screenshot looks blank: %.4f", ink)
	}

	b, ids := matrixBooks(t)
	if !b.matrixLoad(ids) {
		t.Fatal("matrix did not load")
	}
	b.matrixAddCustom("我的笔记")
	bt := ui.NewTester(b.matrixView, 1080, 680)
	for range 3 {
		bt.Frame()
	}
	if ink := esInk(t, bt, filepath.Join(dir, "es-matrix.png")); ink < 0.002 {
		t.Fatalf("matrix screenshot looks blank: %.4f", ink)
	}

	ba, _ := freshApp(t)
	book := addBook(t, ba, "被引用的书", "Autora", "2001")
	src := addBook(t, ba, "笔记所在的书", "Otro", "2002")
	saveChildNote(t, ba, savedItemID(t, ba, src.Key), `<div data-schema-version="9"><h1>引用笔记</h1><p>见 <a href="gotero://item/`+book.Key+`">这本书</a></p></div>`)
	selectItemID(ba, savedItemID(t, ba, book.Key))
	bat := ui.NewTester(ba.view, 1240, 1600)
	for range 3 {
		bat.Frame()
	}
	if !bat.HasText("被谁引用") {
		t.Fatalf("backlinks missing: %v", bat.Texts())
	}
	if ink := esInk(t, bat, filepath.Join(dir, "es-backlinks.png")); ink < 0.002 {
		t.Fatalf("backlinks screenshot looks blank: %.4f", ink)
	}

	for _, name := range []string{"es-preview-pdf.png", "es-notes-hub.png", "es-matrix.png", "es-backlinks.png"} {
		p := filepath.Join(dir, name)
		fi, err := os.Stat(p)
		if err != nil || fi.Size() < 2000 {
			t.Fatalf("screenshot %s missing or tiny: %v %v", name, fi, err)
		}
	}
}
