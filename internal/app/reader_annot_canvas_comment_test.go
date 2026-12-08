package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func closeSidebar(r *nativeReader, tt *ui.Tester) {
	r.sideOpen = false
	r.wp3bBump()
	settle(tt, 3)
}

func storedComment(t *testing.T, st *reader.MemoryAnnotations, key string) string {
	t.Helper()
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if a.Key == key {
			return a.Data.AnnotationComment
		}
	}
	t.Fatalf("annotation %s is not in the store", key)
	return ""
}

func TestCanvasPopupTakesCommentWithSidebarClosed(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	closeSidebar(r, tt)
	const key = "CSEL0001"
	p := canvasPointOf(r, key)
	tt.Press(p, 0)
	tt.Release(p)
	settle(tt, 4)
	if !sidebarUI(r).popCommentEl.Valid() {
		t.Fatal("the quick popup has no comment field while the sidebar is closed")
	}
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	tt.Type("zhuye")
	tt.Key(0, ui.KeyBackspace)
	settle(tt, 2)
	if _, ok := r.annotationByKey(key); !ok {
		t.Fatal("backspace in the comment field deleted the annotation")
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if got := storedComment(t, st, key); got != "zhuy" {
		t.Fatalf("stored comment = %q, want %q", got, "zhuy")
	}
	if r.sideOpen {
		t.Fatal("commenting from the canvas opened the sidebar")
	}
}

func TestCanvasPopupCommentCommitsOnClickAway(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	closeSidebar(r, tt)
	const key = "CSEL0000"
	p := canvasPointOf(r, key)
	tt.Press(p, 0)
	tt.Release(p)
	settle(tt, 4)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	tt.Type("left by clicking away")
	away := ui.Point{X: r.canvasX + r.viewW/2, Y: r.canvasY + r.viewH - 60}
	tt.Press(away, 0)
	tt.Release(away)
	settle(tt, 4)
	if got := storedComment(t, st, key); got != "left by clicking away" {
		t.Fatalf("stored comment = %q", got)
	}
	if r.active != "" {
		t.Fatalf("clicking empty space kept the selection: %q", r.active)
	}
}

func TestCanvasPopupLeavesCommentToVisibleCard(t *testing.T) {
	r, _, tt := canvasSelectReader(t, 3)
	const key = "CSEL0001"
	p := canvasPointOf(r, key)
	tt.Press(p, 0)
	tt.Release(p)
	settle(tt, 4)
	st := sidebarUI(r)
	if st.popCommentEl.Valid() {
		t.Fatal("popup duplicates the comment field the sidebar card already shows")
	}
	if !st.commentEl.Valid() {
		t.Fatal("the selected card has no comment field")
	}
	if err := tt.Click("评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if !tt.Focused("批注评论") {
		t.Fatal("评论 did not focus the card's comment field")
	}
	if r.annotPopupKey != "" {
		t.Fatal("popup stayed open after handing over to the card")
	}
}

func TestCanvasMenuCommentOnInkWithSidebarClosed(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 0)
	ox, oy := textPageOrigin(r)
	drawTestInk(t, r, tt, ox+120, oy+300)
	r.tool = toolSelect
	closeSidebar(r, tt)
	ox, oy = textPageOrigin(r)
	var ink nreader.Annotation
	for _, a := range r.annots {
		if a.Type == nreader.TypeInk {
			ink = a
		}
	}
	if ink.Key == "" || len(ink.Paths) == 0 {
		t.Fatal("no ink annotation to work with")
	}
	z := r.layout.Zoom
	pt := ink.Paths[0][len(ink.Paths[0])/2]
	tt.RightClickAt(ui.Point{X: ox + pt.X*z, Y: oy + pt.Y*z})
	settle(tt, 3)
	if r.active != ink.Key {
		t.Fatalf("right click did not select the ink: active=%q", r.active)
	}
	if err := tt.Click("添加评论…"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if r.sideOpen {
		t.Fatal("the comment command opened the sidebar")
	}
	if !tt.Focused("批注评论") {
		t.Fatal("the popup comment field is not focused")
	}
	tt.Type("ink note")
	tt.Key(0, ui.KeyEscape)
	settle(tt, 3)
	if got := storedComment(t, st, ink.Key); got != "ink note" {
		t.Fatalf("stored comment = %q", got)
	}
	if r.active != ink.Key {
		t.Fatal("escape in the comment field dropped the selection")
	}
}

func TestNoteToolWritesOnCanvasWithSidebarClosed(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 1)
	closeSidebar(r, tt)
	r.tool = toolNote
	ox, oy := textPageOrigin(r)
	p := ui.Point{X: ox + 200*r.layout.Zoom, Y: oy + 400*r.layout.Zoom}
	tt.Press(p, 0)
	tt.Release(p)
	settle(tt, 4)
	var note nreader.Annotation
	for _, a := range r.annots {
		if a.Type == nreader.TypeNote {
			note = a
		}
	}
	if note.Key == "" {
		t.Fatal("note tool created nothing")
	}
	if r.sideOpen {
		t.Fatal("adding a note opened the sidebar")
	}
	if !tt.Focused("批注评论") {
		t.Fatal("a new note should be ready to type into on the canvas")
	}
	tt.Type("note body")
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if got := storedComment(t, st, note.Key); got != "note body" {
		t.Fatalf("stored comment = %q", got)
	}
}

func TestSelectionPopupCommentStaysOnCanvas(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 0)
	closeSidebar(r, tt)
	sel, err := r.tl.Select(context.Background(), nreader.Locator{Page: 0, Offset: 0}, nreader.Locator{Page: 0, Offset: 8})
	if err != nil || sel.Empty() {
		t.Fatalf("select: %v", err)
	}
	r.sel = sel
	r.wp3bBump()
	settle(tt, 3)
	if err := tt.Click("评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if len(r.annots) != 1 || r.active != r.annots[0].Key {
		t.Fatalf("annots=%d active=%q", len(r.annots), r.active)
	}
	if r.sideOpen {
		t.Fatal("评论 on a text selection opened the sidebar")
	}
	if !tt.Focused("批注评论") {
		t.Fatal("the popup comment field is not focused")
	}
	tt.Type("from selection")
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if got := storedComment(t, st, r.annots[0].Key); got != "from selection" {
		t.Fatalf("stored comment = %q", got)
	}
}

func TestCanvasPopupActsOnWholeMergedCard(t *testing.T) {
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	r := demoReaderFor(t, st, "ATT00001", 6, st)
	t.Cleanup(r.close)
	seedMergedAnnot(t, r, st, "MAN00001", 0, "1", pdfapi.Rect{X0: 72, Y0: 100, X1: 300, Y1: 118}, "#ffd400", nreader.TypeHighlight, "primera")
	seedMergedAnnot(t, r, st, "MAN00002", 0, "1", pdfapi.Rect{X0: 72, Y0: 240, X1: 300, Y1: 258}, "#ffd400", nreader.TypeHighlight, "segunda")
	seedMergedAnnot(t, r, st, "MAN00003", 0, "1", pdfapi.Rect{X0: 72, Y0: 400, X1: 300, Y1: 418}, "#2ea8e5", nreader.TypeHighlight, "tercera")
	r.sideOpen = false
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 12)
	r.relayout(r.mainPane().viewW)
	r.loadAnnotations()
	r.annotSel.keys = []string{"MAN00001", "MAN00002"}
	if !r.mergeSelected() {
		t.Fatalf("merge failed: %s", r.status)
	}
	r.clearAnnotSelection()
	r.wp3bBump()
	settle(tt, 3)
	lead := r.cardKey("MAN00002")
	if lead != "MAN00001" {
		t.Fatalf("lead = %q", lead)
	}
	p := canvasPointOf(r, "MAN00002")
	tt.Press(p, 0)
	tt.Release(p)
	settle(tt, 4)
	if r.active != lead {
		t.Fatalf("active=%q, want the card's lead %q", r.active, lead)
	}
	if !sidebarUI(r).popCommentEl.Valid() {
		t.Fatal("clicking a non-lead member of a merged card gave a read-only popup")
	}
	if err := tt.Click("删除批注"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if len(r.annots) != 1 || r.annots[0].Key != "MAN00003" {
		t.Fatalf("popup delete should remove the whole merged card, left %d", len(r.annots))
	}
}
