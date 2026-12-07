package app

import (
	"context"
	"fmt"
	"image"
	"strings"
	"testing"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

func searchOverlayPixels(img *image.RGBA) int {
	if img == nil {
		return 0
	}
	n := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.R > 240 && c.G > 200 && c.B < 210 && c.B > 60 {
				n++
			}
		}
	}
	return n
}

func TestReaderFindOptionsChangeHits(t *testing.T) {
	r, _ := demoNative(t, 4)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 10)
	if err := tt.Click("页内查找"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	for _, want := range []string{"全部高亮", "区分大小写", "整词", "完成"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
	r.query = "the"
	r.runSearch()
	r.changed()
	settle(tt, 2)
	plain := len(r.hits)
	if plain == 0 {
		t.Fatal("no hits for the demo text")
	}
	wantCount := fmt.Sprintf("第 1 处，共 %d 处", plain)
	if !tt.HasText(wantCount) {
		t.Fatalf("missing hit counter %q in %v", wantCount, tt.Texts())
	}
	if err := tt.Click("整词"); err != nil {
		t.Fatalf("checkbox: %v", err)
	}
	settle(tt, 2)
	if !r.wholeWords || len(r.hits) >= plain {
		t.Fatalf("whole words kept %d of %d hits", len(r.hits), plain)
	}
	whole := len(r.hits)
	r.query = "THE"
	r.runSearch()
	r.changed()
	settle(tt, 2)
	if len(r.hits) == 0 {
		t.Fatal("a case insensitive search found nothing")
	}
	if err := tt.Click("区分大小写"); err != nil {
		t.Fatalf("checkbox: %v", err)
	}
	settle(tt, 2)
	if !r.matchCase || len(r.hits) != 0 {
		t.Fatalf("case sensitive search found %d hits of THE", len(r.hits))
	}
	if !tt.HasText("没找到") {
		t.Fatalf("missing not-found label in %v", tt.Texts())
	}
	if err := tt.Click("区分大小写"); err != nil {
		t.Fatalf("checkbox: %v", err)
	}
	settle(tt, 2)
	if r.matchCase || len(r.hits) == 0 {
		t.Fatalf("case insensitive search found %d hits of THE", len(r.hits))
	}
	if whole == 0 || whole >= plain {
		t.Fatalf("whole word count %d of %d", whole, plain)
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if r.isFindOpen() {
		t.Fatal("find bar stayed open after clicking 完成")
	}
}

func hitViewportRect(r *nativeReader, h nreader.Hit) ui.Rect {
	rr := h.Rects[0]
	for _, next := range h.Rects[1:] {
		rr = rr.Union(next)
	}
	box := r.layout.Pages[h.Page]
	dr := r.layout.DisplayRect(box, rr)
	return ui.Rect{
		X: box.X + dr.X0 - r.scrollX,
		Y: box.Y + dr.Y0 - r.scroll,
		W: dr.W(),
		H: dr.H(),
	}
}

func assertHitVisible(t *testing.T, r *nativeReader, h nreader.Hit) ui.Rect {
	t.Helper()
	hr := hitViewportRect(r, h)
	if hr.Y < 0 || hr.Y+hr.H > r.viewH {
		t.Fatalf("hit on page %d is vertically off-screen: rectY=[%.1f, %.1f], viewH=%.1f, scroll=%.1f",
			h.Page, hr.Y, hr.Y+hr.H, r.viewH, r.scroll)
	}
	if hr.X < 0 || hr.X+hr.W > r.viewW {
		t.Fatalf("hit on page %d is horizontally off-screen: rectX=[%.1f, %.1f], viewW=%.1f, scrollX=%.1f",
			h.Page, hr.X, hr.X+hr.W, r.viewW, r.scrollX)
	}
	return hr
}

func TestReaderFindStepHitScrollsToOffscreenMatchOnSamePage(t *testing.T) {
	r, _ := demoNative(t, 4)
	tt := newV1Tester(t, r.view, 1000, 520)
	settle(tt, 10)

	r.fit = false
	r.zoom = 1.35
	r.relayout(r.viewW)
	r.changed()
	settle(tt, 4)

	if err := tt.Click("页内查找"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)

	r.highlightAll = false
	r.query = "the"
	r.runSearch()
	r.changed()
	settle(tt, 4)

	// Find two hits on the same page where the second hit is well below the first viewport.
	page := r.hits[0].Page
	firstIdx := 0
	var lowIdx = -1
	pageBox := r.layout.Pages[page]
	pageTopScroll := r.layout.ScrollForPage(page, r.viewH)
	for i, h := range r.hits {
		if h.Page != page || len(h.Rects) == 0 {
			continue
		}
		dr := r.layout.DisplayRect(pageBox, h.Rects[0])
		screenYAtTop := pageBox.Y + dr.Y0 - pageTopScroll
		if screenYAtTop > r.viewH+40 {
			lowIdx = i
			break
		}
	}
	if lowIdx <= firstIdx {
		t.Fatalf("setup failed: did not find an off-screen same-page hit on page %d (viewH=%.1f, pageH=%.1f, hits=%d)",
			page, r.viewH, pageBox.H, len(r.hits))
	}

	// Start from the top of the page.
	r.scroll = pageTopScroll
	r.clampScroll()
	settle(tt, 2)

	// Click "下一个" until we land on lowIdx.
	for r.hitIdx != lowIdx {
		if err := tt.Click("下一个"); err != nil {
			t.Fatalf("click 下一个: %v", err)
		}
		settle(tt, 2)
	}

	if r.scroll <= pageTopScroll+40 {
		t.Fatalf("view did not scroll down to same-page hit %d: scroll=%.1f, pageTop=%.1f",
			lowIdx, r.scroll, pageTopScroll)
	}
	hr := assertHitVisible(t, r, r.hits[lowIdx])
	centerY := hr.Y + hr.H/2
	if absDiff(centerY, r.viewH/2) > 40 {
		t.Fatalf("hit not centered vertically: centerY=%.1f, want near %.1f", centerY, r.viewH/2)
	}
	if px := searchOverlayPixels(tt.Image()); px == 0 {
		t.Fatal("active search highlight pixels not visible in rendered viewport")
	}

	// Navigating back in reader history should return toward the previous position.
	if !r.canNavigateBack() {
		t.Fatal("same-page search jump did not record back history")
	}

	// Click "上一个" back to the first hit; viewport should scroll back up.
	scrollAtLow := r.scroll
	for r.hitIdx != firstIdx {
		if err := tt.Click("上一个"); err != nil {
			t.Fatalf("click 上一个: %v", err)
		}
		settle(tt, 2)
	}
	if r.scroll >= scrollAtLow-40 {
		t.Fatalf("view did not scroll back up to earlier hit: scroll=%.1f, prev=%.1f", r.scroll, scrollAtLow)
	}
	assertHitVisible(t, r, r.hits[firstIdx])
}

func TestReaderFindCrossPageScrollsToLowerHalfMatch(t *testing.T) {
	r, _ := demoNative(t, 5)
	tt := newV1Tester(t, r.view, 1000, 500)
	settle(tt, 10)

	r.fit = false
	r.zoom = 1.4
	r.relayout(r.viewW)
	r.changed()
	settle(tt, 4)

	r.query = "the"
	r.runSearch()
	r.changed()
	settle(tt, 2)

	// Pick a hit on page 2 that sits below the top viewport of page 2.
	targetIdx := -1
	box2 := r.layout.Pages[2]
	top2 := r.layout.ScrollForPage(2, r.viewH)
	for i, h := range r.hits {
		if h.Page != 2 || len(h.Rects) == 0 {
			continue
		}
		dr := r.layout.DisplayRect(box2, h.Rects[0])
		if box2.Y+dr.Y0-top2 > r.viewH+40 {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		t.Fatalf("setup failed: no lower-half hit on page 2")
	}

	r.jumpTo(0)
	r.hitIdx = targetIdx - 1
	r.stepHit(1)
	r.changed()
	settle(tt, 2)

	if r.hitIdx != targetIdx {
		t.Fatalf("hitIdx = %d, want %d", r.hitIdx, targetIdx)
	}
	if r.scroll <= top2+40 {
		t.Fatalf("cross-page hit stayed near page top: scroll=%.1f, pageTop=%.1f", r.scroll, top2)
	}
	hr := assertHitVisible(t, r, r.hits[targetIdx])
	if absDiff(hr.Y+hr.H/2, r.viewH/2) > 40 {
		t.Fatalf("cross-page hit not centered: centerY=%.1f, viewH/2=%.1f", hr.Y+hr.H/2, r.viewH/2)
	}
}

func TestReaderFindScrollsHorizontallyWhenZoomedOrHorizontalMode(t *testing.T) {
	r, _ := demoNative(t, 4)
	tt := newV1Tester(t, r.view, 700, 500)
	settle(tt, 10)

	// Zoom in so page is much wider than viewport.
	r.fit = false
	r.zoom = 2.4
	r.relayout(r.viewW)
	r.changed()
	settle(tt, 4)
	if r.layout.TotalW <= r.viewW+200 {
		t.Fatalf("setup failed: TotalW=%.1f not wider than viewW=%.1f", r.layout.TotalW, r.viewW)
	}

	r.query = "the"
	r.runSearch()
	r.changed()
	settle(tt, 2)

	// Find a hit near the right edge of page 0 that would be horizontally off-screen at scrollX=0.
	rightIdx := -1
	box0 := r.layout.Pages[0]
	for i, h := range r.hits {
		if h.Page != 0 || len(h.Rects) == 0 {
			continue
		}
		dr := r.layout.DisplayRect(box0, h.Rects[0])
		if box0.X+dr.X1 > r.viewW+40 {
			rightIdx = i
			break
		}
	}
	if rightIdx < 0 {
		t.Fatal("setup failed: no hit near right edge of zoomed page")
	}

	r.scrollX = 0
	r.hitIdx = rightIdx - 1
	r.stepHit(1)
	settle(tt, 2)

	if r.scrollX <= 0 {
		t.Fatalf("scrollX did not advance for right-edge hit: scrollX=%.1f", r.scrollX)
	}
	assertHitVisible(t, r, r.hits[rightIdx])

	// Also verify rotated (90°) and horizontal scroll mode.
	r.rotate = 90
	r.relayout(r.viewW)
	r.changed()
	settle(tt, 2)
	r.scroll = 0
	r.scrollX = 0
	r.hitIdx = rightIdx - 1
	r.stepHit(1)
	r.moved()
	settle(tt, 2)
	assertHitVisible(t, r, r.hits[rightIdx])

	r.rotate = 0
	r.setScroll(nreader.ScrollHorizontal)
	r.changed()
	settle(tt, 2)
	r.scroll = 0
	r.scrollX = 0
	r.hitIdx = rightIdx - 1
	r.stepHit(1)
	r.moved()
	settle(tt, 2)
	assertHitVisible(t, r, r.hits[rightIdx])
}

func TestReaderFindRunSearchAndEdgeHits(t *testing.T) {
	r, _ := demoNative(t, 4)
	tt := newV1Tester(t, r.view, 900, 480)
	settle(tt, 10)

	r.fit = false
	r.zoom = 1.5
	r.relayout(r.viewW)
	r.changed()
	settle(tt, 4)

	// Extract a unique multi-word phrase from the bottom lines of page 2 so runSearch()
	// itself lands directly on a lower-half hit as hit[0].
	pt, err := r.tl.Page(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(pt.Text), "\n")
	phrase := ""
	for i := len(lines) - 1; i >= len(lines)/2; i-- {
		words := strings.Fields(lines[i])
		if len(words) >= 5 {
			phrase = strings.Join(words[:5], " ")
			break
		}
	}
	if phrase == "" {
		t.Fatal("setup failed: could not extract lower-half phrase")
	}

	r.jumpTo(0)
	r.query = phrase
	r.runSearch()
	r.changed()
	settle(tt, 2)
	if len(r.hits) == 0 {
		t.Fatalf("runSearch(%q) found no hits", phrase)
	}
	topHitPage := r.layout.ScrollForPage(r.hits[0].Page, r.viewH)
	if r.scroll <= topHitPage+40 {
		t.Fatalf("runSearch did not scroll to lower-half first hit: scroll=%.1f, pageTop=%.1f", r.scroll, topHitPage)
	}
	assertHitVisible(t, r, r.hits[0])

	// Empty Rects falls back to page jump without panicking.
	r.jumpTo(0)
	r.jumpToHit(nreader.Hit{Page: 2})
	if absDiff(r.scroll, r.layout.ScrollForPage(2, r.viewH)) > 0.5 {
		t.Fatalf("empty-rects fallback scroll=%.1f, want %.1f", r.scroll, r.layout.ScrollForPage(2, r.viewH))
	}

	// Multi-line hit wider than viewport when zoomed in centers the first rect horizontally.
	r.zoom = 2.6
	r.relayout(r.viewW)
	r.changed()
	settle(tt, 2)
	wrapped := nreader.Hit{
		Page: 1,
		Rects: []pdfapi.Rect{
			{X0: 460, Y0: 500, X1: 540, Y1: 514},
			{X0: 72, Y0: 516, X1: 180, Y1: 530},
		},
	}
	r.scroll = 0
	r.scrollX = 0
	r.jumpToHit(wrapped)
	box1 := r.layout.Pages[1]
	firstDR := r.layout.DisplayRect(box1, wrapped.Rects[0])
	firstX := box1.X + firstDR.X0 - r.scrollX
	firstY := box1.Y + firstDR.Y0 - r.scroll
	if firstX < 0 || firstX+firstDR.W() > r.viewW {
		t.Fatalf("wrapped hit start horizontally off-screen: [%.1f, %.1f] vs viewW=%.1f", firstX, firstX+firstDR.W(), r.viewW)
	}
	if firstY < 0 || firstY+firstDR.H() > r.viewH {
		t.Fatalf("wrapped hit start vertically off-screen: [%.1f, %.1f] vs viewH=%.1f", firstY, firstY+firstDR.H(), r.viewH)
	}
}
