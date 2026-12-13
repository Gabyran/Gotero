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

func TestBuildPageTextMergesSameLineWordQuads(t *testing.T) {
	quads := []pdfapi.Quad{
		{Text: "Hello", Rects: []pdfapi.Rect{{X0: 10, Y0: 100, X1: 40, Y1: 112}}},
		{Text: "world", Rects: []pdfapi.Rect{{X0: 44, Y0: 100, X1: 74, Y1: 112}}},
		{Text: "foo", Rects: []pdfapi.Rect{{X0: 78, Y0: 100, X1: 96, Y1: 112}}},

		{Text: "col2", Rects: []pdfapi.Rect{{X0: 320, Y0: 100, X1: 350, Y1: 112}}},

		{Text: "Next", Rects: []pdfapi.Rect{{X0: 10, Y0: 118, X1: 36, Y1: 130}}},
		{Text: "line", Rects: []pdfapi.Rect{{X0: 40, Y0: 118, X1: 62, Y1: 130}}},
	}
	p := buildPageText(0, quads)
	if !strings.HasPrefix(p.Text, "Hello world foo\ncol2\nNext line") {
		t.Fatalf("Text = %q", p.Text)
	}
	rects := p.RectOf(Locator{Page: 0, Offset: 0}, Locator{Page: 0, Offset: len("Hello world foo")})
	if len(rects) != 1 {
		t.Fatalf("expected 1 merged line rect across words, got %d: %+v", len(rects), rects)
	}
	if rects[0].X0 != 10 || rects[0].X1 != 96 {
		t.Fatalf("merged rect bounds = %+v, want X=[10,96]", rects[0])
	}

	tl := &TextLayer{pages: map[int]*PageText{0: p}}
	hits, err := tl.Search(context.Background(), "Hello world", []int{0}, 10, SearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || len(hits[0].Rects) != 1 {
		t.Fatalf("multi-word search hits = %+v", hits)
	}
	if hits[0].Rects[0].X0 != 10 || hits[0].Rects[0].X1 != 74 {
		t.Fatalf("search hit rect = %+v, want X=[10,74]", hits[0].Rects[0])
	}
}

func TestBuildPageTextUsesExactCharRects(t *testing.T) {
	quads := []pdfapi.Quad{{
		Text: "i W",
		Rects: []pdfapi.Rect{
			{X0: 10, Y0: 20, X1: 12, Y1: 32},
			{X0: 12, Y0: 20, X1: 16, Y1: 32},
			{X0: 16, Y0: 20, X1: 28, Y1: 32},
		},
	}}
	p := buildPageText(0, quads)
	if len(p.Chars) != 3 {
		t.Fatalf("chars = %d", len(p.Chars))
	}
	if p.Chars[0].Rect.X1 != 12 || p.Chars[1].Rect.X0 != 12 || p.Chars[1].Rect.X1 != 16 || p.Chars[2].Rect.X0 != 16 || p.Chars[2].Rect.X1 != 28 {
		t.Fatalf("exact char rects not preserved: %+v", p.Chars)
	}
	rects := p.RectOf(Locator{Page: 0, Offset: 0}, Locator{Page: 0, Offset: 3})
	if len(rects) != 1 || rects[0].X0 != 10 || rects[0].X1 != 28 {
		t.Fatalf("line rect = %+v", rects)
	}
}

func TestSelectJoinsHyphenatedLineBreak(t *testing.T) {
	quads := []pdfapi.Quad{
		{Text: "convolu", Hyphen: true, Rects: []pdfapi.Rect{{X0: 10, Y0: 100, X1: 60, Y1: 112}}},
		{Text: "tional networks", Rects: []pdfapi.Rect{{X0: 10, Y0: 118, X1: 110, Y1: 130}}},
	}
	p := buildPageText(0, quads)
	tl := &TextLayer{pages: map[int]*PageText{0: p}}
	sel, err := tl.Select(context.Background(), Locator{Page: 0, Offset: 0}, Locator{Page: 0, Offset: len(p.Chars)})
	if err != nil {
		t.Fatal(err)
	}
	if sel.Text != "convolutional networks" {
		t.Fatalf("sel.Text = %q, want %q", sel.Text, "convolutional networks")
	}
}
