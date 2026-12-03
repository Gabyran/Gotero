package wordint

import (
	"context"
	"errors"
	"testing"
)

func CmdTestSession(t *testing.T, doc *cmdDocument) (*Session, *fakeLibrary, *fakeRenderer, *cmdDialogs) {
	t.Helper()
	lib := &fakeLibrary{}
	rend := &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}}
	dlgs := &cmdDialogs{fakeDialogs: &fakeDialogs{prefsOK: true}}
	deps := Deps{
		Library:      lib,
		Renderer:     rend,
		Dialogs:      dlgs,
		DefaultStyle: func() (string, string) { return "s1", "zh-CN" },
	}
	return NewSession(deps, doc, "fake"), lib, rend, dlgs
}

func TestCmdSessionAddFieldCannotInsert(t *testing.T) {
	doc := CmdFakeDoc()
	no := false
	doc.canInsert = &no
	session, _, _, _ := CmdTestSession(t, doc)

	field, err := session.AddField(true)
	if field != nil {
		t.Fatal("不能插入时仍然返回了字段")
	}
	var userErr *UserError
	if !errors.As(err, &userErr) {
		t.Fatalf("错误 = %v，期望 *UserError", err)
	}
	if userErr.Text != "这里不能插入引文" {
		t.Fatalf("错误文本 = %q", userErr.Text)
	}
	if len(doc.fields) != 0 {
		t.Fatalf("字段数 = %d，期望 0", len(doc.fields))
	}
}

func TestCmdSessionAddFieldCursorReplace(t *testing.T) {
	doc := CmdFakeDoc()
	session, _, _, _ := CmdTestSession(t, doc)
	existing := FakeDocAddField(doc.fakeDocument, FieldTypeField, "TEMP", "旧")
	doc.cursor = existing

	doc.answers = []int{1}
	field, err := session.AddField(true)
	if !errors.Is(err, ErrUserCancelled) {
		t.Fatalf("取消后错误 = %v，期望 ErrUserCancelled", err)
	}
	if field != nil {
		t.Fatal("取消后不应该返回字段")
	}
	if len(doc.alerts) != 1 {
		t.Fatalf("弹窗 = %+v", doc.alerts)
	}
	if doc.alerts[0].text != "这会替换当前的引文，要继续吗" {
		t.Fatalf("弹窗文本 = %q", doc.alerts[0].text)
	}

	doc.answers = []int{0}
	field, err = session.AddField(true)
	if err != nil {
		t.Fatalf("确认后 AddField: %v", err)
	}
	if field != existing {
		t.Fatal("确认后没有复用光标所在的字段")
	}
	if len(doc.fields) != 1 {
		t.Fatalf("字段数 = %d，期望 1", len(doc.fields))
	}
	if existing.setCodeCalls != 0 {
		t.Fatal("复用已有字段时不应该重写 TEMP")
	}
}

func TestCmdSessionCiteNewFieldCancelDeletes(t *testing.T) {
	doc := CmdFakeDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	session, _, _, _ := CmdTestSession(t, doc)
	ctx := context.Background()
	if _, err := session.Init(ctx, false, true); err != nil {
		t.Fatalf("Init: %v", err)
	}

	citations, err := session.Cite(ctx, nil)
	if !errors.Is(err, ErrUserCancelled) {
		t.Fatalf("Cite 错误 = %v，期望 ErrUserCancelled", err)
	}
	if citations != nil {
		t.Fatalf("Cite 返回 = %+v", citations)
	}
	if len(doc.fields) != 1 || !doc.fields[0].deleted {
		t.Fatalf("新字段没有被删除: %+v", doc.fields)
	}
}

func TestCmdSessionCitePlaceholderField(t *testing.T) {
	doc := CmdFakeDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	session, _, _, _ := CmdTestSession(t, doc)
	ctx := context.Background()
	if _, err := session.Init(ctx, false, true); err != nil {
		t.Fatalf("Init: %v", err)
	}
	placeholder := FakeDocAddField(doc.fakeDocument, FieldTypeField, "TEMP", "")

	if _, err := session.Cite(ctx, placeholder); !errors.Is(err, ErrUserCancelled) {
		t.Fatalf("Cite 错误 = %v，期望 ErrUserCancelled", err)
	}
	if !placeholder.deleted {
		t.Fatal("占位字段取消后没有被删除")
	}
}

func TestCmdSessionCiteDialogItems(t *testing.T) {
	uriCN := "http://zotero.org/users/1/items/CN"
	uriEN := "http://zotero.org/users/1/items/EN"
	doc := CmdFakeDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	session, lib, _, dlgs := CmdTestSession(t, doc)
	ctx := context.Background()
	if _, err := session.Init(ctx, false, true); err != nil {
		t.Fatalf("Init: %v", err)
	}

	cn := FakeLibItem(11, "CN", uriCN)
	cn.CSL = map[string]any{
		"id":              11,
		"type":            "book",
		"title":           "中文书",
		"container-title": "中文集",
		"author": []any{
			map[string]any{"family": "张三"},
			map[string]any{"family": "李四"},
			map[string]any{"family": "王五"},
		},
		"issued": map[string]any{"date-parts": []any{[]any{2020}}},
	}
	en := FakeLibItem(12, "EN", uriEN)
	en.CSL = map[string]any{
		"id":    12,
		"type":  "book",
		"title": "English Book",
		"author": []any{
			map[string]any{"family": "Smith"},
			map[string]any{"family": "Jones"},
			map[string]any{"family": "Brown"},
		},
		"issued": map[string]any{"date-parts": []any{[]any{1997}}},
	}
	lib.items = []*Item{cn, en}

	base := SessionTestCitationData("c1", "", "",
		CitationItemData{URIs: []string{uriCN}, Locator: "7", Label: "page"},
		CitationItemData{URIs: []string{uriEN}},
	)
	field := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestCitationCode(t, base), "")

	var got CitationDialogRequest
	dlgs.citationFn = func(_ context.Context, req CitationDialogRequest) ([]CitationDialogItem, bool, error) {
		got = req
		return nil, false, nil
	}
	if _, err := session.Cite(ctx, field); !errors.Is(err, ErrUserCancelled) {
		t.Fatalf("Cite 错误 = %v，期望 ErrUserCancelled", err)
	}
	if len(got.Items) != 2 {
		t.Fatalf("对话框条目数 = %d，期望 2", len(got.Items))
	}
	first := got.Items[0]
	if first.Ref != "0" || first.ItemID != 11 {
		t.Fatalf("第一条 = %+v", first)
	}
	if first.Title != "中文书" || first.Container != "中文集" || first.Year != "2020" {
		t.Fatalf("第一条题录 = %+v", first)
	}
	if first.Creators != "张三李四等" {
		t.Fatalf("中文作者 = %q", first.Creators)
	}
	if first.Locator != "7" || first.Label != "page" {
		t.Fatalf("第一条 locator = %q/%q", first.Locator, first.Label)
	}
	second := got.Items[1]
	if second.Ref != "1" || second.ItemID != 12 {
		t.Fatalf("第二条 = %+v", second)
	}
	if second.Creators != "Smith et al." {
		t.Fatalf("英文作者 = %q", second.Creators)
	}
	if second.Year != "1997" {
		t.Fatalf("年份 = %q", second.Year)
	}
	if field.deleted {
		t.Fatal("已有字段取消后不应该删除")
	}
}
