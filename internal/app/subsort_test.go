//go:build mygo_v0_pending

package app

import (
	"context"
	"testing"

	"gotero/internal/sync"
)

func addSortItem(t *testing.T, f *libFixture, key, title, pub string) {
	t.Helper()
	data := map[string]any{"itemType": "book", "title": title, "key": key, "date": "1966",
		"collections": []any{}, "dateAdded": "2024-01-02 00:00:00", "dateModified": "2024-01-02 00:00:00"}
	if err := f.a.st.PutObject(context.Background(), testLib, sync.TypeItem,
		&sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
		t.Fatal(err)
	}
	r, err := f.a.st.Query(`SELECT id FROM items WHERE key=?`, key)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if r.Next() {
		id = r.Int("id")
	}
	if id == 0 {
		t.Fatalf("item %s not created", key)
	}
	if err := f.a.st.SetField(id, "publisher", pub); err != nil {
		t.Fatal(err)
	}
}
