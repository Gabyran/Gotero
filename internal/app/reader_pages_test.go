package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
)

func pageEditReader(t *testing.T, name string) (*App, *nativeReader, *ui.Tester, string) {
	t.Helper()
	needsAnnotCore(t)
	data, err := os.ReadFile(filepath.Join("..", "reader", "testdata", name))
	if err != nil {
		t.Skipf("missing test pdf: %v", err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	a := emptyApp(t)
	book := putBook(t, a, "Libro de pruebas", "Autora", "2003")
	att := rdLinkedAttachment(t, a, book, "application/pdf", path)
	t.Cleanup(a.closeAllTabs)
	tt := newV1Tester(t, a.rootView, 1240, 900)
	tt.Frame()
	a.openTab(att)
	if !rdWaitActivePage(tt, a, 20*time.Second) {
		t.Fatalf("first page never rendered, status = %q", a.status)
	}
	r := a.activeReader()
	r.sideOpen, r.sideTab = true, 1
	r.changed()
	settle(tt, 6)
	return a, r, tt, path
}

func addPageAnnot(t *testing.T, r *nativeReader, key string, page int, rects []pdfapi.Rect) {
	t.Helper()
	a := nreader.Annotation{
		Key:          key,
		Type:         nreader.TypeHighlight,
		Text:         "la luz de la tarde",
		Color:        "#ffd400",
		Page:         page,
		PageLabel:    r.pageLabelAt(page),
		Rects:        rects,
		DateAdded:    isoNow(),
		DateModified: isoNow(),
	}
	a.SortIndex = nreader.SortIndex(page, 0, rects)
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
}

func pdfPagesAt(t *testing.T, path string) int {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	return doc.PageCount()
}

func pdfPageSizeAt(t *testing.T, path string, page int) pdfapi.Size {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	size, err := doc.Size(page)
	if err != nil {
		t.Fatal(err)
	}
	return size
}

func readFileBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func openThumbMenu(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.RightClick("缩略图 " + label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func TestThumbRotateRewritesFile(t *testing.T) {
	_, r, tt, path := pageEditReader(t, "rotated.pdf")
	before := readFileBytes(t, path)
	total := pdfPagesAt(t, path)
	old := pdfPageSizeAt(t, path, 0)
	openThumbMenu(t, tt, r.pageLabelAt(0))
	if err := tt.Click("顺时针旋转"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	after := readFileBytes(t, path)
	if bytes.Equal(before, after) {
		t.Fatal("the pdf file was not rewritten")
	}
	if !bytes.HasPrefix(after, before) {
		t.Fatal("the original file bytes were not kept")
	}
	if got := pdfPageSizeAt(t, path, 0); got.W != old.H || got.H != old.W {
		t.Fatalf("page size = %vx%v, want %vx%v", got.W, got.H, old.H, old.W)
	}
	if r.pages != total {
		t.Fatalf("reader shows %d pages, want %d", r.pages, total)
	}
	waitPage(t, r, tt, 0, 5*time.Second)
	if r.layout == nil || r.layout.Pages[0].W <= r.layout.Pages[0].H {
		t.Fatalf("layout did not follow the rotation: %+v", r.layout.Pages[0])
	}
	if r.bmps[r.pageRequest(0).Key()] == nil {
		t.Fatal("the rotated page was not rendered again")
	}
}

func TestThumbRotateMovesAnnotations(t *testing.T) {
	_, r, tt, path := pageEditReader(t, "rotated.pdf")
	page0, err := r.tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page0.Chars) < 12 {
		t.Skip("page 0 has too little text to follow")
	}
	line := page0.Chars[0].Line
	rect := page0.Chars[0].Rect
	for _, c := range page0.Chars {
		if c.Line != line {
			continue
		}
		rect = rect.Union(c.Rect)
	}
	rects := []pdfapi.Rect{rect}
	word := page0.TextIn(rects)
	if word == "" {
		t.Skip("no text under the chosen rect")
	}
	addPageAnnot(t, r, "ROTANN01", 0, rects)
	old := pdfPageSizeAt(t, path, 0)
	beforeSize, beforeRects := old, rects
	settle(tt, 3)
	openThumbMenu(t, tt, r.pageLabelAt(0))
	if err := tt.Click("顺时针旋转"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	want := nreader.RotatePageRect(beforeSize, 90, beforeRects[0])
	list, err := r.opts.Store.Annotations(context.Background(), r.opts.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("stored %d annotations", len(list))
	}
	raw := list[0].Data.AnnotationPosition
	page, got, err := nreader.ParsePosition(raw, r.pageH(0))
	if err != nil {
		t.Fatal(err)
	}
	if page != 0 || len(got) != 1 {
		t.Fatalf("position = %s, page %d rects %d", raw, page, len(got))
	}
	if d := rectDiff(got[0], want); d > 0.05 {
		t.Fatalf("annotation at %+v, want %+v (diff %v)", got[0], want, d)
	}
	rotated, err := r.tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if under := rotated.TextIn(got); under != word {
		t.Fatalf("text under the rotated annotation = %q, want %q", under, word)
	}
}

func rectDiff(a, b pdfapi.Rect) float32 {
	d := float32(0)
	for _, pair := range [][2]float32{{a.X0, b.X0}, {a.Y0, b.Y0}, {a.X1, b.X1}, {a.Y1, b.Y1}} {
		v := pair[0] - pair[1]
		if v < 0 {
			v = -v
		}
		if v > d {
			d = v
		}
	}
	return d
}

func TestThumbDeletePages(t *testing.T) {
	_, r, tt, path := pageEditReader(t, "en.pdf")
	total := pdfPagesAt(t, path)
	addPageAnnot(t, r, "DELPG001", 0, []pdfapi.Rect{{X0: 72, Y0: 100, X1: 300, Y1: 112}})
	addPageAnnot(t, r, "DELPG002", 2, []pdfapi.Rect{{X0: 72, Y0: 200, X1: 300, Y1: 212}})
	label := r.pageLabelAt(0)
	r.thumbSel.Add(0)
	settle(tt, 3)
	openThumbMenu(t, tt, label)
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("删除页面") || !tt.HasText("确定要从 PDF 文件中删除 1 个页面吗？") {
		t.Fatalf("no confirmation: %v", tt.Texts())
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 6)
	if got := pdfPagesAt(t, path); got != total-1 {
		t.Fatalf("file has %d pages, want %d", got, total-1)
	}
	if r.pages != total-1 {
		t.Fatalf("reader shows %d pages, want %d", r.pages, total-1)
	}
	list, err := r.opts.Store.Annotations(context.Background(), r.opts.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("stored %d annotations, want 1", len(list))
	}
	if list[0].Key != "DELPG002" {
		t.Fatalf("kept %q", list[0].Key)
	}
	var pos nreader.Position
	if err := json.Unmarshal([]byte(list[0].Data.AnnotationPosition), &pos); err != nil {
		t.Fatal(err)
	}
	if pos.PageIndex != 1 {
		t.Fatalf("annotation on page %d, want 1", pos.PageIndex)
	}
	if got := list[0].Data.AnnotationPageLabel; got != r.pageLabelAt(1) {
		t.Fatalf("page label %q, want %q", got, r.pageLabelAt(1))
	}
	if len(r.annots) != 1 || r.annots[0].Page != 1 {
		t.Fatalf("in-memory annotations = %+v", r.annots)
	}
}

func TestThumbRotateKeepsFileOnWriteFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上把目录设成只读挡不住写入，造不出这个失败")
	}
	_, r, tt, path := pageEditReader(t, "rotated.pdf")
	before := readFileBytes(t, path)
	total := pdfPagesAt(t, path)
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Skipf("cannot make the directory read-only: %v", err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	openThumbMenu(t, tt, r.pageLabelAt(0))
	if err := tt.Click("顺时针旋转"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if !bytes.Equal(before, readFileBytes(t, path)) {
		t.Fatal("the pdf file changed after a failed write")
	}
	if !strings.Contains(r.status, "失败") {
		t.Fatalf("status = %q", r.status)
	}
	if r.pages != total {
		t.Fatalf("reader shows %d pages, want %d", r.pages, total)
	}
}
