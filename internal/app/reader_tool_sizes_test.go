package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

type wp3bThemePrefs map[string]string

func (p wp3bThemePrefs) get(k, def string) string {
	if v, ok := p[k]; ok {
		return v
	}
	return def
}

func (p wp3bThemePrefs) set(k, v string) error {
	p[k] = v
	return nil
}

func inkStoredWidth(t *testing.T, r *nativeReader, key string) float32 {
	t.Helper()
	a, ok := r.annotationByKey(key)
	if !ok {
		t.Fatalf("ink %s missing", key)
	}
	var ip nreader.InkPosition
	if err := json.Unmarshal([]byte(a.Position), &ip); err != nil {
		t.Fatal(err)
	}
	return float32(ip.Width)
}

func redPixels(img *image.RGBA, x0, y0, w, h int) int {
	n := 0
	b := img.Bounds()
	for y := max(b.Min.Y, y0); y < min(b.Max.Y, y0+h); y++ {
		for x := max(b.Min.X, x0); x < min(b.Max.X, x0+w); x++ {
			c := img.RGBAAt(x, y)
			if c.R > 200 && c.G < 170 && c.B < 170 {
				n++
			}
		}
	}
	return n
}

func redInkCoverage(img *image.RGBA, x0, y0, w, h int) int {
	total := 0
	b := img.Bounds()
	for y := max(b.Min.Y, y0); y < min(b.Max.Y, y0+h); y++ {
		for x := max(b.Min.X, x0); x < min(b.Max.X, x0+w); x++ {
			c := img.RGBAAt(x, y)
			if diff := int(c.R) - int(c.G); diff > 4 && int(c.R)-int(c.B) > 4 {
				total += diff
			}
		}
	}
	return total
}

func sizeTestReader(t *testing.T, prefs wp3bThemePrefs) (*nativeReader, *ui.Tester, *reader.MemoryAnnotations) {
	t.Helper()
	doc, err := pdfapi.Demo{Pages: 2, Title: "sizes"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	st := reader.NewMemoryAnnotations()
	opts := nativeOptions{
		Key:         "ATT00001",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
		ThemePref:   prefs.get,
		ThemeSet:    prefs.set,
	}
	setOptField(&opts, "Title", "sizes.pdf")
	r := wp3bNewReader(t, doc, opts)
	t.Cleanup(r.close)
	viewFn := func() {
		ui.Box().Style(s.Width(600), s.Height(400)).Children(func() {
			r.toolSizeOverlay()
		})
	}
	if wp3aActive() {
		viewFn = r.view
	}
	tt := newV1Tester(t, viewFn, 1240, 900)
	wp3bSettle(tt, 6)
	return r, tt, st
}

func TestInkWidthChangesDrawnStroke(t *testing.T) {
	prefs := wp3bThemePrefs{prefInkSize: "0.2"}
	r, tt, _ := sizeTestReader(t, prefs)
	r.pen = "#ff6666"
	r.tool = toolInk
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	x0 := pane.canvasX + box.X - pane.scrollX + 160
	y0 := pane.canvasY + box.Y - pane.scroll + 180
	dragInk := func(y float32) string {
		r.tool = toolInk
		tt.Press(ui.Point{X: x0, Y: y}, 0)
		for _, dx := range []float32{20, 40, 60, 80, 100, 120} {
			tt.MoveTo(ui.Point{X: x0 + dx, Y: y})
		}
		tt.Release(ui.Point{X: x0 + 120, Y: y})
		wp3bSettle(tt, 4)
		return r.active
	}
	thinKey := dragInk(y0)
	r.tool = toolSelect
	r.selectSingleAnnot("")
	r.wp3bBump()
	wp3bSettle(tt, 8)
	if got := inkStoredWidth(t, r, thinKey); got != 0.2 {
		t.Fatalf("thin stored width = %v, want 0.2", got)
	}
	thin := redInkCoverage(tt.Image(), int(x0)-10, int(y0)-20, 150, 40)
	if thin == 0 {
		t.Fatalf("thin stroke drew nothing")
	}
	r.setInkSize(1)
	thickKey := dragInk(y0 + 200)
	r.tool = toolSelect
	r.selectSingleAnnot("")
	r.wp3bBump()
	wp3bSettle(tt, 8)
	if got := inkStoredWidth(t, r, thickKey); got != 1 {
		t.Fatalf("thick stored width = %v, want 1", got)
	}
	thick := redInkCoverage(tt.Image(), int(x0)-10, int(y0)+180, 150, 40)
	if thick*2 <= thin*5 {
		t.Fatalf("thick stroke coverage %d, thin %d", thick, thin)
	}
}

func TestInkWidthDefaultAndRangeClampedToZeroOne(t *testing.T) {
	prefs := wp3bThemePrefs{}
	r, tt, _ := sizeTestReader(t, prefs)
	if got := r.inkWidthDefault(); got != 0.5 {
		t.Fatalf("default ink width = %v, want 0.5", got)
	}
	r.tool = toolInk
	r.wp3bBump()
	wp3bSettle(tt, 4)
	tg, ok := r.toolSizeTarget()
	if !ok {
		t.Fatal("toolSizeTarget missing for toolInk")
	}
	if tg.lo != 0.1 || tg.hi != 1 || tg.step != 0.1 || tg.value != 0.5 {
		t.Fatalf("ink slider target = {lo:%v hi:%v step:%v value:%v}, want {0.1 1 0.1 0.5}", tg.lo, tg.hi, tg.step, tg.value)
	}
	if !tt.HasText("0.5") {
		t.Fatalf("overlay missing default width 0.5: %v", tt.Texts())
	}

	pane := r.mainPane()
	box := pane.layout.Pages[0]
	x0 := pane.canvasX + box.X - pane.scrollX + 160
	y0 := pane.canvasY + box.Y - pane.scroll + 180
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x0 + 80, Y: y0})
	tt.Release(ui.Point{X: x0 + 80, Y: y0})
	wp3bSettle(tt, 4)
	inkKey := r.active
	if got := inkStoredWidth(t, r, inkKey); got != 0.5 {
		t.Fatalf("drawn default ink width = %v, want 0.5", got)
	}

	r.setInkSize(2)
	if got := r.inkWidthDefault(); got != 1 {
		t.Fatalf("setInkSize(2) = %v, want 1", got)
	}
	if prefs[prefInkSize] != "1" {
		t.Fatalf("pref after setInkSize(2) = %q, want 1", prefs[prefInkSize])
	}
	r.setInkSize(0)
	if got := r.inkWidthDefault(); got != 0.1 {
		t.Fatalf("setInkSize(0) = %v, want 0.1", got)
	}
	if prefs[prefInkSize] != "0.1" {
		t.Fatalf("pref after setInkSize(0) = %q, want 0.1", prefs[prefInkSize])
	}

	r.tool = toolSelect
	r.active = inkKey
	r.wp3bBump()
	wp3bSettle(tt, 4)
	atg, ok := r.toolSizeTarget()
	if !ok {
		t.Fatal("toolSizeTarget missing for selected ink annotation")
	}
	if atg.lo != 0.1 || atg.hi != 1 || atg.step != 0.1 {
		t.Fatalf("annot ink target = {lo:%v hi:%v step:%v}, want {0.1 1 0.1}", atg.lo, atg.hi, atg.step)
	}
	r.setInkWidth(inkKey, 5)
	if got := inkStoredWidth(t, r, inkKey); got != 1 {
		t.Fatalf("setInkWidth(5) stored %v, want 1", got)
	}
	r.setInkWidth(inkKey, -1)
	if got := inkStoredWidth(t, r, inkKey); got != 0.1 {
		t.Fatalf("setInkWidth(-1) stored %v, want 0.1", got)
	}

	legacyPrefs := wp3bThemePrefs{prefInkSize: "2"}
	r2, _, _ := sizeTestReader(t, legacyPrefs)
	if got := r2.inkWidthDefault(); got != 1 {
		t.Fatalf("legacy pref 2 loaded as %v, want 1", got)
	}
	if got := r2.eraserWidth(); got != 16 {
		t.Fatalf("default eraser width = %v, want 16", got)
	}
	r2.setEraserSize(20)
	if got := r2.eraserWidth(); got != 20 {
		t.Fatalf("setEraserSize(20) = %v, want 20", got)
	}
}

func TestTextFontSizeControlUpdatesAnnotation(t *testing.T) {
	prefs := wp3bThemePrefs{}
	r, tt, st := sizeTestReader(t, prefs)
	pageH := r.pageH(0)
	rect := pdfapi.Rect{X0: 100, Y0: 500, X1: 300, Y1: 560}
	key := "TEXTSIZE1"
	if err := st.SaveAnnotation(context.Background(), reader.Annotation{
		Key: key,
		Data: reader.AnnotationData{
			ParentItem:          "ATT00001",
			AnnotationType:      nreader.TypeText,
			AnnotationColor:     "#ff6666",
			AnnotationPageLabel: "1",
			AnnotationSortIndex: "00000|000000|00440",
			AnnotationPosition:  string(nreader.TextPositionJSON(0, []pdfapi.Rect{rect}, pageH, 12, 0)),
			DateAdded:           "2024-01-01T00:00:00Z",
			DateModified:        "2024-01-01T00:00:00Z",
		},
	}); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.active = key
	r.tool = toolSelect
	r.wp3bBump()
	wp3bSettle(tt, 4)
	if !tt.HasText("字号") {
		t.Fatalf("text size control missing: %v", tt.Texts())
	}
	if err := tt.Click("文字批注字号"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 4)
	a, ok := r.annotationByKey(key)
	if !ok {
		t.Fatal("text annotation lost")
	}
	if a.FontSize == 12 {
		t.Fatalf("font size unchanged: %v", a.FontSize)
	}
	saved, err := st.Annotation(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	var pos nreader.Position
	if err := json.Unmarshal([]byte(saved.Data.AnnotationPosition), &pos); err != nil {
		t.Fatal(err)
	}
	if float32(pos.FontSize) != a.FontSize {
		t.Fatalf("stored font %v, want %v", pos.FontSize, a.FontSize)
	}
	if got := prefs[prefTextSize]; got != "" {
		t.Fatalf("annotation edit changed default pref %q", got)
	}
	r.setTextSizeDefault(24)
	if prefs[prefTextSize] != "24" {
		t.Fatalf("default pref %q", prefs[prefTextSize])
	}
}
