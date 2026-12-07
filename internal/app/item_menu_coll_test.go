package app

import (
	"slices"
	"testing"
)

func TestItemMenuAddToSubcollection(t *testing.T) {
	f := newWP2BLibFixture(t)
	f.click("Bajo la niebla")
	f.rightClick("Bajo la niebla")
	if !f.tt.HasText("添加到分类") {
		t.Fatalf("no add to collection: %v", f.tt.Texts())
	}
	if err := wp2bChoosePopover(f.tt, "添加到分类", "Poesía", "Posguerra"); err != nil {
		t.Fatalf("choose subcollection: %v", err)
	}
	f.tt.Frame()
	if got := f.collItems("POSGUE01"); !slices.Equal(got, []string{"ITEMBBBB"}) {
		t.Fatalf("added %v", got)
	}
	if got := f.collItems("POESIA01"); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Fatalf("parent changed %v", got)
	}
}

func TestItemMenuRemoveFromCollection(t *testing.T) {
	f := newWP2BLibFixture(t)
	f.click("Poesía")
	f.tt.Frame()
	f.click("Cantos de la orilla")
	f.rightClick("Cantos de la orilla")
	if !f.tt.HasText("从分类中移除条目…") {
		t.Fatalf("no remove item: %v", f.tt.Texts())
	}
	if err := f.tt.Click("从分类中移除条目…"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if f.tt.HasText("您确定要从分类中移除所选的条目吗？") {
		f.click("移除")
	}
	if got := f.collItems("POESIA01"); len(got) != 0 {
		t.Fatalf("still in collection: %v", got)
	}
	rows, err := f.a.st.ListItems(0, "title", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r.ID == f.item["ITEMCCCC"] {
			found = true
		}
	}
	if !found {
		t.Fatalf("item left the library")
	}
}

func countTop(t *testing.T, f *wp2bLibFixture) int {
	t.Helper()
	r, err := f.a.st.Query(`SELECT count(*) AS n FROM items WHERE deleted=0 AND parent=0`)
	if err != nil || !r.Next() {
		t.Fatalf("count: %v", err)
	}
	return int(r.Int("n"))
}

func TestItemMenuDuplicateItem(t *testing.T) {
	f := newWP2BLibFixture(t)
	before := countTop(t, f)
	f.click("Arco de la niebla")
	f.rightClick("Arco de la niebla")
	if !f.tt.HasText("创建条目副本") {
		t.Fatalf("no duplicate item: %v", f.tt.Texts())
	}
	if err := f.tt.Click("创建条目副本"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if got := countTop(t, f); got != before+1 {
		t.Fatalf("items %d, want %d", got, before+1)
	}
	d := f.a.sig().detail.Peek()
	if d == nil || d.Title != "Arco de la niebla" {
		t.Fatalf("detail %+v", d)
	}
	if f.a.sig().selID.Peek() == f.item["ITEMAAAA"] {
		t.Fatalf("still on the original item")
	}
	if got := fieldText(d, "date"); got != "1966" {
		t.Fatalf("date %q", got)
	}
	if len(d.Attachments) != 0 || len(d.Notes) != 0 {
		t.Fatalf("children copied: %d %d", len(d.Attachments), len(d.Notes))
	}
	if d.ID == 0 || d.ID == f.item["ITEMAAAA"] {
		t.Fatalf("selected %d", d.ID)
	}
}

func TestItemMenuDuplicateAndConvert(t *testing.T) {
	f := newWP2BLibFixture(t)
	before := countTop(t, f)
	f.click("Arco de la niebla")
	f.rightClick("Arco de la niebla")
	if !f.tt.HasText("创建图书章节") {
		t.Fatalf("no 创建图书章节: %v", f.tt.Texts())
	}
	if f.tt.HasText("从章节创建图书") {
		t.Fatalf("book shows 从章节创建图书")
	}
	if err := f.tt.Click("创建图书章节"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if got := countTop(t, f); got != before+1 {
		t.Fatalf("items %d, want %d", got, before+1)
	}
	d := f.a.sig().detail.Peek()
	if d == nil || d.Type != "bookSection" {
		t.Fatalf("detail %+v", d)
	}
	if f.a.sig().selID.Peek() == f.item["ITEMAAAA"] {
		t.Fatalf("still on the book")
	}
	if got := fieldText(d, "bookTitle"); got != "Arco de la niebla" {
		t.Fatalf("bookTitle %q", got)
	}

	f.rightClick("(无标题)")
	if !f.tt.HasText("从章节创建图书") {
		t.Fatalf("no 从章节创建图书: %v", f.tt.Texts())
	}
	if err := f.tt.Click("从章节创建图书"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if got := countTop(t, f); got != before+2 {
		t.Fatalf("items %d, want %d", got, before+2)
	}
	d = f.a.sig().detail.Peek()
	if d == nil || d.Type != "book" || d.Title != "Arco de la niebla" {
		t.Fatalf("detail %+v", d)
	}
}
