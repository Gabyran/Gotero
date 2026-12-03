package store

import (
	"strings"
	"testing"
)

func xbridgeInsertCollection(t *testing.T, st *Store, id int64, key, name string, parent int64) {
	t.Helper()
	if err := st.Exec(`INSERT INTO collections(id, key, library, name, parent, version, synced) VALUES(?,?,1,?,?,1,1)`, id, key, name, parent); err != nil {
		t.Fatal(err)
	}
}

func TestXBridgeItemStampsFollowWrites(t *testing.T) {
	st, _ := libStore(t)
	id := libItem(t, st, "XBSTAMP1", "book", "原始标题", 0, 1)
	stamps, err := st.ItemStamps()
	if err != nil {
		t.Fatal(err)
	}
	first, ok := stamps[id]
	if !ok {
		t.Fatal("missing item stamp")
	}
	if first.Deleted || first.Version != 1 || first.Modified == "" {
		t.Fatalf("stamp %+v", first)
	}
	base, err := st.ChangeCounter()
	if err != nil {
		t.Fatal(err)
	}
	if base <= 0 {
		t.Fatalf("change counter %d", base)
	}
	if err := st.Exec(`UPDATE items SET modified='2024-05-05 10:00:00', version=7 WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	stamps, err = st.ItemStamps()
	if err != nil {
		t.Fatal(err)
	}
	if got := stamps[id]; got.Version != 7 || got.Modified == first.Modified || got.Deleted {
		t.Fatalf("stamp after edit %+v", got)
	}
	if err := st.TrashItems([]int64{id}); err != nil {
		t.Fatal(err)
	}
	stamps, err = st.ItemStamps()
	if err != nil {
		t.Fatal(err)
	}
	if !stamps[id].Deleted {
		t.Fatalf("stamp not trashed: %+v", stamps[id])
	}
	next, err := st.ChangeCounter()
	if err != nil {
		t.Fatal(err)
	}
	if next <= base {
		t.Fatalf("counter did not move: %d -> %d", base, next)
	}
	if err := st.Exec(`DELETE FROM items WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	stamps, err = st.ItemStamps()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := stamps[id]; ok {
		t.Fatal("deleted item still stamped")
	}
}

func TestXBridgeCollectionStampsJoinParent(t *testing.T) {
	st, _ := libStore(t)
	xbridgeInsertCollection(t, st, 1, "PARENT01", "父类", 0)
	xbridgeInsertCollection(t, st, 2, "CHILD001", "子类", 1)
	colls, err := st.CollectionStamps()
	if err != nil {
		t.Fatal(err)
	}
	if colls[1] != "父类" {
		t.Fatalf("parent stamp %q", colls[1])
	}
	if colls[2] != "子类 / 父类" {
		t.Fatalf("child stamp %q", colls[2])
	}
	before := colls[2]
	if err := st.Exec(`UPDATE collections SET name='新父类' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	colls, err = st.CollectionStamps()
	if err != nil {
		t.Fatal(err)
	}
	if colls[2] == before || !strings.Contains(colls[2], "新父类") {
		t.Fatalf("child stamp after rename %q", colls[2])
	}
	if err := st.Exec(`DELETE FROM collections WHERE id=2`); err != nil {
		t.Fatal(err)
	}
	colls, err = st.CollectionStamps()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := colls[2]; ok {
		t.Fatal("deleted collection still stamped")
	}
}
