package app

import (
	"context"
	"slices"
	"testing"

	"gotero/internal/connector"
)

func collItem(t *testing.T, a *App, title string, coll int64) int64 {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "book", Title: title,
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Tomás", LastName: "Muestra"}},
		Extra:    map[string]any{"date": "2001"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	id, err := a.st.ItemIDByKey(1, saved[0].Key)
	if err != nil || id == 0 {
		t.Fatalf("item %q id %d %v", title, id, err)
	}
	if coll != 0 {
		if _, err := a.st.AddToCollection(coll, []int64{id}); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshLibrary(0)
	return id
}

func TestNavCollectionBibUsesTopLevelItems(t *testing.T) {
	a := emptyApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	cid := putColl(t, a, "COLLBIB01", "Poesía")
	other := putColl(t, a, "COLLBIB02", "Otra")
	first := collItem(t, a, "Primera obra", cid)
	second := collItem(t, a, "Segunda obra", other)
	sub, err := a.st.CreateCollection("Subcolección", cid)
	if err != nil {
		t.Fatal(err)
	}
	subID := collItem(t, a, "Tercera obra", sub)
	outside := collItem(t, a, "Fuera de la colección", 0)
	if _, err := a.st.NewNote(0, cid); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	if err := tt.Click("Otra"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if err := tt.RightClick("Poesía"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if err := pickMenu(tt, "创建参考文献表…"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if !a.bib.open {
		needsWP(t, "WP-4b", "openCreateBib")
	}
	got := slices.Clone(a.bib.ids)
	slices.Sort(got)
	want := []int64{first, subID}
	slices.Sort(want)
	if !a.bib.open || !slices.Equal(got, want) {
		t.Fatalf("bibliography items %v, want %v", got, want)
	}
	for _, id := range []int64{second, outside} {
		if slices.Contains(got, id) {
			t.Fatalf("item %d is not in the collection: %v", id, got)
		}
	}
}
