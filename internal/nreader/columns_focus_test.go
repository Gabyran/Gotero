package nreader

import (
	"testing"

	"gotero/internal/pdfapi"
)

func TestDetectPageColumnsTwoColumnAcademic(t *testing.T) {
	var quads []pdfapi.Quad
	// Full-width title and abstract spanning across both columns.
	quads = append(quads,
		exactLineQuad("Attention Is All You Need in Multi-Column PDFs", 50, 40, 8, 14),
		exactLineQuad("Abstract: This paper investigates dual-column layout detection for", 50, 70, 6.5, 10),
		exactLineQuad("academic papers with spanning titles, abstracts, and figure captions.", 50, 84, 6.5, 10),
	)
	// Upper two-column section (interleaved).
	for i := 0; i < 5; i++ {
		y := float32(114 + i*14)
		quads = append(quads,
			exactLineQuad("Upper left column body text", 50, y, 6, 10),
			exactLineQuad("Upper right column body text", 310, y, 6, 10),
		)
	}
	// Full-width figure caption in the middle.
	quads = append(quads,
		exactLineQuad("Figure 1: Spanning table or caption across both columns on the page.", 50, 198, 6.5, 10),
	)
	// Lower two-column section (interleaved).
	for i := 0; i < 5; i++ {
		y := float32(226 + i*14)
		quads = append(quads,
			exactLineQuad("Lower left column body text", 50, y, 6, 10),
			exactLineQuad("Lower right column body text", 310, y, 6, 10),
		)
	}
	// Full-width footer.
	quads = append(quads, exactLineQuad("Proceedings of Gotero Systems 2026 - Page 1", 50, 320, 6.5, 10))

	cols := DetectPageColumns(quads)
	if len(cols) != 2 {
		t.Fatalf("got %d columns, want 2: %+v", len(cols), cols)
	}
	if cols[0].X0 >= cols[1].X0 || cols[0].X1 >= cols[1].X0 {
		t.Fatalf("columns not cleanly separated left-to-right: %+v", cols)
	}
	if cols[0].X0 != 50 {
		t.Fatalf("left col X0 = %v, want 50", cols[0].X0)
	}
	if cols[1].X0 != 310 {
		t.Fatalf("right col X0 = %v, want 310", cols[1].X0)
	}
	// Title/abstract (Y=40..94) and footer (Y=320..330) must be excluded, while
	// upper (Y=114) and lower (Y=226..292) segments must be merged per column.
	if cols[0].Y0 < 110 || cols[0].Y1 < 280 || cols[0].Y1 > 305 {
		t.Fatalf("left col Y bounds unexpected (expected merged 114..292): %+v", cols[0])
	}
	if cols[1].Y0 < 110 || cols[1].Y1 < 280 || cols[1].Y1 > 305 {
		t.Fatalf("right col Y bounds unexpected (expected merged 114..292): %+v", cols[1])
	}
}

func TestDetectPageColumnsThreeColumn(t *testing.T) {
	var quads []pdfapi.Quad
	for i := 0; i < 4; i++ {
		y := float32(80 + i*14)
		quads = append(quads,
			exactLineQuad("Column one text line", 30, y, 6, 10),
			exactLineQuad("Column two text line", 200, y, 6, 10),
			exactLineQuad("Column three text ln", 370, y, 6, 10),
		)
	}
	cols := DetectPageColumns(quads)
	if len(cols) != 3 {
		t.Fatalf("got %d columns, want 3: %+v", len(cols), cols)
	}
	if !(cols[0].X1 < cols[1].X0 && cols[1].X1 < cols[2].X0) {
		t.Fatalf("3 columns not ordered and separated: %+v", cols)
	}
}

func TestDetectPageColumnsSingleColumnReturnsNil(t *testing.T) {
	t.Run("plain prose", func(t *testing.T) {
		var quads []pdfapi.Quad
		for i := 0; i < 8; i++ {
			quads = append(quads, exactLineQuad("This is a normal single-column line of prose spanning the full page width.", 50, float32(80+i*14), 6, 10))
		}
		if cols := DetectPageColumns(quads); len(cols) != 0 {
			t.Fatalf("expected nil for single-column prose, got %+v", cols)
		}
	})

	t.Run("flush-right equation numbers", func(t *testing.T) {
		quads := []pdfapi.Quad{
			exactLineQuad("Introductory paragraph spanning full width of page.", 50, 100, 6, 10),
			exactLineQuad("E = mc^2", 220, 120, 6, 10),
			exactLineQuad("(1)", 500, 120, 6, 10),
			exactLineQuad("F = ma", 220, 140, 6, 10),
			exactLineQuad("(2)", 500, 140, 6, 10),
			exactLineQuad("Closing paragraph spanning full width of page.", 50, 160, 6, 10),
		}
		if cols := DetectPageColumns(quads); len(cols) != 0 {
			t.Fatalf("expected nil for equation numbers, got %+v", cols)
		}
	})

	t.Run("numeric table", func(t *testing.T) {
		quads := []pdfapi.Quad{
			exactLineQuad("Base", 80, 100, 6, 10),
			exactLineQuad("27.3", 220, 100, 6, 10),
			exactLineQuad("65M", 340, 100, 6, 10),
			exactLineQuad("Big", 80, 114, 6, 10),
			exactLineQuad("28.4", 220, 114, 6, 10),
			exactLineQuad("213M", 340, 114, 6, 10),
			exactLineQuad("Ours", 80, 128, 6, 10),
			exactLineQuad("29.1", 220, 128, 6, 10),
			exactLineQuad("180M", 340, 128, 6, 10),
		}
		if cols := DetectPageColumns(quads); len(cols) != 0 {
			t.Fatalf("expected nil for numeric table, got %+v", cols)
		}
	})

	t.Run("empty", func(t *testing.T) {
		if cols := DetectPageColumns(nil); len(cols) != 0 {
			t.Fatalf("expected nil for empty quads, got %+v", cols)
		}
	})
}
