package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

func TestIssue96TextAnnotClickOutsideSavesContentAndDragCreatesBox(t *testing.T) {
	r, st, tt := textAnnotReader(t, false)
	if err := tt.Click("新增文字"); err != nil {
		t.Fatal(err)
	}
	ox, oy := textPageOrigin(r)
	z := r.layout.Zoom

	// Drag to create a custom-sized text box.
	x0, y0 := ox+80*z, oy+160*z
	x1, y1 := ox+340*z, oy+260*z
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x1, Y: y1})
	tt.Release(ui.Point{X: x1, Y: y1})
	settle(tt, 3)

	if len(r.annots) != 1 || r.annots[0].Type != nreader.TypeText {
		t.Fatalf("annots = %+v", r.annots)
	}
	gotRect := r.annots[0].Rects[0]
	if gotRect.W() < 240 || gotRect.H() < 90 {
		t.Fatalf("dragged rect = %+v, want ~260x100", gotRect)
	}
	if r.textEditKey == "" {
		t.Fatal("expected text editor to be open after creation")
	}

	// Type text and immediately click outside the text box (no extra settle before click).
	tt.Type("点击外部保存不丢失")
	tt.Press(ui.Point{X: ox + 20*z, Y: oy + 20*z}, 0)
	tt.Release(ui.Point{X: ox + 20*z, Y: oy + 20*z})
	settle(tt, 3)

	if r.textEditKey != "" {
		t.Fatalf("text editor still open: %q", r.textEditKey)
	}
	if len(r.annots) != 1 || r.annots[0].Comment != "点击外部保存不丢失" {
		t.Fatalf("annotation after click outside = %+v", r.annots)
	}
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil || len(list) != 1 || list[0].Data.AnnotationComment != "点击外部保存不丢失" {
		t.Fatalf("stored = %+v err=%v", list, err)
	}
}

func TestIssue96TextResizeHandleOuterCornerWorks(t *testing.T) {
	r, st, tt, rect := textDragReader(t)
	ox, oy := textPageOrigin(r)
	z := r.layout.Zoom

	// First click selects the text annotation.
	cx := ox + (rect.X0+rect.X1)/2*z
	cy := oy + (rect.Y0+rect.Y1)/2*z
	tt.Press(ui.Point{X: cx, Y: cy}, 0)
	tt.Release(ui.Point{X: cx, Y: cy})
	settle(tt, 2)
	if r.active != "TXTDRAG1" {
		t.Fatalf("active = %q", r.active)
	}

	// Click 4px OUTSIDE the bottom-right corner (inside the outer quadrant of the corner handle).
	hx := ox + rect.X1*z + 4
	hy := oy + rect.Y1*z + 4
	tt.MoveTo(ui.Point{X: hx, Y: hy})
	settle(tt, 2)
	if tt.Cursor() != style.CursorResizeNWSE {
		t.Fatalf("cursor over outer corner handle = %v, want ResizeNWSE", tt.Cursor())
	}
	tt.Press(ui.Point{X: hx, Y: hy}, 0)
	tt.MoveTo(ui.Point{X: hx + 40, Y: hy + 24})
	settle(tt, 1)
	if !r.textDrag.active || r.textDrag.mode != textDragResizing || r.textDrag.corner != 2 {
		t.Fatalf("outer corner handle did not start resize: %+v", r.textDrag)
	}
	tt.Release(ui.Point{X: hx + 40, Y: hy + 24})
	settle(tt, 2)
	got := textAnnotRect(t, r)
	if got.W() <= rect.W()+25/z || got.H() <= rect.H()+15/z {
		t.Fatalf("rect did not grow: got %+v orig %+v", got, rect)
	}
	stored := textStoredRect(t, r, st)
	if !nearCoord(stored.W(), got.W()) || !nearCoord(stored.H(), got.H()) {
		t.Fatalf("stored = %+v want %+v", stored, got)
	}
}

func TestIssue96NoWhiteFlashOnAnnotations(t *testing.T) {
	r, _, tt := eraserReader(t)
	waitTile(t, r, tt, 0)
	key := r.pageRequest(0).Key()
	origEntry := r.bmps[key]
	if origEntry == nil {
		t.Fatal("expected rendered page tile")
	}

	// 1. Ink annotation does not drop or stale the page bitmap.
	ox, oy := textPageOrigin(r)
	drawTestInk(t, r, tt, ox+100, oy+260)
	if e := r.bmps[key]; e != origEntry || e.stale {
		t.Fatalf("ink invalidated bitmap: entry=%v stale=%v", e != nil, e != nil && e.stale)
	}

	// 2. Text annotation create + edit does not drop or stale the page bitmap.
	if !r.addTextAt(0, nreader.Point{X: 120, Y: 320}) {
		t.Fatal("addTextAt failed")
	}
	r.textEditDraft = "不闪烁"
	r.finishTextEdit()
	if e := r.bmps[key]; e != origEntry || e.stale {
		t.Fatalf("text annotation invalidated bitmap: entry=%v stale=%v", e != nil, e != nil && e.stale)
	}

	// 3. Highlight marks bitmap stale in-place (never drops bitmap to nil -> zero white flash).
	p, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(p.Chars) < 10 {
		t.Fatalf("page text: %v len=%d", err, len(p.Chars))
	}
	sel, err := r.tl.Select(context.Background(), nreader.Locator{Page: 0, Offset: 0}, nreader.Locator{Page: 0, Offset: 8})
	if err != nil || sel.Empty() {
		t.Fatalf("select: %v", err)
	}
	r.sel = sel
	r.addAnnotation(nreader.TypeHighlight)
	if e := r.bmps[key]; e == nil {
		t.Fatal("highlight dropped page bitmap -> would cause white flash!")
	} else if !e.stale {
		t.Fatal("expected highlight to mark page bitmap stale for in-place update")
	}
	if len(r.pendingMarkup) == 0 {
		t.Fatal("expected pendingMarkup for frame-0 highlight preview")
	}
	// After pumping scheduler, stale clears and bitmap stays valid in-place.
	for i := 0; i < 40; i++ {
		settle(tt, 1)
		if e := r.bmps[key]; e != nil && !e.stale {
			break
		}
	}
	if e := r.bmps[key]; e == nil || e.stale {
		t.Fatalf("stale bitmap did not refresh: %+v", e)
	}
	if len(r.pendingMarkup) != 0 {
		t.Fatalf("pendingMarkup not cleared after refresh: %+v", r.pendingMarkup)
	}
}

func TestIssue96ToolCursorsAndEraserHoverRedraw(t *testing.T) {
	r, _, tt := eraserReader(t)
	ox, oy := textPageOrigin(r)
	z := r.layout.Zoom

	// Find a real text character position and a blank margin position on page 0.
	pt, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(pt.Chars) == 0 {
		t.Fatalf("page text: %v", err)
	}
	ch := pt.Chars[0].Rect
	textX := ox + (ch.X0+ch.X1)/2*z
	textY := oy + (ch.Y0+ch.Y1)/2*z
	blankX := ox + 8*z
	blankY := oy + 8*z

	// Highlight tool: blank -> default (+ colored dot overlay), over text -> I-beam (CursorText).
	r.tool = toolHighlight
	tt.MoveTo(ui.Point{X: blankX, Y: blankY})
	settle(tt, 2)
	if !r.toolCur.on || r.toolCur.overText {
		t.Fatalf("blank hover state = %+v", r.toolCur)
	}
	if tt.Cursor() != style.CursorDefault {
		t.Fatalf("highlight over blank cursor = %v, want Default", tt.Cursor())
	}
	tt.MoveTo(ui.Point{X: textX, Y: textY})
	settle(tt, 2)
	if !r.toolCur.on || !r.toolCur.overText {
		t.Fatalf("text hover state = %+v", r.toolCur)
	}
	if tt.Cursor() != style.CursorText {
		t.Fatalf("highlight over text cursor = %v, want CursorText", tt.Cursor())
	}

	// Ink tool: crosshair cursor + overlay tracking.
	r.tool = toolInk
	tt.MoveTo(ui.Point{X: blankX + 20, Y: blankY + 20})
	settle(tt, 2)
	if tt.Cursor() != style.CursorCrosshair {
		t.Fatalf("ink cursor = %v, want Crosshair", tt.Cursor())
	}

	// Eraser tool: hover InputPointerMove returns true so mygo schedules smooth vsync frames.
	r.tool = toolEraser
	box := r.layout.Pages[0]
	pageLocalX := box.X - r.scrollX + 80*z
	pageLocalY := box.Y - r.scroll + 120*z
	if !r.pointerMove(pageLocalX, pageLocalY) {
		t.Fatal("eraser hover InputPointerMove returned false (would freeze/stutter cursor ring)")
	}
	if !r.eraser.on {
		t.Fatal("eraser cursor not active on page hover")
	}
	prevPt := r.eraser.pt
	if !r.pointerMove(pageLocalX+40, pageLocalY+20) {
		t.Fatal("second eraser hover InputPointerMove returned false")
	}
	if r.eraser.pt == prevPt {
		t.Fatal("eraser cursor position did not update on hover move")
	}
}

func TestIssue96ClickExistingHighlightOpensActionPopup(t *testing.T) {
	r, st, tt := eraserReader(t)
	waitTile(t, r, tt, 0)
	rects := []pdfapi.Rect{{X0: 100, Y0: 220, X1: 300, Y1: 236}}
	a := nreader.Annotation{
		Key:       "HI96POP1",
		Type:      nreader.TypeHighlight,
		Text:      "Highlighted sample text",
		Page:      0,
		PageLabel: "1",
		Rects:     rects,
		Color:     "#ffd400",
	}
	a.SortIndex = nreader.SortIndex(0, 0, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	settle(tt, 2)

	ox, oy := textPageOrigin(r)
	z := r.layout.Zoom
	cx := ox + 180*z
	cy := oy + 228*z

	// Single click on existing highlight selects it and opens action popup.
	tt.Press(ui.Point{X: cx, Y: cy}, 0)
	tt.Release(ui.Point{X: cx, Y: cy})
	settle(tt, 2)
	if r.active != "HI96POP1" || r.annotPopupKey != "HI96POP1" {
		t.Fatalf("active=%q popup=%q", r.active, r.annotPopupKey)
	}
	if _, ok := tt.Find("批注快捷操作"); !ok {
		t.Fatal("annotation action popup missing after clicking highlight")
	}

	// Change color from the popup.
	if err := tt.Click("批注颜色 #ff6666"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if r.annots[0].Color != "#ff6666" {
		t.Fatalf("color = %q, want #ff6666", r.annots[0].Color)
	}

	// Convert highlight to underline from the popup.
	if err := tt.Click("转为下划线"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if r.annots[0].Type != nreader.TypeUnderline {
		t.Fatalf("type = %q, want underline", r.annots[0].Type)
	}

	// Delete annotation from the popup.
	if err := tt.Click("删除批注"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if len(r.annots) != 0 {
		t.Fatalf("annotation survived delete: %+v", r.annots)
	}
	if r.annotPopupKey != "" {
		t.Fatalf("popup still open: %q", r.annotPopupKey)
	}
	if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 0 {
		t.Fatalf("stored = %d, want 0", len(list))
	}
}

func TestIssue96ImageAreaTooltipDescribesFeature(t *testing.T) {
	for _, tool := range readerTools {
		if tool.id == toolImage {
			if !strings.Contains(tool.tip, "图片批注") && !strings.Contains(tool.tip, "截图") {
				t.Fatalf("image tool tooltip unclear: %q", tool.tip)
			}
			return
		}
	}
	t.Fatal("toolImage not found in readerTools")
}

func TestIssue96DragAcrossHighlightSelectsTextAndLivePreviewWorks(t *testing.T) {
	r, st, tt := eraserReader(t)
	pt, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(pt.Chars) < 20 {
		t.Fatalf("page text: %v len=%d", err, len(pt.Chars))
	}
	// Create an existing highlight covering the first few characters.
	sel, err := r.tl.Select(context.Background(), nreader.Locator{Page: 0, Offset: 0}, nreader.Locator{Page: 0, Offset: 10})
	if err != nil || sel.Empty() {
		t.Fatalf("select: %v", err)
	}
	rects := sel.Rects[0]
	a := nreader.Annotation{Key: "HI96DRAG", Type: nreader.TypeHighlight, Text: sel.Text, Page: 0, PageLabel: "1", Rects: rects, Color: "#ffd400"}
	a.SortIndex = nreader.SortIndex(0, 0, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	settle(tt, 2)

	ox, oy := textPageOrigin(r)
	z := r.layout.Zoom
	r0 := pt.Chars[0].Rect
	r1 := pt.Chars[15].Rect
	x0, y0 := ox+(r0.X0+r0.X1)/2*z, oy+(r0.Y0+r0.Y1)/2*z
	x1, y1 := ox+(r1.X0+r1.X1)/2*z, oy+(r1.Y0+r1.Y1)/2*z

	// Dragging in toolSelect over the existing highlight still selects text rather than opening annotPopup.
	r.tool = toolSelect
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x1, Y: y1})
	tt.Release(ui.Point{X: x1, Y: y1})
	settle(tt, 2)
	if r.sel.Empty() {
		t.Fatal("dragging across existing highlight should still select text")
	}
	if r.annotPopupKey != "" {
		t.Fatalf("annotPopup should not open on drag selection: %q", r.annotPopupKey)
	}

	// Highlight tool shows live selection rects mid-drag before release.
	r.sel = nreader.Selection{}
	r.tool = toolHighlight
	r.pen = "#5fb236"
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x1, Y: y1})
	settle(tt, 2)
	if !r.drag || r.sel.Empty() || len(r.sel.Rects[0]) == 0 {
		t.Fatalf("expected live highlight selection mid-drag: drag=%v sel=%+v", r.drag, r.sel)
	}
	tt.Release(ui.Point{X: x1, Y: y1})
	settle(tt, 2)
	if len(r.annots) != 2 || r.annots[1].Type != nreader.TypeHighlight {
		t.Fatalf("annots after highlight drag = %+v", r.annots)
	}

	// Underline tool also previews mid-drag and saves underline on release.
	r.tool = toolUnderline
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x1, Y: y1})
	settle(tt, 2)
	if !r.drag || r.sel.Empty() {
		t.Fatalf("expected live underline selection mid-drag")
	}
	tt.Release(ui.Point{X: x1, Y: y1})
	settle(tt, 2)
	foundUnderline := false
	for _, an := range r.annots {
		if an.Type == nreader.TypeUnderline {
			foundUnderline = true
		}
	}
	if !foundUnderline {
		t.Fatalf("underline annotation not created: %+v", r.annots)
	}
}

func TestIssue96EraserElementDeletesTextAndNoteAndRespectsFilter(t *testing.T) {
	r, st, tt := eraserReader(t)
	addTextAnnotation(t, r, st, "TX96ERA1", 0, []pdfapi.Rect{{X0: 100, Y0: 260, X1: 240, Y1: 310}}, "待擦除文本")
	noteRect := pdfapi.Rect{X0: 120, Y0: 360, X1: 142, Y1: 382}
	note := nreader.Annotation{Key: "NT96ERA1", Type: nreader.TypeNote, Page: 0, PageLabel: "1", Rects: []pdfapi.Rect{noteRect}, Color: "#ffd400"}
	note.SortIndex = nreader.SortIndex(0, 0, note.Rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(note)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	settle(tt, 2)

	ox, oy := textPageOrigin(r)
	z := r.layout.Zoom

	// Disable text erasing -> text stays, note gets erased.
	r.toggleEraserTarget(eraseTargetText)
	r.tool = toolEraser
	tt.Press(ui.Point{X: ox + 150*z, Y: oy + 285*z}, 0)
	tt.MoveTo(ui.Point{X: ox + 130*z, Y: oy + 370*z})
	tt.Release(ui.Point{X: ox + 130*z, Y: oy + 370*z})
	settle(tt, 2)
	if len(r.annots) != 1 || r.annots[0].Key != "TX96ERA1" {
		t.Fatalf("expected only text annotation to remain, got %+v", r.annots)
	}

	// Re-enable text erasing -> text gets erased on click.
	r.toggleEraserTarget(eraseTargetText)
	tt.Press(ui.Point{X: ox + 150*z, Y: oy + 285*z}, 0)
	tt.Release(ui.Point{X: ox + 150*z, Y: oy + 285*z})
	settle(tt, 2)
	if len(r.annots) != 0 {
		t.Fatalf("expected text annotation to be erased, got %+v", r.annots)
	}
}
