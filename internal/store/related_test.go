package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/sync"
)

func TestRelatedRoundTrip(t *testing.T) {
	st, _ := libStore(t)
	a := libItem(t, st, "ITEMAAAA", "book", "A", 0, 3)
	b := libItem(t, st, "ITEMBBBB", "book", "B", 0, 3)

	if err := st.AddRelated(a, a); err == nil {
		t.Fatal("AddRelated to itself: no error")
	}
	if err := st.AddRelated(a, b); err != nil {
		t.Fatal(err)
	}
	checkRelated := func(id int64, want ...int64) {
		t.Helper()
		ids, err := st.RelatedItems(id)
		if err != nil {
			t.Fatal(err)
		}
		if len(ids) != len(want) {
			t.Fatalf("RelatedItems(%d) = %v, want %v", id, ids, want)
		}
		for i := range want {
			if ids[i] != want[i] {
				t.Fatalf("RelatedItems(%d) = %v, want %v", id, ids, want)
			}
		}
	}
	checkRelated(a, b)
	checkRelated(b, a)

	keys := unsynced(t, st, sync.TypeItem)
	for _, key := range []string{"ITEMAAAA", "ITEMBBBB"} {
		if !strings.Contains(strings.Join(keys, " "), key) {
			t.Fatalf("%s not pending sync: %v", key, keys)
		}
	}
	if r, err := st.Query(`SELECT count(*) AS n FROM items WHERE synced=0 AND key IN ('ITEMAAAA','ITEMBBBB')`); err != nil || !r.Next() || r.Int("n") != 2 {
		t.Fatalf("items not marked unsynced: %v", err)
	}
	data, _ := syncData(t, st, sync.TypeItem, "ITEMAAAA")
	if rel, ok := data["relations"].(map[string]any); !ok || len(rel["dc:relation"].([]any)) != 1 {
		t.Fatalf("sync json relations = %v", data["relations"])
	}

	if err := st.RemoveRelated(a, b); err != nil {
		t.Fatal(err)
	}
	checkRelated(a)
	checkRelated(b)
	data, _ = syncData(t, st, sync.TypeItem, "ITEMAAAA")
	if rel, ok := data["relations"].(map[string]any); !ok || len(rel) != 0 {
		t.Fatalf("sync json relations after remove = %v", data["relations"])
	}

	if err := st.AddRelated(a, b); err != nil {
		t.Fatal(err)
	}
	if err := st.SetField(a, "title", "A2"); err != nil {
		t.Fatal(err)
	}
	checkRelated(a, b)
}

func TestItemURIPrefixClone(t *testing.T) {
	st, path := libStore(t)
	a := libItem(t, st, "ITEMAAAA", "book", "A", 0, 3)
	b := libItem(t, st, "ITEMBBBB", "book", "B", 0, 3)
	const account = "http://zotero.org/users/7654321/"
	for _, row := range []struct {
		id  int64
		key string
	}{{a, "ITEMBBBB"}, {b, "ITEMAAAA"}} {
		if err := st.Exec(`INSERT INTO relations(item, predicate, object) VALUES(?,?,?)`, row.id, relationRelated, account+"items/"+row.key); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()
	dir := t.TempDir()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gotero.db"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	clone, err := Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer clone.Close()
	prefix, err := clone.ItemURIPrefix()
	if err != nil {
		t.Fatal(err)
	}
	if prefix != account {
		t.Fatalf("prefix %q", prefix)
	}
}
