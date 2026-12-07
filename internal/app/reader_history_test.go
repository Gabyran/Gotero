//go:build mygo_v0_pending

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func historyTab(t *testing.T, n int) (*App, []*nativeReader, *ui.Tester) {
	t.Helper()
	a, ids := tabsApp(t, n)
	tt := ui.NewTester(a.rootView, 1240, 800)
	tt.Frame()
	var rs []*nativeReader
	for _, id := range ids {
		a.openTab(id)
		settle(tt, 10)
		r := a.activeReader()
		if r == nil {
			t.Fatal("reader did not open")
		}
		if r.pages < 6 {
			t.Fatalf("demo reader has %d pages", r.pages)
		}
		rs = append(rs, r)
	}
	return a, rs, tt
}

func TestReaderGoHistoryBackForward(t *testing.T) {
	_, rs, tt := historyTab(t, 1)
	r := rs[0]
	r.jumpToRecorded(1)
	settle(tt, 2)
	for _, p := range []int{4, 2} {
		r.jumpToRecorded(p)
		settle(tt, 2)
		if got := r.readerPosition().page; got != p {
			t.Fatalf("jump to %d landed on %d", p, got)
		}
	}
	for _, want := range []int{4, 1, 0} {
		r.navigateBack()
		settle(tt, 2)
		if got := r.readerPosition().page; got != want {
			t.Fatalf("back expected page %d, got %d", want, got)
		}
	}
	r.navigateBack()
	settle(tt, 2)
	if got := r.readerPosition().page; got != 0 {
		t.Fatalf("back past the first point moved to %d", got)
	}
	for _, want := range []int{1, 4, 2} {
		r.navigateForward()
		settle(tt, 2)
		if got := r.readerPosition().page; got != want {
			t.Fatalf("forward expected page %d, got %d", want, got)
		}
	}
	r.navigateForward()
	settle(tt, 2)
	if got := r.readerPosition().page; got != 2 {
		t.Fatalf("forward past the last point moved to %d", got)
	}
}

func TestReaderGoHistoryIgnoresScrollingAndPageTurns(t *testing.T) {
	_, rs, tt := historyTab(t, 1)
	r := rs[0]
	r.jumpToRecorded(2)
	settle(tt, 2)
	r.jumpToRecorded(5)
	settle(tt, 2)
	r.turnPage(1)
	settle(tt, 2)
	r.turnPage(1)
	r.scrollBy(120)
	settle(tt, 2)
	if got := r.readerPosition().page; got <= 5 {
		t.Fatalf("scrolling did not move, page %d", got)
	}
	r.navigateBack()
	settle(tt, 2)
	if got := r.readerPosition().page; got != 2 {
		t.Fatalf("back after scrolling went to %d, want 2", got)
	}
	r.navigateForward()
	settle(tt, 2)
	if got := r.readerPosition().page; got != 5 {
		t.Fatalf("forward after scrolling went to %d, want 5", got)
	}
}

func TestReaderGoFirstAndLastPage(t *testing.T) {
	_, rs, tt := historyTab(t, 1)
	r := rs[0]
	last := r.pages - 1
	r.navigateToLastPage()
	settle(tt, 2)
	if got := r.readerPosition().page; got != last {
		t.Fatalf("last page: got %d, want %d", got, last)
	}
	r.navigateToFirstPage()
	settle(tt, 2)
	if got := r.readerPosition().page; got != 0 {
		t.Fatalf("first page: got %d", got)
	}
	r.navigateToFirstPage()
	r.navigateToLastPage()
	settle(tt, 2)
	if got := r.readerPosition().page; got != last {
		t.Fatalf("last page after repeating first: got %d", got)
	}
	r.navigateBack()
	settle(tt, 2)
	if got := r.readerPosition().page; got != 0 {
		t.Fatalf("backed to %d, want the first page", got)
	}
	r.navigateForward()
	settle(tt, 2)
	if got := r.readerPosition().page; got != last {
		t.Fatalf("forward to %d, want the last page", got)
	}
}

func TestReaderGoHistoryIsPerTab(t *testing.T) {
	a, rs, tt := historyTab(t, 2)
	first, second := rs[0], rs[1]
	if first == second {
		t.Fatal("both tabs share a reader")
	}
	first.jumpToRecorded(1)
	first.jumpToRecorded(3)
	settle(tt, 2)
	if second.canNavigateBack() {
		t.Fatal("a new tab inherited another tab's history")
	}
	second.jumpToRecorded(2)
	second.jumpToRecorded(5)
	settle(tt, 2)
	a.selectTab(a.tabs().list[0])
	settle(tt, 6)
	first.navigateBack()
	settle(tt, 2)
	if got := first.readerPosition().page; got != 1 {
		t.Fatalf("first tab back went to %d", got)
	}
	if got := second.readerPosition().page; got != 5 {
		t.Fatalf("second tab moved along with the first: %d", got)
	}
	a.selectTab(a.tabs().list[1])
	settle(tt, 6)
	second.navigateBack()
	settle(tt, 2)
	if got := second.readerPosition().page; got != 2 {
		t.Fatalf("second tab back went to %d", got)
	}
}

func TestReaderGoBackKeepsPageOffsetAfterOutlineJump(t *testing.T) {
	_, rs, tt := historyTab(t, 1)
	r := rs[0]
	r.sideTab = 0
	settle(tt, 6)
	r.scroll = r.layout.ScrollForPage(1, r.viewH) + r.layout.Pages[1].H*0.3
	r.clampScroll()
	settle(tt, 2)
	before := r.readerPosition()
	if before.page != 1 || before.fy == 0 {
		t.Fatalf("setup did not land mid page: %+v", before)
	}
	if err := tt.Click("Sort order and Zotero"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if got := r.readerPosition().page; got != 6 {
		t.Fatalf("outline jump went to %d, want 6", got)
	}
	tt.Key(ui.Cmd, ui.KeyBracketLeft)
	settle(tt, 2)
	got := r.readerPosition()
	if got.page != before.page || absDiff(got.fy, before.fy) > 0.02 {
		t.Fatalf("back went to page %d fy %v, want page %d fy %v", got.page, got.fy, before.page, before.fy)
	}
	tt.Key(ui.Cmd, ui.KeyBracketRight)
	settle(tt, 2)
	if got := r.readerPosition().page; got != 6 {
		t.Fatalf("forward went to %d, want 6", got)
	}
}
