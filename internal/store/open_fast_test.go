package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"
)

func TestOpenSetsSchemaUserVersionAndFastReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gotero.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := st.Query(`PRAGMA user_version`)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() || r.Int("user_version") < 1 {
		t.Fatalf("expected user_version >= 1 after Open, got %d", r.Int("user_version"))
	}
	ver := r.Int("user_version")

	tr, err := st.Query(`SELECT COUNT(*) AS n FROM sqlite_master WHERE type='trigger' AND name LIKE 'trg_webdav_%'`)
	if err != nil {
		t.Fatal(err)
	}
	if !tr.Next() || tr.Int("n") < 30 {
		t.Fatalf("expected >= 30 webdav triggers, got %d", tr.Int("n"))
	}

	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO items(id, key, library, type, parent, parent_key, added, modified, title) VALUES(1, 'FAST0001', 1, 'book', 0, '', '2026-01-01', '2026-01-01', 'Fast Open Book')`); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()

	r2, err := st2.Query(`PRAGMA user_version`)
	if err != nil {
		t.Fatal(err)
	}
	if !r2.Next() || r2.Int("user_version") != ver {
		t.Fatalf("reopened user_version = %d, want %d", r2.Int("user_version"), ver)
	}
	ir, err := st2.Query(`SELECT title FROM items WHERE key='FAST0001'`)
	if err != nil {
		t.Fatal(err)
	}
	if !ir.Next() || ir.Str("title") != "Fast Open Book" {
		t.Fatalf("expected persisted item after fast reopen")
	}
	if st2.DeviceID() == "" {
		t.Fatalf("expected DeviceID populated after fast reopen")
	}
}

func TestOpenMigratesLegacyDatabaseWithZeroUserVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	legacyStmts := []sqlite.Statement{
		{SQL: `CREATE TABLE items(id INTEGER PRIMARY KEY, key TEXT NOT NULL, library INTEGER NOT NULL, type TEXT NOT NULL, parent INTEGER NOT NULL DEFAULT 0, version INTEGER NOT NULL DEFAULT 0, synced INTEGER NOT NULL DEFAULT 0, deleted INTEGER NOT NULL DEFAULT 0, added TEXT NOT NULL, modified TEXT NOT NULL, title TEXT NOT NULL DEFAULT '', creators_sort TEXT NOT NULL DEFAULT '', date TEXT NOT NULL DEFAULT '')`},
		{SQL: `CREATE TABLE fields(item INTEGER NOT NULL, name TEXT NOT NULL, val TEXT NOT NULL, PRIMARY KEY(item, name))`},
		{SQL: `CREATE INDEX fields_name_val ON fields(name, val)`},
		{SQL: `CREATE TABLE creators(item INTEGER NOT NULL, ord INTEGER NOT NULL, first TEXT, last TEXT, mode INTEGER, role TEXT, PRIMARY KEY(item, ord))`},
		{SQL: `CREATE TABLE collections(id INTEGER PRIMARY KEY, key TEXT, library INTEGER, name TEXT, parent INTEGER NOT NULL DEFAULT 0, version INTEGER, synced INTEGER)`},
		{SQL: `INSERT INTO items(id, key, library, type, parent, added, modified, title) VALUES(1, 'LEG00001', 1, 'book', 0, '2025-01-01', '2025-01-01', 'Legacy Paper')`},
		{SQL: `INSERT INTO items(id, key, library, type, parent, added, modified, title) VALUES(2, 'LEG00002', 1, 'note', 1, '2025-01-01', '2025-01-01', 'Child Note')`},
		{SQL: `INSERT INTO items(id, key, library, type, parent, added, modified, title) VALUES(3, 'LEG00003', 1, 'note', 0, '2025-01-01', '2025-01-01', 'Standalone Note')`},
		{SQL: `INSERT INTO fields(item, name, val) VALUES(1, 'publicationTitle', 'Nature')`},
		{SQL: `INSERT INTO creators(item, ord, first, last, mode, role) VALUES(1, 0, 'Ada', 'Lovelace', 0, 'author')`},
	}
	if _, err := db.Transaction(context.Background(), legacyStmts); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	vr, err := st.Query(`PRAGMA user_version`)
	if err != nil {
		t.Fatal(err)
	}
	if !vr.Next() || vr.Int("user_version") < 1 {
		t.Fatalf("legacy migration did not bump user_version, got %d", vr.Int("user_version"))
	}

	for _, check := range []struct {
		table string
		col   string
	}{
		{"items", "parent_key"},
		{"items", "listable"},
		{"collections", "parent_key"},
		{"fields", "val_fold"},
		{"creators", "last_fold"},
		{"creators", "first_fold"},
	} {
		ok, err := st.hasColumn(check.table, check.col)
		if err != nil || !ok {
			t.Fatalf("missing migrated column %s.%s (err=%v)", check.table, check.col, err)
		}
	}

	lr, err := st.Query(`SELECT id, listable FROM items ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	gotList := map[int64]int64{}
	for lr.Next() {
		gotList[lr.Int("id")] = lr.Int("listable")
	}
	if gotList[1] != 1 || gotList[2] != 0 || gotList[3] != 1 {
		t.Fatalf("migrated listable = %v, want {1:1, 2:0, 3:1}", gotList)
	}

	fr, err := st.Query(`SELECT val_fold FROM fields WHERE item=1 AND name='publicationTitle'`)
	if err != nil || !fr.Next() || fr.Str("val_fold") != Fold("Nature") {
		t.Fatalf("val_fold backfill failed: got=%q want=%q err=%v", fr.Str("val_fold"), Fold("Nature"), err)
	}

	cr, err := st.Query(`SELECT last_fold, first_fold FROM creators WHERE item=1 AND ord=0`)
	if err != nil || !cr.Next() || cr.Str("last_fold") != Fold("Lovelace") || cr.Str("first_fold") != Fold("Ada") {
		t.Fatalf("creator fold backfill failed: err=%v", err)
	}
}

func BenchmarkOpenFresh(b *testing.B) {
	dir := b.TempDir()
	for i := 0; i < b.N; i++ {
		p := filepath.Join(dir, "db-"+string(rune('a'+i%26))+"-"+filepath.Base(b.TempDir())+".db")
		st, err := Open(p)
		if err != nil {
			b.Fatal(err)
		}
		_ = st.Close()
	}
}
