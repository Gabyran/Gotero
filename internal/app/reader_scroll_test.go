package app

import (
	"bytes"
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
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

type mixedSizeDoc struct {
	pdfapi.Document
	sizes []pdfapi.Size
}

func (d *mixedSizeDoc) PageCount() int { return len(d.sizes) }

func (d *mixedSizeDoc) Size(page int) (pdfapi.Size, error) {
	if page < 0 || page >= len(d.sizes) {
		return pdfapi.Size{}, pdfapi.ErrPageRange
	}
	return d.sizes[page], nil
}

func TestIssue113WheelScrollMixedPageSizesDoesNotJumpOrThrash(t *testing.T) {
	sizes := make([]pdfapi.Size, 30)
	for i := range sizes {
		switch {
		case i >= 16 && i <= 19:
			sizes[i] = pdfapi.Size{W: 842, H: 420} // landscape figure/table pages
		case i >= 20 && i <= 23:
			sizes[i] = pdfapi.Size{W: 612, H: 1400} // tall foldout pages
		default:
			sizes[i] = pdfapi.Size{W: 612, H: 792}
		}
	}
	baseDoc, err := pdfapi.Demo{Pages: len(sizes), Title: "mixed"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	doc := &mixedSizeDoc{Document: baseDoc, sizes: sizes}
	for _, mode := range []string{scalePageFit, scaleAuto} {
		t.Run(mode, func(t *testing.T) {
			r := newNativeReader(doc, nativeOptions{
				Key:   "MIX113",
				Title: "mixed.pdf",
				Scale: mode,
			})
			t.Cleanup(r.close)
			tt := newV1Tester(t, r.view, 1200, 900)
			settle(tt, 6)

			initZoom := r.zoom
			if initZoom <= nreader.MinZoom {
				t.Fatalf("unexpected initial zoom %v", initZoom)
			}

			// Scroll down continuously with Windows-sized notches (99 DIPs).
			prevPage := r.currentPage()
			seen := map[int]bool{prevPage: true}
			pt := ui.Point{X: r.canvasX + r.viewW/2, Y: r.canvasY + r.viewH/2}
			for step := 0; step < 400 && prevPage < len(sizes)-1; step++ {
				tt.Wheel(pt, 0, 99, false, 0)
				tt.Frame()
				if math.Abs(float64(r.zoom-initZoom)) > 1e-4 {
					t.Fatalf("step %d (page %d): zoom drifted mid-scroll from %v to %v", step, r.currentPage(), initZoom, r.zoom)
				}
				cur := r.currentPage()
				if cur < prevPage || cur-prevPage > 1 {
					t.Fatalf("step %d: page jumped from %d to %d (scroll=%.1f)", step, prevPage, cur, r.scroll)
				}
				seen[cur] = true
				prevPage = cur
			}
			for p := 0; p < len(sizes); p++ {
				if !seen[p] {
					t.Fatalf("page %d was skipped during continuous downward wheel scroll", p+1)
				}
			}

			// Scroll back up continuously: never skip pages or drift zoom.
			for step := 0; step < 400 && prevPage > 0; step++ {
				tt.Wheel(pt, 0, -99, false, 0)
				tt.Frame()
				if math.Abs(float64(r.zoom-initZoom)) > 1e-4 {
					t.Fatalf("up step %d (page %d): zoom drifted mid-scroll from %v to %v", step, r.currentPage(), initZoom, r.zoom)
				}
				cur := r.currentPage()
				if cur > prevPage || prevPage-cur > 1 {
					t.Fatalf("up step %d: page jumped backward from %d to %d (scroll=%.1f)", step, prevPage, cur, r.scroll)
				}
				prevPage = cur
			}
			if prevPage != 0 {
				t.Fatalf("did not return to page 0, stopped at %d", prevPage)
			}
		})
	}
}

func TestIssue113WheelNonFiniteAndGapRelayoutSafety(t *testing.T) {
	r, _ := demoNative(t, 30)
	tt := newV1Tester(t, r.view, 1200, 900)
	settle(tt, 6)
	r.jumpTo(15)
	settle(tt, 2)
	before := r.scroll

	// Non-finite wheel deltas must not corrupt scroll to NaN/Inf or jump to page 0.
	r.wheel(ui.ScrollEvent{X: 300, Y: 300, DY: float32(math.NaN())})
	r.wheel(ui.ScrollEvent{X: 300, Y: 300, DY: float32(math.Inf(1))})
	r.wheel(ui.ScrollEvent{X: 300, Y: 300, DX: float32(math.NaN())})
	if math.IsNaN(float64(r.scroll)) || math.IsInf(float64(r.scroll), 0) || r.scroll != before {
		t.Fatalf("non-finite wheel corrupted scroll: got %v, want %v", r.scroll, before)
	}

	// Transient tiny viewH must not collapse fitZoom to MinZoom.
	r.fit, r.fitMode = true, scalePageFit
	r.viewH = 10
	if z, ok := r.fitZoom(r.viewW); ok && z <= nreader.MinZoom+0.01 {
		t.Fatalf("tiny viewH collapsed fitZoom to %v", z)
	}
	r.viewH = 800

	// Relayout when viewport center sits in the gap after page 15 must not jump into page 16+.
	b15 := r.layout.Pages[15]
	r.scroll = b15.Y + b15.H + 10 - r.viewH/2
	r.clampScroll()
	r.zoomBy(3.0, r.viewW/2, r.viewH/2)
	if got := r.currentPage(); got != 15 {
		t.Fatalf("relayout from inter-page gap jumped to page %d, want 15", got)
	}
}
