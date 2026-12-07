package app

import (
	"bytes"
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func splitReader(t *testing.T, pages int, st *reader.MemoryAnnotations) (*nativeReader, *ui.Tester) {
	t.Helper()
	doc, err := pdfapi.Demo{Pages: pages, Title: "Split PDF"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "split.pdf",
		Store:       st,
		ViewState:   st,
		LibraryID:   1,
		LibraryType: "user",
	})
	t.Cleanup(r.close)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 10)
	return r, tt
}

func panePage(p *readerPane) int {
	if p.layout == nil {
		return -1
	}
	return p.layout.PageAt(p.scroll + p.viewH/2)
}

func chooseSplit(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click("显示"); err != nil {
		t.Fatalf("layout menu: %v", err)
	}
	settle(tt, 2)
	if err := tt.Click("拆分视图"); err != nil {
		t.Fatalf("split submenu: %v", err)
	}
	settle(tt, 2)
	if err := tt.Click(label); err != nil {
		t.Fatalf("split choice %s: %v", label, err)
	}
	settle(tt, 6)
}

func TestReaderSplitVerticallyShowsTwoViews(t *testing.T) {
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	before := r.panes[0].viewW
	chooseSplit(t, tt, "竖向拆分")
	if r.splitType != splitVertical {
		t.Fatalf("split type %d", r.splitType)
	}
	if !tt.HasText("阅读区（副）") {
		t.Fatalf("no second view: %v", tt.Texts())
	}
	first, second := r.panes[0], r.panes[1]
	if second.layout == nil {
		t.Fatal("second view has no layout")
	}
	if first.viewW >= before/2 || second.viewW >= before/2 {
		t.Fatalf("panes not side by side: %v and %v of %v", first.viewW, second.viewW, before)
	}
	if first.canvasY != second.canvasY {
		t.Fatalf("panes stacked: %v and %v", first.canvasY, second.canvasY)
	}
	if first.canvasX >= second.canvasX {
		t.Fatalf("second view is not on the right: %v and %v", first.canvasX, second.canvasX)
	}
	if panePage(second) != panePage(first) {
		t.Fatalf("second view opened on page %d, want %d", panePage(second), panePage(first))
	}
}

func TestReaderSplitViewsScrollIndependently(t *testing.T) {
	r, tt := splitReader(t, 60, reader.NewMemoryAnnotations())
	chooseSplit(t, tt, "竖向拆分")
	first, second := r.panes[0], r.panes[1]
	secondStart, firstStart := panePage(second), panePage(first)
	tt.Wheel(ui.Point{X: second.canvasX + second.viewW/2, Y: second.canvasY + second.viewH/2}, 0, 2400, false, 0)
	settle(tt, 6)
	if panePage(second) <= secondStart {
		t.Fatalf("the second view did not scroll: page %d of %d", panePage(second), secondStart)
	}
	if panePage(first) != firstStart {
		t.Fatalf("the first view scrolled to page %d, want %d", panePage(first), firstStart)
	}
	if second.scroll <= 0 || first.scroll != 0 {
		t.Fatalf("scroll offsets %v and %v", first.scroll, second.scroll)
	}
}

func dividerPoint(r *nativeReader) (float32, float32) {
	first := r.panes[0]
	return first.canvasX + first.viewW, first.canvasY + first.viewH/2
}

func dragDivider(tt *ui.Tester, r *nativeReader, dx float32) {
	x, y := dividerPoint(r)
	tt.Press(ui.Point{X: x, Y: y}, 0)
	settle(tt, 1)
	for _, step := range []float32{0.4, 0.7, 1} {
		tt.MoveTo(ui.Point{X: x + dx*step, Y: y})
		settle(tt, 1)
	}
	tt.Release(ui.Point{X: x + dx, Y: y})
	settle(tt, 4)
}

func TestReaderSplitDividerDrags(t *testing.T) {
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	chooseSplit(t, tt, "竖向拆分")
	dragDivider(tt, r, -90)
	if r.splitSize <= 50 {
		t.Fatalf("dragging left left the second view at %v%%", r.splitSize)
	}
	dragDivider(tt, r, 800)
	if r.splitSize != minSplitSize {
		t.Fatalf("dragging right left the second view at %v%%, want %v", r.splitSize, minSplitSize)
	}
	x, y := dividerPoint(r)
	if x <= r.panes[0].canvasX {
		t.Fatalf("first view shrank away: %v", x)
	}
	dragDivider(tt, r, -800)
	if r.splitSize != maxSplitSize {
		t.Fatalf("dragging left left the second view at %v%%, want %v", r.splitSize, maxSplitSize)
	}
	_ = y
}

func TestReaderSplitSharesAnnotationsAndSidebar(t *testing.T) {
	needsAnnotCore(t)
	st := reader.NewMemoryAnnotations()
	r, tt := splitReader(t, 12, st)
	chooseSplit(t, tt, "竖向拆分")
	second := r.panes[1]
	box := second.layout.Pages[0]
	x0 := second.canvasX + box.X - second.scrollX + 74
	y0 := second.canvasY + box.Y - second.scroll + box.Points.H*0.09
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x0 + 320, Y: y0 + 40})
	tt.Release(ui.Point{X: x0 + 320, Y: y0 + 40})
	settle(tt, 4)
	if r.sel.Empty() {
		t.Fatalf("nothing selected in the second view")
	}
	if r.activeIndex() != 1 {
		t.Fatalf("selecting in the second view left view %d active", r.activeIndex())
	}
	if err := tt.Click("高亮"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("stored %d annotations", len(list))
	}
	if len(r.annots) != 1 {
		t.Fatalf("reader holds %d annotations", len(r.annots))
	}
	cards := 0
	for _, text := range tt.Texts() {
		if text == "第 1 页" {
			cards++
		}
	}
	if cards != 1 {
		t.Fatalf("the sidebar shows %d cards for one annotation: %v", cards, tt.Texts())
	}
}

func TestReaderSplitStateSavedAndRestored(t *testing.T) {
	st := reader.NewMemoryAnnotations()
	r, tt := splitReader(t, 40, st)
	chooseSplit(t, tt, "横向拆分")
	second := r.panes[1]
	tt.ClickAt(ui.Point{X: second.canvasX + second.viewW/2, Y: second.canvasY + second.viewH/2})
	settle(tt, 3)
	tt.Wheel(ui.Point{X: second.canvasX + second.viewW/2, Y: second.canvasY + second.viewH/2}, 0, 2400, false, 0)
	settle(tt, 6)
	r.setSplitSize(35)
	settle(tt, 3)
	wantPage := panePage(r.panes[1])
	if wantPage <= 0 {
		t.Fatalf("second view page %d", wantPage)
	}
	r.saveState()
	r.close()

	r2, tt2 := splitReader(t, 40, st)
	settle(tt2, 10)
	if r2.splitType != splitHorizontal {
		t.Fatalf("split type %d", r2.splitType)
	}
	if r2.splitSize != 35 {
		t.Fatalf("split size %v", r2.splitSize)
	}
	if r2.panes[1].layout == nil {
		t.Fatal("the second view is missing after restoring")
	}
	if got := panePage(r2.panes[1]); got != wantPage {
		t.Fatalf("second view page %d, want %d", got, wantPage)
	}
	if got := panePage(r2.panes[0]); got != 0 {
		t.Fatalf("first view page %d, want 0", got)
	}
	if r2.panes[0].zoom != r2.panes[1].zoom {
		t.Fatalf("second view zoom %v, want %v", r2.panes[1].zoom, r2.panes[0].zoom)
	}
}
