package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gotero/internal/sync"
)

func libStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gotero.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, path
}

func reopenAt(t *testing.T, st *Store, path string) *Store {
	t.Helper()
	st.Close()
	st2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st2.Close() })
	return st2
}

func libItem(t *testing.T, st *Store, key, typ, title string, parent int64, version int) int64 {
	t.Helper()
	if err := st.Exec(`INSERT INTO items(key, library, type, parent, parent_key, version, synced, deleted, added, modified, title, creators_sort, date, listable)
		VALUES(?,1,?,?,'',?,1,0,'2024-01-01 00:00:00','2024-01-01 00:00:00',?,'','',?)`,
		key, typ, parent, version, title, boolInt(listableType(typ, parentKeyOf(parent)))); err != nil {
		t.Fatal(err)
	}
	id, err := st.itemID(userLib, key)
	if err != nil || id == 0 {
		t.Fatalf("item %s: %v", key, err)
	}
	if title != "" {
		if err := st.Exec(`INSERT INTO fields(item, name, val) VALUES(?,'title',?)`, id, title); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func syncData(t *testing.T, st *Store, typ sync.ObjectType, key string) (map[string]any, bool) {
	t.Helper()
	data, ok, err := st.syncJSON(userLib, typ, key)
	if err != nil {
		t.Fatal(err)
	}
	return data, ok
}

func unsynced(t *testing.T, st *Store, typ sync.ObjectType) []string {
	t.Helper()
	keys, err := st.UnsyncedKeys(context.Background(), userLib, typ)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func collByName(t *testing.T, st *Store, name string) *Collection {
	t.Helper()
	cs, err := st.ListCollections()
	if err != nil {
		t.Fatal(err)
	}
	for i := range cs {
		if cs[i].Name == name {
			return &cs[i]
		}
	}
	return nil
}

func TestCollectionCreateRenameMove(t *testing.T) {
	st, path := libStore(t)
	top, err := st.CreateCollection("诗歌", 0)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := st.CreateCollection(" 战后 ", top)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateCollection("  ", 0); err == nil {
		t.Fatal("empty name accepted")
	}
	other, err := st.CreateCollection("小说", 0)
	if err != nil {
		t.Fatal(err)
	}
	st = reopenAt(t, st, path)
	c := collByName(t, st, "战后")
	if c == nil || c.ID != sub || c.Parent != top {
		t.Fatalf("sub collection %+v", c)
	}
	topKey, subKey := st.collKey(top), st.collKey(sub)
	data, ok := syncData(t, st, sync.TypeCollection, subKey)
	if !ok || data["parentCollection"] != topKey || data["name"] != "战后" {
		t.Fatalf("sub json %v", data)
	}
	if keys := unsynced(t, st, sync.TypeCollection); len(keys) != 3 {
		t.Fatalf("unsynced %v", keys)
	}

	if err := st.RenameCollection(sub, "战后诗歌"); err != nil {
		t.Fatal(err)
	}
	if err := st.MoveCollection(top, sub); err == nil {
		t.Fatal("cycle accepted")
	}
	if err := st.MoveCollection(sub, sub); err == nil {
		t.Fatal("self parent accepted")
	}
	if err := st.MoveCollection(sub, other); err != nil {
		t.Fatal(err)
	}
	st = reopenAt(t, st, path)
	c = collByName(t, st, "战后诗歌")
	if c == nil || c.Parent != other {
		t.Fatalf("moved %+v", c)
	}
	data, _ = syncData(t, st, sync.TypeCollection, subKey)
	if data["parentCollection"] != st.collKey(other) || data["name"] != "战后诗歌" {
		t.Fatalf("moved json %v", data)
	}
	if err := st.MoveCollection(sub, 0); err != nil {
		t.Fatal(err)
	}
	st = reopenAt(t, st, path)
	if c = collByName(t, st, "战后诗歌"); c.Parent != 0 {
		t.Fatalf("top level %+v", c)
	}
	data, _ = syncData(t, st, sync.TypeCollection, subKey)
	if data["parentCollection"] != false {
		t.Fatalf("top json %v", data)
	}
	obj, ok, err := st.GetObject(context.Background(), userLib, sync.TypeCollection, subKey)
	if err != nil || !ok || obj.Synced {
		t.Fatalf("object %+v %v %v", obj, ok, err)
	}
}

func TestCollectionMembership(t *testing.T) {
	st, path := libStore(t)
	coll, err := st.CreateCollection("诗歌", 0)
	if err != nil {
		t.Fatal(err)
	}
	a := libItem(t, st, "ITEMAAAA", "book", "Libro A", 0, 5)
	b := libItem(t, st, "ITEMBBBB", "journalArticle", "Artículo B", 0, 0)
	att := libItem(t, st, "ATTAAAAA", "attachment", "a.pdf", a, 5)
	n, err := st.AddToCollection(coll, []int64{a, b, att, a})
	if err != nil || n != 2 {
		t.Fatalf("added %d %v", n, err)
	}
	st = reopenAt(t, st, path)
	rows, err := st.ListItems(coll, "title", false, 0)
	if err != nil || len(rows) != 2 {
		t.Fatalf("collection rows %v %v", rows, err)
	}
	key := st.collKey(coll)
	data, ok := syncData(t, st, sync.TypeItem, "ITEMAAAA")
	if !ok || !slices.Contains(anyList(data["collections"]), any(key)) || data["version"] != float64(5) || data["title"] != "Libro A" {
		t.Fatalf("item json %v", data)
	}
	if keys := unsynced(t, st, sync.TypeItem); len(keys) != 2 {
		t.Fatalf("unsynced %v", keys)
	}
	cs, err := st.ItemCollections(a)
	if err != nil || len(cs) != 1 || cs[0] != coll {
		t.Fatalf("item collections %v %v", cs, err)
	}
	if err := st.RemoveFromCollection(coll, []int64{a}); err != nil {
		t.Fatal(err)
	}
	st = reopenAt(t, st, path)
	rows, _ = st.ListItems(coll, "title", false, 0)
	if len(rows) != 1 || rows[0].ID != b {
		t.Fatalf("after remove %v", rows)
	}
	data, _ = syncData(t, st, sync.TypeItem, "ITEMAAAA")
	if len(anyList(data["collections"])) != 0 {
		t.Fatalf("collections after remove %v", data["collections"])
	}
	_, _, unfiled, _ := st.Counts()
	if unfiled != 1 {
		t.Fatalf("unfiled %d", unfiled)
	}
}

func TestTrashRestoreErase(t *testing.T) {
	st, path := libStore(t)
	parent := libItem(t, st, "PARENT01", "book", "Libro", 0, 7)
	att := libItem(t, st, "ATTACH01", "attachment", "linked.pdf", parent, 7)
	note := libItem(t, st, "NOTE0001", "note", "nota", parent, 0)
	other := libItem(t, st, "OTHER001", "book", "Otro", 0, 3)
	if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,?,2,'application/pdf','D:\papers\linked.pdf')`, att, parent); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO notes(item, parent, title, html) VALUES(?,?,'nota','<p>nota</p>')`, note, parent); err != nil {
		t.Fatal(err)
	}
	if err := st.TrashItems([]int64{parent}); err != nil {
		t.Fatal(err)
	}
	st = reopenAt(t, st, path)
	trash, err := st.ListItems(CollTrash, "title", false, 0)
	if err != nil || len(trash) != 1 || trash[0].ID != parent {
		t.Fatalf("trash %v %v", trash, err)
	}
	kids, err := st.TrashChildRows()
	if err != nil || len(kids) != 2 {
		t.Fatalf("trash kids %v %v", kids, err)
	}
	if all, n, _, _ := st.Counts(); all != 1 || n != 1 {
		t.Fatalf("counts all %d trash %d", all, n)
	}
	data, _ := syncData(t, st, sync.TypeItem, "ATTACH01")
	if data["deleted"] != true || data["parentItem"] != "PARENT01" || data["linkMode"] != "linked_file" || data["path"] != `D:\papers\linked.pdf` {
		t.Fatalf("attachment json %v", data)
	}
	if keys := unsynced(t, st, sync.TypeItem); len(keys) != 3 {
		t.Fatalf("unsynced %v", keys)
	}

	if err := st.RestoreItems([]int64{note}); err != nil {
		t.Fatal(err)
	}
	st = reopenAt(t, st, path)
	trash, _ = st.ListItems(CollTrash, "title", false, 0)
	if len(trash) != 1 || trash[0].ID != att {
		t.Fatalf("after child restore %v", trash)
	}
	data, _ = syncData(t, st, sync.TypeItem, "PARENT01")
	if _, ok := data["deleted"]; ok {
		t.Fatalf("parent still deleted %v", data)
	}

	if err := st.TrashItems([]int64{other}); err != nil {
		t.Fatal(err)
	}
	if err := st.EraseItems([]int64{att}); err != nil {
		t.Fatal(err)
	}
	if err := st.EmptyTrash(); err != nil {
		t.Fatal(err)
	}
	st = reopenAt(t, st, path)
	trash, _ = st.ListItems(CollTrash, "title", false, 0)
	if len(trash) != 0 {
		t.Fatalf("trash not empty %v", trash)
	}
	deleted, err := st.DeletedKeys(context.Background(), userLib, sync.TypeItem)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(deleted)
	if !slices.Equal(deleted, []string{"ATTACH01", "OTHER001"}) {
		t.Fatalf("deleted keys %v", deleted)
	}
	if _, ok := syncData(t, st, sync.TypeItem, "OTHER001"); ok {
		t.Fatal("sync object kept")
	}
	kidRows, _ := st.ChildRows()
	if len(kidRows) != 1 || kidRows[0].ID != note {
		t.Fatalf("children %v", kidRows)
	}
}

func TestEraseRemovesStoredFile(t *testing.T) {
	st, path := libStore(t)
	parent := libItem(t, st, "PARENT01", "book", "Libro", 0, 0)
	src := filepath.Join(t.TempDir(), "paper.pdf")
	if err := os.WriteFile(src, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	att, err := st.AddAttachment(parent, src, false)
	if err != nil {
		t.Fatal(err)
	}
	link, err := st.AddAttachment(parent, src, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddAttachment(att, src, false); err == nil {
		t.Fatal("attachment on attachment")
	}
	st = reopenAt(t, st, path)
	file, err := st.AttachmentFile(att)
	if err != nil || filepath.Base(file) != "paper.pdf" {
		t.Fatalf("stored file %q %v", file, err)
	}
	file = filepath.Join(filepath.Dir(path), "storage", file)
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	lp, ct, err := st.AttachmentPath(link)
	if err != nil || lp != src || ct != "application/pdf" {
		t.Fatalf("linked %q %q %v", lp, ct, err)
	}
	kids, _ := st.ChildRows()
	if len(kids) != 2 {
		t.Fatalf("children %v", kids)
	}
	key, _ := st.ItemKey(att)
	data, _ := syncData(t, st, sync.TypeItem, key)
	if data["linkMode"] != "imported_file" || data["parentItem"] != "PARENT01" || data["md5"] == "" {
		t.Fatalf("attachment json %v", data)
	}
	if err := st.TrashItems([]int64{parent}); err != nil {
		t.Fatal(err)
	}
	if err := st.EmptyTrash(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Fatalf("storage dir kept: %v", err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("linked source removed")
	}
	if deleted, _ := st.DeletedKeys(context.Background(), userLib, sync.TypeItem); len(deleted) != 0 {
		t.Fatalf("unsynced objects queued as deleted %v", deleted)
	}
}

func TestDeleteCollection(t *testing.T) {
	st, path := libStore(t)
	top, _ := st.CreateCollection("A", 0)
	sub, _ := st.CreateCollection("B", top)
	keep, _ := st.CreateCollection("C", 0)
	if err := st.Exec(`UPDATE collections SET version=4 WHERE id=?`, sub); err != nil {
		t.Fatal(err)
	}
	x := libItem(t, st, "ITEMXXXX", "book", "X", 0, 2)
	y := libItem(t, st, "ITEMYYYY", "book", "Y", 0, 2)
	st.AddToCollection(top, []int64{x})
	st.AddToCollection(sub, []int64{y})
	st.AddToCollection(keep, []int64{x})
	subKey := st.collKey(sub)

	if err := st.DeleteCollection(top, false); err != nil {
		t.Fatal(err)
	}
	st = reopenAt(t, st, path)
	cs, _ := st.ListCollections()
	if len(cs) != 1 || cs[0].ID != keep {
		t.Fatalf("collections %v", cs)
	}
	all, trash, unfiled, _ := st.Counts()
	if all != 2 || trash != 0 || unfiled != 1 {
		t.Fatalf("counts %d %d %d", all, trash, unfiled)
	}
	data, _ := syncData(t, st, sync.TypeItem, "ITEMXXXX")
	if got := anyList(data["collections"]); len(got) != 1 || got[0] != st.collKey(keep) {
		t.Fatalf("x collections %v", got)
	}
	deleted, _ := st.DeletedKeys(context.Background(), userLib, sync.TypeCollection)
	if !slices.Equal(deleted, []string{subKey}) {
		t.Fatalf("deleted collections %v", deleted)
	}

	if err := st.DeleteCollection(keep, true); err != nil {
		t.Fatal(err)
	}
	st = reopenAt(t, st, path)
	all, trash, _, _ = st.Counts()
	if all != 1 || trash != 1 {
		t.Fatalf("after delete with items %d %d", all, trash)
	}
	data, _ = syncData(t, st, sync.TypeItem, "ITEMXXXX")
	if data["deleted"] != true || len(anyList(data["collections"])) != 0 {
		t.Fatalf("x json %v", data)
	}
}

func parentKeyOf(parent int64) string {
	if parent == 0 {
		return ""
	}
	return fmt.Sprint(parent)
}
