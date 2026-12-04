package importer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"
	"gotero/internal/store"
)

func bbtWriteDB(t *testing.T, zoteroDir string, ddl, rows []string) string {
	t.Helper()
	if err := os.MkdirAll(zoteroDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(zoteroDir, "better-bibtex.sqlite")
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range ddl {
		if _, err := db.Execute(context.Background(), stmt); err != nil {
			t.Fatalf("ddl %q: %v", stmt, err)
		}
	}
	for _, stmt := range rows {
		if _, err := db.Execute(context.Background(), stmt); err != nil {
			t.Fatalf("row %q: %v", stmt, err)
		}
	}
	return path
}

func bbtStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0), (2, 'group', 0)`); err != nil {
		t.Fatal(err)
	}
	return st
}

func bbtAddItem(t *testing.T, st *store.Store, id, library int64, key string) {
	t.Helper()
	if err := st.Exec(`INSERT INTO items(id, key, library, type, parent, version, added, modified, title, listable)
		VALUES(?,?,?,'book',0,1,'2024-01-01 00:00:00','2024-01-01 00:00:00','book',1)`, id, key, library); err != nil {
		t.Fatalf("insert item %d: %v", id, err)
	}
}

func bbtNewDDL() []string {
	return []string{
		`CREATE TABLE citationkey(itemID INT, libraryID INT, itemKey TEXT, citationKey TEXT, pinned INT)`,
	}
}

func TestImportBetterBibTeXMissingFile(t *testing.T) {
	st := bbtStore(t)
	n, err := ImportBetterBibTeX(st, t.TempDir())
	if err != nil || n != 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestImportBetterBibTeXOldSchema(t *testing.T) {
	st := bbtStore(t)
	bbtAddItem(t, st, 10, 1, "AAAA1111")
	dir := t.TempDir()
	bbtWriteDB(t, dir, []string{
		`CREATE TABLE citationkey(itemID INT PRIMARY KEY, citationKey TEXT)`,
	}, []string{
		`INSERT INTO citationkey(itemID, citationKey) VALUES(10, 'doe2020')`,
	})
	n, err := ImportBetterBibTeX(st, dir)
	if err != nil || n != 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestImportBetterBibTeXMissingTable(t *testing.T) {
	st := bbtStore(t)
	bbtAddItem(t, st, 10, 1, "AAAA1111")
	dir := t.TempDir()
	bbtWriteDB(t, dir, []string{`CREATE TABLE other(itemKey TEXT, libraryID INT, citationKey TEXT)`}, nil)
	n, err := ImportBetterBibTeX(st, dir)
	if err != nil || n != 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestImportBetterBibTeXKeys(t *testing.T) {
	st := bbtStore(t)
	bbtAddItem(t, st, 10, 1, "AAAA1111")
	bbtAddItem(t, st, 11, 1, "BBBB2222")
	bbtAddItem(t, st, 12, 2, "CCCC3333")
	bbtAddItem(t, st, 13, 1, "DDDD4444")
	bbtAddItem(t, st, 14, 1, "D5F3B6CF")

	dir := t.TempDir()
	path := bbtWriteDB(t, dir, bbtNewDDL(), []string{
		`INSERT INTO citationkey(itemID, libraryID, itemKey, citationKey, pinned) VALUES
			(1, 1, 'AAAA1111', 'doe2020', 0),
			(2, 1, 'BBBB2222', '', 0),
			(3, 2, 'CCCC3333', 'roe2019', 1),
			(4, 1, 'ZZZZ9999', 'ghost2018', 0),
			(5, 1, 'AAAA1111', 'doe2020b', 0),
			(6, 2, 'AAAA1111', 'samekey2021', 0),
			(7, 1, 'D5F3B6CF', 'ghi2021', 0)`,
	})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	n, err := ImportBetterBibTeX(st, dir)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("n=%d, 想要 3", n)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("better-bibtex.sqlite 被改了")
	}
}

func TestImportBetterBibTeXKeepsExistingKey(t *testing.T) {
	st := bbtStore(t)
	bbtAddItem(t, st, 10, 1, "AAAA1111")
	if err := st.SetCitationKeyQuiet(10, "mine2000"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bbtWriteDB(t, dir, bbtNewDDL(), []string{
		`INSERT INTO citationkey(itemID, libraryID, itemKey, citationKey, pinned) VALUES(1, 1, 'AAAA1111', 'doe2020', 0)`,
	})
	n, err := ImportBetterBibTeX(st, dir)
	if err != nil || n != 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	r, err := st.Query(`SELECT val FROM fields WHERE item=10 AND name='citationKey'`)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() || r.Str("val") != "mine2000" {
		t.Fatal("已有引用键被覆盖了")
	}
}

func TestImportBetterBibTeXReadOnlyJSON(t *testing.T) {
	st := bbtStore(t)
	bbtAddItem(t, st, 20, 2, "GRP00001")
	bbtAddItem(t, st, 21, 2, "GRP00002")
	if err := st.SetCitationKeyQuiet(21, "kept2001"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "better-bibtex"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "better-bibtex", "read-only.json")
	raw := `[{"itemID":1,"itemKey":"GRP00001","libraryID":2,"citationKey":"group2020"},{"itemID":2,"itemKey":"GRP00002","libraryID":2,"citationKey":"other2001"},{"itemID":3,"itemKey":"","libraryID":2,"citationKey":"bad"}]`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	n, err := ImportBetterBibTeX(st, dir)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	for id, want := range map[int64]string{20: "group2020", 21: "kept2001"} {
		r, err := st.Query(`SELECT val FROM fields WHERE item=? AND name='citationKey'`, id)
		if err != nil {
			t.Fatal(err)
		}
		if !r.Next() || r.Str("val") != want {
			t.Fatalf("item %d 引用键不对，想要 %s", id, want)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != raw {
		t.Fatal("read-only.json 被改了")
	}
}
