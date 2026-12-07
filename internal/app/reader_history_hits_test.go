//go:build mygo_v0_pending

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestReaderFindJumpsEnterBackHistory(t *testing.T) {
	r, _ := demoNative(t, 12)
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 10)
	waitPage(t, r, tt, 0, 5*time.Second)
	r.scroll = r.layout.ScrollForPage(2, r.viewH) + 23
	r.clampScroll()
	settle(tt, 2)
	before := r.readerPosition()
	if before.page != 2 {
		t.Fatalf("setup landed on page %d", before.page)
	}
	r.query = "the"
	r.runSearch()
	settle(tt, 2)
	if len(r.hits) == 0 {
		t.Skip("the demo text has no hits")
	}
	if got := r.readerPosition().page; got == before.page {
		t.Skipf("the first hit is on page %d too", got)
	}
	if !r.canNavigateBack() {
		t.Fatal("the search jump did not enter the back history")
	}
	r.navigateBack()
	settle(tt, 2)
	if got := r.readerPosition(); got.page != before.page || absDiff(got.fy, before.fy) > 0.0005 {
		t.Fatalf("back after the search jump went to page %d fy %v, want page %d fy %v", got.page, got.fy, before.page, before.fy)
	}
	if absDiff(r.scroll, r.layout.ScrollForPage(2, r.viewH)+23) > 0.5 {
		t.Fatalf("the restored scroll is %v, want %v", r.scroll, r.layout.ScrollForPage(2, r.viewH)+23)
	}
}
