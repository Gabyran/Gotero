package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/sync"
)

func TestSaveItemsBatchIntegrity(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "batch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	collID, err := st.CreateCollectionIn(1, "BatchColl", 0)
	if err != nil {
		t.Fatal(err)
	}
	_, collKey, err := st.CollectionRef(collID)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	const n = 50
	datas := make([]connector.ItemData, 0, n+2)
	for i := 0; i < n; i++ {
		datas = append(datas, connector.ItemData{
			ItemType: "journalArticle",
			Title:    fmt.Sprintf("Batch Paper %d", i),
			Extra: map[string]any{
				"publicationTitle": "Journal of Batch Testing",
				"date":             fmt.Sprintf("%d", 2000+i%25),
				"abstractNote":     fmt.Sprintf("Abstract content for item %d with transformer models", i),
			},
			Creators: []connector.Creator{
				{CreatorType: "author", FirstName: "Alice", LastName: fmt.Sprintf("Smith%d", i%5)},
				{CreatorType: "author", FirstName: "三", LastName: "张"},
			},
			Tags: []connector.Tag{
				{Tag: "精读"},
				{Tag: fmt.Sprintf("t%d", i%3), Type: 1},
			},
			Collections: []string{collKey},
			Relations:   map[string]any{"dc:relation": []any{fmt.Sprintf("http://example.org/%d", i)}},
		})
	}
	datas = append(datas,
		connector.ItemData{
			Key:        "CHILD001",
			ItemType:   "note",
			ParentItem: "PARENT01",
			Note:       "<p>Linked note body</p>",
		},
		connector.ItemData{
			Key:      "PARENT01",
			ItemType: "book",
			Title:    "Parent Book",
		},
	)

	saved, err := st.SaveItems(ctx, 1, datas)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != n+2 {
		t.Fatalf("saved len = %d, want %d", len(saved), n+2)
	}

	rows, err := st.ListItems(collID, "title", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != n {
		t.Fatalf("collection rows = %d, want %d", len(rows), n)
	}

	res, err := st.Find([]Condition{{Condition: "quicksearch-everything", Operator: "contains", Value: "transformer"}}, FindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Top) != n {
		t.Fatalf("search hits = %d, want %d", len(res.Top), n)
	}

	pr, err := st.Query(`SELECT id FROM items WHERE key='PARENT01'`)
	if err != nil || !pr.Next() {
		t.Fatalf("parent missing: %v", err)
	}
	parentID := pr.Int("id")
	cr, err := st.Query(`SELECT parent FROM items WHERE key='CHILD001'`)
	if err != nil || !cr.Next() {
		t.Fatalf("child missing: %v", err)
	}
	if cr.Int("parent") != parentID {
		t.Fatalf("child parent = %d, want %d", cr.Int("parent"), parentID)
	}

	or, err := st.Query(`SELECT COUNT(*) AS n FROM webdav_oplog WHERE entity_type='item'`)
	if err != nil || !or.Next() {
		t.Fatalf("oplog query: %v", err)
	}
	if or.Int("n") < n+1 {
		t.Fatalf("item oplog count = %d, want >= %d", or.Int("n"), n+1)
	}
	tr, err := st.Query(`SELECT COUNT(*) AS n FROM webdav_oplog WHERE entity_type='tag'`)
	if err != nil || !tr.Next() {
		t.Fatalf("tag oplog query: %v", err)
	}
	if tr.Int("n") != n*2 {
		t.Fatalf("tag oplog count = %d, want %d", tr.Int("n"), n*2)
	}
	rr, err := st.Query(`SELECT COUNT(*) AS n FROM webdav_oplog WHERE entity_type='relation'`)
	if err != nil || !rr.Next() {
		t.Fatalf("relation oplog query: %v", err)
	}
	if rr.Int("n") != n {
		t.Fatalf("relation oplog count = %d, want %d", rr.Int("n"), n)
	}

	if err := st.PutObject(ctx, sync.Library{Type: sync.UserLibrary, ID: 1}, sync.TypeItem, &sync.Object{
		Key: "ORPHAN01", Version: 1, Synced: true,
		Data: map[string]any{"itemType": "note", "parentItem": "LATEPR01", "note": "<p>orphan</p>"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveItems(ctx, 1, []connector.ItemData{{Key: "LATEPR01", ItemType: "book", Title: "Late Parent"}}); err != nil {
		t.Fatal(err)
	}
	lr, err := st.Query(`SELECT o.parent AS op, p.id AS pid FROM items o JOIN items p ON p.key='LATEPR01' WHERE o.key='ORPHAN01'`)
	if err != nil || !lr.Next() {
		t.Fatalf("orphan link query: %v", err)
	}
	if lr.Int("op") != lr.Int("pid") {
		t.Fatalf("orphan parent = %d, want %d", lr.Int("op"), lr.Int("pid"))
	}

	idx, err := st.Query(`SELECT 1 FROM sqlite_master WHERE type='index' AND name='items_parent_key'`)
	if err != nil || !idx.Next() {
		t.Fatalf("items_parent_key index missing: %v", err)
	}
}

func BenchmarkSaveItems1000(b *testing.B) {
	ctx := context.Background()
	datas := make([]connector.ItemData, 1000)
	for i := range datas {
		datas[i] = connector.ItemData{
			ItemType: "journalArticle",
			Title:    fmt.Sprintf("Transformer for Medical Image Segmentation %d", i),
			Extra: map[string]any{
				"publicationTitle": "Journal of Machine Learning",
				"date":             fmt.Sprintf("%d", 1995+i%30),
				"abstractNote":     "model data results method analysis performance evidence sample training baseline significant context measure effect approach structure language clinical network robust",
			},
			Creators: []connector.Creator{
				{CreatorType: "author", FirstName: "A", LastName: "Smith"},
				{CreatorType: "author", FirstName: "B", LastName: "Chen"},
			},
			Tags: []connector.Tag{{Tag: "精读"}},
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		st, err := Open(filepath.Join(b.TempDir(), "bench.db"))
		if err != nil {
			b.Fatal(err)
		}
		_ = st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`)
		b.StartTimer()
		if _, err := st.SaveItems(ctx, 1, datas); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		st.Close()
	}
}
