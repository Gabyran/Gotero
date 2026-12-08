package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func p7WP2Reader(t *testing.T, withAI bool) (*App, *nativeReader, *reader.MemoryAnnotations, *ui.Tester) {
	t.Helper()
	a := testApp(t)
	if withAI {
		if err := a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{
			{ID: "p7", Name: "TestAI", BaseURL: "https://example.com/v1", Key: "sk-test", Models: []string{"gpt-test"}},
		})); err != nil {
			t.Fatal(err)
		}
		if err := a.st.SetPref(aichat.PrefDefault, "p7/gpt-test"); err != nil {
			t.Fatal(err)
		}
	}
	st := reader.NewMemoryAnnotations()
	doc, err := pdfapi.Demo{Pages: 8, Title: "Split PDF"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "split.pdf",
		Store:       st,
		ViewState:   st,
		LibraryID:   1,
		LibraryType: "user",
		App:         a,
		Notes:       a.st,
		NoteDB:      a.st,
		Translate: func(ctx context.Context, s string, next bool) (trResult, error) {
			if next {
				return trResult{Text: "另一个译文", Service: "另一个服务"}, nil
			}
			return trResult{Text: "译文：" + s, Service: "假服务"}, nil
		},
	})
	t.Cleanup(r.close)
	themedView := func() {
		c := ui.Current()
		th := a.styledTheme(c.Theme())
		ui.Themed(th).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			r.view()
		})
	}
	tt := newV1Tester(t, themedView, 1280, 800)
	settle(tt, 8)
	return a, r, st, tt
}

func seedP7Annot(t *testing.T, r *nativeReader, st annotStore, key, kind, text, comment, color string, offset int, tags ...string) {
	t.Helper()
	rects := []pdfapi.Rect{{X0: 72, Y0: float32(100 + offset), X1: 320, Y1: float32(114 + offset)}}
	a := nreader.Annotation{
		Key:          key,
		Type:         kind,
		Text:         text,
		Comment:      comment,
		Color:        color,
		Page:         0,
		PageLabel:    "1",
		Rects:        rects,
		Tags:         tags,
		DateAdded:    "2026-12-04T00:00:00Z",
		DateModified: "2026-12-04T00:00:00Z",
	}
	a.SortIndex = nreader.SortIndex(0, offset, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
}

func TestReaderPopupButtonsAndAskAI(t *testing.T) {
	needsAnnotCore(t)
	_, r, st, tt := p7WP2Reader(t, true)
	rdDragSelectFirstLine(t, tt, r)
	selectedText := strings.Join(strings.Fields(r.sel.Text), " ")
	if selectedText == "" {
		t.Fatal("empty selection")
	}

	// Assert all 7 popup actions + color row are visible.
	for _, want := range []string{"高亮", "下划线", "评论", "复制", "翻译", "AI 问答", "更多操作", "颜色"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("popup missing %q: %v", want, tt.Texts())
		}
	}
	for _, col := range r.annotColors() {
		if _, ok := tt.Find("选区颜色 " + col.Value); !ok {
			t.Fatalf("popup missing color dot %s", col.Value)
		}
	}

	// Clicking ⋯ reveals 加入生词本 and 添加至笔记.
	if err := tt.Click("更多操作"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.HasText("加入生词本") || !tt.HasText("添加至笔记") {
		t.Fatalf("popup more menu missing expected items: %v", tt.Texts())
	}
	tt.CloseMenu()
	settle(tt, 2)

	// Clicking AI 问答 opens right pane AI Q&A tab with selected text carried in.
	if err := tt.Click("AI 问答"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if !r.notes.open || r.contextTab() != paneAIChat {
		t.Fatalf("AI 问答 did not open AI tab: open=%v tab=%q", r.notes.open, r.contextTab())
	}
	gotSel, _ := r.aiSelection()
	if gotSel != selectedText {
		t.Fatalf("aiSelection = %q, want %q", gotSel, selectedText)
	}
	short := selectedText
	if len([]rune(short)) > 14 {
		short = string([]rune(short)[:14]) + "…"
	}
	if !tt.HasText("选中「" + short + "」") {
		t.Fatalf("AI composer missing selected text chip %q: %v", short, tt.Texts())
	}

	// Clicking 评论 creates an annotation, switches sidebar to 批注, and focuses comment input.
	r.notes.open = false
	r.changed()
	settle(tt, 2)
	rdDragSelectFirstLine(t, tt, r)
	if err := tt.Click("评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 1 {
		t.Fatalf("评论 created %d annotations, want 1", len(list))
	}
	if !r.sideOpen || r.sideTab != 2 {
		t.Fatalf("评论 did not open annotations sidebar: sideOpen=%v sideTab=%d", r.sideOpen, r.sideTab)
	}
	if !tt.Focused("批注评论") {
		t.Fatalf("comment field not focused after 评论")
	}
}

func TestReaderSidebarTabsCountFilterAndCardSelection(t *testing.T) {
	needsAnnotCore(t)
	_, r, st, tt := p7WP2Reader(t, false)
	seedP7Annot(t, r, st, "P7ANN001", nreader.TypeHighlight, "这里的匹配程度用点积来算", "与缩放点积注意力一致", "#ffd400", 0, "方法")
	seedP7Annot(t, r, st, "P7ANN002", nreader.TypeUnderline, "免得数值太大推到梯度很小的区域", "回头看附录推导", "#ff6666", 40)
	seedP7Annot(t, r, st, "P7ANN003", nreader.TypeHighlight, "多个头各自在不同的子空间里看", "", "#2ea8e5", 80, "综述用")
	r.loadAnnotations()
	r.sideOpen = true
	r.sideTab = 2
	r.active = ""
	r.annotSel = annotSelection{}
	settle(tt, 6)

	// Sidebar tabs show labels and annotation count.
	for _, want := range []string{"目录", "缩略图", "批注", "3", "搜索批注", "筛选批注"} {
		if !tt.HasText(want) {
			if _, ok := tt.Find(want); !ok {
				t.Fatalf("sidebar missing %q: %v", want, tt.Texts())
			}
		}
	}

	// Filter criteria are collapsed until 筛选批注 is clicked.
	if _, ok := tt.Find("筛选颜色 #ffd400"); ok {
		t.Fatalf("filter bar expanded before clicking filter button")
	}
	if err := tt.Click("筛选批注"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if _, ok := tt.Find("筛选颜色 #ffd400"); !ok {
		t.Fatalf("filter bar did not open after clicking 筛选批注: %v", tt.Texts())
	}
	if err := tt.Click("筛选批注"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)

	// Unselected cards hide operations and editing inputs.
	for _, hidden := range []string{"加到笔记", "复制引用", "改颜色", "更多操作", "批注评论", "添加标签"} {
		if _, ok := tt.Find(hidden); ok {
			t.Fatalf("unselected card unexpectedly shows %q", hidden)
		}
	}
	if !tt.HasText("这里的匹配程度用点积来算") || !tt.HasText("与缩放点积注意力一致") {
		t.Fatalf("unselected card missing text/comment: %v", tt.Texts())
	}

	// Clicking a card reveals its operations.
	if err := tt.Click("批注 P7ANN001"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	for _, want := range []string{"加到笔记", "复制引用", "标签", "改颜色", "更多操作", "批注评论", "添加标签"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("selected card missing %q: %v", want, tt.Texts())
		}
	}

	// Delete is inside ⋯ and requires confirmation.
	if err := tt.Click("更多操作"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	for _, want := range []string{"改颜色", "编辑原文", "删除批注…"} {
		if !tt.HasText(want) {
			t.Fatalf("card more menu missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("删除批注…"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.HasText("确定要删除选中的批注吗？") {
		t.Fatalf("delete confirmation dialog did not appear: %v", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if len(r.annots) != 3 {
		t.Fatalf("cancel deleted annotation, remaining=%d", len(r.annots))
	}

	// Confirm delete actually removes the annotation and updates the count.
	if err := tt.Click("更多操作"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("删除批注…"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if len(r.annots) != 2 {
		t.Fatalf("confirm did not delete annotation, remaining=%d", len(r.annots))
	}
	if !tt.HasText("2") {
		t.Fatalf("tab count did not update to 2: %v", tt.Texts())
	}
}

func TestReaderSidebarP7Screenshots(t *testing.T) {
	_, r, st, tt := p7WP2Reader(t, true)
	seedP7Annot(t, r, st, "SHOT0001", nreader.TypeHighlight, "这里的匹配程度用点积来算，算完再做一次 softmax，得到一组加起来等于一的权重。", "跟 Luong 2015 的乘法注意力是一回事，只多了缩放。", "#ffd400", 0, "方法")
	seedP7Annot(t, r, st, "SHOT0002", nreader.TypeUnderline, "免得数值太大，把 softmax 推到梯度很小的区域。", "为什么除 √dk 不除 dk？回头看附录。", "#ff6666", 40)
	seedP7Annot(t, r, st, "SHOT0003", nreader.TypeHighlight, "多个头各自在不同的子空间里看", "", "#2ea8e5", 80, "综述用")
	seedP7Annot(t, r, st, "SHOT0004", nreader.TypeNote, "", "表 2 的 BLEU 对比可以放进综述第二节。", "#f19837", 120)
	r.loadAnnotations()
	r.sideOpen = true
	r.sideTab = 2
	r.active = "SHOT0001"
	r.annotSel.keys = []string{"SHOT0001"}
	settle(tt, 6)
	rdDragSelectFirstLine(t, tt, r)
	r.active = "SHOT0001"
	r.annotSel.keys = []string{"SHOT0001"}
	settle(tt, 4)

	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	tt.SetScale(2)
	tt.SetDark(false)
	settle(tt, 4)
	writeShot(t, tt, filepath.Join(dir, "p7-wp2-reader-light.png"))

	tt.SetDark(true)
	settle(tt, 4)
	writeShot(t, tt, filepath.Join(dir, "p7-wp2-reader-dark.png"))
}
