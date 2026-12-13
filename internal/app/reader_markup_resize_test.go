package app

import (
	"context"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func markupTestLines(t *testing.T, pt *nreader.PageText) (line0 [2]int, line1 [2]int) {
	t.Helper()
	type span struct{ from, to int }
	var lines []span
	for i := 0; i < len(pt.Chars); {
		ln := pt.Chars[i].Line
		j := i + 1
		for j < len(pt.Chars) && pt.Chars[j].Line == ln {
			j++
		}
		lines = append(lines, span{from: i, to: j})
		i = j
	}
	for i := 0; i+1 < len(lines); i++ {
		if lines[i].to-lines[i].from >= 30 && lines[i+1].to-lines[i+1].from >= 20 {
			return [2]int{lines[i].from, lines[i].to}, [2]int{lines[i+1].from, lines[i+1].to}
		}
	}
	t.Fatalf("no consecutive long lines found in page (lines=%d)", len(lines))
	return [2]int{}, [2]int{}
}

func nonSpaceAtOrAfter(pt *nreader.PageText, idx, limit int) int {
	for idx < limit && unicode.IsSpace(pt.Chars[idx].R) {
		idx++
	}
	return idx
}

func nonSpaceEndAtOrBefore(pt *nreader.PageText, idx, floor int) int {
	for idx > floor && unicode.IsSpace(pt.Chars[idx-1].R) {
		idx--
	}
	return idx
}

func expectedMarkupText(pt *nreader.PageText, from, to int) string {
	var b strings.Builder
	for i := from; i < to && i < len(pt.Chars); i++ {
		if i > from && pt.Chars[i].Line != pt.Chars[i-1].Line {
			b.WriteByte('\n')
		}
		b.WriteRune(pt.Chars[i].R)
	}
	return strings.TrimSpace(b.String())
}

func markupScreenPoint(r *nativeReader, page int, px, py float32) ui.Point {
	pane := r.mainPane()
	box := pane.layout.Pages[page]
	dx, dy := pane.layout.DisplayPoint(box, px, py)
	return ui.Point{
		X: pane.canvasX + box.X - pane.scrollX + dx,
		Y: pane.canvasY + box.Y - pane.scroll + dy,
	}
}

func markupEdgePoint(r *nativeReader, a nreader.Annotation, end bool) ui.Point {
	rects := nreader.MergeLineRects(a.Rects)
	rr := rects[0]
	px := rr.X0
	if end {
		rr = rects[len(rects)-1]
		px = rr.X1
	}
	py := (rr.Y0 + rr.Y1) / 2
	if a.Type == nreader.TypeUnderline {
		py = rr.Y1
	}
	return markupScreenPoint(r, a.Page, px, py)
}

func charBoundaryScreenPoint(r *nativeReader, pt *nreader.PageText, offset int, afterChar bool) ui.Point {
	idx := offset
	frac := float32(0.2)
	if afterChar {
		idx = offset - 1
		frac = 0.8
	}
	rc := pt.Chars[idx].Rect
	return markupScreenPoint(r, pt.Page, rc.X0+rc.W()*frac, (rc.Y0+rc.Y1)/2)
}

func seedMarkupSelection(t *testing.T, r *nativeReader, tt *ui.Tester, kind string, from, to int) string {
	t.Helper()
	sel, err := r.tl.Select(context.Background(), nreader.Locator{Page: 0, Offset: from}, nreader.Locator{Page: 0, Offset: to})
	if err != nil || sel.Empty() {
		t.Fatalf("select [%d,%d): %v", from, to, err)
	}
	r.sel = sel
	if !r.addAnnotationComment(kind, "") {
		t.Fatalf("addAnnotationComment(%s) failed: %s", kind, r.status)
	}
	r.sel = nreader.Selection{}
	wp3bSettle(tt, 3)
	if len(r.annots) == 0 {
		t.Fatal("annotation not created")
	}
	return r.active
}

func storedMarkupByKey(t *testing.T, st *reader.MemoryAnnotations, key string, pageH float32) (reader.Annotation, []pdfapi.Rect) {
	t.Helper()
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if a.Key != key {
			continue
		}
		_, rects, err := nreader.ParsePosition(a.Data.AnnotationPosition, pageH)
		if err != nil {
			t.Fatalf("ParsePosition: %v", err)
		}
		return a, rects
	}
	t.Fatalf("stored annotation %q missing", key)
	return reader.Annotation{}, nil
}

func assertCoordNear(t *testing.T, label string, got, want float32) {
	t.Helper()
	if math.Abs(float64(got-want)) > 1.5 {
		t.Fatalf("%s = %.2f, want %.2f", label, got, want)
	}
}

func TestMarkupEdgeDragExpandsAndShrinksEnd(t *testing.T) {
	r, st, tt := eraserReader(t)
	pt, err := r.tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	line0, _ := markupTestLines(t, pt)
	start := nonSpaceAtOrAfter(pt, line0[0]+8, line0[1]-12)
	end := nonSpaceEndAtOrBefore(pt, start+10, start+4)
	expandEnd := nonSpaceEndAtOrBefore(pt, start+20, end+4)
	shrinkEnd := nonSpaceEndAtOrBefore(pt, start+5, start+2)

	key := seedMarkupSelection(t, r, tt, nreader.TypeHighlight, start, end)
	origText := expectedMarkupText(pt, start, end)
	if r.annots[0].Text != origText {
		t.Fatalf("initial text = %q, want %q", r.annots[0].Text, origText)
	}

	edgePt := markupEdgePoint(r, r.annots[0], true)
	tt.MoveTo(edgePt)
	wp3bSettle(tt, 2)
	if cur := r.canvasCursor(); cur != style.CursorResizeEW {
		t.Fatalf("cursor on selected highlight end edge = %v, want CursorResizeEW", cur)
	}

	expandPt := charBoundaryScreenPoint(r, pt, expandEnd, true)
	tt.Press(edgePt, 0)
	tt.MoveTo(expandPt)
	wp3bSettle(tt, 2)
	if !r.sel.Empty() {
		t.Fatalf("edge drag unexpectedly started text selection: %q", r.sel.Text)
	}
	midStored, _ := storedMarkupByKey(t, st, key, r.pageH(0))
	if midStored.Data.AnnotationText != origText {
		t.Fatalf("store mutated mid-drag: got %q, want %q", midStored.Data.AnnotationText, origText)
	}

	tt.Release(expandPt)
	wp3bSettle(tt, 3)

	wantExpanded := expectedMarkupText(pt, start, expandEnd)
	if len(r.annots) != 1 {
		t.Fatalf("annot count = %d, want 1", len(r.annots))
	}
	if r.active != key {
		t.Fatalf("active = %q, want %q", r.active, key)
	}
	if r.annots[0].Text != wantExpanded {
		t.Fatalf("expanded memory text = %q, want %q", r.annots[0].Text, wantExpanded)
	}
	stored, storedRects := storedMarkupByKey(t, st, key, r.pageH(0))
	if stored.Data.AnnotationText != wantExpanded {
		t.Fatalf("expanded stored text = %q, want %q", stored.Data.AnnotationText, wantExpanded)
	}
	if len(storedRects) == 0 {
		t.Fatal("expanded stored rects empty")
	}
	assertCoordNear(t, "expanded X1", storedRects[len(storedRects)-1].X1, pt.Chars[expandEnd-1].Rect.X1)

	newEdgePt := markupEdgePoint(r, r.annots[0], true)
	shrinkPt := charBoundaryScreenPoint(r, pt, shrinkEnd, true)
	tt.Press(newEdgePt, 0)
	tt.MoveTo(shrinkPt)
	tt.Release(shrinkPt)
	wp3bSettle(tt, 3)

	wantShrunk := expectedMarkupText(pt, start, shrinkEnd)
	if r.annots[0].Text != wantShrunk {
		t.Fatalf("shrunk memory text = %q, want %q", r.annots[0].Text, wantShrunk)
	}
	stored, storedRects = storedMarkupByKey(t, st, key, r.pageH(0))
	if stored.Data.AnnotationText != wantShrunk {
		t.Fatalf("shrunk stored text = %q, want %q", stored.Data.AnnotationText, wantShrunk)
	}
	assertCoordNear(t, "shrunk X1", storedRects[len(storedRects)-1].X1, pt.Chars[shrinkEnd-1].Rect.X1)
}

func TestMarkupEdgeDragExpandsAndShrinksStart(t *testing.T) {
	r, st, tt := eraserReader(t)
	pt, err := r.tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	line0, _ := markupTestLines(t, pt)
	expandStart := nonSpaceAtOrAfter(pt, line0[0]+2, line0[0]+8)
	start := nonSpaceAtOrAfter(pt, line0[0]+10, line0[1]-14)
	shrinkStart := nonSpaceAtOrAfter(pt, start+5, line0[1]-8)
	end := nonSpaceEndAtOrBefore(pt, start+14, shrinkStart+3)

	key := seedMarkupSelection(t, r, tt, nreader.TypeHighlight, start, end)

	edgePt := markupEdgePoint(r, r.annots[0], false)
	tt.MoveTo(edgePt)
	wp3bSettle(tt, 2)
	if cur := r.canvasCursor(); cur != style.CursorResizeEW {
		t.Fatalf("cursor on selected highlight start edge = %v, want CursorResizeEW", cur)
	}

	expandPt := charBoundaryScreenPoint(r, pt, expandStart, false)
	tt.Press(edgePt, 0)
	tt.MoveTo(expandPt)
	tt.Release(expandPt)
	wp3bSettle(tt, 3)

	wantExpanded := expectedMarkupText(pt, expandStart, end)
	if r.annots[0].Text != wantExpanded {
		t.Fatalf("start-expanded memory text = %q, want %q", r.annots[0].Text, wantExpanded)
	}
	stored, storedRects := storedMarkupByKey(t, st, key, r.pageH(0))
	if stored.Data.AnnotationText != wantExpanded {
		t.Fatalf("start-expanded stored text = %q, want %q", stored.Data.AnnotationText, wantExpanded)
	}
	assertCoordNear(t, "start-expanded X0", storedRects[0].X0, pt.Chars[expandStart].Rect.X0)

	newEdgePt := markupEdgePoint(r, r.annots[0], false)
	shrinkPt := charBoundaryScreenPoint(r, pt, shrinkStart, false)
	tt.Press(newEdgePt, 0)
	tt.MoveTo(shrinkPt)
	tt.Release(shrinkPt)
	wp3bSettle(tt, 3)

	wantShrunk := expectedMarkupText(pt, shrinkStart, end)
	if r.annots[0].Text != wantShrunk {
		t.Fatalf("start-shrunk memory text = %q, want %q", r.annots[0].Text, wantShrunk)
	}
	stored, storedRects = storedMarkupByKey(t, st, key, r.pageH(0))
	if stored.Data.AnnotationText != wantShrunk {
		t.Fatalf("start-shrunk stored text = %q, want %q", stored.Data.AnnotationText, wantShrunk)
	}
	assertCoordNear(t, "start-shrunk X0", storedRects[0].X0, pt.Chars[shrinkStart].Rect.X0)
}

func TestMarkupEdgeDragMultiLineAndCrossOver(t *testing.T) {
	r, st, tt := eraserReader(t)
	pt, err := r.tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	line0, line1 := markupTestLines(t, pt)
	beforeStart := nonSpaceAtOrAfter(pt, line0[0]+2, line0[0]+7)
	start := nonSpaceAtOrAfter(pt, line0[0]+10, line0[1]-10)
	end := nonSpaceEndAtOrBefore(pt, start+9, start+4)
	line1End := nonSpaceEndAtOrBefore(pt, line1[0]+12, line1[0]+5)

	key := seedMarkupSelection(t, r, tt, nreader.TypeHighlight, start, end)

	endPt := markupEdgePoint(r, r.annots[0], true)
	nextLinePt := charBoundaryScreenPoint(r, pt, line1End, true)
	tt.Press(endPt, 0)
	tt.MoveTo(nextLinePt)
	tt.Release(nextLinePt)
	wp3bSettle(tt, 3)

	wantMulti := expectedMarkupText(pt, start, line1End)
	stored, storedRects := storedMarkupByKey(t, st, key, r.pageH(0))
	if len(storedRects) < 2 {
		t.Fatalf("expected multi-line rects >= 2, got %d", len(storedRects))
	}
	if stored.Data.AnnotationText != wantMulti {
		t.Fatalf("multi-line text = %q, want %q", stored.Data.AnnotationText, wantMulti)
	}

	endPt = markupEdgePoint(r, r.annots[0], true)
	backPt := charBoundaryScreenPoint(r, pt, end, true)
	tt.Press(endPt, 0)
	tt.MoveTo(backPt)
	tt.Release(backPt)
	wp3bSettle(tt, 3)

	wantSingle := expectedMarkupText(pt, start, end)
	stored, storedRects = storedMarkupByKey(t, st, key, r.pageH(0))
	if len(storedRects) != 1 {
		t.Fatalf("expected single-line rect after shrink, got %d", len(storedRects))
	}
	if stored.Data.AnnotationText != wantSingle {
		t.Fatalf("single-line text = %q, want %q", stored.Data.AnnotationText, wantSingle)
	}

	endPt = markupEdgePoint(r, r.annots[0], true)
	crossPt := charBoundaryScreenPoint(r, pt, beforeStart, false)
	tt.Press(endPt, 0)
	tt.MoveTo(crossPt)
	tt.Release(crossPt)
	wp3bSettle(tt, 3)

	wantCross := expectedMarkupText(pt, beforeStart, start)
	stored, storedRects = storedMarkupByKey(t, st, key, r.pageH(0))
	if len(storedRects) == 0 || stored.Data.AnnotationText != wantCross {
		t.Fatalf("cross-over = (%q, %d rects), want %q", stored.Data.AnnotationText, len(storedRects), wantCross)
	}

	endPt = markupEdgePoint(r, r.annots[0], true)
	startPt := markupEdgePoint(r, r.annots[0], false)
	tt.Press(endPt, 0)
	tt.MoveTo(startPt)
	tt.Release(startPt)
	wp3bSettle(tt, 3)

	stored, storedRects = storedMarkupByKey(t, st, key, r.pageH(0))
	if stored.Data.AnnotationText == "" || len(storedRects) == 0 {
		t.Fatalf("collapse produced empty annotation: text=%q rects=%v", stored.Data.AnnotationText, storedRects)
	}
}

func TestMarkupEdgeDragUnderlineUndoRedoAndEscapeCancel(t *testing.T) {
	r, st, tt := eraserReader(t)
	pt, err := r.tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	line0, _ := markupTestLines(t, pt)
	expandStart := nonSpaceAtOrAfter(pt, line0[0]+2, line0[0]+7)
	start := nonSpaceAtOrAfter(pt, line0[0]+10, line0[1]-14)
	end := nonSpaceEndAtOrBefore(pt, start+8, start+4)
	expandEnd := nonSpaceEndAtOrBefore(pt, start+18, end+4)

	key := seedMarkupSelection(t, r, tt, nreader.TypeUnderline, start, end)
	origText := expectedMarkupText(pt, start, end)
	wantExpanded := expectedMarkupText(pt, start, expandEnd)

	endPt := markupEdgePoint(r, r.annots[0], true)
	expandPt := charBoundaryScreenPoint(r, pt, expandEnd, true)
	tt.Press(endPt, 0)
	tt.MoveTo(expandPt)
	tt.Release(expandPt)
	wp3bSettle(tt, 3)

	stored, _ := storedMarkupByKey(t, st, key, r.pageH(0))
	if stored.Data.AnnotationType != nreader.TypeUnderline || stored.Data.AnnotationText != wantExpanded {
		t.Fatalf("underline after drag = (%s, %q), want (underline, %q)", stored.Data.AnnotationType, stored.Data.AnnotationText, wantExpanded)
	}

	r.undoAnnotationChange()
	wp3bSettle(tt, 2)
	stored, _ = storedMarkupByKey(t, st, key, r.pageH(0))
	if r.annots[0].Text != origText || stored.Data.AnnotationText != origText {
		t.Fatalf("after undo = (mem=%q, store=%q), want %q", r.annots[0].Text, stored.Data.AnnotationText, origText)
	}

	r.redoAnnotationChange()
	wp3bSettle(tt, 2)
	stored, _ = storedMarkupByKey(t, st, key, r.pageH(0))
	if r.annots[0].Text != wantExpanded || stored.Data.AnnotationText != wantExpanded {
		t.Fatalf("after redo = (mem=%q, store=%q), want %q", r.annots[0].Text, stored.Data.AnnotationText, wantExpanded)
	}

	startPt := markupEdgePoint(r, r.annots[0], false)
	cancelTarget := charBoundaryScreenPoint(r, pt, expandStart, false)
	tt.Press(startPt, 0)
	tt.MoveTo(cancelTarget)
	wp3bSettle(tt, 2)
	tt.Key(0, ui.KeyEscape)
	tt.Release(cancelTarget)
	wp3bSettle(tt, 3)

	stored, _ = storedMarkupByKey(t, st, key, r.pageH(0))
	if r.annots[0].Text != wantExpanded || stored.Data.AnnotationText != wantExpanded {
		t.Fatalf("after Escape cancel = (mem=%q, store=%q), want %q", r.annots[0].Text, stored.Data.AnnotationText, wantExpanded)
	}
}

func TestMarkupEdgeDragRespectsSelectionToolAndPermissions(t *testing.T) {
	r, st, tt := eraserReader(t)
	pt, err := r.tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	line0, _ := markupTestLines(t, pt)
	start := nonSpaceAtOrAfter(pt, line0[0]+8, line0[1]-16)
	end := nonSpaceEndAtOrBefore(pt, start+8, start+4)
	expandEnd := nonSpaceEndAtOrBefore(pt, start+16, end+4)

	key := seedMarkupSelection(t, r, tt, nreader.TypeHighlight, start, end)
	origText := expectedMarkupText(pt, start, end)

	r.clearAnnotSelection()
	wp3bSettle(tt, 2)
	edgePt := markupEdgePoint(r, r.annots[0], true)
	expandPt := charBoundaryScreenPoint(r, pt, expandEnd, true)
	tt.Press(edgePt, 0)
	tt.MoveTo(expandPt)
	tt.Release(expandPt)
	wp3bSettle(tt, 3)
	if r.annots[0].Text != origText {
		t.Fatalf("unselected highlight was resized: got %q, want %q", r.annots[0].Text, origText)
	}
	if r.sel.Empty() {
		t.Fatal("dragging from unselected highlight edge should select text")
	}

	r.sel = nreader.Selection{}
	r.annots[0].External = true
	r.selectSingleAnnot(key)
	wp3bSettle(tt, 2)
	tt.MoveTo(edgePt)
	wp3bSettle(tt, 2)
	if r.canvasCursor() == style.CursorResizeEW {
		t.Fatal("external highlight should not show resize cursor")
	}
	tt.Press(edgePt, 0)
	tt.MoveTo(expandPt)
	tt.Release(expandPt)
	wp3bSettle(tt, 3)
	if r.annots[0].Text != origText {
		t.Fatalf("external highlight was resized: got %q, want %q", r.annots[0].Text, origText)
	}

	r.annots[0].External = false
	r.tool = toolHighlight
	r.selectSingleAnnot(key)
	wp3bSettle(tt, 2)
	tt.Press(edgePt, 0)
	tt.MoveTo(expandPt)
	tt.Release(expandPt)
	wp3bSettle(tt, 3)
	wantExpanded := expectedMarkupText(pt, start, expandEnd)
	if len(r.annots) != 1 || r.annots[0].Text != wantExpanded {
		t.Fatalf("toolHighlight edge drag = (count=%d text=%q), want (1, %q)", len(r.annots), r.annots[0].Text, wantExpanded)
	}
	stored, _ := storedMarkupByKey(t, st, key, r.pageH(0))
	if stored.Data.AnnotationText != wantExpanded {
		t.Fatalf("toolHighlight stored text = %q, want %q", stored.Data.AnnotationText, wantExpanded)
	}
}

func TestMarkupEdgeDragReadOnlyBlocked(t *testing.T) {
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("missing test pdf")
	}
	doc, done := wp3bOpenReal(t, path)
	st := reader.NewMemoryAnnotations()
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "en.pdf",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
		ReadOnly:    true,
	})
	t.Cleanup(func() {
		r.close()
		done()
	})
	tt := newV1Tester(t, r.view, 1240, 900)
	wp3bSettle(tt, 12)
	r.relayout(r.mainPane().viewW)

	pt, err := r.tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	line0, _ := markupTestLines(t, pt)
	start := nonSpaceAtOrAfter(pt, line0[0]+8, line0[1]-16)
	end := nonSpaceEndAtOrBefore(pt, start+8, start+4)
	expandEnd := nonSpaceEndAtOrBefore(pt, start+16, end+4)

	sel, err := r.tl.Select(context.Background(), nreader.Locator{Page: 0, Offset: start}, nreader.Locator{Page: 0, Offset: end})
	if err != nil || sel.Empty() {
		t.Fatal("select failed")
	}
	a := nreader.Annotation{
		Key:       "ROHIGH01",
		Type:      nreader.TypeHighlight,
		Text:      sel.Text,
		Color:     "#ffd400",
		Page:      0,
		PageLabel: "1",
		Rects:     sel.Rects[0],
		SortIndex: nreader.SortIndex(0, start, sel.Rects[0]),
	}
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.selectSingleAnnot(a.Key)
	wp3bSettle(tt, 3)

	edgePt := markupEdgePoint(r, r.annots[0], true)
	expandPt := charBoundaryScreenPoint(r, pt, expandEnd, true)
	tt.MoveTo(edgePt)
	wp3bSettle(tt, 2)
	if r.canvasCursor() == style.CursorResizeEW {
		t.Fatal("read-only highlight should not show resize cursor")
	}
	tt.Press(edgePt, 0)
	tt.MoveTo(expandPt)
	tt.Release(expandPt)
	wp3bSettle(tt, 3)
	if r.annots[0].Text != sel.Text {
		t.Fatalf("read-only highlight was resized: got %q, want %q", r.annots[0].Text, sel.Text)
	}
}

func TestMarkupEdgeDragRotatedPage(t *testing.T) {
	r, st, tt := eraserReader(t)
	pt, err := r.tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	line0, _ := markupTestLines(t, pt)
	start := nonSpaceAtOrAfter(pt, line0[0]+8, line0[1]-16)
	end := nonSpaceEndAtOrBefore(pt, start+8, start+4)
	expandEnd := nonSpaceEndAtOrBefore(pt, start+18, end+4)

	key := seedMarkupSelection(t, r, tt, nreader.TypeHighlight, start, end)

	r.rotate = 90
	r.relayout(r.mainPane().viewW)
	wp3bSettle(tt, 6)

	edgePt := markupEdgePoint(r, r.annots[0], true)
	tt.MoveTo(edgePt)
	wp3bSettle(tt, 2)
	if cur := r.canvasCursor(); cur != style.CursorResizeNS {
		t.Fatalf("cursor on 90deg rotated highlight end edge = %v, want CursorResizeNS", cur)
	}

	expandPt := charBoundaryScreenPoint(r, pt, expandEnd, true)
	tt.Press(edgePt, 0)
	tt.MoveTo(expandPt)
	tt.Release(expandPt)
	wp3bSettle(tt, 3)

	wantExpanded := expectedMarkupText(pt, start, expandEnd)
	stored, _ := storedMarkupByKey(t, st, key, r.pageH(0))
	if r.annots[0].Text != wantExpanded || stored.Data.AnnotationText != wantExpanded {
		t.Fatalf("rotated drag = (mem=%q, store=%q), want %q", r.annots[0].Text, stored.Data.AnnotationText, wantExpanded)
	}
}

func diffPixels(a, b *image.RGBA, x0, y0, w, h int) int {
	n := 0
	ba, bb := a.Bounds(), b.Bounds()
	for y := max(max(ba.Min.Y, bb.Min.Y), y0); y < min(min(ba.Max.Y, bb.Max.Y), y0+h); y++ {
		for x := max(max(ba.Min.X, bb.Min.X), x0); x < min(min(ba.Max.X, bb.Max.X), x0+w); x++ {
			ca, cb := a.RGBAAt(x, y), b.RGBAAt(x, y)
			dr := int(ca.R) - int(cb.R)
			dg := int(ca.G) - int(cb.G)
			db := int(ca.B) - int(cb.B)
			if dr < 0 {
				dr = -dr
			}
			if dg < 0 {
				dg = -dg
			}
			if db < 0 {
				db = -db
			}
			if dr+dg+db > 30 {
				n++
			}
		}
	}
	return n
}

func TestMarkupEdgeDragDrawsHandlesOnSelectedHighlight(t *testing.T) {
	r, tt, _ := themedReader(t, themePrefs{})
	r.pen = "#ff6666"
	pt, err := r.tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	line0, _ := markupTestLines(t, pt)
	start := nonSpaceAtOrAfter(pt, line0[0]+4, line0[1]-14)
	end := nonSpaceEndAtOrBefore(pt, start+12, start+5)

	key := seedMarkupSelection(t, r, tt, nreader.TypeHighlight, start, end)
	wp3bSettle(tt, 10)

	startPt := markupEdgePoint(r, r.annots[0], false)
	endPt := markupEdgePoint(r, r.annots[0], true)

	selectedImg := tt.Image()

	r.clearAnnotSelection()
	r.wp3bBump()
	wp3bSettle(tt, 10)
	unselectedImg := tt.Image()

	startDiff := diffPixels(selectedImg, unselectedImg, int(startPt.X)-4, int(startPt.Y)-4, 3, 9)
	endDiff := diffPixels(selectedImg, unselectedImg, int(endPt.X)+2, int(endPt.Y)-4, 3, 9)
	if startDiff == 0 || endDiff == 0 {
		t.Fatalf("selected highlight missing visible edge handle markers outside box: startDiff=%d endDiff=%d (key=%s)", startDiff, endDiff, key)
	}
}

