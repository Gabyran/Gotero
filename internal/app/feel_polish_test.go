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
	needsEssWrites(t, a, item)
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
	needsEssWrites(t, a, item)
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
	needsEssWrites(t, a, item)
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
	needsWP(t, "WP-3b", "标签栏与 tabsApp 夹具")
}

func TestFeelPolishGraphCancelAndSlop(t *testing.T) {
	needsWP(t, "WP-4a", "关系图与 graphFixture 夹具")
}

func TestFeelPolishTrCardBounds(t *testing.T) {
	needsWP(t, "WP-3d", "trCardDraw 与 trCardOpts")
}
