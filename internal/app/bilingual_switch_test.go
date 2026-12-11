package app

import (
	"bytes"
	"context"
	"testing"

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
