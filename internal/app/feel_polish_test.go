package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func setupRatingCell(t *testing.T) (*libFixture, int64, ui.Rect) {
	t.Helper()
	f := newLibFixture(t)
	a := f.a
	a.layout.item = false
	item := f.item["ITEMAAAA"]
	a.setItemRating([]int64{item}, 3)
	essShow(t, f, essRatingKind)
	a.reload()
	f.tt.Frame()
	f.click("Arco de la niebla")
	f.tt.Frame()
	r, ok := f.tt.Find("★")
	if !ok {
		t.Fatalf("rating star not found: %v", f.tt.Texts())
	}
	return f, item, r
}

func TestFeelPolishDragFromStarDoesNotRate(t *testing.T) {
	f, item, r := setupRatingCell(t)
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	f.tt.Press(ui.Point{X: cx, Y: cy}, 0)
	f.tt.MoveTo(ui.Point{X: cx + 20, Y: cy})
	f.tt.Release(ui.Point{X: cx + 20, Y: cy})
	f.tt.Frame()
	if got := f.a.ratingOf(item); got != 3 {
		t.Fatalf("dragging from star changed rating to %d, want 3", got)
	}

	// CancelPress on star must also leave rating unchanged.
	f.tt.Press(ui.Point{X: cx, Y: cy}, 0)
	f.tt.CancelPress()
	f.tt.Frame()
	if got := f.a.ratingOf(item); got != 3 {
		t.Fatalf("canceled press on star changed rating to %d, want 3", got)
	}

	// Normal click within slop must change rating on release.
	f.tt.Advance(600 * time.Millisecond)
	f.tt.Press(ui.Point{X: cx, Y: cy}, 0)
	if got := f.a.ratingOf(item); got != 3 {
		t.Fatalf("rating changed on PointerDown before release: %d", got)
	}
	f.tt.Release(ui.Point{X: cx + 1, Y: cy + 1})
	f.tt.Frame()
	if got := f.a.ratingOf(item); got != 1 {
		t.Fatalf("normal click on first star gave rating %d, want 1", got)
	}
}

func TestFeelPolishDoubleClickStarSetsOnce(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	a.layout.item = false
	item := f.item["ITEMAAAA"]
	a.setItemRating([]int64{item}, 3)
	essShow(t, f, essRatingKind)
	a.reload()
	f.tt.Frame()
	f.click("Arco de la niebla")
	f.tt.Frame()
	// Click star 1 once (rating -> 1), wait past double-click window, then verify we can double-click star 1 from rating=0.
	r, ok := f.tt.Find("★")
	if !ok {
		t.Fatalf("rating star not found: %v", f.tt.Texts())
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	// First click sets rating from 3 -> 1.
	f.tt.ClickAt(ui.Point{X: cx, Y: cy})
	f.tt.Frame()
	if got := a.ratingOf(item); got != 1 {
		t.Fatalf("first click rating = %d, want 1", got)
	}
	// Advance past double-click threshold, click star 1 again to clear to 0.
	f.tt.Advance(600 * time.Millisecond)
	f.tt.ClickAt(ui.Point{X: cx, Y: cy})
	f.tt.Frame()
	if got := a.ratingOf(item); got != 0 {
		t.Fatalf("slow second click rating = %d, want 0", got)
	}
	// Hover rating cell so empty stars appear, then double-click star 1 rapidly.
	f.tt.Advance(600 * time.Millisecond)
	f.tt.MoveTo(ui.Point{X: cx, Y: cy})
	f.tt.Frame()
	f.tt.ClickAt(ui.Point{X: cx, Y: cy})
	f.tt.ClickCount(ui.Point{X: cx, Y: cy}, 2)
	f.tt.Frame()
	if got := a.ratingOf(item); got != 1 {
		t.Fatalf("double-clicking star toggled rating to %d, want 1 (set once)", got)
	}
}

func TestFeelPolishStatusCellUpAndCancel(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	a.layout.item = false
	for i, c := range []struct{ name, color string }{{"/未读", "#999999"}, {"/已读", "#5FB236"}} {
		if err := a.st.SetTagColor(c.name, c.color, i); err != nil {
			t.Fatal(err)
		}
	}
	item := f.item["ITEMAAAA"]
	essSetTags(t, a, item, "/未读")
	essShow(t, f, essStatusKind)
	a.reload()
	f.tt.Frame()
	r := f.find("未读")
	cx, cy := r.X+r.W/2, r.Y+r.H/2

	// Press without release must not open popover.
	f.tt.Press(ui.Point{X: cx, Y: cy}, 0)
	f.tt.Frame()
	if a.ess.statusOpen {
		t.Fatal("status popover opened on PointerDown")
	}
	// CancelPress must not open popover.
	f.tt.CancelPress()
	f.tt.Frame()
	if a.ess.statusOpen {
		t.Fatal("status popover opened on CancelPress")
	}
	// Drag past gestureSlopPx must not open popover.
	f.tt.Press(ui.Point{X: cx, Y: cy}, 0)
	f.tt.MoveTo(ui.Point{X: cx + 16, Y: cy})
	f.tt.Release(ui.Point{X: cx + 16, Y: cy})
	f.tt.Frame()
	if a.ess.statusOpen {
		t.Fatal("status popover opened after drag")
	}
	// Normal click opens popover.
	f.tt.ClickAt(ui.Point{X: cx, Y: cy})
	f.tt.Frame()
	if !a.ess.statusOpen {
		t.Fatal("status popover did not open on click")
	}
}

func TestFeelPolishRemarkDoubleClick(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	a.layout.item = false
	item := f.item["ITEMAAAA"]
	if err := a.setRemark(item, "旧简记"); err != nil {
		t.Fatal(err)
	}
	essShow(t, f, essRemarkKind)
	a.reload()
	f.tt.Frame()
	r := f.find("旧简记")
	cx, cy := r.X+r.W/2, r.Y+r.H/2

	// Single click must not enter edit mode.
	f.tt.ClickAt(ui.Point{X: cx, Y: cy})
	f.tt.Frame()
	if a.ess.remID != 0 {
		t.Fatalf("single click opened remark editor: remID=%d", a.ess.remID)
	}
	// Second click after >400ms (outside double-click) must still not enter edit mode.
	f.tt.Advance(600 * time.Millisecond)
	f.tt.ClickAt(ui.Point{X: cx, Y: cy})
	f.tt.Frame()
	if a.ess.remID != 0 {
		t.Fatalf("slow second click opened remark editor: remID=%d", a.ess.remID)
	}
	// Double click enters edit mode.
	f.tt.Advance(600 * time.Millisecond)
	f.tt.ClickAt(ui.Point{X: cx, Y: cy})
	f.tt.ClickCount(ui.Point{X: cx, Y: cy}, 2)
	f.tt.Frame()
	if a.ess.remID != item {
		t.Fatalf("double click did not open remark editor: remID=%d, want %d", a.ess.remID, item)
	}
}

func TestFeelPolishMiddleClickTabCancelAndLeave(t *testing.T) {
	a, ids := tabsApp(t, 2)
	if err := a.st.SetPref(prefTabsPlacement, "left"); err != nil {
		t.Fatal(err)
	}
	ts := a.tabs()
	a.openTab(ids[0])
	a.openTab(ids[1])
	tt := newV1Tester(t, a.rootView, 1100, 800)
	settle(tt, 6)

	r, ok := tt.Find(tabName(1))
	if !ok {
		t.Fatalf("tab 1 not found: %v", tt.Texts())
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2

	// Middle press + CancelPress must not close tab.
	tt.PressButton(ui.Point{X: cx, Y: cy}, 2, 1)
	tt.Frame()
	tt.CancelPress()
	tt.Frame()
	if len(ts.list) != 2 {
		t.Fatalf("canceled middle-click closed tab: len=%d, want 2", len(ts.list))
	}

	// Middle press + move outside tab + release must not close tab.
	tt.PressButton(ui.Point{X: cx, Y: cy}, 2, 1)
	tt.Frame()
	tt.MoveTo(ui.Point{X: cx + 300, Y: cy + 200})
	tt.Frame()
	tt.ReleaseButton(ui.Point{X: cx + 300, Y: cy + 200}, 2)
	tt.Frame()
	if len(ts.list) != 2 {
		t.Fatalf("middle-click released outside tab closed tab: len=%d, want 2", len(ts.list))
	}

	// Middle press + release inside same tab must close tab.
	r, ok = tt.Find(tabName(1))
	if !ok {
		t.Fatalf("tab 1 vanished: %v", tt.Texts())
	}
	cx, cy = r.X+r.W/2, r.Y+r.H/2
	tt.PressButton(ui.Point{X: cx, Y: cy}, 2, 1)
	tt.Frame()
	tt.ReleaseButton(ui.Point{X: cx, Y: cy}, 2)
	tt.Frame()
	if len(ts.list) != 1 || ts.list[0].att != ids[1] {
		t.Fatalf("normal middle-click did not close tab 1: %+v", tabAtts(ts))
	}
}

func TestFeelPolishGraphCancelAndSlop(t *testing.T) {
	f, a, b, _, _ := graphFixture(t)
	f.a.openGraph(a)
	f.tt.Frame()
	f.tt.Frame()
	i := f.a.graphIndex(b)
	if i < 0 {
		t.Fatalf("node %d missing", b)
	}
	nx, ny := f.a.graphScreen(f.a.graph.nodes[i])

	// Canceled press on node b must not select b or queue open/reveal.
	f.a.lib.later = nil
	f.a.status = ""
	f.tt.Press(ui.Point{X: nx, Y: ny}, 0)
	f.tt.CancelPress()
	f.tt.Frame()
	if f.a.graph.sel == b {
		t.Fatalf("canceled press selected node %d", b)
	}
	if len(f.a.lib.later) != 0 || f.a.status != "" {
		t.Fatalf("canceled press queued action/status: later=%d status=%q", len(f.a.lib.later), f.a.status)
	}

	// Canceled second press of a double-click must not open node b.
	f.tt.Advance(600 * time.Millisecond)
	f.tt.ClickAt(ui.Point{X: nx, Y: ny})
	f.tt.Frame()
	f.a.status = ""
	f.tt.Press(ui.Point{X: nx, Y: ny}, 0)
	f.tt.CancelPress()
	f.tt.Frame()
	if f.a.status != "" || len(f.a.tabs().list) != 0 {
		t.Fatalf("canceled double-click opened node: status=%q tabs=%d", f.a.status, len(f.a.tabs().list))
	}
	f.a.graph.sel = a
	f.tt.Advance(600 * time.Millisecond)

	// Drag far away and release away must not select b.
	f.tt.Press(ui.Point{X: nx, Y: ny}, 0)
	f.tt.MoveTo(ui.Point{X: nx + 30, Y: ny})
	f.tt.Release(ui.Point{X: nx + 30, Y: ny})
	f.tt.Frame()
	if f.a.graph.sel == b {
		t.Fatalf("dragged press selected node %d", b)
	}

	// Move out > 4px and return within gestureSlopPx of start -> release selects b.
	nx, ny = f.a.graphScreen(f.a.graph.nodes[i])
	f.tt.Press(ui.Point{X: nx, Y: ny}, 0)
	f.tt.MoveTo(ui.Point{X: nx + 10, Y: ny})
	f.tt.MoveTo(ui.Point{X: nx, Y: ny})
	f.tt.Release(ui.Point{X: nx, Y: ny})
	f.tt.Frame()
	if f.a.graph.sel != b {
		t.Fatalf("return-to-origin click did not select node %d (sel=%d)", b, f.a.graph.sel)
	}
}

func TestFeelPolishTrCardBounds(t *testing.T) {
	var card trCard
	card.signals()
	card.open = true
	card.src = "hello"
	card.dst = "你好"
	const winW, winH = 600, 400
	tt := newV1Tester(t, func() {
		ui.Overlay(func() {
			st, ok := card.snap()
			if !ok {
				return
			}
			trCardDraw(st, func() ui.Point { return ui.Point{X: 100, Y: 100} }, trCardW, trCardOpts{
				Target: "zh-CN",
				Offset: card.offset,
				Height: func(h float32) { card.cardH = h },
			})
		})
	}, winW, winH)
	settle(tt, 4)

	r, ok := tt.Find("翻译卡片")
	if !ok {
		t.Fatalf("translation card not found: %v", tt.Texts())
	}
	cx, cy := r.X+r.W/2, r.Y+14

	// Drag far past bottom-right corner.
	tt.Drag(ui.Point{X: cx, Y: cy}, ui.Point{X: cx + 800, Y: cy + 800})
	tt.Frame()
	b, ok := tt.Find("翻译卡片")
	if !ok {
		t.Fatal("translation card disappeared after drag")
	}
	if b.X < -0.5 || b.Y < -0.5 || b.X+b.W > winW+0.5 || b.Y+b.H > winH+0.5 {
		t.Fatalf("card dragged outside bottom-right window bounds: %+v in %dx%d", b, winW, winH)
	}

	// Drag far past top-left corner.
	cx, cy = b.X+b.W/2, b.Y+14
	tt.Drag(ui.Point{X: cx, Y: cy}, ui.Point{X: cx - 900, Y: cy - 900})
	tt.Frame()
	b, _ = tt.Find("翻译卡片")
	if b.X < -0.5 || b.Y < -0.5 || b.X+b.W > winW+0.5 || b.Y+b.H > winH+0.5 {
		t.Fatalf("card settled outside top-left window bounds: %+v in %dx%d", b, winW, winH)
	}
}
