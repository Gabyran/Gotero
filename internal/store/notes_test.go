package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/sync"
)

func repeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

func TestNoteTitleMatchesLibrary(t *testing.T) {
	dir := os.Getenv("GOTERO_DATA")
	if dir == "" {
		t.Skip("set GOTERO_DATA to a sandbox copy of the library")
	}
	st, err := OpenRO(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Skip("no gotero library:", err)
	}
	defer st.Close()
	r, err := st.Query(`SELECT n.item, n.html, i.title FROM notes n JOIN items i ON i.id=n.item`)
	if err != nil {
		t.Fatal(err)
	}
	total, same := 0, 0
	for r.Next() {
		total++
		if got := NoteTitle(r.Str("html")); got == r.Str("title") {
			same++
		} else {
			t.Errorf("note %d: title %q, Zotero has %q", r.Int("item"), got, r.Str("title"))
		}
	}
	t.Logf("%d of %d note titles match Zotero", same, total)
}

func noteStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gotero.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := st.PutObject(ctx, userLib, sync.TypeCollection, &sync.Object{Key: "COLL0001", Version: 3, Synced: true, Data: map[string]any{"key": "COLL0001", "name": "读书"}}); err != nil {
		t.Fatal(err)
	}
	book := map[string]any{"itemType": "book", "title": "La casa de los espejos", "dateAdded": "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00"}
	if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: "BOOK0001", Version: 7, Synced: true, Data: book}); err != nil {
		t.Fatal(err)
	}
	return st, path
}

func itemRow(t *testing.T, st *Store, id int64) (title string, listable, synced, version int64, modified string) {
	t.Helper()
	r, err := st.Query(`SELECT title, listable, synced, version, modified FROM items WHERE id=?`, id)
	if err != nil || !r.Next() {
		t.Fatalf("item %d: %v", id, err)
	}
	return r.Str("title"), r.Int("listable"), r.Int("synced"), r.Int("version"), r.Str("modified")
}

func TestChildNoteSaveAndReload(t *testing.T) {
	st, path := noteStore(t)
	ctx := context.Background()
	parent, err := st.itemID(userLib, "BOOK0001")
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.NewNote(parent, 0)
	if err != nil || id == 0 {
		t.Fatalf("new note: %d %v", id, err)
	}
	n, err := st.Note(id)
	if err != nil || n.Parent != parent || n.HTML != "" {
		t.Fatalf("new note %+v %v", n, err)
	}
	if _, listable, synced, _, _ := itemRow(t, st, id); listable != 0 || synced != 0 {
		t.Errorf("child note listable %d synced %d", listable, synced)
	}
	keys, _ := st.UnsyncedKeys(ctx, userLib, sync.TypeItem)
	if len(keys) != 1 || keys[0] != n.Key {
		t.Fatalf("unsynced %v, want [%s]", keys, n.Key)
	}
	if err := st.Exec(`UPDATE items SET modified='2000-01-01 00:00:00', version=5 WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	html := `<div data-schema-version="9"><h1>第三章</h1>` + "\n<p>时间与空间</p>\n</div>"
	if err := st.SaveNote(id, html); err != nil {
		t.Fatal(err)
	}
	st.Close()
	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	n, err = st.Note(id)
	if err != nil || n.HTML != html {
		t.Fatalf("reloaded note %+v %v", n, err)
	}
	title, _, synced, version, modified := itemRow(t, st, id)
	if title != "第三章" || synced != 0 || version != 5 || modified == "2000-01-01 00:00:00" {
		t.Errorf("item title %q synced %d version %d modified %s", title, synced, version, modified)
	}
	obj, ok, err := st.GetObject(ctx, userLib, sync.TypeItem, n.Key)
	if err != nil || !ok || obj.Synced || obj.Data["note"] != html || obj.Data["parentItem"] != "BOOK0001" {
		t.Fatalf("sync object %+v %v %v", obj, ok, err)
	}
	if _, has := obj.Data["title"]; has {
		t.Error("note object carries a title")
	}
	rows, err := st.ChildRows()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r.ID == id {
			found = r.Note && r.Parent == parent && r.Title == "第三章"
		}
	}
	if !found {
		t.Errorf("child rows %+v", rows)
	}
	d, err := st.Detail(parent)
	if err != nil || len(d.Notes) != 1 || d.Notes[0].Title != "第三章" {
		t.Fatalf("detail notes %+v %v", d, err)
	}
}

func TestStandaloneNoteInCollection(t *testing.T) {
	st, _ := noteStore(t)
	coll, err := st.collectionID(userLib, "COLL0001")
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.NewNote(0, coll)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveNote(id, `<div data-schema-version="9"><p>随想</p>`+"\n</div>"); err != nil {
		t.Fatal(err)
	}
	if title, listable, _, _, _ := itemRow(t, st, id); title != "随想" || listable != 1 {
		t.Errorf("standalone note title %q listable %d", title, listable)
	}
	loose, err := st.NewNote(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := st.Query(`SELECT library, listable FROM items WHERE id=?`, loose); !r.Next() || r.Int("library") != 1 || r.Int("listable") != 1 {
		t.Error("loose note not in the user library")
	}
	for _, c := range []int64{CollAll, coll} {
		rows, err := st.ListItems(c, "title", false, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range rows {
			found = found || r.ID == id && r.Type == "note" && r.Title == "随想"
		}
		if !found {
			t.Errorf("collection %d rows %+v lack the note", c, rows)
		}
	}
	rows, _ := st.ListItems(CollUnfiled, "title", false, 0)
	for _, r := range rows {
		if r.ID == id {
			t.Error("note in a collection listed as unfiled")
		}
	}
}
