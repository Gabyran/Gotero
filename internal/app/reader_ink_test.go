package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/reader"
)

func addInkStroke(t *testing.T, r *nativeReader, st *reader.MemoryAnnotations, key string, page int, pts []nreader.Point, width float64) {
	t.Helper()
	pageH := r.pageH(page)
	ip := nreader.InkPosition{PageIndex: page, Width: width, Paths: make([][]float64, 1)}
	for _, p := range pts {
		ip.Paths[0] = append(ip.Paths[0], roundCoord(p.X), roundCoord(pageH-p.Y))
	}
	raw, err := json.Marshal(ip)
	if err != nil {
		t.Fatal(err)
	}
	a := reader.Annotation{
		Key: key,
		Data: reader.AnnotationData{
			Key:                 key,
			ItemType:            "annotation",
			ParentItem:          "ATT00001",
			AnnotationType:      nreader.TypeInk,
			AnnotationColor:     "#ff6666",
			AnnotationPageLabel: "1",
			AnnotationSortIndex: "00001|00000100",
			AnnotationPosition:  string(raw),
		},
	}
	if err := st.SaveAnnotation(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
}

func TestNativeReaderInkSelectionAndCardJump(t *testing.T) {
	r, st, tt := eraserReader(t)
	pts := []nreader.Point{{X: 100, Y: 600}, {X: 250, Y: 600}, {X: 400, Y: 600}}
	addInkStroke(t, r, st, "INKHIT01", 0, pts, 6)
	wp3bSettle(tt, 3)
	if len(r.annots) != 1 || len(r.annots[0].Paths) != 1 || len(r.annots[0].Paths[0]) != 3 {
		t.Fatalf("loaded ink = %+v", r.annots)
	}
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	originX := pane.canvasX + box.X - pane.scrollX
	originY := pane.canvasY + box.Y - pane.scroll
	sy := originY + 600*pane.layout.Zoom
	pt := ui.Point{X: originX + 250*pane.layout.Zoom, Y: sy}
	tt.Press(pt, 0)
	tt.Release(pt)
	if r.active != "INKHIT01" {
		t.Fatalf("active = %q", r.active)
	}
	addInkStroke(t, r, st, "INKJUMP1", 2, []nreader.Point{{X: 120, Y: 700}, {X: 260, Y: 700}, {X: 400, Y: 700}}, 3)
	wp3bSettle(tt, 3)
	pane.scroll = 0
	if err := tt.Click("批注 INKJUMP1"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if r.active != "INKJUMP1" {
		t.Fatalf("active after card = %q", r.active)
	}
	if want := pane.layout.ScrollForPage(2, pane.viewH); pane.scroll <= want+50 {
		t.Fatalf("scroll after card = %v, page top = %v", pane.scroll, want)
	}
}

func TestInkHitAndStrokeWidthUnit(t *testing.T) {
	st := reader.NewMemoryAnnotations()
	r := &nativeReader{
		opts:   nativeOptions{Key: "ATT00001", Store: st},
		pages:  1,
		labels: []string{"1"},
	}
	addInkStroke(t, r, st, "INKHIT01", 0, []nreader.Point{{X: 100, Y: 200}, {X: 300, Y: 200}}, 6)
	a, ok := r.inkAt(0, nreader.Point{X: 200, Y: 201})
	if !ok || a.Key != "INKHIT01" {
		t.Fatalf("inkAt missed: %+v %v", a, ok)
	}
	if _, ok := r.inkAt(0, nreader.Point{X: 200, Y: 250}); ok {
		t.Fatal("inkAt hit far away")
	}
	if w := inkStrokeWidth(a, 2); w != 12 {
		t.Fatalf("inkStrokeWidth = %v, want 12", w)
	}
}

func TestInkStrokeWidthAllowsSubPixelBelowOne(t *testing.T) {
	half := nreader.Annotation{Type: nreader.TypeInk, Position: `{"pageIndex":0,"width":0.5,"paths":[[0,0,10,10]]}`}
	if got := inkStrokeWidth(half, 1); got != 0.5 {
		t.Fatalf("inkStrokeWidth(0.5, 1) = %v, want 0.5", got)
	}
	thin := nreader.Annotation{Type: nreader.TypeInk, Position: `{"pageIndex":0,"width":0.2,"paths":[[0,0,10,10]]}`}
	if got := inkStrokeWidth(thin, 1); got != 0.2 {
		t.Fatalf("inkStrokeWidth(0.2, 1) = %v, want 0.2", got)
	}
	missing := nreader.Annotation{Type: nreader.TypeInk}
	if got := inkWidthPoints(missing); got != 0.5 {
		t.Fatalf("inkWidthPoints(missing) = %v, want 0.5", got)
	}
	zero := nreader.Annotation{Type: nreader.TypeInk, Position: `{"pageIndex":0,"width":0,"paths":[[0,0,10,10]]}`}
	if got := inkWidthPoints(zero); got != 0.5 {
		t.Fatalf("inkWidthPoints(zero) = %v, want 0.5", got)
	}
	legacy := nreader.Annotation{Type: nreader.TypeInk, Position: `{"pageIndex":0,"width":6,"paths":[[0,0,10,10]]}`}
	if got := inkStrokeWidth(legacy, 2); got != 12 {
		t.Fatalf("inkStrokeWidth(6, 2) = %v, want 12", got)
	}
}
