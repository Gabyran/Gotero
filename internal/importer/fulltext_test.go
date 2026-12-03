package importer

import (
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/store"
)

func TestImportFullTextFromCache(t *testing.T) {
	dir := t.TempDir()
	zotero := filepath.Join(dir, "Zotero")
	data := filepath.Join(dir, "Gotero")
	if err := os.MkdirAll(filepath.Join(zotero, "storage", "ABCD1234"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	text := "第一章 文心雕龙\n\n夫文心者，言为文之用心也。\n"
	if err := os.WriteFile(filepath.Join(zotero, "storage", "ABCD1234", ".zotero-ft-cache"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(data, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO items(id, key, library, type, parent, version, added, modified, title, listable) VALUES(1, 'PARENT01', 1, 'book', 0, 1, '2024-01-01 00:00:00', '2024-01-01 00:00:00', '文心雕龙注', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO items(id, key, library, type, parent, version, added, modified, title, listable) VALUES(2, 'ABCD1234', 1, 'attachment', 1, 1, '2024-01-01 00:00:00', '2024-01-01 00:00:00', 'full.pdf', 0)`); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(2, 1, 0, 'application/pdf', 'storage:full.pdf')`); err != nil {
		t.Fatal(err)
	}
	res, err := ImportFullText(st, zotero)
	if err != nil {
		t.Fatal(err)
	}
	if res.Imported != 1 || res.Missing != 0 {
		t.Fatalf("imported=%d missing=%d", res.Imported, res.Missing)
	}
	hits, err := st.Search("文心雕龙", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("no hit for the imported pdf text")
	}
	if hits[0].ID != 1 {
		t.Fatalf("hit on item %d, want the parent item", hits[0].ID)
	}
	again, err := ImportFullText(st, zotero)
	if err != nil {
		t.Fatal(err)
	}
	if again.Imported != 0 || again.Skipped != 1 {
		t.Fatalf("second run imported=%d skipped=%d", again.Imported, again.Skipped)
	}
}
