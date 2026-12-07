package app

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

func rgbaDiff(a, b color.RGBA) int {
	abs := func(v int) int {
		if v < 0 {
			return -v
		}
		return v
	}
	return abs(int(a.R)-int(b.R)) + abs(int(a.G)-int(b.G)) + abs(int(a.B)-int(b.B))
}

func TestReaderVerticalScrollbarRendersAndTracksScroll(t *testing.T) {
	r, _ := demoNative(t, 20)
	r.sideOpen = false
	tt := newV1Tester(t, r.view, 1100, 800)
	settle(tt, 8)

	v, _, hasV, hasH := r.scrollbars(ui.Rect{X: r.canvasX, Y: r.canvasY, W: r.viewW, H: r.viewH}, readerScrollbarLayoutStyle())
	if !hasV {
		t.Fatalf("expected vertical scrollbar for 20-page PDF (height=%v viewH=%v)", r.layout.Height, r.viewH)
	}
	if hasH {
		t.Fatalf("did not expect horizontal scrollbar at default zoom (totalW=%v viewW=%v)", r.layout.TotalW, r.viewW)
	}

	thumbX := int(r.canvasX + r.viewW - readerScrollbarTrackWidth/2)
	bgX := int(r.canvasX + r.viewW - readerScrollbarTrackWidth - 2)
	topStart, topLen := v.Thumb()
	topY := int(topStart + topLen/2)
	botY := int(r.canvasY + r.viewH - 12)

	img := tt.Image()
	bgPix := img.RGBAAt(bgX, topY)
	topThumbPix := img.RGBAAt(thumbX, topY)
	botTrackPix := img.RGBAAt(thumbX, botY)

	if rgbaDiff(topThumbPix, bgPix) < 30 {
		t.Fatalf("vertical scrollbar thumb not visibly painted at (%d,%d): thumb=%v bg=%v", thumbX, topY, topThumbPix, bgPix)
	}
	if rgbaDiff(botTrackPix, bgPix) > 4 {
		t.Fatalf("resting scrollbar track should stay transparent at (%d,%d): track=%v bg=%v", thumbX, botY, botTrackPix, bgPix)
	}

	// Scroll to the very bottom: thumb should move from top to bottom.
	r.scroll = r.layout.MaxScroll(r.viewH)
	r.moved()
	settle(tt, 3)

	img2 := tt.Image()
	topAfter := img2.RGBAAt(thumbX, topY)
	botAfter := img2.RGBAAt(thumbX, botY)
	if rgbaDiff(topAfter, bgPix) > 4 {
		t.Fatalf("top thumb position did not clear after scrolling to bottom: got=%v bg=%v", topAfter, bgPix)
	}
	if rgbaDiff(botAfter, bgPix) < 30 {
		t.Fatalf("bottom thumb not visibly painted at end of document: got=%v bg=%v", botAfter, bgPix)
	}
}

func TestReaderScrollbarHiddenWhenDocumentFits(t *testing.T) {
	r, _ := demoNative(t, 1)
	r.sideOpen = false
	r.zoom = 0.5
	tt := newV1Tester(t, r.view, 1100, 900)
	settle(tt, 6)

	_, _, hasV, hasH := r.scrollbars(ui.Rect{W: r.viewW, H: r.viewH}, readerScrollbarLayoutStyle())
	if hasV || hasH {
		t.Fatalf("expected no scrollbars when single page fits (hasV=%v hasH=%v h=%v viewH=%v)", hasV, hasH, r.layout.Height, r.viewH)
	}

	thumbX := int(r.canvasX + r.viewW - readerScrollbarTrackWidth/2)
	bgX := int(r.canvasX + r.viewW - readerScrollbarTrackWidth - 2)
	y := int(r.canvasY + 24)
	img := tt.Image()
	if rgbaDiff(img.RGBAAt(thumbX, y), img.RGBAAt(bgX, y)) > 4 {
		t.Fatalf("unexpected scrollbar pixels when document fits: edge=%v bg=%v", img.RGBAAt(thumbX, y), img.RGBAAt(bgX, y))
	}
}

func TestReaderVerticalScrollbarThumbDragAndTrackClick(t *testing.T) {
	r, _ := demoNative(t, 30)
	r.sideOpen = false
	tt := newV1Tester(t, r.view, 1100, 800)
	settle(tt, 8)

	v, _, hasV, _ := r.scrollbars(ui.Rect{W: r.viewW, H: r.viewH}, readerScrollbarLayoutStyle())
	if !hasV {
		t.Fatal("expected vertical scrollbar")
	}
	trackX := r.canvasX + r.viewW - readerScrollbarTrackWidth/2
	start, length := v.Thumb()
	grabY := r.canvasY + start + length/2

	// Pressing on the thumb starts drag without jumping scroll.
	tt.Press(ui.Point{X: trackX, Y: grabY}, 0)
	settle(tt, 2)
	if r.barDrag != barAxisV {
		t.Fatalf("barDrag = %d, want barAxisV", r.barDrag)
	}
	if r.scroll != 0 {
		t.Fatalf("pressing on thumb jumped scroll to %v", r.scroll)
	}

	// Dragging halfway down scrolls proportionally and advances pages.
	midY := r.canvasY + r.viewH/2
	tt.MoveTo(ui.Point{X: trackX, Y: midY})
	settle(tt, 2)
	maxScroll := r.layout.MaxScroll(r.viewH)
	if r.scroll < maxScroll*0.3 || r.scroll > maxScroll*0.75 {
		t.Fatalf("mid drag scroll = %v, want roughly half of %v", r.scroll, maxScroll)
	}
	if r.currentPage() < 5 {
		t.Fatalf("currentPage = %d after mid drag, want >= 5", r.currentPage())
	}

	// Dragging past the bottom clamps to MaxScroll.
	tt.MoveTo(ui.Point{X: trackX, Y: r.canvasY+r.viewH+100})
	settle(tt, 2)
	if r.scroll != maxScroll {
		t.Fatalf("drag past bottom scroll = %v, want %v", r.scroll, maxScroll)
	}

	// Dragging above the top clamps to 0.
	tt.MoveTo(ui.Point{X: trackX, Y: r.canvasY-80})
	settle(tt, 2)
	if r.scroll != 0 {
		t.Fatalf("drag above top scroll = %v, want 0", r.scroll)
	}

	// Releasing ends drag; later moves must not scroll.
	tt.Release(ui.Point{X: trackX, Y: r.canvasY-80})
	settle(tt, 2)
	if r.barDrag != barAxisNone {
		t.Fatalf("barDrag = %d after release, want barAxisNone", r.barDrag)
	}
	tt.MoveTo(ui.Point{X: trackX, Y: midY})
	settle(tt, 2)
	if r.scroll != 0 {
		t.Fatalf("scroll changed after release: %v", r.scroll)
	}

	// Clicking directly on the track below the thumb jumps immediately and lets user continue dragging.
	clickY := r.canvasY + r.viewH*0.75
	tt.Press(ui.Point{X: trackX, Y: clickY}, 0)
	settle(tt, 2)
	if r.barDrag != barAxisV {
		t.Fatalf("track click did not begin scrub drag: %d", r.barDrag)
	}
	if r.scroll < maxScroll*0.6 {
		t.Fatalf("track click at 75%% scroll = %v, want >= 60%% of %v", r.scroll, maxScroll)
	}
	jumped := r.scroll
	tt.MoveTo(ui.Point{X: trackX, Y: clickY+60})
	settle(tt, 2)
	if r.scroll <= jumped {
		t.Fatalf("continuing drag after track click did not scroll further: before=%v after=%v", jumped, r.scroll)
	}
	tt.Release(ui.Point{X: trackX, Y: clickY+60})
	settle(tt, 2)
}

func TestReaderScrollbarTakesPriorityOverHandAndInkTools(t *testing.T) {
	r, _ := demoNative(t, 15)
	r.sideOpen = false
	tt := newV1Tester(t, r.view, 1100, 800)
	settle(tt, 8)

	trackX := r.canvasX + r.viewW - readerScrollbarTrackWidth/2
	clickY := r.canvasY + r.viewH*0.5

	// Hand tool active: clicking scrollbar scrolls instead of hand-panning.
	r.hand = true
	r.changed()
	settle(tt, 2)
	tt.MoveTo(ui.Point{X: trackX, Y: clickY})
	settle(tt, 2)
	if r.barHover != barAxisV {
		t.Fatalf("barHover = %d, want barAxisV", r.barHover)
	}
	if got := tt.Cursor(); got != style.CursorDefault {
		t.Fatalf("cursor over scrollbar with hand tool = %v, want CursorDefault", got)
	}
	tt.Press(ui.Point{X: trackX, Y: clickY}, 0)
	settle(tt, 2)
	if r.handDrag {
		t.Fatal("handDrag started on scrollbar press")
	}
	if r.barDrag != barAxisV || r.scroll <= 0 {
		t.Fatalf("scrollbar press with hand tool failed: barDrag=%d scroll=%v", r.barDrag, r.scroll)
	}
	tt.Release(ui.Point{X: trackX, Y: clickY})
	settle(tt, 2)

	// Moving off scrollbar back to canvas restores hand cursor and clears hover.
	tt.MoveTo(ui.Point{X: r.canvasX+200, Y: clickY})
	settle(tt, 2)
	if r.barHover != barAxisNone {
		t.Fatalf("barHover = %d after leaving track, want barAxisNone", r.barHover)
	}
	if got := tt.Cursor(); got != style.CursorGrab {
		t.Fatalf("cursor on canvas with hand tool = %v, want CursorGrab", got)
	}

	// Ink tool active: pressing scrollbar does not start an ink stroke.
	r.hand = false
	r.tool = toolInk
	r.scroll = 0
	r.changed()
	settle(tt, 2)
	tt.Press(ui.Point{X: trackX, Y: clickY}, 0)
	settle(tt, 2)
	if r.dragInk {
		t.Fatal("dragInk started on scrollbar press")
	}
	if r.barDrag != barAxisV || r.scroll <= 0 {
		t.Fatalf("scrollbar press with ink tool failed: barDrag=%d scroll=%v", r.barDrag, r.scroll)
	}
	tt.Release(ui.Point{X: trackX, Y: clickY})
	settle(tt, 2)

	// Moving pointer onto toolbar clears barHover when leaving canvas box.
	tt.MoveTo(ui.Point{X: trackX, Y: clickY})
	settle(tt, 2)
	if r.barHover != barAxisV {
		t.Fatalf("expected barHover before leaving box, got %d", r.barHover)
	}
	tt.MoveTo(ui.Point{X: 100, Y: 12})
	settle(tt, 2)
	if r.barHover != barAxisNone {
		t.Fatalf("barHover = %d after leaving canvas box, want barAxisNone", r.barHover)
	}
}

func TestReaderScrollbarContrastFollowsPDFPageTheme(t *testing.T) {
	r, _ := demoNative(t, 15)
	prefs := map[string]string{}
	r.opts.ThemePref = func(key, def string) string {
		if v, ok := prefs[key]; ok {
			return v
		}
		return def
	}
	r.opts.ThemeSet = func(key, val string) error {
		prefs[key] = val
		return nil
	}
	r.sideOpen = false
	tt := newV1Tester(t, r.view, 1100, 800)
	settle(tt, 8)

	// Light app theme + black PDF theme: scrollbar thumb must be light so it is visible on black canvas.
	r.chooseTheme("black", false)
	r.changed()
	settle(tt, 4)

	v, _, hasV, _ := r.scrollbars(ui.Rect{X: r.canvasX, Y: r.canvasY, W: r.viewW, H: r.viewH}, readerScrollbarLayoutStyle())
	if !hasV {
		t.Fatal("expected vertical scrollbar")
	}
	thumbX := int(r.canvasX + r.viewW - readerScrollbarTrackWidth/2)
	start, length := v.Thumb()
	thumbY := int(start + length/2)

	img := tt.Image()
	bgX := int(r.canvasX + r.viewW - readerScrollbarTrackWidth - 2)
	blackBG := img.RGBAAt(bgX, thumbY)
	pix := img.RGBAAt(thumbX, thumbY)
	if blackBG.R > 5 || blackBG.G > 5 || blackBG.B > 5 {
		t.Fatalf("expected black canvas background, got %v", blackBG)
	}
	if pix.R < 50 || pix.G < 50 || pix.B < 50 {
		t.Fatalf("scrollbar thumb too dark on black PDF theme: %v", pix)
	}

	// Dark app theme + sepia PDF theme: canvas is light, thumb must be darker than sepia background.
	tt.SetDark(true)
	r.chooseTheme("sepia", true)
	r.changed()
	settle(tt, 4)

	img2 := tt.Image()
	sepiaBG := img2.RGBAAt(bgX, thumbY)
	sepiaThumb := img2.RGBAAt(thumbX, thumbY)
	if sepiaBG.R < 220 {
		t.Fatalf("expected sepia canvas background, got %v", sepiaBG)
	}
	if sepiaThumb.R >= sepiaBG.R-20 {
		t.Fatalf("scrollbar thumb should be darker than sepia canvas: thumb=%v bg=%v", sepiaThumb, sepiaBG)
	}
}

func TestReaderHorizontalScrollbarAndCornerClearance(t *testing.T) {
	r, _ := demoNative(t, 12)
	r.sideOpen = false
	tt := newV1Tester(t, r.view, 1100, 800)
	settle(tt, 8)

	// Zoom in so both vertical and horizontal scrollbars are active.
	r.zoom = 2.5
	r.relayout(r.viewW)
	r.changed()
	settle(tt, 4)

	v, h, hasV, hasH := r.scrollbars(ui.Rect{W: r.viewW, H: r.viewH}, readerScrollbarLayoutStyle())
	if !hasV || !hasH {
		t.Fatalf("expected both scrollbars when zoomed in: hasV=%v hasH=%v", hasV, hasH)
	}
	if v.Box.H != r.viewH-readerScrollbarTrackWidth {
		t.Fatalf("vertical bar did not leave corner clearance: boxH=%v viewH=%v", v.Box.H, r.viewH)
	}
	if h.Box.W != r.viewW-readerScrollbarTrackWidth {
		t.Fatalf("horizontal bar did not leave corner clearance: boxW=%v viewW=%v", h.Box.W, r.viewW)
	}

	// Horizontal scroll mode: dragging horizontal scrollbar moves scrollX.
	r.setScroll(nreader.ScrollHorizontal)
	r.zoom = 1
	r.relayout(r.viewW)
	r.scrollX = 0
	r.changed()
	settle(tt, 4)

	trackY := r.canvasY + r.viewH - readerScrollbarTrackWidth/2
	clickX := r.canvasX + r.viewW*0.6
	tt.Press(ui.Point{X: clickX, Y: trackY}, 0)
	settle(tt, 2)
	if r.barDrag != barAxisH || r.scrollX <= 0 {
		t.Fatalf("horizontal track click failed: barDrag=%d scrollX=%v", r.barDrag, r.scrollX)
	}
	tt.Release(ui.Point{X: clickX, Y: trackY})
	settle(tt, 2)
}

func TestReaderScrollbarSplitPanesIndependent(t *testing.T) {
	r, _ := demoNative(t, 20)
	r.sideOpen = false
	r.setSplitType(splitVertical)
	tt := newV1Tester(t, r.view, 1200, 800)
	settle(tt, 8)

	p0, p1 := r.panes[0], r.panes[1]
	p0.scroll, p1.scroll = 0, 0
	r.moved()
	settle(tt, 3)

	// Drag secondary pane's vertical scrollbar.
	trackX := p1.canvasX + p1.viewW - readerScrollbarTrackWidth/2
	clickY := p1.canvasY + p1.viewH*0.5
	tt.Press(ui.Point{X: trackX, Y: clickY}, 0)
	settle(tt, 2)
	tt.Release(ui.Point{X: trackX, Y: clickY})
	settle(tt, 2)

	if r.activeView != 1 {
		t.Fatalf("expected secondary pane to activate, got activeView=%d", r.activeView)
	}
	if p1.scroll <= 0 {
		t.Fatalf("secondary pane did not scroll: %v", p1.scroll)
	}
	if p0.scroll != 0 {
		t.Fatalf("primary pane scrolled unexpectedly: %v", p0.scroll)
	}
}

func TestReaderScrollbarHoverActiveVisualAndCancel(t *testing.T) {
	r, _ := demoNative(t, 20)
	r.sideOpen = false
	tt := newV1Tester(t, r.view, 1100, 800)
	settle(tt, 8)

	v, _, hasV, _ := r.scrollbars(ui.Rect{X: r.canvasX, Y: r.canvasY, W: r.viewW, H: r.viewH}, readerScrollbarLayoutStyle())
	if !hasV {
		t.Fatal("expected vertical scrollbar")
	}
	thumbX := int(r.canvasX + r.viewW - readerScrollbarTrackWidth/2)
	start, length := v.Thumb()
	thumbY := int(start + length/2)

	restPix := tt.Image().RGBAAt(thumbX, thumbY)

	// Hovering over the thumb darkens it (on light canvas) and shows subtle track.
	tt.MoveTo(ui.Point{X: float32(thumbX), Y: float32(thumbY)})
	settle(tt, 2)
	hoverPix := tt.Image().RGBAAt(thumbX, thumbY)
	if hoverPix.R >= restPix.R-10 {
		t.Fatalf("hover thumb should be darker than resting thumb on light canvas: hover=%v rest=%v", hoverPix, restPix)
	}

	// Pressing the thumb darkens it further into active state.
	tt.Press(ui.Point{X: float32(thumbX), Y: float32(thumbY)}, 0)
	settle(tt, 2)
	activePix := tt.Image().RGBAAt(thumbX, thumbY)
	if activePix.R >= hoverPix.R-5 {
		t.Fatalf("active thumb should be darker than hovered thumb on light canvas: active=%v hover=%v", activePix, hoverPix)
	}

	// Canceling gesture clears drag state cleanly.
	r.cancelGesture()
	if r.barDrag != barAxisNone || r.barHover != barAxisNone {
		t.Fatalf("cancelGesture did not clear scrollbar state: drag=%d hover=%d", r.barDrag, r.barHover)
	}
}
