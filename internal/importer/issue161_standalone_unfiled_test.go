package importer

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"
	"gotero/internal/store"
)

func TestZoteroMigrationStandalonePDFAttachmentListedInUnfiled(t *testing.T) {
	zotDir := t.TempDir()
	dbPath := filepath.Join(zotDir, "zotero.sqlite")
	writeZoteroDB(t, dbPath, 130)

	db, err := sqlite.Open(context.Background(), dbPath, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO items(itemID, itemTypeID, libraryID, key, version, synced, dateAdded, dateModified)
			VALUES(5, 1, 1, 'LOOSEPDF', 10, 1, '2024-01-03 10:00:00', '2024-01-03 10:00:00')`,
		`INSERT INTO itemDataValues(valueID, value) VALUES(3, 'loose.pdf')`,
		`INSERT INTO itemData(itemID, fieldID, valueID) VALUES(5, 1, 3)`,
		`INSERT INTO itemAttachments(itemID, parentItemID, linkMode, contentType, path, syncState, storageHash, storageModTime)
			VALUES(5, NULL, 0, 'application/pdf', 'storage:loose.pdf', 0, '', 0)`,
	} {
		if _, err := db.Execute(context.Background(), stmt); err != nil {
			db.Close()
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	db.Close()

	outDir := t.TempDir()
	if _, err := Run(Options{ZoteroDir: zotDir, DataDir: outDir, Fresh: true, SkipFiles: true}); err != nil {
		t.Fatal(err)
	}

	st, err := store.OpenRO(filepath.Join(outDir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	rows, err := st.ListItems(store.CollUnfiled, "title", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r.ID == 5 {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("standalone PDF attachment missing from CollUnfiled immediately after migration: rows=%+v", rows)
	}
	_, _, unfiled, err := st.Counts()
	if err != nil {
		t.Fatal(err)
	}
	if unfiled != 1 {
		t.Fatalf("unfiled count = %d, want 1", unfiled)
	}
}
