package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func flowStoredComment(t *testing.T, store *flowTestStore, key string) string {
	t.Helper()
	list, err := store.annots.Annotations(context.Background(), "ATTFLOW1")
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

func flowPauseTyping(tt *ui.Tester) {
	tt.Advance(commentSaveDelay + 50*time.Millisecond)
	flowSettle(tt, 3)
}

func flowSetupAnnotReader(t *testing.T) (*flowReader, *flowTestStore, *ui.Tester, string) {
	t.Helper()
	store := newFlowTestStore()
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	dragAcross(tt, r.rowRects[2], r.rowRects[2], 0.05, 0.4, 0.5, 0.5)
	flowSettle(tt, 3)
	if err := tt.Click("标记颜色 #ffd400"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	if len(r.annots) != 1 {
		t.Fatalf("annots = %d", len(r.annots))
	}
	key := r.annots[0].Key
	r.setActive("")
	flowSettle(tt, 2)
	return r, store, tt, key
}

func flowClickAnnotInBody(r *flowReader, tt *ui.Tester, rowIdx int) {
	row := r.rowRects[rowIdx]
	tt.ClickAt(ui.Point{X: row.X + row.W*0.2, Y: row.Y + row.H*0.5})
	flowSettle(tt, 4)
}

func TestFlowClickAnnotKeepsSidebarClosedAndSwitchesWhenOpen(t *testing.T) {
	r, _, tt, key := flowSetupAnnotReader(t)
	r.setSideOpen(false)
	r.setSideTab(0)
	flowSettle(tt, 3)

	dragAcross(tt, r.rowRects[3], r.rowRects[3], 0.05, 0.4, 0.45, 0.5)
	flowSettle(tt, 3)
	if _, ok := tt.Find("批注评论"); ok {
		t.Fatal("text selection bar should not show comment area")
	}
	if r.selBarH != flowBarH {
		t.Fatalf("text selection bar height = %.1f, want %.1f", r.selBarH, float32(flowBarH))
	}
	r.clearSelection()
	flowSettle(tt, 2)

	flowClickAnnotInBody(r, tt, 2)
	if r.active != key {
		t.Fatalf("active = %q, want %q", r.active, key)
	}
	if r.sideOpen {
		t.Fatal("clicking annotation opened closed sidebar")
	}
	if _, ok := tt.Find("评论"); ok {
		t.Fatal("selection bar still shows standalone 评论 button when annotation is selected")
	}
	if _, ok := tt.Find("批注评论"); !ok {
		t.Fatal("selection bar missing inline comment area")
	}

	r.setActive("")
	r.setSideOpen(true)
	r.setSideTab(0)
	flowSettle(tt, 3)
	flowClickAnnotInBody(r, tt, 2)
	if !r.sideOpen || r.sideTab != 1 {
		t.Fatalf("sideOpen=%v sideTab=%d, want true and 1", r.sideOpen, r.sideTab)
	}
	if _, ok := tt.Find("批注 " + key); !ok {
		t.Fatal("sidebar did not switch to annotation card")
	}
}

func TestFlowInlineCommentTypingPauseEnterAndNoDelete(t *testing.T) {
	r, store, tt, key := flowSetupAnnotReader(t)
	r.setSideOpen(false)
	flowSettle(tt, 3)

	flowClickAnnotInBody(r, tt, 2)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	tt.Type("zhuye")
	tt.Key(0, ui.KeyBackspace)
	flowSettle(tt, 2)
	if len(r.annots) != 1 {
		t.Fatal("backspace in comment area deleted the annotation")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Type("er")
	flowSettle(tt, 2)
	if got := flowStoredComment(t, store, key); got != "" {
		t.Fatalf("comment saved before typing paused: %q", got)
	}
	flowPauseTyping(tt)
	if got := flowStoredComment(t, store, key); got != "zhuy\ner" {
		t.Fatalf("stored comment = %q, want %q", got, "zhuy\ner")
	}
	if !tt.Focused("批注评论") {
		t.Fatal("saving on pause took focus out of comment area")
	}
	tt.Type(" more")
	flowPauseTyping(tt)
	if got := flowStoredComment(t, store, key); got != "zhuy\ner more" {
		t.Fatalf("stored comment after typing on = %q", got)
	}
	if r.sideOpen {
		t.Fatal("inline commenting opened sidebar")
	}
}

func TestFlowInlineCommentGrowsToSixLines(t *testing.T) {
	r, _, tt, _ := flowSetupAnnotReader(t)
	r.setSideOpen(false)
	flowSettle(tt, 3)

	flowClickAnnotInBody(r, tt, 2)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	one, _ := tt.Find("批注评论")
	for i := 0; i < 3; i++ {
		tt.Type("line")
		tt.Key(0, ui.KeyEnter)
	}
	flowSettle(tt, 2)
	four, _ := tt.Find("批注评论")
	line := (four.H - one.H) / 3
	if line < 12 {
		t.Fatalf("four lines %.0f tall, one line %.0f", four.H, one.H)
	}
	for i := 0; i < 8; i++ {
		tt.Type("line")
		tt.Key(0, ui.KeyEnter)
	}
	flowSettle(tt, 2)
	many, _ := tt.Find("批注评论")
	if want := one.H + 5*line; many.H > want+2 || many.H < want-2 {
		t.Fatalf("twelve lines %.0f tall, want six lines %.0f", many.H, want)
	}
}

func TestFlowInlineCommentSavesOnSubmitChord(t *testing.T) {
	r, store, tt, key := flowSetupAnnotReader(t)
	r.setSideOpen(false)
	flowSettle(tt, 3)

	flowClickAnnotInBody(r, tt, 2)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	tt.Type("chord")
	tt.Key(ui.Cmd, ui.KeyEnter)
	flowSettle(tt, 2)
	if got := flowStoredComment(t, store, key); got != "chord" {
		t.Fatalf("stored comment = %q, want %q", got, "chord")
	}
}

func TestFlowInlineCommentWaitsForComposition(t *testing.T) {
	r, store, tt, key := flowSetupAnnotReader(t)
	r.setSideOpen(false)
	flowSettle(tt, 3)

	flowClickAnnotInBody(r, tt, 2)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	tt.Type("a")
	tt.Compose("zhu", 3)
	flowPauseTyping(tt)
	if got := flowStoredComment(t, store, key); strings.Contains(got, "zhu") {
		t.Fatalf("half composed text was saved: %q", got)
	}
	tt.Type("注")
	flowPauseTyping(tt)
	if got := flowStoredComment(t, store, key); got != "a注" {
		t.Fatalf("stored comment = %q, want %q", got, "a注")
	}
}

func TestFlowInlineCommentSavesOnBlurAndClose(t *testing.T) {
	r, store, tt, key := flowSetupAnnotReader(t)
	r.setSideOpen(false)
	flowSettle(tt, 3)

	flowClickAnnotInBody(r, tt, 2)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	tt.Type("left by clicking away")
	away := ui.Point{X: r.listRect.X + r.listRect.W/2, Y: r.listRect.Y + r.listRect.H - 40}
	tt.ClickAt(away)
	flowSettle(tt, 4)
	if got := flowStoredComment(t, store, key); got != "left by clicking away" {
		t.Fatalf("stored comment after blur = %q", got)
	}
	if r.active != "" {
		t.Fatalf("clicking away kept selection: %q", r.active)
	}

	flowClickAnnotInBody(r, tt, 2)
	if err := tt.Click("批注评论"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 3)
	tt.Type(" before close")
	r.close()
	if got := flowStoredComment(t, store, key); got != "left by clicking away before close" {
		t.Fatalf("stored comment on close = %q", got)
	}
}

func TestFlowInlineCommentEscapeSavesKeepsSelectionAndFocusesBody(t *testing.T) {
	r, store, tt, key := flowSetupAnnotReader(t)
	r.setSideOpen(false)
	flowSettle(tt, 3)

	flowClickAnnotInBody(r, tt, 2)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	tt.Type("esc note")
	tt.Key(0, ui.KeyEscape)
	flowSettle(tt, 3)
	if got := flowStoredComment(t, store, key); got != "esc note" {
		t.Fatalf("stored comment = %q", got)
	}
	if r.active != key {
		t.Fatalf("escape dropped selection: active=%q", r.active)
	}
	if tt.Focused("批注评论") {
		t.Fatal("escape left focus in comment area")
	}
	if !r.listEl.Focused() {
		t.Fatal("escape did not return focus to body")
	}
	if r.popCommentEl.Valid() {
		t.Fatal("comment should rest as note after escape")
	}
	if !tt.HasExactText("esc note") {
		t.Fatalf("cinnabar note missing: %v", tt.Texts())
	}
}

func TestFlowInlineCommentShowsWrittenNoteAndReopensAtEnd(t *testing.T) {
	r, store, tt, key := flowSetupAnnotReader(t)
	r.setAnnotComment(key, "written before")
	r.setSideOpen(false)
	flowSettle(tt, 3)

	flowClickAnnotInBody(r, tt, 2)
	if r.popCommentEl.Valid() {
		t.Fatal("written comment should rest as note, not open field")
	}
	if !tt.HasExactText("written before") {
		t.Fatalf("popup does not show written comment: %v", tt.Texts())
	}
	if err := tt.Click("批注评论"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	if !r.popCommentEl.Valid() || !tt.Focused("批注评论") {
		t.Fatal("clicking note did not open comment field for editing")
	}
	tt.Type(", and after")
	flowPauseTyping(tt)
	if got := flowStoredComment(t, store, key); got != "written before, and after" {
		t.Fatalf("stored comment = %q, want %q", got, "written before, and after")
	}
}

func TestFlowInlineCommentExternalAndReadOnlyCannotEdit(t *testing.T) {
	r, store, tt, key := flowSetupAnnotReader(t)
	r.setAnnotComment(key, "from someone else")
	r.annots[0].External = true
	r.setSideOpen(false)
	r.notifyAnnotsChanged()
	flowSettle(tt, 3)

	flowClickAnnotInBody(r, tt, 2)
	if !tt.HasExactText("from someone else") {
		t.Fatalf("external comment not shown: %v", tt.Texts())
	}
	_ = tt.Click("批注评论")
	flowSettle(tt, 4)
	if r.popCommentEl.Valid() {
		t.Fatal("external annotation opened comment field")
	}
	if got := flowStoredComment(t, store, key); got != "from someone else" {
		t.Fatalf("stored comment = %q", got)
	}

	roStore := newFlowTestStore()
	ro := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", roStore, func(o *flowOptions) {
		o.ReadOnly = true
	})
	ro.sideOpen = false
	roTT := newV1Tester(t, ro.view, 1000, 700)
	flowSettle(roTT, 10)
	ch := ro.chapterAt(0)
	b := ch.doc.Blocks[1]
	pos, si, pl, ok := ro.positionForParts([]flowSelPart{{Block: 1, DocStart: b.Start, DocEnd: b.Start + 6}})
	if !ok {
		t.Fatal("position failed")
	}
	ro.annots = []flowAnnot{{
		Key: "ROKEY001", Type: "highlight", Color: "#ffd400", Text: "Primer",
		Comment: "readonly note", Raw: pos, SortIndex: si, Page: pl, chapter: -1,
	}}
	ro.resolveAnnot(&ro.annots[0])
	ro.marksDirty = true
	ro.ensureMarks()
	ro.notifyAnnotsChanged()
	flowSettle(roTT, 4)
	flowClickAnnotInBody(ro, roTT, 2)
	if !roTT.HasExactText("readonly note") {
		t.Fatalf("readonly comment not shown: %v", roTT.Texts())
	}
	_ = roTT.Click("批注评论")
	flowSettle(roTT, 4)
	if ro.popCommentEl.Valid() {
		t.Fatal("read-only reader opened comment field")
	}
}

func TestFlowAddNoteAndContextMenuCommentFocusInlineWithoutSidebar(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	r.setSideOpen(false)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)

	dragAcross(tt, r.rowRects[2], r.rowRects[2], 0.05, 0.4, 0.45, 0.5)
	flowSettle(tt, 3)
	if err := tt.Click("加笔记"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	if r.sideOpen {
		t.Fatal("加笔记 opened sidebar")
	}
	if len(r.annots) != 1 || r.active != r.annots[0].Key {
		t.Fatalf("annots=%d active=%q", len(r.annots), r.active)
	}
	if !tt.Focused("批注评论") {
		t.Fatal("加笔记 did not focus inline comment area")
	}
	tt.Type("from add note")
	flowPauseTyping(tt)
	if got := flowStoredComment(t, store, r.annots[0].Key); got != "from add note" {
		t.Fatalf("stored comment = %q", got)
	}

	dragAcross(tt, r.rowRects[3], r.rowRects[3], 0.05, 0.4, 0.45, 0.5)
	flowSettle(tt, 3)
	if err := tt.Click("标记颜色 #5fb236"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	var secondKey string
	for _, a := range r.annots {
		if a.Key != r.annots[0].Key {
			secondKey = a.Key
		}
	}
	r.setActive("")
	flowSettle(tt, 2)
	row3 := r.rowRects[3]
	tt.RightClickAt(ui.Point{X: row3.X + row3.W*0.2, Y: row3.Y + row3.H*0.5})
	flowSettle(tt, 3)
	if err := tt.ChooseMenuItem("加/改评论"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	if r.sideOpen {
		t.Fatal("context menu 加/改评论 opened sidebar")
	}
	if r.active != secondKey || !tt.Focused("批注评论") {
		t.Fatalf("active=%q want %q, focused=%v", r.active, secondKey, tt.Focused("批注评论"))
	}
	tt.Type("from context menu")
	flowPauseTyping(tt)
	if got := flowStoredComment(t, store, secondKey); got != "from context menu" {
		t.Fatalf("stored comment = %q", got)
	}
}

func TestFlowInlineAndCardShareDraftAndCardTextAreaBehavior(t *testing.T) {
	r, store, tt, key := flowSetupAnnotReader(t)
	r.setSideOpen(true)
	r.setSideTab(1)
	flowSettle(tt, 3)

	flowClickAnnotInBody(r, tt, 2)
	if !r.cardCommentEl.Valid() || !r.popCommentEl.Valid() {
		t.Fatalf("card=%v pop=%v", r.cardCommentEl.Valid(), r.popCommentEl.Valid())
	}
	r.cardCommentEl.Focus()
	flowSettle(tt, 2)
	tt.Type("line1")
	tt.Key(0, ui.KeyEnter)
	tt.Type("line2")
	flowSettle(tt, 2)
	if got := r.sig().commentDraft.Peek(); got != "line1\nline2" {
		t.Fatalf("shared draft = %q", got)
	}
	if got := flowStoredComment(t, store, key); got != "" {
		t.Fatalf("card saved before pause: %q", got)
	}
	flowPauseTyping(tt)
	if got := flowStoredComment(t, store, key); got != "line1\nline2" {
		t.Fatalf("stored comment after card pause = %q", got)
	}
	if !r.cardCommentEl.Focused() {
		t.Fatal("card comment field lost focus on autosave")
	}
	if r.popCommentEl.Valid() {
		t.Fatal("inline bar should rest as note after card saves")
	}

	tt.Type(" chord")
	tt.Key(ui.Cmd, ui.KeyEnter)
	flowSettle(tt, 2)
	if got := flowStoredComment(t, store, key); got != "line1\nline2 chord" {
		t.Fatalf("stored comment after card Cmd+Enter = %q", got)
	}

	tt.Type(" blur")
	r.sideEl.Focus(ui.FocusOptions{PreventScroll: true})
	flowSettle(tt, 3)
	if got := flowStoredComment(t, store, key); got != "line1\nline2 chord blur" {
		t.Fatalf("stored comment after card blur = %q", got)
	}

	if err := tt.Click("line1\nline2 chord blur"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	if !r.popCommentEl.Valid() {
		t.Fatal("clicking inline note did not reopen inline editor")
	}
	tt.Type(" + pop")
	flowPauseTyping(tt)
	if got := flowStoredComment(t, store, key); got != "line1\nline2 chord blur + pop" {
		t.Fatalf("stored comment = %q", got)
	}
	if got := r.sig().commentDraft.Peek(); got != "line1\nline2 chord blur + pop" {
		t.Fatalf("card draft = %q", got)
	}
}

func TestFlowInlineBarGrowsUpwardNearViewBottom(t *testing.T) {
	var body strings.Builder
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&body, "<p>Párrafo número %d con varias palabras claras para llenar líneas.</p>", i)
	}
	store := newFlowTestStore()
	r := flowReaderOpts(t, buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: body.String()}}), "application/epub+zip", store, nil)
	r.setSideOpen(false)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)

	targetRow := -1
	var targetRect ui.Rect
	viewBot := r.listRect.Y + r.listRect.H
	for idx, rect := range r.rowRects {
		if idx < 2 || rect.H <= 0 {
			continue
		}
		if rect.Y >= r.listRect.Y+260 && rect.Y+rect.H <= viewBot-20 {
			if targetRow < 0 || rect.Y > targetRect.Y {
				targetRow = idx
				targetRect = rect
			}
		}
	}
	if targetRow < 0 {
		t.Fatalf("no paragraph near view bottom: listRect=%+v rows=%+v", r.listRect, r.rowRects)
	}
	dragAcross(tt, targetRect, targetRect, 0.05, 0.4, 0.5, 0.5)
	flowSettle(tt, 3)
	if err := tt.Click("标记颜色 #ffd400"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	if !r.popCommentEl.Valid() {
		t.Fatal("inline comment area not shown")
	}
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	before, _ := tt.Find("批注评论")
	if before.Y+before.H > targetRect.Y {
		t.Fatalf("bar sits below bottom-near paragraph: field bottom %.0f, row top %.0f", before.Y+before.H, targetRect.Y)
	}
	for i := 0; i < 4; i++ {
		tt.Type("line")
		tt.Key(0, ui.KeyEnter)
	}
	flowSettle(tt, 3)
	after, _ := tt.Find("批注评论")
	if after.H <= before.H {
		t.Fatal("inline comment area did not grow")
	}
	if d := (after.Y + after.H) - (before.Y + before.H); d > 1 || d < -1 {
		t.Fatalf("inline bar bottom moved by %.1f while growing; should grow upward", d)
	}
	if after.Y+after.H > viewBot || after.Y < r.listRect.Y {
		t.Fatalf("grown comment area outside viewport: after=%+v list=%+v", after, r.listRect)
	}
}

func TestFlowUndoneCommentStaysUndoneAfterLeaving(t *testing.T) {
	r, store, tt, key := flowSetupAnnotReader(t)
	r.setSideOpen(false)
	flowSettle(tt, 3)

	flowClickAnnotInBody(r, tt, 2)
	if err := tt.Focus("批注评论"); err != nil {
		t.Fatal(err)
	}
	tt.Type("draft")
	flowPauseTyping(tt)
	if got := flowStoredComment(t, store, key); got != "draft" {
		t.Fatalf("stored comment before undo = %q", got)
	}
	tt.Key(0, ui.KeyEscape)
	flowSettle(tt, 3)

	r.undoAnnot()
	flowSettle(tt, 3)
	if got := flowStoredComment(t, store, key); got != "" {
		t.Fatalf("stored comment after undo = %q, want empty", got)
	}
	if got := r.sig().commentDraft.Peek(); got != "" {
		t.Fatalf("comment draft signal after undo = %q, want empty", got)
	}
	r.setActive("")
	flowSettle(tt, 3)
	if got := flowStoredComment(t, store, key); got != "" {
		t.Fatalf("stored comment after leaving undone annot = %q, want empty", got)
	}

	r.redoAnnot()
	flowSettle(tt, 3)
	if got := flowStoredComment(t, store, key); got != "draft" {
		t.Fatalf("stored comment after redo = %q, want %q", got, "draft")
	}
	if got := r.sig().commentDraft.Peek(); got != "draft" {
		t.Fatalf("comment draft signal after redo = %q, want %q", got, "draft")
	}
	r.setActive("")
	flowSettle(tt, 3)
	if got := flowStoredComment(t, store, key); got != "draft" {
		t.Fatalf("stored comment after leaving redone annot = %q, want %q", got, "draft")
	}
}
