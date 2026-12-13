package pdfreflow

import (
	"strings"
	"testing"
	"unicode/utf8"

	"gotero/internal/pdfapi"
)

func lineWithChars(text string, x0, y0, charW, h float32) Line {
	runes := []rune(text)
	crs := make([]pdfapi.Rect, len(runes))
	for i := range runes {
		cx := x0 + float32(i)*charW
		crs[i] = pdfapi.Rect{X0: cx, Y0: y0, X1: cx + charW, Y1: y0 + h}
	}
	return Line{
		Text:      text,
		Rect:      pdfapi.Rect{X0: x0, Y0: y0, X1: x0 + float32(len(runes))*charW, Y1: y0 + h},
		Size:      12,
		charRects: crs,
	}
}

func TestBlockSpanRoundTripMultiLineAndHyphen(t *testing.T) {
	l1 := lineWithChars("Sequence transduc-", 72, 100, 8, 12)
	l2 := lineWithChars("tion models work well.", 72, 118, 8, 12)
	text, spans := joinLinesWithSpans([]Line{l1, l2}, []int{0, 0})
	want := "Sequence transduction models work well."
	if text != want {
		t.Fatalf("text = %q, want %q", text, want)
	}
	blk := Block{Kind: Para, Text: text, Page: 0, Rect: l1.Rect.Union(l2.Rect), Spans: spans}

	start := strings.Index(text, "transduction")
	end := start + len("transduction")
	prs := blk.RectsForRange(start, end)
	if len(prs) != 2 {
		t.Fatalf("RectsForRange(transduction) = %d rects, want 2: %+v", len(prs), prs)
	}
	rects := []pdfapi.Rect{prs[0].Rect, prs[1].Rect}
	gotStart, gotEnd, ok := blk.RangeForRects(0, rects)
	if !ok || gotStart != start || gotEnd != end {
		t.Fatalf("RangeForRects = (%d, %d, %v), want (%d, %d, true)", gotStart, gotEnd, ok, start, end)
	}
}

func TestBlockSpanCJKAndProportionalFallback(t *testing.T) {
	l1 := Line{Text: "双语学术文献阅读器", Rect: pdfapi.Rect{X0: 72, Y0: 100, X1: 252, Y1: 114}, Size: 12}
	l2 := Line{Text: "支持原生批注功能。", Rect: pdfapi.Rect{X0: 72, Y0: 120, X1: 252, Y1: 134}, Size: 12}
	text, spans := joinLinesWithSpans([]Line{l1, l2}, []int{2, 2})
	if text != "双语学术文献阅读器支持原生批注功能。" {
		t.Fatalf("text = %q", text)
	}
	blk := Block{Kind: Para, Text: text, Page: 2, Rect: l1.Rect.Union(l2.Rect), Spans: spans}

	start := utf8.RuneCountInString("双语学术文献阅读器支持")
	end := start + utf8.RuneCountInString("原生批注")
	prs := blk.RectsForRange(start, end)
	if len(prs) != 1 || prs[0].Page != 2 {
		t.Fatalf("prs = %+v", prs)
	}
	gotStart, gotEnd, ok := blk.RangeForRects(2, []pdfapi.Rect{prs[0].Rect})
	if !ok || gotStart != start || gotEnd != end {
		t.Fatalf("CJK RangeForRects = (%d, %d, %v), want (%d, %d, true)", gotStart, gotEnd, ok, start, end)
	}
}

func TestBlockPointAtAndCaretForPointRoundTrip(t *testing.T) {
	l1 := lineWithChars("Hello world", 72, 100, 10, 14)
	text, spans := joinLinesWithSpans([]Line{l1}, []int{1})
	blk := Block{Kind: Para, Text: text, Page: 1, Rect: l1.Rect, Spans: spans}

	for _, idx := range []int{0, 6, len(text)} {
		page, cr, ok := blk.PointAt(idx)
		if !ok || page != 1 {
			t.Fatalf("PointAt(%d) = (%d, %+v, %v)", idx, page, cr, ok)
		}
		cx := cr.X0 + cr.W()/2
		cy := (cr.Y0 + cr.Y1) / 2
		got, _, ok := blk.CaretForPoint(1, cx, cy)
		if !ok || got != idx {
			t.Fatalf("CaretForPoint(%d) = (%d, %v), want %d", idx, got, ok, idx)
		}
	}
}

func TestBuildRangeOffsetsSpanPages(t *testing.T) {
	pg := Page{
		W: 612, H: 792,
		Lines: []Line{
			{Text: "Windowed paragraph line.", Rect: pdfapi.Rect{X0: 72, Y0: 100, X1: 280, Y1: 114}, Size: 12},
		},
	}
	res := BuildRange([]Page{pg}, 3, 10)
	if len(res.Blocks) != 1 {
		t.Fatalf("blocks = %d", len(res.Blocks))
	}
	blk := res.Blocks[0]
	if blk.Page != 3 || len(blk.Spans) != 1 || blk.Spans[0].Page != 3 {
		t.Fatalf("unexpected windowed span pages: blk.Page=%d spans=%+v", blk.Page, blk.Spans)
	}
}
