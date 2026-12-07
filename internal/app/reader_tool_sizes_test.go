//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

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

func sizeTestReader(t *testing.T, prefs themePrefs) (*nativeReader, *ui.Tester) {
	t.Helper()
	doc, err := pdfapi.Demo{Pages: 2, Title: "sizes"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "sizes.pdf",
		Author:      "Gabi",
		Store:       reader.NewMemoryAnnotations(),
		LibraryID:   1,
		LibraryType: "user",
		ThemePref:   prefs.get,
		ThemeSet:    prefs.set,
	})
	t.Cleanup(r.close)
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 10)
	return r, tt
}

func TestInkWidthChangesDrawnStroke(t *testing.T) {
	prefs := themePrefs{prefInkSize: "1"}
	r, tt := sizeTestReader(t, prefs)
	r.pen = "#ff6666"
	r.tool = toolInk
	box := r.layout.Pages[0]
	x0 := r.canvasX + box.X - r.scrollX + 160
	y0 := r.canvasY + box.Y - r.scroll + 180
	dragInk := func(y float32) {
		r.tool = toolInk
		tt.Press(x0, y)
		for _, dx := range []float32{20, 40, 60, 80, 100, 120} {
			tt.Move(x0+dx, y)
		}
		tt.Release(x0+120, y)
		settle(tt, 4)
	}
	dragInk(y0)
	settle(tt, 8)
	thin := redPixels(tt.Image(), int(x0)-10, int(y0)-20, 150, 40)
	if thin == 0 {
		t.Fatalf("thin stroke drew nothing")
	}
	r.setInkSize(12)
	dragInk(y0 + 200)
	settle(tt, 8)
	thick := redPixels(tt.Image(), int(x0)-10, int(y0)+180, 150, 40)
	if thick <= thin*3 {
		t.Fatalf("thick stroke %d px, thin %d px", thick, thin)
	}
}

func TestTextFontSizeControlUpdatesAnnotation(t *testing.T) {
	prefs := themePrefs{}
	r, tt, st := themedReader(t, prefs)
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
	settle(tt, 4)
	if !tt.HasText("字号") {
		t.Fatalf("text size control missing: %v", tt.Texts())
	}
	if err := tt.Click("文字批注字号"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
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
