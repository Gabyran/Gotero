package nreader

import (
	"testing"

	"gotero/internal/pdfapi"
)

func TestPageTextContainsPointMatchesBruteForce(t *testing.T) {
	quads := []pdfapi.Quad{
		{Text: "First line of text", Rects: []pdfapi.Rect{{X0: 72, Y0: 100, X1: 220, Y1: 112}}},
		{Text: "Second line below", Rects: []pdfapi.Rect{{X0: 72, Y0: 130, X1: 210, Y1: 142}}},
		{Text: "Third line further down", Rects: []pdfapi.Rect{{X0: 72, Y0: 180, X1: 260, Y1: 192}}},
	}
	pt := buildPageText(0, quads)
	brute := func(x, y, pad float32) bool {
		for _, ch := range pt.Chars {
			r := ch.Rect
			if x >= r.X0-pad && x <= r.X1+pad && y >= r.Y0-pad && y <= r.Y1+pad {
				return true
			}
		}
		return false
	}
	for y := float32(90); y <= 210; y += 3 {
		for x := float32(60); x <= 275; x += 5 {
			want := brute(x, y, 2)
			got := pt.ContainsPoint(x, y, 2)
			if got != want {
				t.Fatalf("ContainsPoint(%.1f, %.1f, 2) = %v, want %v", x, y, got, want)
			}
		}
	}
}
