package citekey

import (
	"context"
	"path/filepath"
	"testing"

	"gotero/internal/store"
	"gotero/internal/sync"
)

func ckstoreOpen(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	return st
}

func ckstoreSeed(t *testing.T, st *store.Store, key, title, citationKey string) {
	t.Helper()
	data := map[string]any{
		"itemType": "book", "title": title, "extra": "Note: " + key,
		"dateAdded": "2024-01-01T00:00:00Z", "dateModified": "2024-01-02T00:00:00Z",
	}
	if citationKey != "" {
		data["citationKey"] = citationKey
	}
	obj := &sync.Object{Key: key, Version: 7, Synced: true, Data: data}
	if err := st.PutObject(context.Background(), sync.Library{Type: sync.UserLibrary, ID: 1}, sync.TypeItem, obj); err != nil {
		t.Fatal(err)
	}
}

func ckstoreID(t *testing.T, st *store.Store, key string) int64 {
	t.Helper()
	r, err := st.Query(`SELECT id FROM items WHERE key=?`, key)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() {
		t.Fatalf("item %s not persisted", key)
	}
	return r.Int("id")
}

func ckstoreField(t *testing.T, st *store.Store, id int64, name string) string {
	t.Helper()
	d, err := st.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range d.Fields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

func ckstoreModified(t *testing.T, st *store.Store, id int64) string {
	t.Helper()
	_, modified, err := st.ItemTimes(id)
	if err != nil {
		t.Fatal(err)
	}
	return modified
}

func TestCKAssignKeepsExistingKeys(t *testing.T) {
	st := ckstoreOpen(t)
	ctx := context.Background()
	ckstoreSeed(t, st, "KEEP0001", "Kept", "KEEPKEY1")
	ckstoreSeed(t, st, "MISS0001", "Missing", "")
	keepID := ckstoreID(t, st, "KEEP0001")
	missID := ckstoreID(t, st, "MISS0001")
	keepMod := ckstoreModified(t, st, keepID)
	missMod := ckstoreModified(t, st, missID)

	n, err := Assign(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if got := ckstoreField(t, st, keepID, "citationKey"); got != "KEEPKEY1" {
		t.Fatalf("existing citationKey overwritten: %q", got)
	}
	if got := ckstoreModified(t, st, keepID); got != keepMod {
		t.Fatalf("existing item modified changed: %q -> %q", keepMod, got)
	}

	item, err := st.Item(ctx, 1, "MISS0001")
	if err != nil {
		t.Fatal(err)
	}
	want := FromExtra(item.Data.Field("extra"))
	if want == "" {
		want = Base(item.Data)
	}
	gotKey := ckstoreField(t, st, missID, "citationKey")
	gotMod := ckstoreModified(t, st, missID)
	if want == "" {
		if n != 0 {
			t.Fatalf("assigned %d keys without a base key", n)
		}
		if gotKey != "" {
			t.Fatalf("unexpected citationKey %q", gotKey)
		}
	} else {
		if n != 1 {
			t.Fatalf("assigned %d keys, want 1", n)
		}
		if gotKey == "" {
			t.Fatal("citationKey not written")
		}
	}
	if gotMod != missMod {
		t.Fatalf("assigned item modified changed: %q -> %q", missMod, gotMod)
	}

	again, err := Assign(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if again != 0 {
		t.Fatalf("second run assigned %d keys", again)
	}
	if got := ckstoreField(t, st, keepID, "citationKey"); got != "KEEPKEY1" {
		t.Fatalf("existing citationKey overwritten: %q", got)
	}
	if got := ckstoreField(t, st, missID, "citationKey"); got != gotKey {
		t.Fatalf("second run changed citationKey: %q -> %q", gotKey, got)
	}
}

func TestCKAssignEmptyStore(t *testing.T) {
	st := ckstoreOpen(t)
	n, err := Assign(context.Background(), st)
	if err != nil || n != 0 {
		t.Fatalf("empty store: %d %v", n, err)
	}
}

func TestCKAssignCanceledContext(t *testing.T) {
	st := ckstoreOpen(t)
	ckstoreSeed(t, st, "MISS0001", "Missing", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n, err := Assign(ctx, st)
	if err == nil {
		t.Fatalf("canceled context returned %d nil error", n)
	}
	if n != 0 {
		t.Fatalf("canceled context assigned %d keys", n)
	}
}
