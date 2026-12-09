package app

import (
	"context"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func TestActiveUnderlineDrawsUnderlineNotBox(t *testing.T) {
	r, tt, st := themedReader(t, themePrefs{})
	rect := pdfapi.Rect{X0: 100, Y0: 200, X1: 360, Y1: 236}
	key := "UNDER001"
	if err := st.SaveAnnotation(context.Background(), reader.Annotation{
		Key: key,
		Data: reader.AnnotationData{
			ParentItem:          "ATT00001",
			AnnotationType:      nreader.TypeUnderline,
			AnnotationColor:     "#ff6666",
			AnnotationPageLabel: "1",
			AnnotationSortIndex: "00000|000000|00200",
			AnnotationPosition:  string(nreader.PositionJSON(0, []pdfapi.Rect{rect}, r.pageH(0))),
			DateAdded:           "2024-01-01T00:00:00Z",
			DateModified:        "2024-01-01T00:00:00Z",
		},
	}); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.invalidatePage(0)
	r.active = key
	r.wp3bBump()
	settle(tt, 12)

	box := r.layout.Pages[0]
	dst := ui.Rect{X: r.canvasX + box.X - r.scrollX, Y: r.canvasY + box.Y - r.scroll, W: box.W, H: box.H}
	dr := r.uiRect(box, dst, rect)

	checkRegions := func(phase string, img *image.RGBA) {
		t.Helper()

		topRed := redPixels(img, int(dr.X)+10, int(dr.Y)-3, int(dr.W)-20, 6)
		if topRed > 0 {
			t.Fatalf("%s: underline drew %d red pixels along top edge (box instead of underline)", phase, topRed)
		}

		midY := int(dr.Y + dr.H/2 - 4)
		leftRed := redPixels(img, int(dr.X)-3, midY, 6, 8)
		rightRed := redPixels(img, int(dr.X+dr.W)-3, midY, 6, 8)
		if leftRed > 0 || rightRed > 0 {
			t.Fatalf("%s: underline drew vertical box edges (left=%d right=%d)", phase, leftRed, rightRed)
		}

		botRed := redPixels(img, int(dr.X)+10, int(dr.Y+dr.H)-4, int(dr.W)-20, 8)
		if botRed < int(dr.W)-40 {
			t.Fatalf("%s: underline missing along bottom edge: got %d red pixels, width=%v", phase, botRed, dr.W)
		}
	}

	checkRegions("active-light", tt.Image())

	r.active = ""
	r.wp3bBump()
	settle(tt, 8)
	checkRegions("inactive-light", tt.Image())

	r.setPageTheme("dark", true)
	r.active = key
	r.wp3bBump()
	settle(tt, 12)
	checkRegions("active-dark", tt.Image())

	r.active = ""
	r.wp3bBump()
	settle(tt, 8)
	checkRegions("inactive-dark", tt.Image())
}

func TestActiveUnderlineRotated90(t *testing.T) {
	r, tt, st := themedReader(t, themePrefs{})
	rect := pdfapi.Rect{X0: 100, Y0: 200, X1: 360, Y1: 236}
	key := "UNDER090"
	if err := st.SaveAnnotation(context.Background(), reader.Annotation{
		Key: key,
		Data: reader.AnnotationData{
			ParentItem:          "ATT00001",
			AnnotationType:      nreader.TypeUnderline,
			AnnotationColor:     "#ff6666",
			AnnotationPageLabel: "1",
			AnnotationSortIndex: "00000|000000|00200",
			AnnotationPosition:  string(nreader.PositionJSON(0, []pdfapi.Rect{rect}, r.pageH(0))),
			DateAdded:           "2024-01-01T00:00:00Z",
			DateModified:        "2024-01-01T00:00:00Z",
		},
	}); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.rotate = 90
	r.invalidatePage(0)
	r.active = key
	r.wp3bBump()
	settle(tt, 12)

	box := r.layout.Pages[0]
	dst := ui.Rect{X: r.canvasX + box.X - r.scrollX, Y: r.canvasY + box.Y - r.scroll, W: box.W, H: box.H}
	ax, ay := r.layout.DisplayPoint(box, rect.X0, rect.Y1)
	_, by := r.layout.DisplayPoint(box, rect.X1, rect.Y1)

	lineX := int(dst.X + ax)
	minY := int(dst.Y + min(ay, by))
	lineH := int(max(ay, by) - min(ay, by))

	tx, _ := r.layout.DisplayPoint(box, rect.X0, rect.Y0)
	oppX := int(dst.X + tx)

	img := tt.Image()
	if opp := redPixels(img, oppX-3, minY+10, 6, lineH-20); opp > 0 {
		t.Fatalf("rotated 90 underline stroked opposite edge (%d red px)", opp)
	}
	if line := redPixels(img, lineX-4, minY+10, 8, lineH-20); line < lineH-40 {
		t.Fatalf("rotated 90 underline missing along rotated baseline: %d red px, len=%d", line, lineH)
	}
}

func TestClickUnderlineOrBoxSelectsAnnotationAndAllowsDrag(t *testing.T) {
	r, tt, st := themedReader(t, themePrefs{})

	p0, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(p0.Chars) < 10 {
		t.Fatalf("load page 0 text: %v", err)
	}
	lineID := p0.Chars[0].Line
	end := 0
	for end < len(p0.Chars) && p0.Chars[end].Line == lineID {
		end++
	}
	sel, err := r.tl.Select(context.Background(), nreader.Locator{Page: 0, Offset: 0}, nreader.Locator{Page: 0, Offset: end})
	if err != nil || len(sel.Rects[0]) == 0 {
		t.Fatalf("select first line: %v rects=%v", err, sel.Rects)
	}
	rect := nreader.MergeLineRects(sel.Rects[0])[0]
	key := "UNDCLK01"
	if err := st.SaveAnnotation(context.Background(), reader.Annotation{
		Key: key,
		Data: reader.AnnotationData{
			ParentItem:          "ATT00001",
			AnnotationType:      nreader.TypeUnderline,
			AnnotationColor:     "#ffd400",
			AnnotationText:      sel.Text,
			AnnotationPageLabel: "1",
			AnnotationSortIndex: "00000|000000|00010",
			AnnotationPosition:  string(nreader.PositionJSON(0, sel.Rects[0], r.pageH(0))),
			DateAdded:           "2024-01-01T00:00:00Z",
			DateModified:        "2024-01-01T00:00:00Z",
		},
	}); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.active = ""
	r.tool = toolSelect
	r.wp3bBump()
	settle(tt, 8)

	box := r.layout.Pages[0]
	dst := ui.Rect{X: r.canvasX + box.X - r.scrollX, Y: r.canvasY + box.Y - r.scroll, W: box.W, H: box.H}
	dr := r.uiRect(box, dst, rect)

	clickAt := func(x, y float32) {
		tt.Press(ui.Point{X: x, Y: y}, 0)
		tt.Release(ui.Point{X: x, Y: y})
		settle(tt, 4)
	}

	clickAt(dr.X+dr.W/2, dr.Y+dr.H/2)
	if r.active != key {
		t.Fatalf("click inside box: active = %q, want %q", r.active, key)
	}
	if !r.sel.Empty() {
		t.Fatalf("click inside box left text selection: %q", r.sel.Text)
	}

	clickAt(dst.X+10, dst.Y+10)
	if r.active != "" {
		t.Fatalf("click outside: active = %q, want empty", r.active)
	}

	clickAt(dr.X+dr.W/2, dr.Y+dr.H+3)
	if r.active != key {
		t.Fatalf("click near underline: active = %q, want %q", r.active, key)
	}

	tt.Press(ui.Point{X: dr.X + 4, Y: dr.Y + dr.H/2}, 0)
	tt.MoveTo(ui.Point{X: dr.X + min(dr.W-4, 60), Y: dr.Y + dr.H/2})
	tt.Release(ui.Point{X: dr.X + min(dr.W-4, 60), Y: dr.Y + dr.H/2})
	settle(tt, 4)
	if r.sel.Empty() {
		t.Fatalf("dragging over underlined text did not produce a text selection")
	}

	clickAt(dr.X+dr.W/2, dr.Y+dr.H/2)
	if r.active != key {
		t.Fatalf("re-select click: active = %q, want %q", r.active, key)
	}
	if !r.handleKey(ui.KeyEvent{Key: ui.KeyBackspace}) {
		t.Fatalf("Backspace did not handle active underline deletion")
	}
	if len(r.annots) != 0 || r.active != "" {
		t.Fatalf("underline not deleted after click+Backspace: annots=%d active=%q", len(r.annots), r.active)
	}
}

func TestMarkupAtPrefersDirectBoxOverNeighborUnderlinePad(t *testing.T) {
	annots := []nreader.Annotation{
		{Key: "LINE1", Page: 0, Type: nreader.TypeUnderline, Rects: []pdfapi.Rect{{X0: 10, Y0: 20, X1: 200, Y1: 32}}},
		{Key: "LINE2", Page: 0, Type: nreader.TypeHighlight, Rects: []pdfapi.Rect{{X0: 10, Y0: 34, X1: 200, Y1: 46}}},
	}

	got, ok := markupAt(annots, 0, nreader.Point{X: 50, Y: 35}, 6)
	if !ok || got.Key != "LINE2" {
		t.Fatalf("markupAt(50,35) = (%q, %v), want LINE2", got.Key, ok)
	}

	got, ok = markupAt(annots, 0, nreader.Point{X: 50, Y: 33}, 6)
	if !ok || got.Key != "LINE1" {
		t.Fatalf("markupAt(50,33) = (%q, %v), want LINE1", got.Key, ok)
	}
}

func TestActiveNoteDrawsTightRingAroundBadgeNotOversizedRect(t *testing.T) {
	r, tt, _ := themedReader(t, themePrefs{})
	r.fit = false
	r.zoom = 2.0
	r.relayout(r.viewW)
	r.pen = "#ff6666"
	r.addNoteAt(0, nreader.Point{X: 200, Y: 260})
	settle(tt, 10)

	if len(r.annots) != 1 || r.active == "" {
		t.Fatalf("note not active: len=%d active=%q", len(r.annots), r.active)
	}
	box := r.layout.Pages[0]
	dst := ui.Rect{X: r.canvasX + box.X - r.scrollX, Y: r.canvasY + box.Y - r.scroll, W: box.W, H: box.H}
	dr := r.uiRect(box, dst, r.annots[0].Rects[0])

	img := tt.Image()
	cornerRed := redPixels(img, int(dr.X+dr.W)-4, int(dr.Y+dr.H)-4, 6, 6)
	if cornerRed > 0 {
		t.Fatalf("active note stroked oversized dr corner (%d red px) instead of badge ring", cornerRed)
	}

	cx, cy := int(dr.X+dr.W/2), int(dr.Y+dr.H/2)
	centerRed := redPixels(img, cx-4, cy-4, 8, 8)
	if centerRed < 40 {
		t.Fatalf("note badge missing at center (%d,%d): got %d red px", cx, cy, centerRed)
	}
}
