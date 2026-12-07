//go:build mygo_v0_pending

package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNewSavedSearchSavesFromSidebar(t *testing.T) {
	a, _ := searchApp(t)
	a.newSavedSearch()
	if !a.srch.adv.creating || a.srch.adv.name != "未命名" || len(a.srch.adv.conds) != 1 {
		t.Fatalf("new saved search state %+v", a.srch.adv)
	}
	tt := ui.NewTester(a.advView, 720, 560)
	if !tt.HasText("名称:") {
		t.Fatalf("name field missing: %v", tt.Texts())
	}
	tt.Frame()
	a.srch.adv.name = "我的搜索"
	a.srch.adv.conds = []advCond{{cond: "title", op: "contains", val: "nieve", unit: "days"}}
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	key := a.srch.adv.key
	stored, err := a.st.SavedSearchByKey(key)
	if err != nil || stored == nil || stored.Name != "我的搜索" || a.srch.adv.creating {
		t.Fatalf("stored %+v adv %+v %v", stored, a.srch.adv, err)
	}
	if len(stored.Conditions) == 0 || stored.Conditions[0].Condition != "title" || stored.Conditions[0].Value != "nieve" {
		t.Fatalf("conditions %+v", stored.Conditions)
	}
	if a.nav != fmt.Sprintf("search:%d", stored.ID) || a.cur.kind != "search" {
		t.Fatalf("not selected after save: nav %q cur %+v", a.nav, a.cur)
	}
	mt := ui.NewTester(a.view, 1240, 780)
	mt.Frame()
	if !mt.HasText("我的搜索") {
		t.Fatalf("sidebar missing saved search: %v", mt.Texts())
	}
	mt.RightClickAt(libraryRowAt(t, mt, a))
	mt.Frame()
	if !mt.HasText("新建已保存搜索…") {
		t.Fatalf("library context menu missing entry: %v", mt.Texts())
	}
	if err := mt.Click("新建已保存搜索…"); err != nil {
		t.Fatal(err)
	}
	mt.Frame()
	if !a.srch.adv.creating || a.srch.adv.name != "未命名" || a.srch.adv.conds[0].cond != "title" {
		t.Fatalf("menu entry state %+v", a.srch.adv)
	}
}
