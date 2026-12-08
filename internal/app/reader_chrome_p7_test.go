package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/reader"
)

func saveP7WP1Shot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tt.SetScale(2)
	settle(tt, 4)
	writeShot(t, tt, filepath.Join(dir, name))
	tt.SetScale(1)
	settle(tt, 2)
}

func p7WP1RealReader(t *testing.T) (*App, *nativeReader, *ui.Tester) {
	t.Helper()
	a, ids := rdTabsApp(t, 1)
	st := a.st
	var opened *nativeReader
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		doc, done := openReal(t, filepath.Join("..", "reader", "testdata", "en.pdf"))
		r := newNativeReader(doc, nativeOptions{
			Key:         tab.key,
			Title:       "Attention Is All You Need",
			Author:      "Gabi",
			Store:       reader.NewMemoryAnnotations(),
			ViewState:   st,
			LibraryID:   1,
			LibraryType: "user",
			Notes:       st,
			NoteDB:      st,
			NoteHub:     a.noteHub(),
			OnNoteSaved: a.noteSaved,
			OnShowItem:  a.showItemInLibrary,
			App:         a,
			ThemePref:   st.Pref,
			ThemeSet:    st.SetPref,
			Pref:        st.Pref,
			PrefSet:     st.SetPref,
		})
		r.dispose = done
		t.Cleanup(r.close)
		opened = r
		return r, nil
	}
	tt := newV1Tester(t, a.rootView, 1280, 800)
	a.openTab(ids[0])
	settle(tt, 12)
	if opened == nil {
		t.Fatal("reader tab did not load")
	}
	waitTile(t, opened, tt, 0)
	return a, opened, tt
}

func TestReaderChromeP7ToolbarDisplayFindDarkAndAI(t *testing.T) {
	a, r, tt := p7WP1RealReader(t)

	// 1. Verify 7 annotation tools and single current color dot in toolbar.
	for _, tool := range readerTools {
		if _, ok := tt.Find(tool.name); !ok {
			t.Fatalf("missing toolbar tool %q", tool.name)
		}
	}
	if _, ok := tt.Find("当前颜色"); !ok {
		t.Fatal("missing single current color dot button")
	}
	if _, ok := tt.Find("更多颜色"); ok {
		t.Fatal("old folded more-colors button should not appear on toolbar")
	}
	if _, ok := tt.Find("颜色 #ff6666"); ok {
		t.Fatal("extra color dots should be collapsed behind 当前颜色")
	}

	// Open current color popover and verify all 8 colors appear and pick works.
	if err := tt.Click("当前颜色"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	for _, want := range []string{"黄色", "红色", "绿色", "蓝色", "紫色", "洋红色", "橙色", "灰色"} {
		if !tt.HasText(want) {
			t.Fatalf("missing palette color %q in %v", want, tt.Texts())
		}
	}
	if err := tt.Click(annotColorMenuLabel(r.annotColors(), "#ff6666", "红色")); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if r.pen != "#ff6666" {
		t.Fatalf("pen color = %q, want #ff6666", r.pen)
	}

	// 2. Verify Display menu ("显示") groups.
	if err := tt.Click("显示"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	for _, want := range []string{
		"适应宽度", "适应整页", "自动调整大小",
		"竖向滚动", "横向滚动", "多页滚动",
		"单页视图", "双页视图（无封面）", "双页视图（有封面）",
		"阅读主题", "拆分视图", "打印",
	} {
		if !tt.HasText(want) {
			t.Fatalf("display menu missing %q in %v", want, tt.Texts())
		}
	}
	if err := tt.Click("双页视图（无封面）"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if r.spread != nreader.SpreadOdd {
		t.Fatalf("spread = %d, want SpreadOdd", r.spread)
	}
	if err := tt.Click("显示"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("单页视图"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)

	// 3. Verify "AI 问答" button opens right pane on AI Q&A tab.
	if err := tt.Click("AI 问答"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if !r.notes.open || r.contextTab() != paneAIChat {
		t.Fatalf("QA button state: open=%v tab=%q", r.notes.open, r.contextTab())
	}

	// Light screenshot (1280x800 @2x)
	r.pickPen("#ffd400")
	r.tool = toolHighlight
	settle(tt, 4)
	saveP7WP1Shot(t, tt, "p7-wp1-reader-light.png")

	// 4. Verify Find bar (⌘F) shows "第 N 处，共 M 处" and "没找到".
	tt.Key(ui.Cmd, ui.KeyF)
	settle(tt, 2)
	if !r.isFindOpen() {
		t.Fatal("Cmd+F did not open find bar")
	}
	r.query = "the"
	r.runSearch()
	r.changed()
	settle(tt, 3)
	wantMatch := fmt.Sprintf("第 %d 处，共 %d 处", r.hitIdx+1, len(r.hits))
	if len(r.hits) == 0 || !tt.HasText(wantMatch) {
		t.Fatalf("find counter %q missing (hits=%d) in %v", wantMatch, len(r.hits), tt.Texts())
	}
	saveP7WP1Shot(t, tt, "p7-wp1-reader-find.png")

	r.query = "zzzznotfound999"
	r.runSearch()
	r.changed()
	settle(tt, 2)
	if !tt.HasText("没找到") {
		t.Fatalf("not-found text missing in %v", tt.Texts())
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if r.isFindOpen() {
		t.Fatal("Done did not close find bar")
	}

	// 5. Verify Dark mode uses neutral gray page background and renders dark shot.
	r.notes.open = false
	tt.SetDark(true)
	settle(tt, 8)
	waitTile(t, r, tt, 0)
	if r.themeID != "dark" || r.pageTheme == nil {
		t.Fatalf("dark theme not active: id=%q theme=%+v", r.themeID, r.pageTheme)
	}
	bg := r.pageTheme.Background
	if bg == [3]uint8{0, 0, 0} || (bg[2]-bg[0] > 12) {
		t.Fatalf("dark page bg %v should be neutral gray, not pure black or blue", bg)
	}
	saveP7WP1Shot(t, tt, "p7-wp1-reader-dark.png")
	_ = a
}
