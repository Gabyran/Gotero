package store

import (
	"context"
	"testing"

	"gotero/internal/sync"
)

func sortFixture(t *testing.T) (*Store, map[string]int64) {
	t.Helper()
	st := openTestStore(t)
	ctx := context.Background()
	put := func(key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("ITEMS0001", map[string]any{"itemType": "book", "title": "Uno", "publisher": "Alfa",
		"dateAdded": "2021-01-01 00:00:00", "dateModified": "2021-01-01 00:00:00"})
	put("ITEMS0002", map[string]any{"itemType": "book", "title": "Dos", "publisher": "Beta",
		"dateAdded": "2020-01-01 00:00:00", "dateModified": "2022-01-01 00:00:00"})
	put("ITEMS0003", map[string]any{"itemType": "book", "title": "Tres",
		"dateAdded": "2023-01-01 00:00:00", "dateModified": "2019-01-01 00:00:00"})
	put("ITEMS0004", map[string]any{"itemType": "book", "title": "Cuatro", "publisher": "Alfa",
		"dateAdded": "2019-01-01 00:00:00", "dateModified": "2020-01-01 00:00:00"})
	put("ITEMN0001", map[string]any{"itemType": "note", "parentItem": "ITEMS0002", "note": "<p>a</p>"})
	put("ITEMN0002", map[string]any{"itemType": "note", "parentItem": "ITEMS0002", "note": "<p>b</p>"})
	ids := map[string]int64{}
	for _, k := range []string{"ITEMS0001", "ITEMS0002", "ITEMS0003", "ITEMS0004"} {
		id, err := st.itemID(userLib, k)
		if err != nil || id == 0 {
			t.Fatalf("item %s: %v", k, err)
		}
		ids[k] = id
	}
	return st, ids
}

func titlesOf(rows []Row) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Title
	}
	return out
}

func sameOrder(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSortByFieldColumn(t *testing.T) {
	st, _ := sortFixture(t)
	cases := []struct {
		sortBy string
		desc   bool
		want   []string
	}{
		{"publisher", false, []string{"Uno", "Cuatro", "Dos", "Tres"}},
		{"publisher", true, []string{"Tres", "Dos", "Uno", "Cuatro"}},
		{"notes", false, []string{"Uno", "Tres", "Cuatro", "Dos"}},
		{"notes", true, []string{"Dos", "Uno", "Tres", "Cuatro"}},
		{"dateAdded", false, []string{"Cuatro", "Dos", "Uno", "Tres"}},
		{"dateAdded", true, []string{"Tres", "Uno", "Dos", "Cuatro"}},
		{"dateModified", false, []string{"Tres", "Cuatro", "Uno", "Dos"}},
	}
	for _, c := range cases {
		rows, err := st.ListItems(CollAll, c.sortBy, c.desc, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := titlesOf(rows); !sameOrder(got, c.want) {
			t.Errorf("%s desc=%v: got %v want %v", c.sortBy, c.desc, got, c.want)
		}
	}
}
