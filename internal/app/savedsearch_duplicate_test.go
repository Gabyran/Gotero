package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func TestDuplicateSavedSearchFromSidebar(t *testing.T) {
	a, path := searchApp(t)
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()
	orig := a.srch.saved[0]
	origName, origKey, origConds := orig.Name, orig.Key, orig.Conditions
	clickLibraryRow(t, tt, a)
	duplicateFromSidebar(t, tt, origName)
	dupName := origName + " 2"
	if !tt.HasText(dupName) {
		t.Fatalf("duplicate not in sidebar: %v", tt.Texts())
	}
	dup := savedSearchNamed(t, a, dupName)
	if dup == nil {
		t.Fatalf("duplicate missing: %+v", a.srch.saved)
	}
	if dup.Key == origKey || dup.ID == orig.ID {
		t.Fatalf("duplicate reused original %+v", dup)
	}
	if len(dup.Conditions) != len(origConds) {
		t.Fatalf("conditions %+v want %+v", dup.Conditions, origConds)
	}
	for i := range dup.Conditions {
		if dup.Conditions[i] != origConds[i] {
			t.Fatalf("conditions %+v want %+v", dup.Conditions, origConds)
		}
	}
	kept, err := a.st.SavedSearchByKey(origKey)
	if err != nil || kept == nil || kept.Name != origName || len(kept.Conditions) != len(origConds) || kept.Conditions[0] != origConds[0] {
		t.Fatalf("original changed: %+v %v", kept, err)
	}
	if got := syncState(t, a, dup.Key); got != "0/0" {
		t.Fatalf("duplicate sync state %s want 0/0", got)
	}
	if err := tt.Click(dupName); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cur := a.sig().cur.Peek()
	if cur.kind != "search" || cur.name != dupName {
		t.Fatalf("scope %+v", cur)
	}
	if got := shownTitles(a); len(got) != 2 || got[0] != "La casa de los espejos" || got[1] != "La sombra del relojero" {
		t.Fatalf("duplicate rows %v", got)
	}
	clickLibraryRow(t, tt, a)
	duplicateFromSidebar(t, tt, origName)
	if !tt.HasText(origName + " 3") {
		t.Fatalf("next number missing: %+v", a.srch.saved)
	}
	clickLibraryRow(t, tt, a)
	duplicateFromSidebar(t, tt, dupName)
	if !tt.HasText(dupName + " 2") {
		t.Fatalf("duplicate of a numbered search missing: %+v", a.srch.saved)
	}
	if n := len(a.srch.saved); n != 4 {
		t.Fatalf("saved searches %d want 4", n)
	}
	st2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	list, err := st2.SavedSearches()
	if err != nil || len(list) != 4 {
		t.Fatalf("stored after reopen %+v %v", list, err)
	}
	for _, want := range []string{origName, dupName, origName + " 3", dupName + " 2"} {
		ss := savedSearchNamed(t, &App{st: st2}, want)
		if ss == nil {
			t.Fatalf("%q not persisted: %+v", want, list)
		}
		if len(ss.Conditions) != 1 || ss.Conditions[0].Condition != "tag" || ss.Conditions[0].Value != "novela" {
			t.Fatalf("%q conditions %+v", want, ss.Conditions)
		}
	}
}

func duplicateFromSidebar(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.RightClick(name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("重复搜索") {
		t.Fatalf("menu of %q lacks duplicate entry: %v", name, tt.Texts())
	}
	if err := tt.Click("重复搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func savedSearchNamed(t *testing.T, a *App, name string) *store.SavedSearch {
	t.Helper()
	if a.srch.saved == nil {
		list, err := a.st.SavedSearches()
		if err != nil {
			t.Fatal(err)
		}
		a.srch.saved = list
	}
	for i := range a.srch.saved {
		if a.srch.saved[i].Name == name {
			return &a.srch.saved[i]
		}
	}
	return nil
}

func syncState(t *testing.T, a *App, key string) string {
	t.Helper()
	r, err := a.st.Query(`SELECT version AS v, synced AS s FROM saved_searches WHERE key=?`, key)
	if err != nil || !r.Next() {
		t.Fatalf("sync state of %s: %v", key, err)
	}
	v, s := r.Str("v"), r.Str("s")
	if r.Next() {
		t.Fatalf("multiple rows for %s", key)
	}
	return v + "/" + s
}
