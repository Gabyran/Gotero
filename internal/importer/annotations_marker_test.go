package importer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"
	"gotero/internal/store"
)

func TestMigrateWritesImportedAnnotationsMarker(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Zotero")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, "zotero.sqlite")
	writeZoteroDB(t, dbPath, 120)
	ctx := context.Background()
	zdb, err := sqlite.Open(ctx, dbPath, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`ALTER TABLE itemAttachments ADD COLUMN lastProcessedModificationTime INT`,
		`UPDATE itemAttachments SET lastProcessedModificationTime=1700000000 WHERE itemID=2`,
		`INSERT INTO items(itemID, itemTypeID, libraryID, key, version, synced, dateAdded, dateModified)
			VALUES(5, 1, 1, 'ATTBBBBB', 10, 1, '2024-01-01 10:00:00', '2024-01-02 10:00:00')`,
		`INSERT INTO itemAttachments(itemID, parentItemID, linkMode, contentType, path, syncState, storageHash, storageModTime)
			VALUES(5, 1, 0, 'application/pdf', 'storage:otro.pdf', 0, '', 0)`,
	}
	for _, stmt := range stmts {
		if _, err := zdb.Execute(ctx, stmt); err != nil {
			t.Fatalf("%q: %v", stmt, err)
		}
	}
	zdb.Close()

	src, err := read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := src.lastProcessed[2]; got != 1700000000 {
		t.Fatalf("lastProcessed[2] = %d, want 1700000000", got)
	}
	if _, ok := src.lastProcessed[5]; ok {
		t.Fatal("an attachment without a processed time got one")
	}

	target := filepath.Join(t.TempDir(), "gotero.db")
	st, err := store.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := writeInto(st, src); err != nil {
		t.Fatal(err)
	}
	if got := st.Pref(store.ImportedAnnotationsMarker("ATTAAAAA"), ""); got != "1700000000000" {
		t.Fatalf("marker = %q, want 1700000000000", got)
	}
	if got := st.Pref(store.ImportedAnnotationsMarker("ATTBBBBB"), ""); got != "" {
		t.Fatalf("unexpected marker for an unprocessed attachment: %q", got)
	}
}
