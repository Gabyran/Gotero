package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func TestEmptyStateFirstRunAndActions(t *testing.T) {
	a := emptyApp(t)
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()

	for _, want := range []string{
		"开始建立你的文献库",
		"从 Zotero 完整迁移，或按 DOI / ISBN 添加第一篇文献。",
		"从 Zotero 迁移…",
		"按标识符添加",
		"新建条目",
		"也可以直接把 PDF、EPUB 或 .bib 文件拖进这里",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in first-run empty state: %v", want, tt.Texts())
		}
	}

	if err := tt.Click("按标识符添加"); err != nil {
		t.Fatalf("click add by identifier: %v", err)
	}
	tt.Frame()
	if !a.look.open || !a.look.sig().open.Peek() {
		t.Fatalf("lookup popover did not open: open=%v sig=%v", a.look.open, a.look.sig().open.Peek())
	}
	a.look.sig().open.Set(false)
	tt.Frame()

	var newBtnBounds ui.Rect
	foundNewBtn := false
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == "新建条目" && n.Bounds.Y > 100 {
			newBtnBounds = n.Bounds
			foundNewBtn = true
			break
		}
	}
	if !foundNewBtn {
		t.Fatalf("empty-state 新建条目 button not found in access tree: %+v", tt.AccessAll())
	}
	tt.ClickAt(rectMid(newBtnBounds))
	tt.Frame()
	if got := len(a.sig().items.Peek()); got != 1 {
		t.Fatalf("expected 1 item after new item, got %d", got)
	}
	if tt.HasText("开始建立你的文献库") {
		t.Fatalf("first-run empty state still visible after adding item: %v", tt.Texts())
	}
}

func TestEmptyStateFilteredZeroResultsAndClear(t *testing.T) {
	a, _ := searchApp(t)
	a.layout.collections = true
	a.layout.tags = true
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()

	// Combine quick search and tag selection to trigger zero results.
	a.srch.tags = map[string]bool{"novela": true}
	quick(a, store.ModeFields, "zzzz-no-match-zzzz")
	tt.Frame()

	if len(a.sig().items.Peek()) != 0 {
		t.Fatalf("expected 0 items, got %d", len(a.sig().items.Peek()))
	}
	for _, want := range []string{"没有匹配的条目", "清除全部筛选", "打开高级搜索…"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in filtered empty state: %v", want, tt.Texts())
		}
	}
	if !tt.HasText("关键词“zzzz-no-match-zzzz”") || !tt.HasText("已选 1 个标签") {
		t.Fatalf("expected filter summary in subtitle, got: %v", tt.Texts())
	}

	if err := tt.Click("清除全部筛选"); err != nil {
		t.Fatalf("click clear all filters: %v", err)
	}
	tt.Frame()

	if a.srch.text != "" || a.sv().text.Peek() != "" {
		t.Fatalf("quick search not cleared: text=%q sig=%q", a.srch.text, a.sv().text.Peek())
	}
	if len(a.srch.tags) != 0 {
		t.Fatalf("tags not cleared: %v", a.srch.tags)
	}
	if got := len(a.sig().items.Peek()); got != 3 {
		t.Fatalf("expected 3 items restored, got %d", got)
	}
	if tt.HasText("没有匹配的条目") {
		t.Fatalf("filtered empty state still shown after clear: %v", tt.Texts())
	}

	// Saved search with zero results should also show State B and recover on clear.
	ssKey, err := a.st.SaveSearch("", "EmptySavedSearch", []store.Condition{{Condition: "title", Operator: "contains", Value: "nothing-here"}})
	if err != nil {
		t.Fatal(err)
	}
	ss, err := a.st.SavedSearchByKey(ssKey)
	if err != nil || ss == nil {
		t.Fatalf("saved search %q: %v", ssKey, err)
	}
	a.loadSaved()
	a.selectScope("search", ss.ID, ss.Name)
	tt.Frame()
	if !tt.HasText("没有匹配的条目") {
		t.Fatalf("expected filtered empty state for empty saved search: %v", tt.Texts())
	}
	if err := tt.Click("清除全部筛选"); err != nil {
		t.Fatalf("clear saved search filter: %v", err)
	}
	tt.Frame()
	if got := len(a.sig().items.Peek()); got != 3 {
		t.Fatalf("expected library items restored from saved search, got %d", got)
	}
}

func TestEmptyStateScopesCollectionTrashDuplicatesUnfiled(t *testing.T) {
	a := emptyApp(t)
	// Add one item in a second collection so totalItems > 0 while target scopes are empty.
	putBook(t, a, "Sample Book", "Author", "2024")
	collID := putColl(t, a, "COLL0001", "Empty Reading")
	tt := newV1Tester(t, a.mainTestView, 1240, 780)

	// State C: Empty Collection
	a.selectScope("coll", collID, "Empty Reading")
	tt.Frame()
	for _, want := range []string{
		"该分类还没有条目",
		"可以从「我的文库」拖拽条目到此分类，或直接拖入 PDF 文件。",
		"按标识符添加",
		"新建条目",
	} {
		if !tt.HasText(want) {
			t.Fatalf("collection empty state missing %q: %v", want, tt.Texts())
		}
	}

	// State D: Empty Trash
	a.selectScope("lib", store.CollTrash, tr(trashName))
	tt.Frame()
	for _, want := range []string{
		"回收站为空",
		"移入回收站的条目会暂时保留在这里，可随时还原。",
	} {
		if !tt.HasText(want) {
			t.Fatalf("trash empty state missing %q: %v", want, tt.Texts())
		}
	}

	// State E1: Empty Duplicates
	a.selectScope("lib", store.CollDuplicates, tr(dupName))
	tt.Frame()
	for _, want := range []string{
		"没有重复条目",
		"当前文库中未发现重复文献。",
	} {
		if !tt.HasText(want) {
			t.Fatalf("duplicates empty state missing %q: %v", want, tt.Texts())
		}
	}

	// State E2: Empty Unfiled (assign the sample book to collID so unfiled has 0 items)
	rows, err := a.st.ListItems(store.CollAll, "title", false, 0)
	if err != nil || len(rows) == 0 {
		t.Fatalf("list items: %v (%d)", err, len(rows))
	}
	if _, err := a.st.AddToCollection(collID, []int64{rows[0].ID}); err != nil {
		t.Fatal(err)
	}
	a.selectScope("lib", store.CollUnfiled, tr(unfiledName))
	tt.Frame()
	for _, want := range []string{
		"没有未分类条目",
		"所有条目都已归入分类。",
	} {
		if !tt.HasText(want) {
			t.Fatalf("unfiled empty state missing %q: %v", want, tt.Texts())
		}
	}
}

func TestTagPanelQuickClearButton(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()

	// Initially no tag is selected, so quick-clear should be hidden.
	if tt.HasText("清除") {
		t.Fatalf("tag quick-clear should not be visible before selection: %v", tt.Texts())
	}

	if err := tt.Click("小说"); err != nil {
		t.Fatalf("select tag: %v", err)
	}
	tt.Frame()

	if len(a.srch.tags) != 1 || !a.srch.tags["小说"] {
		t.Fatalf("expected tag selected, got %v", a.srch.tags)
	}
	if len(a.sig().items.Peek()) != 3 {
		t.Fatalf("expected 3 items after tag filter, got %d", len(a.sig().items.Peek()))
	}
	if !tt.HasText("已选 1") || !tt.HasText("清除") {
		t.Fatalf("expected selected count and quick-clear button: %v", tt.Texts())
	}

	if err := tt.Click("清除标签筛选"); err != nil {
		t.Fatalf("click tag quick-clear: %v", err)
	}
	tt.Frame()

	if len(a.srch.tags) != 0 {
		t.Fatalf("expected tags cleared, got %v", a.srch.tags)
	}
	if len(a.sig().items.Peek()) != 4 {
		t.Fatalf("expected all 4 items restored, got %d", len(a.sig().items.Peek()))
	}
	if tt.HasText("已选 1") {
		t.Fatalf("selected count should disappear after clear: %v", tt.Texts())
	}
}
