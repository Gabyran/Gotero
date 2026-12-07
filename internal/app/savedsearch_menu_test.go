//go:build mygo_v0_pending

package app

import (
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func savedSearchResultIDs(t *testing.T, a *App, ss *store.SavedSearch) []int64 {
	t.Helper()
	res, err := a.st.Find(ss.Conditions, store.FindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return res.Top
}

func TestSavedSearchMenuReportsResults(t *testing.T) {
	a, _ := searchApp(t)
	ss := &a.srch.saved[0]
	want := savedSearchResultIDs(t, a, ss)
	var opened []string
	a.openPath = func(p string) error { opened = append(opened, p); return nil }
	tt := ui.NewTester(a.view, 1240, 780)
	tt.Frame()
	if err := tt.RightClick("Novelas"); err != nil {
		t.Fatal(err)
	}
	if err := choosePopover(tt, "生成报告…"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	a.settle()
	if len(opened) != 1 {
		t.Fatalf("opened %v (status %q)", opened, a.status)
	}
	path := opened[0]
	defer os.Remove(path)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	row, err := a.st.ItemRow(want[0])
	if err != nil {
		t.Fatal(err)
	}
	if row.Title == "" || !strings.Contains(doc, row.Title) {
		t.Fatalf("report lacks the search result %q: %s", row.Title, doc)
	}
	if n := strings.Count(doc, "<h2>"); n != len(want) {
		t.Fatalf("report has %d items, want %d: %s", n, len(want), doc)
	}
}

func TestSavedSearchMenuActionsDisabledWhenEmpty(t *testing.T) {
	a, _ := searchApp(t)
	if _, err := a.st.SaveSearch("", "Vacía", []store.Condition{{Condition: "tag", Operator: "is", Value: "no-existe"}}); err != nil {
		t.Fatal(err)
	}
	a.loadSaved()
	var empty *store.SavedSearch
	for i := range a.srch.saved {
		if a.srch.saved[i].Name == "Vacía" {
			empty = &a.srch.saved[i]
		}
	}
	if empty == nil || len(savedSearchResultIDs(t, a, empty)) != 0 {
		t.Fatalf("empty search %+v", empty)
	}
	var opened []string
	a.openPath = func(p string) error { opened = append(opened, p); return nil }
	tt := ui.NewTester(a.view, 1240, 780)
	tt.Frame()
	if err := tt.RightClick("Vacía"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"导出…", "创建参考文献表…", "生成报告…"} {
		if !tt.HasText(label) {
			t.Fatalf("saved search menu lacks %q: %v", label, tt.Texts())
		}
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v %v", err, tt.Texts())
		}
		tt.Frame()
		if a.imp.exp != nil || a.bib.open || len(opened) != 0 {
			t.Fatalf("%q is disabled for an empty search: exp %+v bib %+v opened %v", label, a.imp.exp, a.bib, opened)
		}
	}
}
