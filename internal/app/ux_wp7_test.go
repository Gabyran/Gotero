package app

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func TestWP7BilingualSegmentLabelsTooltipsAndExportButton(t *testing.T) {
	a := prefsTestApp(t)
	tab := biTestTab(t, a)
	tab.att = 42
	tt := newV1Tester(t, func() { a.biSegment(tab) }, 640, 140)
	settle(tt, 2)

	for _, want := range []string{"原版 PDF", "重排阅读", "双语对照", "导出双语 PDF"} {
		if !tt.HasText(want) {
			t.Fatalf("bilingual toolbar missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("导出 PDF") {
		t.Fatalf("old label 导出 PDF should be replaced with 导出双语 PDF: %v", tt.Texts())
	}

	cases := []struct {
		label string
		tip   string
	}{
		{"原版 PDF", "保留 PDF 原始固定排版"},
		{"重排阅读", "提取为单栏流式排版，便于连续阅读"},
		{"双语对照", "原文与译文逐段对照阅读"},
	}
	for _, tc := range cases {
		if err := tt.Hover(tc.label); err != nil {
			t.Fatalf("hover %q: %v", tc.label, err)
		}
		tt.Advance(900 * time.Millisecond)
		tt.Frame()
		if !tt.HasText(tc.tip) {
			t.Fatalf("hovering %q did not show tooltip %q: %v", tc.label, tc.tip, tt.Texts())
		}
	}
}

func TestWP7SelectToolButtonInAnnotationPill(t *testing.T) {
	a := prefsTestApp(t)
	tab := biTestTab(t, a)
	r := tab.r
	tt := newV1Tester(t, r.view, 1280, 800)
	settle(tt, 4)

	if _, ok := tt.Find("选字"); !ok {
		t.Fatalf("missing 选字 button in reader toolbar")
	}

	r.pickTool(toolHighlight, true)
	r.changed()
	settle(tt, 2)
	if r.tool != toolHighlight {
		t.Fatalf("tool = %d, want toolHighlight", r.tool)
	}

	if err := tt.Click("选字"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if r.tool != toolSelect || r.hand {
		t.Fatalf("clicking 选字 did not restore select mode: tool=%d hand=%v", r.tool, r.hand)
	}

	r.setHand(true)
	r.changed()
	settle(tt, 2)
	if err := tt.Click("选字"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if r.tool != toolSelect || r.hand {
		t.Fatalf("clicking 选字 should disable hand mode: tool=%d hand=%v", r.tool, r.hand)
	}

	info, ok := tt.AccessNamed("选字")
	if !ok || info.Description != "选字模式：选择文本或点击批注（Esc）" {
		t.Fatalf("选字 access tooltip = %+v (ok=%v)", info, ok)
	}
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.Frame()
	if err := tt.Hover("选字"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(900 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("选字模式：选择文本或点击批注（Esc）") {
		t.Fatalf("missing 选字 tooltip: %v", tt.Texts())
	}
}

func wp7TwoColumnAcademicPDF(t *testing.T) pdfapi.Document {
	t.Helper()
	var b strings.Builder
	b.WriteString("BT /F1 12 Tf\n")
	b.WriteString("1 0 0 1 60 740 Tm (Multi-Column Attention Study Spanning Title) Tj\n")
	b.WriteString("/F1 10 Tf\n")
	b.WriteString("1 0 0 1 55 712 Tm (Abstract: This document verifies NeoRead style column focus.) Tj\n")
	leftLines := []string{
		"Left column first line of academic",
		"Left column second line continues",
		"Left column third line discusses",
		"Left column fourth line evaluates",
		"Left column fifth line summarizes",
		"Left column sixth line concludes",
	}
	rightLines := []string{
		"Right column first line compares",
		"Right column second line reports",
		"Right column third line analyzes",
		"Right column fourth line validates",
		"Right column fifth line measures",
		"Right column sixth line finishes",
	}
	for i := range leftLines {
		y := 660.0 - float64(i)*16.0
		fmt.Fprintf(&b, "1 0 0 1 55 %.1f Tm (%s) Tj\n", y, leftLines[i])
		fmt.Fprintf(&b, "1 0 0 1 320 %.1f Tm (%s) Tj\n", y, rightLines[i])
	}
	b.WriteString("ET\n")
	return pdfDocWithText(t, 612, 792, b.String())
}

func wp7PageToWindow(r *nativeReader, page int, px, py float32) ui.Point {
	box := r.layout.Pages[page]
	dx, dy := r.layout.DisplayPoint(box, px, py)
	return ui.Point{
		X: r.canvasX + box.X - r.scrollX + dx,
		Y: r.canvasY + box.Y - r.scroll + dy,
	}
}

func wp7ColumnZoomOn(key, def string) string {
	if key == "reader.clickZoomColumn" {
		return "true"
	}
	return def
}

func TestClickingAColumnLeavesZoomAloneUnlessTurnedOn(t *testing.T) {
	a := testApp(t)
	r := newNativeReader(wp7TwoColumnAcademicPDF(t), nativeOptions{
		Key:         "WP7COL02",
		Title:       "TwoCol.pdf",
		Store:       reader.NewMemoryAnnotations(),
		HideSidebar: true,
		Pref:        a.st.Pref,
		PrefSet:     a.st.SetPref,
	})
	defer r.close()
	tt := newV1Tester(t, r.view, 1000, 800)
	settle(tt, 6)
	zoom := r.layout.Zoom
	blank := wp7PageToWindow(r, 0, 120, 155)

	tt.MoveTo(blank)
	settle(tt, 10)
	if r.colFocus.hoverOn {
		t.Fatal("column outline shows while click-to-zoom is off")
	}
	tt.ClickAt(blank)
	settle(tt, 4)
	if r.colFocus.active || r.layout.Zoom != zoom {
		t.Fatalf("a plain click zoomed the page from %.3f to %.3f", zoom, r.layout.Zoom)
	}

	a.set.pane = paneReader
	st := newV1Tester(t, a.settingsView, 760, 1400)
	st.Frame()
	if err := st.Click("点一下分栏就放大"); err != nil {
		t.Fatal(err)
	}
	st.Frame()
	tt.ClickAt(blank)
	settle(tt, 4)
	if !r.colFocus.active || r.layout.Zoom <= zoom {
		t.Fatalf("turning the switch on did not bring column zoom back: %+v", r.colFocus)
	}

	if err := st.Click("点一下分栏就放大"); err != nil {
		t.Fatal(err)
	}
	st.Frame()
	tt.ClickAt(wp7PageToWindow(r, 0, 40, 155))
	settle(tt, 4)
	if r.colFocus.active {
		t.Fatal("turning the switch off left the page stuck in column zoom")
	}
}

func TestWP7DualColumnClickToFocusAndNavigation(t *testing.T) {
	doc := wp7TwoColumnAcademicPDF(t)
	st := reader.NewMemoryAnnotations()
	r := newNativeReader(doc, nativeOptions{
		Key:         "WP7COL01",
		Title:       "TwoCol.pdf",
		Store:       st,
		HideSidebar: true,
		Pref:        wp7ColumnZoomOn,
	})
	defer r.close()

	tt := newV1Tester(t, r.view, 1000, 800)
	settle(tt, 6)

	origZoom, origFit, origFitMode := r.zoom, r.fit, r.fitMode
	if r.colFocus.active {
		t.Fatal("column focus should start inactive")
	}
	if tt.HasText("聚焦左栏 · Esc 还原") {
		t.Fatal("focus chip should be hidden before focusing")
	}

	tt.ClickAt(wp7PageToWindow(r, 0, 120, 155))
	settle(tt, 4)

	if !r.colFocus.active || r.colFocus.page != 0 || r.colFocus.colIdx != 0 {
		t.Fatalf("expected active focus on page 0 col 0, got %+v", r.colFocus)
	}
	if len(r.colFocus.cols) != 2 {
		t.Fatalf("expected 2 detected columns, got %+v", r.colFocus.cols)
	}
	if !tt.HasText("聚焦左栏 · Esc 还原") {
		t.Fatalf("focus chip missing after clicking left column: %v", tt.Texts())
	}

	box := r.layout.Pages[0]
	dr := r.layout.DisplayRect(box, r.colFocus.cols[0])
	if fill := dr.W() / r.viewW; fill < 0.76 || fill > 0.84 {
		t.Fatalf("focused column width ratio = %.3f, want ~0.80", fill)
	}
	colScreenCenterX := box.X - r.scrollX + (dr.X0+dr.X1)/2
	if math.Abs(float64(colScreenCenterX-r.viewW/2)) > 4 {
		t.Fatalf("focused column center X = %.1f, want ~%.1f", colScreenCenterX, r.viewW/2)
	}

	tt.Key(0, ui.KeyRight)
	settle(tt, 4)
	if !r.colFocus.active || r.colFocus.colIdx != 1 {
		t.Fatalf("KeyRight did not switch to col 1: %+v", r.colFocus)
	}
	if !tt.HasText("聚焦右栏 · Esc 还原") {
		t.Fatalf("focus chip did not update to right column: %v", tt.Texts())
	}
	box = r.layout.Pages[0]
	drR := r.layout.DisplayRect(box, r.colFocus.cols[1])
	colRScreenCenterX := box.X - r.scrollX + (drR.X0+drR.X1)/2
	if math.Abs(float64(colRScreenCenterX-r.viewW/2)) > 4 {
		t.Fatalf("focused right column center X = %.1f, want ~%.1f", colRScreenCenterX, r.viewW/2)
	}

	tt.Key(0, ui.KeyLeft)
	settle(tt, 4)
	if !r.colFocus.active || r.colFocus.colIdx != 0 {
		t.Fatalf("KeyLeft did not switch back to col 0: %+v", r.colFocus)
	}

	p0 := wp7PageToWindow(r, 0, 62, 134)
	p1 := wp7PageToWindow(r, 0, 210, 166)
	tt.Press(p0, 0)
	for _, f := range []float32{0.3, 0.6, 1.0} {
		tt.MoveTo(ui.Point{X: p0.X + (p1.X-p0.X)*f, Y: p0.Y + (p1.Y-p0.Y)*f})
	}
	tt.Release(p1)
	settle(tt, 3)
	if r.sel.Empty() || !strings.Contains(r.sel.Text, "Left column") || strings.Contains(r.sel.Text, "Right column") {
		t.Fatalf("selection while focused failed or leaked: %q", r.sel.Text)
	}
	if !r.colFocus.active || r.colFocus.colIdx != 0 {
		t.Fatalf("drag selection unexpectedly exited column focus: %+v", r.colFocus)
	}

	tt.ClickAt(wp7PageToWindow(r, 0, 110, 155))
	settle(tt, 3)
	if !r.sel.Empty() {
		t.Fatalf("click inside focused column did not clear selection: %q", r.sel.Text)
	}
	if !r.colFocus.active || r.colFocus.colIdx != 0 {
		t.Fatalf("click inside same column exited focus: %+v", r.colFocus)
	}

	tt.ClickAt(wp7PageToWindow(r, 0, 40, 155))
	settle(tt, 4)
	if r.colFocus.active {
		t.Fatalf("clicking outer page margin should exit focus: %+v", r.colFocus)
	}
	if r.fit != origFit || r.fitMode != origFitMode || math.Abs(float64(r.zoom-origZoom)) > 0.01 {
		t.Fatalf("zoom/fit not restored: got (%v,%v,%q) want (%v,%v,%q)", r.zoom, r.fit, r.fitMode, origZoom, origFit, origFitMode)
	}
	if tt.HasText("聚焦左栏 · Esc 还原") {
		t.Fatal("focus chip should hide after exiting focus")
	}

	tt.ClickAt(wp7PageToWindow(r, 0, 380, 155))
	settle(tt, 4)
	if !r.colFocus.active || r.colFocus.colIdx != 1 {
		t.Fatalf("expected focus on col 1, got %+v", r.colFocus)
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt, 4)
	if r.colFocus.active {
		t.Fatal("Esc did not exit column focus")
	}
	if r.fit != origFit || r.fitMode != origFitMode || math.Abs(float64(r.zoom-origZoom)) > 0.01 {
		t.Fatalf("Esc did not restore zoom/fit: got (%v,%v,%q) want (%v,%v,%q)", r.zoom, r.fit, r.fitMode, origZoom, origFit, origFitMode)
	}

	tt.ClickAt(wp7PageToWindow(r, 0, 120, 155))
	settle(tt, 4)
	if !r.colFocus.active || r.colFocus.colIdx != 0 {
		t.Fatalf("expected focus on col 0, got %+v", r.colFocus)
	}
	if err := tt.Click("聚焦左栏 · Esc 还原"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if r.colFocus.active {
		t.Fatal("clicking focus chip did not exit column focus")
	}
	if r.fit != origFit || r.fitMode != origFitMode || math.Abs(float64(r.zoom-origZoom)) > 0.01 {
		t.Fatalf("chip click did not restore zoom/fit: got (%v,%v,%q) want (%v,%v,%q)", r.zoom, r.fit, r.fitMode, origZoom, origFit, origFitMode)
	}
}

func TestWP7DualColumnClickGuardsSingleColumnAndAnnotations(t *testing.T) {
	t.Run("single column page never triggers column focus", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("BT /F1 11 Tf\n")
		for i := 0; i < 6; i++ {
			fmt.Fprintf(&b, "1 0 0 1 60 %.1f Tm (Single column line of text spanning across the whole page width.) Tj\n", 700.0-float64(i)*16.0)
		}
		b.WriteString("ET\n")
		doc := pdfDocWithText(t, 612, 792, b.String())
		r := newNativeReader(doc, nativeOptions{
			Key:         "WP7ONE01",
			Title:       "OneCol.pdf",
			Store:       reader.NewMemoryAnnotations(),
			HideSidebar: true,
			Pref:        wp7ColumnZoomOn,
		})
		defer r.close()
		tt := newV1Tester(t, r.view, 1000, 800)
		settle(tt, 4)

		tt.ClickAt(wp7PageToWindow(r, 0, 150, 110))
		settle(tt, 3)
		if r.colFocus.active {
			t.Fatalf("single column click should not activate column focus: %+v", r.colFocus)
		}
	})

	t.Run("clicking annotation does not trigger column focus", func(t *testing.T) {
		doc := wp7TwoColumnAcademicPDF(t)
		st := reader.NewMemoryAnnotations()
		r := newNativeReader(doc, nativeOptions{
			Key:         "WP7ANN01",
			Title:       "TwoColAnnot.pdf",
			Store:       st,
			HideSidebar: true,
			Pref:        wp7ColumnZoomOn,
		})
		defer r.close()

		hlRect := pdfapi.Rect{X0: 60, Y0: 145, X1: 200, Y1: 162}
		addPageAnnot(t, r, "WP7HL001", 0, []pdfapi.Rect{hlRect})

		tt := newV1Tester(t, r.view, 1000, 800)
		settle(tt, 4)

		tt.ClickAt(wp7PageToWindow(r, 0, 120, 154))
		settle(tt, 3)
		if r.colFocus.active {
			t.Fatalf("clicking highlight annotation should not activate column focus: %+v", r.colFocus)
		}
		if r.annotPopupKey == "" {
			t.Fatal("clicking highlight annotation should select/open annotation popup")
		}
	})
}
