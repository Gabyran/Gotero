package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/sync"
)

func attStoreItem(t *testing.T, st *Store, dir, key, name, path string) int64 {
	t.Helper()
	id := libItem(t, st, key, "attachment", name, 0, 1)
	if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,0,0,'application/pdf',?)`, id, path); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(path, "storage:") {
		dir = filepath.Join(dir, "storage", key)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, strings.TrimPrefix(path, "storage:"))
		if err := os.WriteFile(file, []byte("%PDF-1.4 test"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func TestRenameAttachmentFile(t *testing.T) {
	st, dbPath := libStore(t)
	dir := filepath.Dir(dbPath)
	id := attStoreItem(t, st, dir, "ATTAAAAA", "PDF", "storage:old.pdf")

	name, err := st.RenameAttachmentFile(id, "新名字")
	if err != nil {
		t.Fatal(err)
	}
	if name != "新名字.pdf" {
		t.Fatalf("name %q", name)
	}
	file := filepath.Join(dir, "storage", "ATTAAAAA", "新名字.pdf")
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("new file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "storage", "ATTAAAAA", "old.pdf")); err == nil {
		t.Fatal("old file still there")
	}
	path, _, err := st.AttachmentPath(id)
	if err != nil {
		t.Fatal(err)
	}
	if path != "storage:新名字.pdf" {
		t.Fatalf("path %q", path)
	}
	keys := unsynced(t, st, sync.TypeItem)
	if len(keys) != 1 || keys[0] != "ATTAAAAA" {
		t.Fatalf("unsynced %v", keys)
	}
	if r, err := st.Query(`SELECT synced FROM items WHERE id=?`, id); err != nil || !r.Next() || r.Int("synced") != 0 {
		t.Fatalf("item not unsynced: %v", err)
	}
	data, ok := syncData(t, st, sync.TypeItem, "ATTAAAAA")
	if !ok || data["filename"] != "新名字.pdf" {
		t.Fatalf("sync data %v", data)
	}

	if _, err := st.RenameAttachmentFile(id, "bad/name"); err == nil {
		t.Fatal("slash name accepted")
	}
	if _, err := st.RenameAttachmentFile(id, "bad:name"); err == nil {
		t.Fatal("colon name accepted")
	}
	if _, err := st.RenameAttachmentFile(id, "  "); err == nil {
		t.Fatal("blank name accepted")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("file changed after errors: %v", err)
	}
	if path, _, _ := st.AttachmentPath(id); path != "storage:新名字.pdf" {
		t.Fatalf("path after errors %q", path)
	}

	if err := os.WriteFile(filepath.Join(dir, "storage", "ATTAAAAA", "taken.pdf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RenameAttachmentFile(id, "taken.pdf"); err == nil {
		t.Fatal("existing name accepted")
	}

	if _, err := st.RenameAttachmentFile(id, "新名字.pdf"); err != nil {
		t.Fatalf("same name: %v", err)
	}
}
