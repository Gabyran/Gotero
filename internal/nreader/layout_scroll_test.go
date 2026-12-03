package nreader

import (
	"testing"

	"gotero/internal/pdfapi"
)

func buildScroll(t *testing.T, doc pdfapi.Document, scroll, spread int, width float32) *Layout {
	t.Helper()
	l, err := BuildLayout(doc, LayoutOptions{Zoom: 1, Width: width, Gap: 16, Margin: 16, Scroll: scroll, Spread: spread})
	if err != nil {
		t.Fatal(err)
	}
	return l
}
