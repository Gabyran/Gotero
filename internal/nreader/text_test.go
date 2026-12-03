package nreader

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"gotero/internal/pdfapi"
)

func demoText(t *testing.T) (*pdfapi.Document, *TextLayer) {
	t.Helper()
	doc, err := pdfapi.Demo{Pages: 8, Title: "Native reader notes"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	return &doc, NewTextLayer(doc)
}

func TestTextLayerHitAndSelect(t *testing.T) {
	ctx := context.Background()
	_, tl := demoText(t)
	p, _ := tl.Page(ctx, 0)
	first := p.Chars[0]
	a, err := tl.Hit(ctx, 0, first.Rect.X0+1, first.Rect.Y0+2)
	if err != nil {
		t.Fatal(err)
	}
	if a.Offset != 0 {
		t.Fatalf("hit at the first glyph = %+v", a)
	}
	line := p.Chars[len(p.Chars)/2]
	b, _ := tl.Hit(ctx, 0, line.Rect.X1-1, line.Rect.Y0+1)
	if b.Offset <= a.Offset {
		t.Fatalf("hit later in the page = %+v", b)
	}
	sel, err := tl.Select(ctx, a, b)
	if err != nil {
		t.Fatal(err)
	}
	if sel.Empty() {
		t.Fatal("empty selection")
	}
	rects := sel.Rects[0]
	if len(rects) < 2 {
		t.Fatalf("selection rects = %v", rects)
	}
	for _, r := range rects {
		if r.Y1 <= r.Y0 || r.X1 <= r.X0 {
			t.Fatalf("degenerate selection rect %+v", r)
		}
	}
	if !strings.HasPrefix(p.Text, strings.SplitN(sel.Text, "\n", 2)[0]) {
		t.Fatalf("selection text %q", sel.Text)
	}
}

func TestTextLayerSelectionAcrossPages(t *testing.T) {
	ctx := context.Background()
	_, tl := demoText(t)
	p0, _ := tl.Page(ctx, 0)
	p1, _ := tl.Page(ctx, 1)
	a := Locator{Page: 0, Offset: len(p0.Chars) - 20}
	b := Locator{Page: 1, Offset: 20}
	sel, err := tl.Select(ctx, a, b)
	if err != nil {
		t.Fatal(err)
	}
	if len(sel.Rects[0]) == 0 || len(sel.Rects[1]) == 0 {
		t.Fatalf("rects per page = %d/%d", len(sel.Rects[0]), len(sel.Rects[1]))
	}
	if !strings.Contains(sel.Text, "\n") {
		t.Fatalf("cross page text lacks a break: %q", sel.Text)
	}
	if len(p1.Chars) < 40 {
		t.Fatalf("second page too short: %d", len(p1.Chars))
	}
}

func TestSortIndexMatchesZotero(t *testing.T) {
	rects := []pdfapi.Rect{{X0: 100, Y0: 205.14, X1: 200, Y1: 216.05}}
	got := SortIndex(0, 12, rects)
	if got != "00000|000012|00205" {
		t.Fatalf("sort index = %q", got)
	}
	top := SortIndex(3, 0, []pdfapi.Rect{{X0: 0, Y0: 100, X1: 10, Y1: 110}})
	bottom := SortIndex(3, 0, []pdfapi.Rect{{X0: 0, Y0: 600, X1: 10, Y1: 610}})
	if !(top < bottom) {
		t.Fatalf("page order: %q then %q", top, bottom)
	}
	if got := SortIndex(123456, 1234567, nil); got != "99999|999999|00000" {
		t.Fatalf("clamped = %q", got)
	}
}

func TestPositionJSONIsPdfSpace(t *testing.T) {
	pageH := float32(680)
	top := []pdfapi.Rect{{X0: 75.35, Y0: 205.14, X1: 131.08, Y1: 216.05}}
	raw := PositionJSON(1, top, 680)
	want := `{"pageIndex":1,"rects":[[75.35,463.95,131.08,474.86]]}`
	if string(raw) != want {
		t.Fatalf("position = %s", raw)
	}
	page, rects, err := ParsePosition(string(raw), pageH)
	if err != nil {
		t.Fatal(err)
	}
	if page != 1 || len(rects) != 1 {
		t.Fatalf("parsed = %d %v", page, rects)
	}
	if absF(rects[0].Y0-205.14) > 0.01 || absF(rects[0].Y1-216.05) > 0.01 {
		t.Fatalf("round trip = %+v", rects[0])
	}
}

func TestTextInWidensToWholeWords(t *testing.T) {
	ctx := context.Background()
	_, tl := demoText(t)
	p0, _ := tl.Page(ctx, 0)
	sel, err := tl.Select(ctx, Locator{Page: 0, Offset: 10}, Locator{Page: 0, Offset: 60})
	if err != nil {
		t.Fatal(err)
	}
	got := p0.TextIn(sel.Rects[0])
	want := "reader notes A renderer in Go, a view drawn by the window"
	if !strings.HasPrefix(sel.Text, "der notes") || got != want {
		t.Fatalf("TextIn = %q, selection = %q", got, want)
	}
}
