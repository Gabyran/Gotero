//go:build mygo_v0_pending

package app

import (
	"context"
	"encoding/json"
	"testing"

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
	settle(tt, 3)
	if len(r.annots) != 1 || len(r.annots[0].Paths) != 1 || len(r.annots[0].Paths[0]) != 3 {
		t.Fatalf("loaded ink = %+v", r.annots)
	}
	box := r.layout.Pages[0]
	originX := r.canvasX + box.X - r.scrollX
	originY := r.canvasY + box.Y - r.scroll
	sy := originY + 600*r.layout.Zoom
	tt.Press(originX+250*r.layout.Zoom, sy)
	tt.Release(originX+250*r.layout.Zoom, sy)
	if r.active != "INKHIT01" {
		t.Fatalf("active = %q", r.active)
	}
	addInkStroke(t, r, st, "INKJUMP1", 2, []nreader.Point{{X: 120, Y: 700}, {X: 260, Y: 700}, {X: 400, Y: 700}}, 3)
	settle(tt, 3)
	r.scroll = 0
	if err := tt.Click("批注 INKJUMP1"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if r.active != "INKJUMP1" {
		t.Fatalf("active after card = %q", r.active)
	}
	if want := r.layout.ScrollForPage(2, r.viewH); r.scroll <= want+50 {
		t.Fatalf("scroll after card = %v, page top = %v", r.scroll, want)
	}
}
