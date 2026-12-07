package app

import (
	"testing"
)

func TestAdvancedSearchFileTypeListsMatchingChild(t *testing.T) {
	a, _ := searchApp(t)
	a.initAdvanced("")
	a.srch.adv.conds = []advCond{{cond: "fileTypeID", op: "is", val: "3", unit: "days"}}
	a.srch.adv.syncAll()
	a.runAdvanced()
	if len(a.srch.adv.results) != 1 || a.srch.adv.results[0].Title != "Geografía de la niebla" {
		t.Fatalf("results %+v", a.srch.adv.results)
	}
	tt := newV1Tester(t, a.advView, 720, 560)
	tt.Frame()
	if !tt.HasText("Geografía de la niebla") {
		t.Fatalf("parent missing: %v", tt.Texts())
	}
	if !tt.HasText("Full Text PDF") {
		t.Fatalf("child attachment missing: %v", tt.Texts())
	}
	if _, ok := tt.Find("Full Text PDF"); !ok {
		t.Fatalf("child attachment not clickable: %v", tt.Texts())
	}
}
