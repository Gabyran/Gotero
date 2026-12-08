package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func issueReaderWithPrefs(t *testing.T, prefs map[string]string) (*nativeReader, *reader.MemoryAnnotations, *ui.Tester) {
	t.Helper()
	doc, done := openReal(t, filepath.Join("..", "reader", "testdata", "en.pdf"))
	st := reader.NewMemoryAnnotations()
	r := newNativeReader(doc, nativeOptions{
		Key:         "ISS114",
		Title:       "en.pdf",
		Author:      "Gabi",
		Store:       st,
		ViewState:   st,
		LibraryID:   1,
		LibraryType: "user",
		Pref: func(key, def string) string {
			if prefs != nil {
				if v, ok := prefs[key]; ok {
					return v
				}
			}
			return def
		},
	})
	r.dispose = done
	t.Cleanup(r.close)
	tt := newV1Tester(t, r.view, 1280, 900)
	settle(tt, 10)
	r.relayout(r.mainPane().viewW)
	settle(tt, 2)
	return r, st, tt
}

func dragChars(t *testing.T, r *nativeReader, tt *ui.Tester, fromIdx, toIdx int) {
	t.Helper()
	pt, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(pt.Chars) <= toIdx {
		t.Fatalf("page text: %v len=%d", err, len(pt.Chars))
	}
	ox, oy := textPageOrigin(r)
	z := r.layout.Zoom
	r0 := pt.Chars[fromIdx].Rect
	r1 := pt.Chars[toIdx].Rect
	x0, y0 := ox+(r0.X0+r0.X1)/2*z, oy+(r0.Y0+r0.Y1)/2*z
	x1, y1 := ox+(r1.X0+r1.X1)/2*z, oy+(r1.Y0+r1.Y1)/2*z
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x1, Y: y1})
	tt.Release(ui.Point{X: x1, Y: y1})
	settle(tt, 3)
}

func TestIssue114HighlightAndUnderlineContinuousMode(t *testing.T) {
	r, _, tt := issueReaderWithPrefs(t, nil)

	// Activate Highlight tool and create two consecutive highlights without re-clicking toolbar.
	if err := tt.Click("高亮"); err != nil {
		t.Fatalf("click highlight tool: %v", err)
	}
	settle(tt, 2)
	if r.tool != toolHighlight {
		t.Fatalf("tool after clicking highlight = %d, want %d", r.tool, toolHighlight)
	}
	dragChars(t, r, tt, 0, 8)
	if r.tool != toolHighlight {
		t.Fatalf("highlight tool auto-disabled after first highlight: got tool=%d", r.tool)
	}
	dragChars(t, r, tt, 12, 22)
	if r.tool != toolHighlight {
		t.Fatalf("highlight tool auto-disabled after second highlight: got tool=%d", r.tool)
	}
	if len(r.annots) != 2 || r.annots[0].Type != nreader.TypeHighlight || r.annots[1].Type != nreader.TypeHighlight {
		t.Fatalf("expected 2 highlights, got %+v", r.annots)
	}

	// Esc exits continuous highlight mode back to select.
	tt.Key(0, ui.KeyEscape)
	settle(tt, 2)
	if r.tool != toolSelect {
		t.Fatalf("Esc did not exit highlight mode: tool=%d", r.tool)
	}

	// Activate Underline tool and create two consecutive underlines without re-clicking toolbar.
	if err := tt.Click("下划线"); err != nil {
		t.Fatalf("click underline tool: %v", err)
	}
	settle(tt, 2)
	if r.tool != toolUnderline {
		t.Fatalf("tool after clicking underline = %d, want %d", r.tool, toolUnderline)
	}
	dragChars(t, r, tt, 25, 34)
	if r.tool != toolUnderline {
		t.Fatalf("underline tool auto-disabled after first underline: got tool=%d", r.tool)
	}
	dragChars(t, r, tt, 36, 45)
	if r.tool != toolUnderline {
		t.Fatalf("underline tool auto-disabled after second underline: got tool=%d", r.tool)
	}
	underlines := 0
	for _, a := range r.annots {
		if a.Type == nreader.TypeUnderline {
			underlines++
		}
	}
	if underlines != 2 {
		t.Fatalf("expected 2 underlines, got %d", underlines)
	}

	// Clicking the active Underline button again exits back to select.
	if err := tt.Click("下划线"); err != nil {
		t.Fatalf("click underline tool again: %v", err)
	}
	settle(tt, 2)
	if r.tool != toolSelect {
		t.Fatalf("re-clicking underline tool did not exit to select: tool=%d", r.tool)
	}
}

func TestIssue114TextBoxToolRespectsAutoDisablePref(t *testing.T) {
	r, _, tt := issueReaderWithPrefs(t, map[string]string{prefAutoDisableTextTool: "false"})
	if err := tt.Click("新增文字"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	ox := pane.canvasX + box.X - pane.scrollX
	oy := pane.canvasY + box.Y - pane.scroll
	pt := ui.Point{X: ox + 120*pane.layout.Zoom, Y: oy + 300*pane.layout.Zoom}
	tt.Press(pt, 0)
	tt.Release(pt)
	settle(tt, 3)
	if r.tool != toolText {
		t.Fatalf("toolText should stay active when prefAutoDisableTextTool=false, got tool=%d", r.tool)
	}
}

func TestIssue115StickyNoteMarkdownPreviewAndEditToggle(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 0)
	closeSidebar(r, tt)
	md := "# 一级标题\n## 二级标题\n第一行\n第二行\n**加粗文字** 与 `内联代码`\n- 列表项一\n- 列表项二"
	a := nreader.Annotation{
		Key:       "NOTE115A",
		Type:      nreader.TypeNote,
		Comment:   md,
		Color:     "#ffd400",
		Page:      0,
		PageLabel: "1",
		Rects:     []pdfapi.Rect{{X0: 140, Y0: 200, X1: 162, Y1: 222}},
	}
	a.SortIndex = nreader.SortIndex(0, 0, a.Rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.wp3bBump()
	settle(tt, 3)

	// Clicking an existing sticky note opens it in Markdown preview mode (not raw editor).
	clickCanvasAnnot(r, tt, "NOTE115A")
	if sidebarUI(r).popCommentEl.Valid() {
		t.Fatal("existing sticky note should open in preview mode, not edit mode")
	}
	texts := tt.Texts()
	for _, raw := range []string{"# 一级标题", "## 二级标题", "**加粗文字**"} {
		if tt.HasText(raw) {
			t.Fatalf("sticky note preview still shows raw markdown %q in texts: %q", raw, texts)
		}
	}
	for _, want := range []string{"一级标题", "二级标题", "加粗文字", "内联代码", "列表项一", "列表项二"} {
		if !tt.HasText(want) {
			t.Fatalf("sticky note preview missing rendered text %q in texts: %q", want, texts)
		}
	}
	if tt.HasText("第一行 第二行") {
		t.Fatalf("multiline sticky note lines were collapsed onto one line: %q", texts)
	}
	h1Rect, ok1 := tt.Find("一级标题")
	h2Rect, ok2 := tt.Find("二级标题")
	if !ok1 || !ok2 || h2Rect.Y <= h1Rect.Y {
		t.Fatalf("headings should stack vertically: h1=%v(%v) h2=%v(%v)", h1Rect, ok1, h2Rect, ok2)
	}

	// Clicking the rendered Markdown preview switches to edit mode with raw Markdown source.
	if err := tt.Click("批注评论"); err != nil {
		t.Fatalf("click sticky note preview: %v", err)
	}
	settle(tt, 4)
	if !sidebarUI(r).popCommentEl.Valid() || !tt.Focused("批注评论") {
		t.Fatal("clicking rendered sticky note preview did not enter edit mode")
	}
	if r.commentDraft != md {
		t.Fatalf("edit draft = %q, want original markdown %q", r.commentDraft, md)
	}

	// Pressing Esc commits and returns to Markdown preview mode.
	tt.Key(0, ui.KeyEscape)
	settle(tt, 4)
	if sidebarUI(r).popCommentEl.Valid() {
		t.Fatal("Esc did not return sticky note to preview mode")
	}
	if !tt.HasText("一级标题") || tt.HasText("# 一级标题") {
		t.Fatalf("after Esc, expected rendered markdown preview, got texts: %q", tt.Texts())
	}
}

func TestIssue115SidebarCardCommentMarkdownAndMultiline(t *testing.T) {
	r, st, tt := canvasSelectReader(t, 0)
	r.sideOpen = true
	r.sideTab = 2
	md := "# 侧栏标题\n第一行\n第二行\n**重点**"
	a := nreader.Annotation{
		Key:       "NOTE115B",
		Type:      nreader.TypeNote,
		Comment:   md,
		Color:     "#ffd400",
		Page:      0,
		PageLabel: "1",
		Rects:     []pdfapi.Rect{{X0: 140, Y0: 260, X1: 162, Y1: 282}},
	}
	a.SortIndex = nreader.SortIndex(0, 0, a.Rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.wp3bBump()
	settle(tt, 4)

	if tt.HasText("# 侧栏标题") || tt.HasText("**重点**") {
		t.Fatalf("sidebar card still shows raw markdown syntax: %q", tt.Texts())
	}
	if tt.HasText("第一行 第二行") {
		t.Fatalf("sidebar card collapsed multiline comment onto one line: %q", tt.Texts())
	}
	for _, want := range []string{"侧栏标题", "重点"} {
		if !tt.HasText(want) {
			t.Fatalf("sidebar card missing rendered text %q: %q", want, tt.Texts())
		}
	}
}

func TestIssue116ImageAreaShowsImmediateActionPopupWithCopyAndSave(t *testing.T) {
	r, _, tt := issueReaderWithPrefs(t, nil)
	closeSidebar(r, tt)

	if err := tt.Click("图片区域"); err != nil {
		t.Fatalf("click image area tool: %v", err)
	}
	settle(tt, 2)
	if r.tool != toolImage {
		t.Fatalf("tool = %d, want toolImage (%d)", r.tool, toolImage)
	}

	pane := r.mainPane()
	box := pane.layout.Pages[0]
	ox := pane.canvasX + box.X - pane.scrollX
	oy := pane.canvasY + box.Y - pane.scroll
	z := pane.layout.Zoom
	p0 := ui.Point{X: ox + 80*z, Y: oy + 120*z}
	p1 := ui.Point{X: ox + 260*z, Y: oy + 260*z}
	tt.Press(p0, 0)
	tt.MoveTo(p1)
	tt.Release(p1)
	settle(tt, 4)

	if len(r.annots) != 1 || r.annots[0].Type != nreader.TypeImage {
		t.Fatalf("expected 1 image annotation, got %+v", r.annots)
	}
	key := r.annots[0].Key
	if r.annotPopupKey != key {
		t.Fatalf("image area selection should immediately open action popup: annotPopupKey=%q, want %q", r.annotPopupKey, key)
	}
	for _, want := range []string{"复制图片", "另存为…", "删除"} {
		if !tt.HasText(want) {
			t.Fatalf("image action popup missing %q in texts: %q", want, tt.Texts())
		}
	}

	if err := tt.Click("复制图片"); err != nil {
		t.Fatalf("click copy image button: %v", err)
	}
	settle(tt, 2)
	if !strings.Contains(r.status, "已复制图片") {
		t.Fatalf("copy image status = %q, want to contain 已复制图片", r.status)
	}
}
