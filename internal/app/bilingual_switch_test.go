package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"gotero/internal/pdf/pdfengine"
)

func biRootTestApp(t *testing.T) (*App, int64) {
	t.Helper()
	a, ids := tabsApp(t, 1)
	biFakeTranslator(t)
	data := buildSpanishPDF(t, biTestLines)
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		doc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		return newNativeReader(doc, nativeOptions{
			Key:          tab.key,
			Title:        tab.title,
			Store:        a.st,
			ViewState:    a.st,
			LibraryID:    1,
			LibraryType:  "user",
			ToolbarExtra: func() { a.biSegment(tab) },
		}), nil
	}
	return a, ids[0]
}

func TestBilingualRootViewModeSwitchingRoundTrip(t *testing.T) {
	a, attID := biRootTestApp(t)
	tt := newV1Tester(t, a.rootView, 1240, 860)

	a.openTab(attID)
	wp3bSettle(tt, 6)
	tab := a.tabs().cur
	if tab == nil || tab.r == nil {
		t.Fatal("expected active PDF tab")
	}
	if _, ok := tt.Find("阅读区"); !ok {
		t.Fatalf("expected native PDF canvas initially: %q", tt.Texts())
	}

	if err := tt.Click("重排阅读"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "reflow mode from rootView", func() bool {
		_, hasBody := tt.Find("正文")
		_, hasPDF := tt.Find("阅读区")
		return hasBody && !hasPDF && tt.HasText("Attention and Translation")
	})
	d := tab.bi
	if d == nil || d.mode != biModeRead || d.flow == nil || d.flow.layout == nil {
		t.Fatalf("unexpected state in read mode: bi=%v", d)
	}
	flowListEl := d.flow.listEl

	if err := tt.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "dual mode keeps original and renders translations", func() bool {
		return tt.HasText("Attention and Translation") &&
			tt.HasText("译文：The") &&
			tt.HasText("译文：We") &&
			tt.HasText("译文：Experiments")
	})
	if d.flow.layout == nil || d.flow.builtBlocks == 0 {
		t.Fatalf("dual mode lost layout: layout=%v builtBlocks=%d", d.flow.layout, d.flow.builtBlocks)
	}
	if d.flow.listEl != flowListEl {
		t.Fatal("switching read -> dual unnecessarily remounted flow ScrollView")
	}

	if err := tt.Click("重排阅读"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "return to read mode keeps original text", func() bool {
		return tt.HasText("Attention and Translation") && !tt.HasText("译文：The")
	})
	if d.flow.layout == nil || d.flow.builtBlocks == 0 {
		t.Fatalf("read mode lost layout: layout=%v builtBlocks=%d", d.flow.layout, d.flow.builtBlocks)
	}
	if d.flow.listEl != flowListEl {
		t.Fatal("switching dual -> read unnecessarily remounted flow ScrollView")
	}

	if err := tt.Click("原版 PDF"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "return to native PDF from read mode", func() bool {
		_, hasPDF := tt.Find("阅读区")
		_, hasBody := tt.Find("正文")
		return d.mode == biModePDF && hasPDF && !hasBody
	})

	if err := tt.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "direct PDF -> dual mode", func() bool {
		return tt.HasText("Attention and Translation") && tt.HasText("译文：The")
	})

	if err := tt.Click("原版 PDF"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "return to native PDF from dual mode", func() bool {
		_, hasPDF := tt.Find("阅读区")
		_, hasBody := tt.Find("正文")
		return d.mode == biModePDF && hasPDF && !hasBody
	})
}

func TestBilingualPopoutReadDualKeepsFlowMounted(t *testing.T) {
	a, attID := biRootTestApp(t)
	installFakePopoutFactory(a)
	ttMain := newV1Tester(t, a.rootView, 1240, 860)

	a.openTab(attID)
	wp3bSettle(ttMain, 6)
	tab := a.tabs().cur
	a.popoutTab(tab)
	wp3bSettle(ttMain, 4)

	pw := a.tabs().popouts[attID]
	if pw == nil {
		t.Fatal("expected popout window")
	}
	ttPop := newV1Tester(t, func() { a.popoutView(pw) }, 1100, 820)
	wp3bSettle(ttPop, 4)

	if err := ttPop.Click("重排阅读"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, ttPop, "popout reflow mode", func() bool {
		return ttPop.HasText("Attention and Translation")
	})
	d := pw.tab.bi
	flowListEl := d.flow.listEl

	if err := ttPop.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, ttPop, "popout dual mode", func() bool {
		return ttPop.HasText("Attention and Translation") && ttPop.HasText("译文：The")
	})
	if d.flow.layout == nil || d.flow.builtBlocks == 0 {
		t.Fatalf("popout dual mode lost layout: layout=%v builtBlocks=%d", d.flow.layout, d.flow.builtBlocks)
	}
	if d.flow.listEl != flowListEl {
		t.Fatal("popout switching read -> dual unnecessarily remounted flow ScrollView")
	}

	if err := ttPop.Click("原版 PDF"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, ttPop, "popout return to native PDF", func() bool {
		_, hasPDF := ttPop.Find("阅读区")
		_, hasBody := ttPop.Find("正文")
		return d.mode == biModePDF && hasPDF && !hasBody
	})
}

func TestFlowPageModeAndReplaceReflowDocKeepBodyRendered(t *testing.T) {
	a := prefsTestApp(t)
	tab := biTestTab(t, a)
	d := a.biDocFor(tab)
	tt := newV1Tester(t, d.view, 1000, 900)

	d.setMode(biModeRead)
	biWait(t, a, tt, "flow ready", func() bool {
		return d.flow != nil && d.flow.layout != nil && tt.HasText("Attention and Translation")
	})

	d.flow.changeAppearance(func() {
		d.flow.pageMode = 1
	})
	settle(tt, 3)
	if d.flow.layout == nil || !tt.HasText("Attention and Translation") {
		t.Fatalf("pageMode change blanked body: layout=%v texts=%q", d.flow.layout, tt.Texts())
	}

	d.flow.replaceReflowDoc(d.flowDoc, 0)
	settle(tt, 3)
	if d.flow.layout == nil || !tt.HasText("Attention and Translation") {
		t.Fatalf("replaceReflowDoc blanked body: layout=%v texts=%q", d.flow.layout, tt.Texts())
	}
}

func TestBilingualModeSwitchAnimatesSmoothly(t *testing.T) {
	a, attID := biRootTestApp(t)
	tt := newV1Tester(t, a.rootView, 1240, 860)

	a.openTab(attID)
	wp3bSettle(tt, 10)
	settlePreviewAnimations(tt)
	tab := a.tabs().cur
	if tab == nil || tab.r == nil {
		t.Fatal("expected active PDF tab")
	}

	frameHash := func() [sha256.Size]byte {
		img := tt.Image()
		if img == nil {
			t.Fatal("nil tester image")
		}
		return sha256.Sum256(img.Pix)
	}

	checkAnimatedSwitch := func(label string, clickTarget string) {
		t.Helper()
		settlePreviewAnimations(tt)
		before := frameHash()
		if err := tt.Click(clickTarget); err != nil {
			t.Fatalf("%s click %q: %v", label, clickTarget, err)
		}
		if tab.bi != nil && tab.bi.mode != biModePDF {
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				tab.bi.mu.Lock()
				ready := tab.bi.ready || tab.bi.failed != ""
				tab.bi.mu.Unlock()
				if ready {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			drainV1UI(a)
		}
		tt.Frame()
		if !tt.Animating() {
			t.Fatalf("%s: expected active transition animation immediately after switching", label)
		}
		tt.Advance(60 * time.Millisecond)
		drainV1UI(a)
		mid := frameHash()
		if mid == before {
			t.Fatalf("%s: mid-transition frame identical to before frame", label)
		}
		for i := 0; i < 45 && tt.Animating(); i++ {
			tt.Advance(25 * time.Millisecond)
			drainV1UI(a)
		}
		if tt.Animating() {
			t.Fatalf("%s: transition did not settle within 1.2s", label)
		}
		after := frameHash()
		if mid == after {
			t.Fatalf("%s: mid-transition frame identical to final settled frame (no smooth interpolation)", label)
		}
	}

	checkAnimatedSwitch("pdf->read", "重排阅读")
	checkAnimatedSwitch("read->dual", "双语对照")
	checkAnimatedSwitch("dual->read", "重排阅读")
	checkAnimatedSwitch("read->pdf", "原版 PDF")
}

func TestBilingualZoomTransitionNoFlashAndSteadyToolbar(t *testing.T) {
	a, attID := biRootTestApp(t)
	tt := newV1Tester(t, a.rootView, 1240, 860)

	a.openTab(attID)
	wp3bSettle(tt, 10)
	settlePreviewAnimations(tt)
	tab := a.tabs().cur
	if tab == nil || tab.r == nil {
		t.Fatal("expected active PDF tab")
	}

	regionLuma := func(x0, y0, x1, y1 int) float64 {
		img := tt.Image()
		if img == nil {
			t.Fatal("nil image")
		}
		var sum float64
		var cnt int
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				off := img.PixOffset(x, y)
				r, g, b := float64(img.Pix[off]), float64(img.Pix[off+1]), float64(img.Pix[off+2])
				sum += 0.299*r + 0.587*g + 0.114*b
				cnt++
			}
		}
		return sum / float64(max(cnt, 1))
	}

	regionHash := func(x0, y0, x1, y1 int) [sha256.Size]byte {
		img := tt.Image()
		if img == nil {
			t.Fatal("nil image")
		}
		h := sha256.New()
		for y := y0; y < y1; y++ {
			start := img.PixOffset(x0, y)
			end := img.PixOffset(x1, y)
			_, _ = h.Write(img.Pix[start:end])
		}
		var out [sha256.Size]byte
		copy(out[:], h.Sum(nil))
		return out
	}

	checkZoomSwitch := func(label, target string) {
		t.Helper()
		settlePreviewAnimations(tt)
		beforeBodyLuma := regionLuma(220, 100, 1020, 740)
		beforeDivLuma := regionLuma(40, 79, 1200, 81)

		if err := tt.Click(target); err != nil {
			t.Fatalf("%s click %q: %v", label, target, err)
		}
		if tab.bi != nil && tab.bi.mode != biModePDF {
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				tab.bi.mu.Lock()
				ready := tab.bi.ready || tab.bi.failed != ""
				tab.bi.mu.Unlock()
				if ready {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			drainV1UI(a)
		}

		seen := map[[sha256.Size]byte]bool{}
		var midLumas []float64
		var divLumas []float64
		for step := 0; step < 12; step++ {
			tt.Advance(30 * time.Millisecond)
			drainV1UI(a)
			seen[regionHash(220, 100, 1020, 740)] = true
			midLumas = append(midLumas, regionLuma(220, 100, 1020, 740))
			divLumas = append(divLumas, regionLuma(40, 79, 1200, 81))
		}
		for i := 0; i < 40 && tt.Animating(); i++ {
			tt.Advance(25 * time.Millisecond)
			drainV1UI(a)
		}
		if tt.Animating() {
			t.Fatalf("%s: transition did not settle", label)
		}
		afterBodyLuma := regionLuma(220, 100, 1020, 740)
		afterDivLuma := regionLuma(40, 79, 1200, 81)

		if len(seen) < 8 {
			t.Fatalf("%s: expected >=8 distinct body frames during smooth zoom, got %d", label, len(seen))
		}
		hi := max(beforeBodyLuma, afterBodyLuma) + 0.9
		lo := min(beforeBodyLuma, afterBodyLuma) - 0.9
		for i, l := range midLumas {
			if l > hi || l < lo {
				t.Fatalf("%s: frame %d body luminance %.2f flashed outside [%.2f, %.2f] (before=%.2f after=%.2f)",
					label, i+1, l, lo, hi, beforeBodyLuma, afterBodyLuma)
			}
		}
		divHi := max(beforeDivLuma, afterDivLuma) + 1.0
		divLo := min(beforeDivLuma, afterDivLuma) - 1.0
		for i, l := range divLumas {
			if l > divHi || l < divLo {
				t.Fatalf("%s: frame %d toolbar divider luminance %.2f flickered outside [%.2f, %.2f]",
					label, i+1, l, divLo, divHi)
			}
		}
	}

	checkZoomSwitch("pdf->read", "重排阅读")
	checkZoomSwitch("read->pdf", "原版 PDF")
}
