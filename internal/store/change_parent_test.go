package store

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/reader"
	"gotero/internal/sync"
)

func openParentStore(t *testing.T, dir string) *Store {
	t.Helper()
	st, err := Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		st.Close()
		t.Fatal(err)
	}
	return st
}

func childKeys(t *testing.T, st *Store, parentKey string) []string {
	t.Helper()
	kids, err := st.Children(context.Background(), 1, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, k := range kids {
		out = append(out, k.Key)
	}
	return out
}

func TestChangeParentMovesAttachmentWithFileAndAnnotations(t *testing.T) {
	dir := t.TempDir()
	st := openParentStore(t, dir)
	ctx := context.Background()
	if err := st.PutObject(ctx, userLib, sync.TypeCollection, &sync.Object{Key: "COLL0001", Version: 1, Data: map[string]any{"key": "COLL0001", "name": "Poesía"}}); err != nil {
		t.Fatal(err)
	}
	books, err := st.SaveItems(ctx, 1, []connector.ItemData{
		{ItemType: "book", Title: "Libro viejo", Collections: []string{"COLL0001"}},
		{ItemType: "book", Title: "Libro nuevo"},
	})
	if err != nil {
		t.Fatal(err)
	}
	oldParent, newParent := books[0], books[1]
	atts, err := st.SaveItems(ctx, 1, []connector.ItemData{{
		ItemType: "attachment", ParentItem: oldParent.Key, Title: "scan.pdf",
		LinkMode: "imported_file", ContentType: "application/pdf", Filename: "scan.pdf",
	}})
	if err != nil {
		t.Fatal(err)
	}
	att := atts[0]
	if err := st.SaveFile(ctx, att.Key, connector.File{Filename: "scan.pdf", ContentType: "application/pdf", Data: []byte("%PDF-1.4")}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAnnotation(ctx, reader.Annotation{
		Key: "ANN00001", Version: 1,
		Data: reader.AnnotationData{
			ParentItem: att.Key, AnnotationType: "highlight", AnnotationText: "aire",
			AnnotationComment: "nota", AnnotationColor: "#ffd400", AnnotationPageLabel: "1",
			AnnotationSortIndex: "00000|000100|00000", DateAdded: "2024-01-01T00:00:00Z",
			DateModified: "2024-01-01T00:00:00Z",
		},
	}); err != nil {
		t.Fatal(err)
	}
	attID, err := st.ItemIDByKey(1, att.Key)
	if err != nil {
		t.Fatal(err)
	}
	newID, err := st.ItemIDByKey(1, newParent.Key)
	if err != nil {
		t.Fatal(err)
	}
	if keys := childKeys(t, st, oldParent.Key); len(keys) != 1 || keys[0] != att.Key {
		t.Fatalf("old parent children %v", keys)
	}
	if err := st.ChangeParentItem([]int64{attID}, newID); err != nil {
		t.Fatal(err)
	}
	if keys := childKeys(t, st, oldParent.Key); len(keys) != 0 {
		t.Fatalf("old parent still holds %v", keys)
	}
	if keys := childKeys(t, st, newParent.Key); len(keys) != 1 || keys[0] != att.Key {
		t.Fatalf("new parent children %v", keys)
	}
	obj, ok, err := st.GetObject(ctx, userLib, sync.TypeItem, att.Key)
	if err != nil || !ok || obj.Synced || obj.Data["parentItem"] != newParent.Key {
		t.Fatalf("attachment object %+v %v %v", obj, ok, err)
	}
	list, err := st.Annotations(ctx, att.Key)
	if err != nil || len(list) != 1 || list[0].Key != "ANN00001" {
		t.Fatalf("annotations %+v %v", list, err)
	}
	path := st.StoragePath(att.Key, "scan.pdf")
	if data, err := os.ReadFile(path); err != nil || string(data) != "%PDF-1.4" {
		t.Fatalf("stored file %q: %v", path, err)
	}
	st.Close()

	st = openParentStore(t, dir)
	defer st.Close()
	if keys := childKeys(t, st, newParent.Key); len(keys) != 1 || keys[0] != att.Key {
		t.Fatalf("after reopen new parent children %v", keys)
	}
	if keys := childKeys(t, st, oldParent.Key); len(keys) != 0 {
		t.Fatalf("after reopen old parent holds %v", keys)
	}
	if list, err := st.Annotations(ctx, att.Key); err != nil || len(list) != 1 {
		t.Fatalf("after reopen annotations %+v %v", list, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("after reopen file: %v", err)
	}
}

func TestChangeParentConvertsNoteToStandalone(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	if err := st.PutObject(ctx, userLib, sync.TypeCollection, &sync.Object{Key: "COLL0001", Version: 1, Data: map[string]any{"key": "COLL0001", "name": "Poesía"}}); err != nil {
		t.Fatal(err)
	}
	books, err := st.SaveItems(ctx, 1, []connector.ItemData{{ItemType: "book", Title: "Libro", Collections: []string{"COLL0001"}}})
	if err != nil {
		t.Fatal(err)
	}
	notes, err := st.SaveItems(ctx, 1, []connector.ItemData{{ItemType: "note", ParentItem: books[0].Key, Note: "<p>marginal</p>"}})
	if err != nil {
		t.Fatal(err)
	}
	noteID, err := st.ItemIDByKey(1, notes[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ChangeParentItem([]int64{noteID}, 0); err != nil {
		t.Fatal(err)
	}
	if keys := childKeys(t, st, books[0].Key); len(keys) != 0 {
		t.Fatalf("book still holds %v", keys)
	}
	data, err := st.ItemData(noteID)
	if err != nil {
		t.Fatal(err)
	}
	if data["parentItem"] != nil && data["parentItem"] != "" {
		t.Fatalf("note still has parent %v", data["parentItem"])
	}
	colls, ok := data["collections"].([]any)
	if !ok || len(colls) != 1 || colls[0] != "COLL0001" {
		t.Fatalf("note collections %v", data["collections"])
	}
	rows, err := st.ListItems(CollAll, "title", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r.ID == noteID {
			found = true
		}
	}
	if !found {
		t.Fatalf("standalone note not listed: %+v", rows)
	}
}

func TestChangeParentRollsBackWhenOneWriteFails(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	books, err := st.SaveItems(ctx, 1, []connector.ItemData{
		{ItemType: "book", Title: "Libro viejo"},
		{ItemType: "book", Title: "Libro nuevo"},
	})
	if err != nil {
		t.Fatal(err)
	}
	notes, err := st.SaveItems(ctx, 1, []connector.ItemData{
		{ItemType: "note", ParentItem: books[0].Key, Note: "<p>uno</p>"},
		{ItemType: "note", ParentItem: books[0].Key, Note: "<p>dos</p>"},
	})
	if err != nil {
		t.Fatal(err)
	}
	oldID, err := st.ItemIDByKey(1, books[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	newID, err := st.ItemIDByKey(1, books[1].Key)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, 0, len(notes))
	before := make([]map[string]any, 0, len(notes))
	for _, note := range notes {
		id, err := st.ItemIDByKey(1, note.Key)
		if err != nil {
			t.Fatal(err)
		}
		data, err := st.ItemData(id)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		before = append(before, data)
	}
	if err := st.Exec(`CREATE TRIGGER bloquea BEFORE UPDATE OF parent_key ON items WHEN NEW.key='` + notes[1].Key + `' BEGIN SELECT RAISE(ABORT, 'fallo'); END`); err != nil {
		t.Fatal(err)
	}
	if err := st.ChangeParentItem(ids, newID); err == nil {
		t.Fatal("mid-write failure reported as success")
	}
	for i, id := range ids {
		data, err := st.ItemData(id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(data, before[i]) {
			t.Fatalf("note %d changed after rollback: %+v want %+v", id, data, before[i])
		}
	}
	if keys := childKeys(t, st, books[0].Key); len(keys) != 2 {
		t.Fatalf("old parent lost children: %v", keys)
	}
	if keys := childKeys(t, st, books[1].Key); len(keys) != 0 {
		t.Fatalf("new parent gained children: %v", keys)
	}
	rows, err := st.ChildRows()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Parent != oldID {
			t.Fatalf("child row moved during rollback: %+v", r)
		}
	}
	if err := st.Exec(`DROP TRIGGER bloquea`); err != nil {
		t.Fatal(err)
	}
	if err := st.ChangeParentItem(ids, newID); err != nil {
		t.Fatal(err)
	}
	if keys := childKeys(t, st, books[1].Key); len(keys) != 2 {
		t.Fatalf("new parent children after retry %v", keys)
	}
}

func TestChangeParentRejectsWebAttachmentsAsStandalone(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	books, err := st.SaveItems(ctx, 1, []connector.ItemData{
		{ItemType: "book", Title: "Libro viejo"},
		{ItemType: "book", Title: "Libro nuevo"},
	})
	if err != nil {
		t.Fatal(err)
	}
	atts, err := st.SaveItems(ctx, 1, []connector.ItemData{
		{ItemType: "attachment", ParentItem: books[0].Key, Title: "instantánea", LinkMode: "imported_url", ContentType: "text/html"},
		{ItemType: "attachment", ParentItem: books[0].Key, Title: "web pdf", LinkMode: "imported_url", ContentType: "application/pdf"},
		{ItemType: "attachment", ParentItem: books[0].Key, Title: "enlace web", LinkMode: "linked_url", ContentType: "text/html"},
		{ItemType: "attachment", ParentItem: books[0].Key, Title: "archivo enlazado", LinkMode: "linked_file", ContentType: "application/pdf"},
	})
	if err != nil {
		t.Fatal(err)
	}
	newID, err := st.ItemIDByKey(1, books[1].Key)
	if err != nil {
		t.Fatal(err)
	}
	idOf := func(key string) int64 {
		t.Helper()
		id, err := st.ItemIDByKey(1, key)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	snapshot, webPDF, webLink, linkedFile := idOf(atts[0].Key), idOf(atts[1].Key), idOf(atts[2].Key), idOf(atts[3].Key)
	for _, id := range []int64{snapshot, webLink} {
		if err := st.ChangeParentItem([]int64{id}, 0); err == nil {
			t.Fatalf("web attachment %d converted to standalone", id)
		}
	}
	for id, want := range map[int64]bool{snapshot: false, webPDF: true, webLink: false, linkedFile: true} {
		if got := st.ChildCanBeStandalone(id); got != want {
			t.Fatalf("ChildCanBeStandalone(%d)=%v want %v", id, got, want)
		}
	}
	if keys := childKeys(t, st, books[0].Key); len(keys) != 4 {
		t.Fatalf("rejected conversion moved items: %v", keys)
	}
	if err := st.ChangeParentItem([]int64{snapshot}, newID); err != nil {
		t.Fatalf("web attachment cannot change parent: %v", err)
	}
	if err := st.ChangeParentItem([]int64{webPDF}, 0); err != nil {
		t.Fatalf("web pdf cannot become standalone: %v", err)
	}
	if keys := childKeys(t, st, books[1].Key); len(keys) != 1 || keys[0] != atts[0].Key {
		t.Fatalf("new parent children %v", keys)
	}
}
