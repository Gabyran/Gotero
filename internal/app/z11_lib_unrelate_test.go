package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/store"
)

func TestZ11LibItemMenuUnrelateItems(t *testing.T) {
	prev := i18n.Requested()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() {
		i18n.SetLocale(prev)
	})

	f := newWP2BLibFixture(t)
	a := f.item["ITEMAAAA"]
	b := f.item["ITEMBBBB"]
	c := f.item["ITEMCCCC"]
	d := f.item["ITEMDDDD"]

	if err := f.a.st.AddRelated(a, b); err != nil {
		t.Fatal(err)
	}
	if err := f.a.st.AddRelated(a, d); err != nil {
		t.Fatal(err)
	}
	f.a.wp2bRefreshLibrary(0)
	f.tt.Frame()

	f.click("Arco de la niebla")
	singleMenu := wp2bInspectItemMenu(t, f, a)
	if slices.Contains(singleMenu, "取消关联条目") {
		t.Fatalf("single selection should hide 取消关联条目: %v", singleMenu)
	}

	f.click("Arco de la niebla")
	f.clickWith(ui.Cmd, "Cantos de la orilla")
	unrelatedMenu := wp2bInspectItemMenu(t, f, a)
	if slices.Contains(unrelatedMenu, "取消关联条目") {
		t.Fatalf("unrelated multi-selection [A, C] should hide 取消关联条目: %v", unrelatedMenu)
	}

	f.click("Arco de la niebla")
	f.clickWith(ui.Shift, "Bajo la niebla")
	if f.a.wp2bChosenLen() != 2 {
		t.Fatalf("expected 2 selected items, got %d", f.a.wp2bChosenLen())
	}
	f.rightClick("Bajo la niebla")
	menu := f.tt.Texts()
	assertMenuOrder(t, menu, []string{"合并条目…", "关联条目", "取消关联条目", "复制引文"})

	if err := wp2bChoosePopover(f.tt, "取消关联条目"); err != nil {
		t.Fatalf("click 取消关联条目: %v; texts=%v", err, f.tt.Texts())
	}
	f.tt.Frame()

	relA, err := f.a.st.RelatedItems(a)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(relA, b) {
		t.Fatalf("A still related to B after unrelate: %v", relA)
	}
	if !slices.Contains(relA, d) {
		t.Fatalf("A lost unrelated external relation D: %v", relA)
	}
	relB, err := f.a.st.RelatedItems(b)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(relB, a) {
		t.Fatalf("B still related to A after unrelate: %v", relB)
	}
	_ = c

	if _, err := f.a.st.AddToCollection(f.coll["NOVELA01"], []int64{a}); err != nil {
		t.Fatal(err)
	}
	f.click("Arco de la niebla")
	f.tt.Frame()
	if got := f.a.relatedRows(a); len(got) != 1 || got[0].ID != d {
		t.Fatalf("relatedRows(A) after unrelate = %v, want only D (%d)", got, d)
	}
	f.click("Novela")
	f.tt.Frame()
	f.click("Arco de la niebla")
	f.tt.Frame()
	if f.tt.HasText("Bajo la niebla") {
		t.Fatalf("detail panel did not clear unrelated item B; texts=%v", f.tt.Texts())
	}
	f.a.selectScope("lib", store.CollAll, tr(libName))
	f.a.wp2bRefreshLibrary(0)
	f.tt.Frame()

	if err := f.a.st.AddRelated(a, b); err != nil {
		t.Fatal(err)
	}
	f.a.setUILanguage(i18n.EnUS)
	f.tt.Frame()
	f.click("Arco de la niebla")
	f.clickWith(ui.Shift, "Bajo la niebla")
	f.rightClick("Bajo la niebla")
	if !slices.Contains(f.tt.Texts(), "Unrelate Items") {
		t.Fatalf("English menu missing Unrelate Items: %v", f.tt.Texts())
	}
}
