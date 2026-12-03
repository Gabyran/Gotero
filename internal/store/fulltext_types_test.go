package store

import (
	"context"
	"testing"

	"gotero/internal/sync"
)

func TestFulltextSearchChineseAndSpanishAccents(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	put := func(key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("ITEMBOOK", map[string]any{"itemType": "book", "title": "雾港手记"})
	put("ATTEPUB1", map[string]any{"itemType": "attachment", "parentItem": "ITEMBOOK", "title": "book.epub",
		"linkMode": "imported_file", "contentType": "application/epub+zip", "filename": "book.epub"})
	put("ATTSNAP1", map[string]any{"itemType": "attachment", "parentItem": "ITEMBOOK", "title": "snap.html",
		"linkMode": "imported_file", "contentType": "text/html", "filename": "snap.html"})
	epubID, err := st.itemID(userLib, "ATTEPUB1")
	if err != nil || epubID == 0 {
		t.Fatalf("epub item: %v", err)
	}
	snapID, err := st.itemID(userLib, "ATTSNAP1")
	if err != nil || snapID == 0 {
		t.Fatalf("snap item: %v", err)
	}
	if err := st.SetItemFullText(epubID, "雾港手记里陆怀川走进雨里。La lírica de Tomás es invernal."); err != nil {
		t.Fatal(err)
	}
	if err := st.SetItemFullText(snapID, "网页快照：canción de cuna，还有一句中文。"); err != nil {
		t.Fatal(err)
	}
	n, err := st.RebuildFulltextIndex()
	if err != nil {
		t.Fatal(err)
	}
	if n < 2 {
		t.Fatalf("indexed = %d", n)
	}
	expect := func(query string, want int64) {
		t.Helper()
		hits, err := st.Search(query, 20)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, h := range hits {
			if h.ID == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("搜索 %q 命中 %+v，找不到 %d", query, hits, want)
		}
	}
	expect("陆怀川", epubID)
	expect("网页快照", snapID)
	expect("canción", snapID)
	expect("cancion", snapID)
	expect("lirica", epubID)
}
