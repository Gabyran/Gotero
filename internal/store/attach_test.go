package store

import (
	"context"
	"path/filepath"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/sync"
)

func TestStandaloneAttachmentListedAndMovedUnderParent(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	if err := st.PutObject(ctx, userLib, sync.TypeCollection, &sync.Object{Key: "COLL0001", Version: 1, Data: map[string]any{"key": "COLL0001", "name": "Poesía"}}); err != nil {
		t.Fatal(err)
	}
	saved, err := st.SaveItems(ctx, 1, []connector.ItemData{
		{ItemType: "attachment", Title: "scan.pdf", LinkMode: "imported_file", ContentType: "application/pdf", Filename: "scan.pdf", Collections: []string{"COLL0001"}},
		{ItemType: "note", Note: "<p>suelta</p>"},
	})
	if err != nil {
		t.Fatal(err)
	}
	att := saved[0]
	rows, err := st.ListItems(CollAll, "title", false, 0)
	if err != nil || len(rows) != 2 {
		t.Fatalf("standalone attachment and note listed: %+v %v", rows, err)
	}
	all, _, unfiled, _ := st.Counts()
	if all != 2 || unfiled != 1 {
		t.Fatalf("counts all=%d unfiled=%d", all, unfiled)
	}
	cid, err := st.collectionID(userLib, "COLL0001")
	if err != nil {
		t.Fatal(err)
	}
	if ids, _ := st.TopItemIDs(cid); len(ids) != 1 {
		t.Fatalf("collection items %v", ids)
	}
	parent, err := st.SaveItems(ctx, 1, []connector.ItemData{{ItemType: "book", Title: "Libro", Collections: []string{"COLL0001"}}})
	if err != nil {
		t.Fatal(err)
	}
	data := att.Data
	data.ParentItem = parent[0].Key
	data.Collections = nil
	data.Title = "PDF"
	moved, err := st.UpdateItem(ctx, 1, data)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Version != att.Version+1 || moved.Data.ParentItem != parent[0].Key || len(moved.Data.Collections) != 0 {
		t.Fatalf("moved %+v", moved)
	}
	obj, _, err := st.GetObject(ctx, userLib, sync.TypeItem, att.Key)
	if err != nil || obj.Synced {
		t.Fatalf("moved attachment must be pending sync: %+v %v", obj, err)
	}
	rows, _ = st.ListItems(CollAll, "title", false, 0)
	if len(rows) != 2 {
		t.Fatalf("after move the list holds the parent and the note: %+v", rows)
	}
	ids, _ := st.TopItemIDs(cid)
	pid, _ := st.ItemIDByKey(1, parent[0].Key)
	if len(ids) != 1 || ids[0] != pid {
		t.Fatalf("collection now holds the parent only: %v want %d", ids, pid)
	}
	aid, _ := st.ItemIDByKey(1, att.Key)
	if first, _ := st.FirstAttachment(pid); first != aid {
		t.Fatalf("first attachment %d want %d", first, aid)
	}
	if lib, key, err := st.ItemLibrary(aid); err != nil || lib != 1 || key != att.Key {
		t.Fatalf("item library %d %q %v", lib, key, err)
	}
	if lib, key, err := st.CollectionRef(cid); err != nil || lib != 1 || key != "COLL0001" {
		t.Fatalf("collection ref %d %q %v", lib, key, err)
	}
	if got := st.StoragePath(att.Key, "../x/scan.pdf"); got != filepath.Join(st.dir, "storage", att.Key, "scan.pdf") {
		t.Fatalf("storage path %q", got)
	}
	if _, err := st.UpdateItem(ctx, 1, connector.ItemData{Key: "NOPE0000", ItemType: "book"}); err != connector.ErrNotFound {
		t.Fatalf("update missing: %v", err)
	}
}
