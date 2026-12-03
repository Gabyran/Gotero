package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func backdateTrash(t *testing.T, st *Store, id int64, when time.Time) {
	t.Helper()
	if err := st.Exec(`UPDATE deleted SET date=? WHERE object='item' AND id=?`, when.UTC().Format("2006-01-02 15:04:05"), id); err != nil {
		t.Fatal(err)
	}
}

func TestPurgeTrashErasesOnlyExpiredItems(t *testing.T) {
	st, _ := libStore(t)
	old := libItem(t, st, "PARENT01", "book", "Viejo", 0, 0)
	fresh := libItem(t, st, "PARENT02", "book", "Nuevo", 0, 0)
	if err := st.TrashItems([]int64{old, fresh}); err != nil {
		t.Fatal(err)
	}
	backdateTrash(t, st, old, time.Now().AddDate(0, 0, -40))
	backdateTrash(t, st, fresh, time.Now().AddDate(0, 0, -1))

	n, err := st.PurgeTrash(30)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("purged %d items, want 1", n)
	}
	all, trash, _, err := st.Counts()
	if err != nil {
		t.Fatal(err)
	}
	if all != 0 || trash != 1 {
		t.Fatalf("counts all=%d trash=%d", all, trash)
	}
	rows, err := st.ListItems(CollTrash, "title", false, 0)
	if err != nil || len(rows) != 1 || rows[0].Title != "Nuevo" {
		t.Fatalf("trash after purge %+v %v", rows, err)
	}
	r, err := st.Query(`SELECT count(*) AS n FROM deleted WHERE object='item' AND id=?`, old)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() || r.Int("n") != 0 {
		t.Fatal("trash date kept for the erased item")
	}
}

func TestPurgeTrashZeroDaysKeepsEverything(t *testing.T) {
	st, _ := libStore(t)
	id := libItem(t, st, "PARENT01", "book", "Viejo", 0, 0)
	if err := st.TrashItems([]int64{id}); err != nil {
		t.Fatal(err)
	}
	backdateTrash(t, st, id, time.Now().AddDate(0, 0, -400))
	n, err := st.PurgeTrash(0)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("purged %d items with days=0", n)
	}
	_, trash, _, err := st.Counts()
	if err != nil {
		t.Fatal(err)
	}
	if trash != 1 {
		t.Fatalf("trash holds %d items, want 1", trash)
	}
}

func TestPurgeTrashRemovesStoredFiles(t *testing.T) {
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
	file, err := st.AttachmentFile(att)
	if err != nil {
		t.Fatal(err)
	}
	file = filepath.Join(filepath.Dir(path), "storage", file)
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	if err := st.TrashItems([]int64{parent}); err != nil {
		t.Fatal(err)
	}
	backdateTrash(t, st, parent, time.Now().AddDate(0, 0, -31))
	backdateTrash(t, st, att, time.Now().AddDate(0, 0, -31))
	n, err := st.PurgeTrash(30)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("purged %d items, want the parent and its attachment", n)
	}
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Fatalf("storage dir kept: %v", err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("source file removed")
	}
	all, trash, _, err := st.Counts()
	if err != nil {
		t.Fatal(err)
	}
	if all != 0 || trash != 0 {
		t.Fatalf("counts after purge all=%d trash=%d", all, trash)
	}
	if n, _ := st.PurgeTrash(30); n != 0 {
		t.Fatalf("second purge removed %d items", n)
	}
}
