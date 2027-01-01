package app

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func TestCollectionSwitchCacheMatchesFreshReload(t *testing.T) {
	a, _ := freshApp(t)
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	ctx := context.Background()
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		if err := a.st.PutObject(ctx, lib, typ, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put(sync.TypeCollection, "CCROOT01", map[string]any{"name": "Parent", "parentCollection": false})
	put(sync.TypeCollection, "CCSUB001", map[string]any{"name": "Child A", "parentCollection": "CCROOT01"})
	put(sync.TypeCollection, "CCSUB002", map[string]any{"name": "Child B", "parentCollection": "CCROOT01"})

	for i := 1; i <= 30; i++ {
		coll := "CCSUB001"
		if i%3 == 0 {
			coll = "CCSUB002"
		} else if i%5 == 0 {
			coll = "CCROOT01"
		}
		put(sync.TypeItem, fmt.Sprintf("CCIT%04d", i), map[string]any{
			"itemType":     "journalArticle",
			"title":        fmt.Sprintf("Collection Item %02d", i),
			"date":         fmt.Sprintf("%d", 2000+i%10),
			"collections":  []any{coll},
			"dateAdded":    "2026-01-01 00:00:00",
			"dateModified": "2026-01-01 00:00:00",
		})
	}

	a.load()
	colls := a.sig().colls.Peek()
	if len(colls) != 3 {
		t.Fatalf("colls = %d, want 3", len(colls))
	}

	for _, label := range []string{"显示为文件夹", "和条目混在一起", "不显示"} {
		it := viewMenuItem(t, a, "子分类", label)
		it.Click(it, nil)
		for _, c := range colls {
			nav := fmt.Sprintf("coll:%d", int64(c.ID))
			a.goNav(nav)
			got := itemIDsOf(a.sig().items.Peek())
			a.invalidateLibCache()
			a.reload()
			want := itemIDsOf(a.sig().items.Peek())
			if !slices.Equal(got, want) {
				t.Fatalf("%s nav=%s mismatch:\n got=%v\nwant=%v", label, nav, got, want)
			}
		}
		a.goNav("lib")
		got := itemIDsOf(a.sig().items.Peek())
		a.invalidateLibCache()
		a.reload()
		want := itemIDsOf(a.sig().items.Peek())
		if !slices.Equal(got, want) {
			t.Fatalf("%s nav=lib mismatch:\n got=%v\nwant=%v", label, got, want)
		}
	}

	var childAID int64
	for _, c := range colls {
		if c.Name == "Child A" {
			childAID = int64(c.ID)
		}
	}
	a.goNav(fmt.Sprintf("coll:%d", childAID))
	before := len(a.sig().items.Peek())
	put(sync.TypeItem, "CCNEW001", map[string]any{
		"itemType":     "journalArticle",
		"title":        "Newly Added In Child A",
		"date":         "2026",
		"collections":  []any{"CCSUB001"},
		"dateAdded":    "2026-01-02 00:00:00",
		"dateModified": "2026-01-02 00:00:00",
	})
	a.goNav(fmt.Sprintf("coll:%d", childAID))
	after := len(a.sig().items.Peek())
	if after != before+1 {
		t.Fatalf("after adding item to collection: got %d, want %d", after, before+1)
	}
}

func TestReadProgressAndExtrasLargeBatch(t *testing.T) {
	a, _ := freshApp(t)
	ctx := context.Background()
	datas := make([]connector.ItemData, 0, 600)
	for i := 1; i <= 600; i++ {
		datas = append(datas, connector.ItemData{
			Key:      fmt.Sprintf("LG%06d", i),
			ItemType: "journalArticle",
			Title:    fmt.Sprintf("Large Batch %d", i),
			Extra:    map[string]any{"extra": fmt.Sprintf("Note %d", i)},
		})
	}
	if _, err := a.st.SaveItems(ctx, 1, datas); err != nil {
		t.Fatal(err)
	}
	rows, err := a.st.ListItems(store.CollAll, "title", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	ids := itemIDsOf(rows)
	extras, err := a.st.RowExtras(ids, []string{"extra"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(extras) != 600 {
		t.Fatalf("extras len = %d, want 600", len(extras))
	}
	if _, ok := a.st.SaveReadProgress("LG000001", store.ReadKindPDF, 5, 10); !ok {
		t.Fatal("SaveReadProgress failed")
	}
	prog, err := a.st.ReadProgressBatch(ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(prog) != 1 || prog[0].Pct != 50 {
		t.Fatalf("ReadProgressBatch = %+v, want 1 item at 50%%", prog)
	}
}
