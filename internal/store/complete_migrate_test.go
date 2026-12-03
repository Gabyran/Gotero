package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"
)

func TestCompleteFoldMigrationBackfillsOldDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	ctx := context.Background()
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE items(id INTEGER PRIMARY KEY, key TEXT NOT NULL, library INTEGER NOT NULL, type TEXT NOT NULL,
			parent INTEGER NOT NULL DEFAULT 0, version INTEGER NOT NULL DEFAULT 0, synced INTEGER NOT NULL DEFAULT 0,
			deleted INTEGER NOT NULL DEFAULT 0, added TEXT NOT NULL, modified TEXT NOT NULL, title TEXT NOT NULL DEFAULT '',
			creators_sort TEXT NOT NULL DEFAULT '', date TEXT NOT NULL DEFAULT '', listable INTEGER NOT NULL DEFAULT 1)`,
		`CREATE TABLE fields(item INTEGER NOT NULL, name TEXT NOT NULL, val TEXT NOT NULL, PRIMARY KEY(item, name))`,
		`CREATE INDEX fields_name ON fields(name)`,
		`CREATE INDEX fields_name_val ON fields(name, val COLLATE NOCASE)`,
		`CREATE TABLE creators(item INTEGER NOT NULL, ord INTEGER NOT NULL, first TEXT, last TEXT, mode INTEGER, role TEXT, PRIMARY KEY(item, ord))`,
		`CREATE INDEX creators_mode_last ON creators(mode, last COLLATE NOCASE)`,
		`CREATE INDEX creators_mode_first ON creators(mode, first COLLATE NOCASE)`,
		`INSERT INTO items(id, key, library, type, added, modified, title) VALUES(1, 'OLDBOOK01', 1, 'book', '2024-01-01 00:00:00', '2024-01-01 00:00:00', 'T')`,
		`INSERT INTO fields(item, name, val) VALUES(1, 'publisher', 'Éditions Anciennes')`,
		`INSERT INTO creators(item, ord, first, last, mode, role) VALUES(1, 0, 'Ana', 'Évora', 0, 'author')`,
	} {
		if _, err := db.Execute(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	got, err := st.FieldValuePrefix(1, "publisher", "ed", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"Éditions Anciennes"}) {
		t.Fatalf("migrated publisher = %v", got)
	}

	last, err := st.CreatorLastPrefix(1, 0, "", "ev", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(last, []CreatorMatch{{Last: "Évora", First: "Ana"}}) {
		t.Fatalf("migrated creators = %v", last)
	}

	rows, err := st.Query("EXPLAIN QUERY PLAN "+fieldPrefixSQL, "publisher", "a", "b", 1, completeFetch)
	if err != nil {
		t.Fatal(err)
	}
	var plan []string
	for rows.Next() {
		plan = append(plan, rows.Str("detail"))
	}
	if len(plan) == 0 || plan[0] != "SEARCH f USING INDEX fields_name_fold (name=? AND val_fold>? AND val_fold<?)" {
		t.Fatalf("plan = %v", plan)
	}
}
