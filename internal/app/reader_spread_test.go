//go:build mygo_v0_pending

package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func spreadReader(t *testing.T) (*nativeReader, *ui.Tester, annotStore) {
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
	tt := ui.NewTester(r.view, 1200, 900)
	settle(tt, 10)
	return r, tt, st
}

func TestReaderSpreadMenuSwitchesLayout(t *testing.T) {
	r, tt, _ := spreadReader(t)
	if r.spread != nreader.SpreadNone {
		t.Fatalf("default spread %d", r.spread)
	}
	if err := tt.Click("显示"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("奇数页起始（无封面）"); err != nil {
		t.Fatalf("menu: %v", err)
	}
	settle(tt, 4)
	if r.spread != nreader.SpreadOdd {
		t.Fatalf("spread %d", r.spread)
	}
	l := r.layout
	if l == nil || len(l.Pages) < 3 {
		t.Fatal("no layout")
	}
	if l.Pages[0].Y == l.Pages[1].Y {
		t.Fatal("first page shares a row")
	}
	if l.Pages[1].Y != l.Pages[2].Y || l.Pages[1].X >= l.Pages[2].X {
		t.Fatalf("pages 2 and 3 are not side by side: %+v %+v", l.Pages[1], l.Pages[2])
	}
	if l.Pages[1].W == 0 || l.Pages[2].X <= l.Pages[1].X+l.Pages[1].W {
		t.Fatalf("pair overlaps: %+v %+v", l.Pages[1], l.Pages[2])
	}
}

func TestReaderSpreadHighlightLandsOnRightPage(t *testing.T) {
	r, tt, st := spreadReader(t)
	r.setSpread(nreader.SpreadEven)
	settle(tt, 4)
	l := r.layout
	if l == nil || len(l.Pages) < 2 {
		t.Fatal("no layout")
	}
	right := l.Pages[1]
	x := right.X - r.scrollX + right.W*0.4
	y := right.Y - r.scroll + right.H*0.1
	page, pt, ok := r.pagePoint(x, y)
	if !ok || page != 1 {
		t.Fatalf("pagePoint = %d %v %v, want the right page", page, pt, ok)
	}
	r.sel = nreader.Selection{
		From:  nreader.Locator{Page: page, Offset: 0},
		To:    nreader.Locator{Page: page, Offset: 4},
		Text:  "prueba",
		Rects: map[int][]pdfapi.Rect{page: {{X0: 72, Y0: 100, X1: 300, Y1: 112}}},
	}
	r.annotateSelection(nreader.TypeHighlight)
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil || len(list) != 1 {
		t.Fatalf("annotations %d %v", len(list), err)
	}
	if got := list[0].Data.AnnotationPageLabel; got != r.labels[1] {
		t.Fatalf("annotation on page %q, want %q", got, r.labels[1])
	}
	if r.sel.Empty() == false {
		t.Fatal("selection kept")
	}
}

func TestReaderSpreadTurnsByRow(t *testing.T) {
	r, tt, _ := spreadReader(t)
	r.setSpread(nreader.SpreadOdd)
	settle(tt, 3)
	r.jumpTo(1)
	settle(tt, 3)
	if got := r.currentPage(); got != 1 {
		t.Fatalf("current page %d", got)
	}
	r.turnPage(1)
	settle(tt, 2)
	if got := r.currentPage(); got != 3 {
		t.Fatalf("next row starts at %d, want 3", got)
	}
	r.turnPage(-1)
	settle(tt, 2)
	if got := r.currentPage(); got != 1 {
		t.Fatalf("previous row starts at %d, want 1", got)
	}
}
