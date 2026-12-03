package store

import (
	"context"
	"path/filepath"
	"testing"

	"gotero/internal/sync"
)

type ckstoreSpec struct {
	Lib            int64
	Key            string
	Type           string
	Parent         string
	CitationKey    string
	HasCitationKey bool
	Deleted        bool
	Modified       string
}

func ckstoreOpen(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for _, q := range []string{
		`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`,
		`INSERT INTO libraries(id, type, version) VALUES(2, 'group', 0)`,
	} {
		if err := st.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func ckstoreSeed(t *testing.T, st *Store, spec ckstoreSpec) int64 {
	t.Helper()
	typ := spec.Type
	if typ == "" {
		typ = "book"
	}
	lib := spec.Lib
	if lib == 0 {
		lib = 1
	}
	modified := spec.Modified
	if modified == "" {
		modified = "2024-01-02T00:00:00Z"
	}
	data := map[string]any{"itemType": typ, "title": "Title " + spec.Key, "dateAdded": "2024-01-01T00:00:00Z", "dateModified": modified}
	if spec.Parent != "" {
		data["parentItem"] = spec.Parent
	}
	if spec.HasCitationKey {
		data["citationKey"] = spec.CitationKey
	}
	if spec.Deleted {
		data["deleted"] = true
	}
	obj := &sync.Object{Key: spec.Key, Version: 7, Synced: true, Data: data}
	if err := st.PutObject(context.Background(), st.libraryOf(lib), sync.TypeItem, obj); err != nil {
		t.Fatal(err)
	}
	r, err := st.Query(`SELECT id FROM items WHERE library=? AND key=?`, lib, spec.Key)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() {
		t.Fatalf("item %s not persisted", spec.Key)
	}
	return r.Int("id")
}

func ckstoreFields(t *testing.T, st *Store, id int64) map[string]string {
	t.Helper()
	d, err := st.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range d.Fields {
		out[f.Name] = f.Value
	}
	return out
}

func ckstoreMissingKeys(t *testing.T, st *Store) []string {
	t.Helper()
	list, err := st.ItemsMissingCitationKey()
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(list))
	for _, m := range list {
		out = append(out, m.Key)
	}
	return out
}

func TestCKStoreItemsMissingCitationKey(t *testing.T) {
	st := ckstoreOpen(t)
	ckstoreSeed(t, st, ckstoreSpec{Key: "AAA00001"})
	ckstoreSeed(t, st, ckstoreSpec{Key: "BBB00002", CitationKey: "Smith2020", HasCitationKey: true})
	ckstoreSeed(t, st, ckstoreSpec{Key: "CCC00003", CitationKey: "", HasCitationKey: true})
	ckstoreSeed(t, st, ckstoreSpec{Key: "DDD00004", Type: "note"})
	ckstoreSeed(t, st, ckstoreSpec{Key: "EEE00005", Type: "attachment", Parent: "AAA00001"})
	ckstoreSeed(t, st, ckstoreSpec{Key: "FFF00006", Type: "annotation", Parent: "EEE00005"})
	ckstoreSeed(t, st, ckstoreSpec{Key: "GGG00007", Parent: "AAA00001"})
	ckstoreSeed(t, st, ckstoreSpec{Key: "HHH00008", Deleted: true})
	ckstoreSeed(t, st, ckstoreSpec{Lib: 2, Key: "III00009"})

	got := ckstoreMissingKeys(t, st)
	want := []string{"AAA00001", "CCC00003", "III00009"}
	if len(got) != len(want) {
		t.Fatalf("missing keys %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("missing keys %v, want %v", got, want)
		}
	}
	list, err := st.ItemsMissingCitationKey()
	if err != nil {
		t.Fatal(err)
	}
	if list[2].Library != 2 {
		t.Fatalf("library %d, want 2", list[2].Library)
	}
	if list[0].ID == 0 {
		t.Fatal("missing id")
	}
}

func TestCKStoreCitationKeys(t *testing.T) {
	st := ckstoreOpen(t)
	ckstoreSeed(t, st, ckstoreSpec{Key: "AAA00001", CitationKey: "MiXeD", HasCitationKey: true})
	ckstoreSeed(t, st, ckstoreSpec{Key: "BBB00002", CitationKey: "", HasCitationKey: true})
	ckstoreSeed(t, st, ckstoreSpec{Key: "CCC00003", Type: "note", CitationKey: "Note1", HasCitationKey: true})
	ckstoreSeed(t, st, ckstoreSpec{Key: "DDD00004", CitationKey: "Gone1", HasCitationKey: true, Deleted: true})
	ckstoreSeed(t, st, ckstoreSpec{Lib: 2, Key: "EEE00005", CitationKey: "Group1", HasCitationKey: true})

	keys, err := st.CitationKeys()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys[1]) != 2 || !keys[1]["mixed"] || !keys[1]["note1"] {
		t.Fatalf("library 1 keys %v", keys[1])
	}
	if len(keys[2]) != 1 || !keys[2]["group1"] {
		t.Fatalf("library 2 keys %v", keys[2])
	}
	if keys[1]["MiXeD"] || keys[1]["gone1"] {
		t.Fatalf("unexpected keys %v", keys[1])
	}
}

func TestCKStoreSetCitationKeyQuiet(t *testing.T) {
	st := ckstoreOpen(t)
	id := ckstoreSeed(t, st, ckstoreSpec{Key: "AAA00001", CitationKey: "Old1", HasCitationKey: true})
	added, modified, err := st.ItemTimes(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetCitationKeyQuiet(id, "NewKey1"); err != nil {
		t.Fatal(err)
	}
	added2, modified2, err := st.ItemTimes(id)
	if err != nil {
		t.Fatal(err)
	}
	if added2 != added || modified2 != modified {
		t.Fatalf("times changed: %q %q -> %q %q", added, modified, added2, modified2)
	}
	r, err := st.Query(`SELECT version, synced FROM items WHERE id=?`, id)
	if err != nil || !r.Next() {
		t.Fatalf("items row: %v", err)
	}
	if r.Int("version") != 7 || r.Int("synced") != 1 {
		t.Fatalf("items version=%d synced=%d", r.Int("version"), r.Int("synced"))
	}
	sr, err := st.Query(`SELECT version, synced, json FROM sync_object WHERE type='item' AND key=?`, "AAA00001")
	if err != nil || !sr.Next() {
		t.Fatalf("sync_object row: %v", err)
	}
	if sr.Int("version") != 7 || sr.Int("synced") != 1 {
		t.Fatalf("sync_object version=%d synced=%d", sr.Int("version"), sr.Int("synced"))
	}
	item, err := st.Item(context.Background(), 1, "AAA00001")
	if err != nil {
		t.Fatal(err)
	}
	if got := item.Data.Field("citationKey"); got != "NewKey1" {
		t.Fatalf("Item field %q", got)
	}
	data, err := st.ItemData(id)
	if err != nil {
		t.Fatal(err)
	}
	if data["citationKey"] != "NewKey1" {
		t.Fatalf("ItemData field %v", data["citationKey"])
	}
	if data["dateModified"] != "2024-01-02T00:00:00Z" {
		t.Fatalf("dateModified %v", data["dateModified"])
	}
	if got := ckstoreFields(t, st, id)["citationKey"]; got != "NewKey1" {
		t.Fatalf("Detail field %q", got)
	}
	extras, err := st.RowExtras([]int64{id}, []string{"citationKey"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := extras[id].Fields["citationKey"]; got != "NewKey1" {
		t.Fatalf("list column %q", got)
	}
	missing := ckstoreMissingKeys(t, st)
	if len(missing) != 0 {
		t.Fatalf("still missing %v", missing)
	}
}

func TestSetCitationKeyQuietKeepsCollections(t *testing.T) {
	st := ckstoreOpen(t)
	id := ckstoreSeed(t, st, ckstoreSpec{Key: "QUIETAA1"})
	if err := st.Exec(`INSERT INTO collection_items(coll, item, ord) VALUES(99, ?, 0)`, id); err != nil {
		t.Fatal(err)
	}
	if err := st.SetCitationKeyQuiet(id, "doe2020"); err != nil {
		t.Fatal(err)
	}
	r, err := st.Query(`SELECT 1 AS x FROM collection_items WHERE coll=99 AND item=?`, id)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() {
		t.Fatal("分类归属丢了")
	}
	if got := ckstoreFields(t, st, id)["citationKey"]; got != "doe2020" {
		t.Fatalf("fields citationKey=%q", got)
	}
	r, err = st.Query(`SELECT json_extract(json,'$.citationKey') AS k FROM sync_object WHERE key='QUIETAA1'`)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() || r.Str("k") != "doe2020" {
		t.Fatal("sync_object 没更新")
	}
}

func TestSetCitationKeyQuietNoSyncObject(t *testing.T) {
	st := ckstoreOpen(t)
	id := ckstoreSeed(t, st, ckstoreSpec{Key: "QUIETBB2"})
	if err := st.Exec(`DELETE FROM sync_object WHERE key='QUIETBB2'`); err != nil {
		t.Fatal(err)
	}
	if err := st.SetCitationKeyQuiet(id, "roe2019"); err != nil {
		t.Fatal(err)
	}
	r, err := st.Query(`SELECT count(*) AS n FROM sync_object WHERE key='QUIETBB2'`)
	if err != nil {
		t.Fatal(err)
	}
	if r.Next(); r.Int("n") != 0 {
		t.Fatal("迁移条目不该新增 sync_object")
	}
	if got := ckstoreFields(t, st, id)["citationKey"]; got != "roe2019" {
		t.Fatalf("fields citationKey=%q", got)
	}
}

func TestSetCitationKeyQuietMissingItem(t *testing.T) {
	st := ckstoreOpen(t)
	if err := st.SetCitationKeyQuiet(424242, "x"); err == nil {
		t.Fatal("条目不存在应报错")
	}
}
