package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func clickCanvasAnnot(r *nativeReader, tt *ui.Tester, key string) {
	p := canvasPointOf(r, key)
	tt.Press(p, 0)
	tt.Release(p)
	settle(tt, 4)
}

func focusPopupComment(t *testing.T, r *nativeReader, tt *ui.Tester) {
	t.Helper()
	el := sidebarUI(r).popCommentEl
	if !el.Valid() {
		t.Fatal("the quick popup has no comment area")
	}
	el.Focus()
	settle(tt, 2)
}

func pauseTyping(tt *ui.Tester) {
	tt.Advance(commentSaveDelay + 50*time.Millisecond)
	settle(tt, 2)
}

func seedComment(t *testing.T, r *nativeReader, tt *ui.Tester, key, comment string) {
	t.Helper()
	r.setComment(key, comment)
	r.clearAnnotSelection()
	r.wp3bBump()
	settle(tt, 3)
}

func TestCanvasPopupTakesCommentWithSidebarClosed(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	closeSidebar(r, tt)
	const key = "CSEL0001"
	clickCanvasAnnot(r, tt, key)
	if !sidebarUI(r).popCommentEl.Valid() {
		t.Fatal("the quick popup has no comment area while the sidebar is closed")
	}
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	tt.Type("zhuye")
	tt.Key(0, ui.KeyBackspace)
	settle(tt, 2)
	if _, ok := r.annotationByKey(key); !ok {
		t.Fatal("backspace in the comment area deleted the annotation")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Type("er")
	settle(tt, 2)
	if got := storedComment(t, st, key); got != "" {
		t.Fatalf("comment saved before the typing paused: %q", got)
	}
	pauseTyping(tt)
	if got := storedComment(t, st, key); got != "zhuy\ner" {
		t.Fatalf("stored comment = %q, want %q", got, "zhuy\ner")
	}
	if !tt.Focused("批注评论") {
		t.Fatal("saving on a pause took the focus out of the comment area")
	}
	tt.Type(" more")
	pauseTyping(tt)
	if got := storedComment(t, st, key); got != "zhuy\ner more" {
		t.Fatalf("stored comment after typing on = %q", got)
	}
	if r.sideOpen {
		t.Fatal("commenting from the canvas opened the sidebar")
	}
}

func TestCanvasPopupCommentGrowsToSixLines(t *testing.T) {
	r, _, tt := canvasSelectReader(t, 3)
	closeSidebar(r, tt)
	clickCanvasAnnot(r, tt, "CSEL0001")
	focusPopupComment(t, r, tt)
	one, _ := tt.Find("批注评论")
	for i := 0; i < 3; i++ {
		tt.Type("line")
		tt.Key(0, ui.KeyEnter)
	}
	settle(tt, 2)
	four, _ := tt.Find("批注评论")
	line := (four.H - one.H) / 3
	if line < 12 {
		t.Fatalf("four lines are %.0f tall, one line is %.0f", four.H, one.H)
	}
	for i := 0; i < 8; i++ {
		tt.Type("line")
		tt.Key(0, ui.KeyEnter)
	}
	settle(tt, 2)
	many, _ := tt.Find("批注评论")
	if want := one.H + 5*line; many.H > want+2 || many.H < want-2 {
		t.Fatalf("twelve lines are %.0f tall, want six lines = %.0f", many.H, want)
	}
}

func TestCanvasPopupCommentSavesOnSubmitChord(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	closeSidebar(r, tt)
	const key = "CSEL0002"
	clickCanvasAnnot(r, tt, key)
	focusPopupComment(t, r, tt)
	tt.Type("chord")
	tt.Key(ui.Cmd, ui.KeyEnter)
	settle(tt, 2)
	if got := storedComment(t, st, key); got != "chord" {
		t.Fatalf("stored comment = %q", got)
	}
}

func TestCanvasPopupCommentWaitsForComposition(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	closeSidebar(r, tt)
	const key = "CSEL0002"
	clickCanvasAnnot(r, tt, key)
	focusPopupComment(t, r, tt)
	tt.Type("a")
	tt.Compose("zhu", 3)
	pauseTyping(tt)
	if got := storedComment(t, st, key); strings.Contains(got, "zhu") {
		t.Fatalf("half composed text was saved: %q", got)
	}
	tt.Type("注")
	pauseTyping(tt)
	if got := storedComment(t, st, key); got != "a注" {
		t.Fatalf("stored comment = %q, want %q", got, "a注")
	}
}

func TestCanvasPopupCommentSavesOnReaderClose(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	closeSidebar(r, tt)
	const key = "CSEL0000"
	clickCanvasAnnot(r, tt, key)
	focusPopupComment(t, r, tt)
	tt.Type("closing the tab")
	r.close()
	if got := storedComment(t, st, key); got != "closing the tab" {
		t.Fatalf("stored comment = %q", got)
	}
}

func TestCanvasPopupShowsWrittenCommentAndReopensIt(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	closeSidebar(r, tt)
	const key = "CSEL0001"
	seedComment(t, r, tt, key, "written before")
	clickCanvasAnnot(r, tt, key)
	if sidebarUI(r).popCommentEl.Valid() {
		t.Fatal("a written comment should rest as a note, not as an open field")
	}
	if !tt.HasExactText("written before") {
		t.Fatalf("the popup does not show the comment: %q", tt.Texts())
	}
	if err := tt.Click("批注评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if !sidebarUI(r).popCommentEl.Valid() || !tt.Focused("批注评论") {
		t.Fatal("clicking the note did not open it for editing")
	}
	tt.Type(", and after")
	pauseTyping(tt)
	if got := storedComment(t, st, key); got != "written before, and after" {
		t.Fatalf("stored comment = %q", got)
	}
}

func TestCanvasPopupExternalCommentIsReadOnly(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	closeSidebar(r, tt)
	const key = "CSEL0001"
	seedComment(t, r, tt, key, "from someone else")
	for i := range r.annots {
		if r.annots[i].Key == key {
			r.annots[i].External = true
		}
	}
	r.wp3bBump()
	settle(tt, 2)
	clickCanvasAnnot(r, tt, key)
	if !tt.HasExactText("from someone else") {
		t.Fatalf("the popup does not show the comment: %q", tt.Texts())
	}
	_ = tt.Click("批注评论")
	settle(tt, 4)
	if sidebarUI(r).popCommentEl.Valid() {
		t.Fatal("a read-only annotation opened a comment field")
	}
	if got := storedComment(t, st, key); got != "from someone else" {
		t.Fatalf("stored comment = %q", got)
	}
}

func TestCanvasPopupGrowsUpwardNearViewBottom(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 0)
	closeSidebar(r, tt)
	_, oy := textPageOrigin(r)
	z := r.layout.Zoom
	y := (r.canvasY + r.viewH - 90 - oy) / z
	rects := []pdfapi.Rect{{X0: 100, Y0: y, X1: 300, Y1: y + 12}}
	a := nreader.Annotation{Key: "CLOW0001", Type: nreader.TypeHighlight, Text: "low", Page: 0, PageLabel: "1", Rects: rects, Color: "#ffd400"}
	a.SortIndex = nreader.SortIndex(0, 0, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.wp3bBump()
	settle(tt, 3)
	clickCanvasAnnot(r, tt, "CLOW0001")
	focusPopupComment(t, r, tt)
	mark := canvasPointOf(r, "CLOW0001")
	before, _ := tt.Find("批注评论")
	if before.Y+before.H > mark.Y {
		t.Fatalf("popup sits below a mark at the view bottom: field bottom %.0f, mark %.0f", before.Y+before.H, mark.Y)
	}
	for i := 0; i < 4; i++ {
		tt.Type("line")
		tt.Key(0, ui.KeyEnter)
	}
	settle(tt, 3)
	after, _ := tt.Find("批注评论")
	if after.H <= before.H {
		t.Fatal("the comment area did not grow")
	}
	if d := (after.Y + after.H) - (before.Y + before.H); d > 1 || d < -1 {
		t.Fatalf("the popup bottom moved by %.1f while growing; it should grow upward", d)
	}
	view, _ := tt.Find("阅读区")
	if after.Y+after.H > view.Y+view.H {
		t.Fatal("the grown comment area runs past the view bottom")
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

func TestCanvasPopupAndCardShareOneComment(t *testing.T) {
	r, store, tt := canvasSelectReader(t, 3)
	const key = "CSEL0001"
	clickCanvasAnnot(r, tt, key)
	st := sidebarUI(r)
	if !st.commentEl.Valid() {
		t.Fatal("the selected card has no comment field")
	}
	if !st.popCommentEl.Valid() {
		t.Fatal("the popup lost its comment area because the sidebar is open")
	}
	st.commentEl.Focus()
	settle(tt, 2)
	tt.Type("from the card")
	settle(tt, 2)
	if got := mirrorOf(r, &r.commentDraft).Peek(); got != "from the card" {
		t.Fatalf("the popup area holds %q while the card holds the typed text", got)
	}
	popHBefore := st.annotPopupH
	tt.Key(0, ui.KeyEnter)
	tt.Type("line two")
	settle(tt, 2)
	if got := mirrorOf(r, &r.commentDraft).Peek(); got != "from the card\nline two" {
		t.Fatalf("the synced draft holds %q", got)
	}
	if st.annotPopupH <= popHBefore {
		t.Fatalf("popup height did not grow with synced multiline draft: before=%.0f after=%.0f", popHBefore, st.annotPopupH)
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	settle(tt, 3)
	if got := storedComment(t, store, key); got != "from the card\nline two" {
		t.Fatalf("stored comment = %q", got)
	}
	if st.popCommentEl.Valid() {
		t.Fatal("a comment written in the card should rest as a note in the popup")
	}
	if err := tt.Click("from the card\nline two"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if !st.popCommentEl.Valid() {
		t.Fatal("clicking the popup note did not open it")
	}
	tt.Type(" and the popup")
	pauseTyping(tt)
	if got := storedComment(t, store, key); got != "from the card\nline two and the popup" {
		t.Fatalf("stored comment = %q", got)
	}
	if got := mirrorOf(r, &r.commentDraft).Peek(); got != "from the card\nline two and the popup" {
		t.Fatalf("the card field holds %q", got)
	}
	if !r.sideOpen || r.active != key {
		t.Fatalf("sideOpen=%v active=%q", r.sideOpen, r.active)
	}
}

func TestCanvasMenuCommentLandsInPopupWithSidebarOpen(t *testing.T) {
	r, _, tt := canvasSelectReader(t, 3)
	clickCanvasAnnot(r, tt, "CSEL0001")
	tt.RightClickAt(canvasPointOf(r, "CSEL0002"))
	settle(tt, 3)
	if err := tt.Click("添加评论…"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	st := sidebarUI(r)
	if r.active != "CSEL0002" || !st.popCommentEl.Valid() {
		t.Fatalf("active=%q popup area=%v", r.active, st.popCommentEl.Valid())
	}
	tt.Type("typed at once")
	settle(tt, 2)
	if r.commentKey != "CSEL0002" || r.commentDraft != "typed at once" {
		t.Fatalf("typing went elsewhere: key=%q draft=%q", r.commentKey, r.commentDraft)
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
	if tt.Focused("批注评论") {
		t.Fatal("escape left the focus in the comment area")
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
	pauseTyping(tt)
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
	pauseTyping(tt)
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

func selectCardOnly(t *testing.T, r *nativeReader, tt *ui.Tester, key string) {
	t.Helper()
	if err := tt.Click("批注 " + key); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.annotPopupKey != "" || sidebarUI(r).popCommentEl.Valid() {
		t.Fatalf("expected sidebar-only selection, got annotPopupKey=%q", r.annotPopupKey)
	}
}

func TestCardCommentEnterNewlineAndAutosaves(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	const key = "CSEL0001"
	selectCardOnly(t, r, tt, key)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Type("first")
	tt.Key(0, ui.KeyEnter)
	tt.Type("second")
	settle(tt, 2)
	if got := storedComment(t, st, key); got != "" {
		t.Fatalf("Enter or typing before pause saved comment early: %q", got)
	}
	if got := mirrorOf(r, &r.commentDraft).Peek(); got != "first\nsecond" {
		t.Fatalf("draft = %q, want %q", got, "first\nsecond")
	}
	pauseTyping(tt)
	if got := storedComment(t, st, key); got != "first\nsecond" {
		t.Fatalf("stored comment = %q, want %q", got, "first\nsecond")
	}
	if !tt.Focused("批注评论") {
		t.Fatal("autosave took focus out of card comment area")
	}
	tt.Type(" more")
	pauseTyping(tt)
	if got := storedComment(t, st, key); got != "first\nsecond more" {
		t.Fatalf("stored comment after typing on = %q", got)
	}
}

func TestCardCommentSavesOnSubmitChord(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	const key = "CSEL0002"
	selectCardOnly(t, r, tt, key)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Type("line one")
	tt.Key(0, ui.KeyEnter)
	tt.Type("line two")
	tt.Key(ui.Cmd, ui.KeyEnter)
	settle(tt, 2)
	if got := storedComment(t, st, key); got != "line one\nline two" {
		t.Fatalf("stored comment = %q, want %q", got, "line one\nline two")
	}
}

func TestCardCommentCommitsOnBlur(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	const key = "CSEL0001"
	selectCardOnly(t, r, tt, key)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Type("blur")
	tt.Key(0, ui.KeyEnter)
	tt.Type("save")
	settle(tt, 2)
	if got := storedComment(t, st, key); got != "" {
		t.Fatalf("comment saved before blur: %q", got)
	}
	if err := tt.Click("批注 CSEL0002"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if got := storedComment(t, st, key); got != "blur\nsave" {
		t.Fatalf("stored comment after blur = %q, want %q", got, "blur\nsave")
	}
}

func TestCardCommentGrowsToSixLines(t *testing.T) {
	r, _, tt := canvasSelectReader(t, 3)
	const key = "CSEL0001"
	selectCardOnly(t, r, tt, key)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	one, ok := tt.Find("批注评论")
	if !ok {
		t.Fatal("card comment field not found")
	}
	if one.H >= 50 {
		t.Fatalf("single-line card comment height = %.0f, expected < 50 (MinHeight(0))", one.H)
	}
	for i := 0; i < 3; i++ {
		tt.Type("line")
		tt.Key(0, ui.KeyEnter)
	}
	settle(tt, 2)
	four, _ := tt.Find("批注评论")
	line := (four.H - one.H) / 3
	if line < 12 {
		t.Fatalf("four lines are %.0f tall, one line is %.0f", four.H, one.H)
	}
	for i := 0; i < 8; i++ {
		tt.Type("line")
		tt.Key(0, ui.KeyEnter)
	}
	settle(tt, 2)
	many, _ := tt.Find("批注评论")
	if want := one.H + 5*line; many.H > want+2 || many.H < want-2 {
		t.Fatalf("twelve lines are %.0f tall, want six lines = %.0f", many.H, want)
	}

	seedComment(t, r, tt, "CSEL0002", "alpha\nbeta\ngamma")
	selectCardOnly(t, r, tt, "CSEL0002")
	three, ok := tt.Find("批注评论")
	if !ok {
		t.Fatal("seeded multiline card comment field not found")
	}
	if want := one.H + 2*line; three.H > want+2 || three.H < want-2 {
		t.Fatalf("seeded three-line comment height = %.0f, want %.0f", three.H, want)
	}
}

func TestCardCommentWaitsForComposition(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	const key = "CSEL0002"
	selectCardOnly(t, r, tt, key)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Type("a")
	tt.Compose("zhu", 3)
	pauseTyping(tt)
	if got := storedComment(t, st, key); strings.Contains(got, "zhu") {
		t.Fatalf("half composed text was saved: %q", got)
	}
	tt.Type("注")
	pauseTyping(tt)
	if got := storedComment(t, st, key); got != "a注" {
		t.Fatalf("stored comment = %q, want %q", got, "a注")
	}
}

func TestCardCommentCancelsAutosaveOnCleanup(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 3)
	const key = "CSEL0001"
	selectCardOnly(t, r, tt, key)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Type("pending")
	r.sideTab = 0
	r.changed()
	settle(tt, 2)
	pauseTyping(tt)
	if got := storedComment(t, st, key); got != "" {
		t.Fatalf("unmounted timer still saved comment: %q", got)
	}
}
