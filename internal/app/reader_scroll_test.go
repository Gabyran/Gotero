package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/reader"
)

func scrollReader(t *testing.T) (*nativeReader, *ui.Tester, annotStore) {
	t.Helper()
	doc, done := openReal(t, filepath.Join("..", "reader", "testdata", "en.pdf"))
	st := reader.NewMemoryAnnotations()
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "en.pdf",
		Store:       st,
		ViewState:   st,
		LibraryID:   1,
		LibraryType: "user",
	})
	r.dispose = done
	t.Cleanup(r.close)
	tt := newV1Tester(t, r.view, 1200, 900)
	settle(tt, 10)
	return r, tt, st
}

func pickLayout(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click("显示"); err != nil {
		t.Fatalf("layout menu: %v", err)
	}
	settle(tt, 2)
	if err := tt.Click(label); err != nil {
		t.Fatalf("layout choice %s: %v", label, err)
	}
	settle(tt, 4)
}

func waitTile(t *testing.T, r *nativeReader, tt *ui.Tester, page int) {
	t.Helper()
	key := r.pageRequest(page).Key()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if r.bmps[key] != nil {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("page %d never rendered", page+1)
}

func TestReaderScrollModesFromTheToolbar(t *testing.T) {
	r, tt, _ := scrollReader(t)
	if r.scrollMode != nreader.ScrollVertical {
		t.Fatalf("default scroll %d", r.scrollMode)
	}
	pickLayout(t, tt, "横向滚动")
	if r.scrollMode != nreader.ScrollHorizontal || r.layout.Scroll != nreader.ScrollHorizontal {
		t.Fatalf("scroll %d layout %d", r.scrollMode, r.layout.Scroll)
	}
	if l := r.layout; len(l.Pages) < 2 || l.Pages[0].Y != l.Pages[1].Y || l.Pages[0].X >= l.Pages[1].X {
		t.Fatalf("pages not in a row: %+v", r.layout.Pages[:2])
	}
	pickLayout(t, tt, "多页滚动")
	if r.scrollMode != nreader.ScrollWrapped || r.spread != nreader.SpreadNone {
		t.Fatalf("wrapped %d spread %d", r.scrollMode, r.spread)
	}
	if l := r.layout; len(l.Pages) < 2 || l.Pages[1].Y == l.Pages[0].Y && l.Pages[1].X > l.Pages[0].X {
		t.Fatalf("wrapped layout %+v", l.Pages[:2])
	}
	pickLayout(t, tt, "竖向滚动")
	if r.scrollMode != nreader.ScrollVertical || r.layout.Scroll != nreader.ScrollVertical {
		t.Fatalf("back to vertical: %d", r.scrollMode)
	}
}

func TestReaderHorizontalPagingAndWheel(t *testing.T) {
	r, tt, _ := scrollReader(t)
	pickLayout(t, tt, "横向滚动")
	r.jumpTo(0)
	settle(tt, 3)
	r.turnPage(1)
	settle(tt, 3)
	if got := r.currentPage(); got != 1 {
		t.Fatalf("next page %d", got)
	}
	r.turnPage(1)
	settle(tt, 3)
	if got := r.currentPage(); got != 2 {
		t.Fatalf("second page %d", got)
	}
	before := r.scrollX
	tt.Wheel(ui.Point{X: 600, Y: 400}, 0, 120, false, 0)
	settle(tt, 3)
	if r.scrollX == before {
		t.Fatalf("wheel did not scroll sideways: %v", r.scrollX)
	}
	if r.scrollX > r.layout.TotalW {
		t.Fatalf("scrollX %v beyond the layout %v", r.scrollX, r.layout.TotalW)
	}
	waitTile(t, r, tt, r.currentPage())
	if vis := r.visiblePages(r.viewH); len(vis) == 0 {
		t.Fatal("no visible pages sideways")
	}
}

func TestReaderScrollModeRestores(t *testing.T) {
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	doc, done := openReal(t, path)
	defer done()
	st := reader.NewMemoryAnnotations()
	opts := nativeOptions{Key: "ATT00001", Title: "en.pdf", Store: st, ViewState: st, LibraryID: 1, LibraryType: "user"}
	r := newNativeReader(doc, opts)
	t.Cleanup(r.close)
	tt := newV1Tester(t, r.view, 1200, 900)
	settle(tt, 10)
	r.setScroll(nreader.ScrollHorizontal)
	r.jumpTo(5)
	settle(tt, 4)
	if got := r.currentPage(); got != 5 {
		t.Fatalf("page before saving %d", got)
	}
	r.saveState()

	doc2, done2 := openReal(t, path)
	defer done2()
	r2 := newNativeReader(doc2, opts)
	t.Cleanup(r2.close)
	tt2 := newV1Tester(t, r2.view, 1200, 900)
	settle(tt2, 10)
	if r2.scrollMode != nreader.ScrollHorizontal {
		t.Fatalf("scroll mode restored as %d", r2.scrollMode)
	}
	if got := r2.currentPage(); got != 5 {
		t.Fatalf("page restored as %d", got)
	}
}
