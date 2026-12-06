package importer

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/sqlite"
	"gotero/internal/platform"
	"gotero/internal/store"
)

func TestMigrateLiveWALAndUnreadableShm(t *testing.T) {
	src := fakeZotero(t)
	dbPath := filepath.Join(src, "zotero.sqlite")

	// Open Zotero DB in WAL mode and write a new item without closing the connection,
	// keeping changes in zotero.sqlite-wal just like a live Zotero 7 session.
	live, err := sqlite.Open(context.Background(), dbPath, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	if _, err := live.Query(context.Background(), `PRAGMA journal_mode=WAL`); err != nil {
		t.Fatal(err)
	}
	if _, err := live.Execute(context.Background(), `PRAGMA wal_autocheckpoint=0`); err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`INSERT INTO items(itemID, itemTypeID, libraryID, key, version, synced, dateAdded, dateModified)
		 VALUES(99, 2, 1, 'WALBOOK1', 11, 1, '2024-05-01 10:00:00', '2024-05-01 10:00:00')`,
		`INSERT INTO itemDataValues(valueID, value) VALUES(99, 'Live WAL Book')`,
		`INSERT INTO itemData(itemID, fieldID, valueID) VALUES(99, 1, 99)`,
	}
	for _, q := range stmts {
		if _, err := live.Execute(context.Background(), q); err != nil {
			t.Fatalf("%q: %v", q, err)
		}
	}
	if _, err := os.Stat(dbPath + "-wal"); err != nil {
		t.Fatalf("expected WAL file to exist: %v", err)
	}

	// Simulate an unreadable/locked -shm (as happens on Windows via byte-range locks).
	shmPath := dbPath + "-shm"
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if _, err := os.Stat(shmPath); err == nil {
			if err := os.Chmod(shmPath, 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(shmPath, 0o644) })
		}
	}

	summary, err := Probe(src)
	if err != nil {
		t.Fatalf("Probe with live WAL failed: %v", err)
	}
	if summary.Items != 5 {
		t.Fatalf("Probe items = %d, want 5 (including WAL item)", summary.Items)
	}

	dst := filepath.Join(t.TempDir(), "Gotero")
	res, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst})
	if err != nil {
		t.Fatalf("Migrate with live WAL failed: %v", err)
	}
	if res.Items != 5 {
		t.Fatalf("migrated items = %d, want 5", res.Items)
	}

	st, err := store.OpenRO(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r, err := st.Query(`SELECT title FROM items WHERE key='WALBOOK1'`)
	if err != nil || !r.Next() || r.Str("title") != "Live WAL Book" {
		t.Fatalf("WAL item missing in migrated db: err=%v", err)
	}
}

func TestMigrateCorruptFulltextSQLiteDoesNotAbort(t *testing.T) {
	src := fakeZotero(t)
	// Write a corrupt fulltext.sqlite into Zotero dir.
	if err := os.WriteFile(filepath.Join(src, "fulltext.sqlite"), []byte("not a sqlite database"), 0o644); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "Gotero")
	res, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst})
	if err != nil {
		t.Fatalf("Migrate failed due to corrupt fulltext.sqlite: %v", err)
	}
	if res.Items != 4 {
		t.Fatalf("items = %d, want 4", res.Items)
	}

	st, err := store.OpenRO(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if ok, err := st.HasFullText(2); err != nil || !ok {
		t.Fatalf("fulltext cache should still be imported when fulltext.sqlite is unreadable: ok=%v err=%v", ok, err)
	}
}

func TestMigrateInvalidUTF8AndNULBytes(t *testing.T) {
	src := fakeZotero(t)
	db, err := sqlite.Open(context.Background(), filepath.Join(src, "zotero.sqlite"), sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Inject raw invalid UTF-8 (0xFF 0xFE) and NUL (0x00) bytes stored as TEXT in SQLite.
	stmts := []string{
		`UPDATE itemDataValues SET value = CAST(X'42616400FFFE5469746C65' AS TEXT) WHERE valueID = 1`,
		`UPDATE tags SET name = CAST(X'746167FF0031' AS TEXT) WHERE tagID = 1`,
		`UPDATE itemNotes SET note = CAST(X'3C703E6E6F746500FE3C2F703E' AS TEXT) WHERE itemID = 3`,
		`UPDATE itemAnnotations SET text = CAST(X'616E6E00FF' AS TEXT) WHERE itemID = 4`,
	}
	for _, q := range stmts {
		if _, err := db.Execute(context.Background(), q); err != nil {
			db.Close()
			t.Fatalf("%q: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Also put invalid UTF-8 + NUL bytes in .zotero-ft-cache.
	badFT := append([]byte("hello "), 0x00, 0xff, 0xfe, ' ', 'w', 'o', 'r', 'l', 'd')
	if err := os.WriteFile(filepath.Join(src, "storage", "ATTAAAAA", ".zotero-ft-cache"), badFT, 0o644); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "Gotero")
	if _, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst}); err != nil {
		t.Fatalf("Migrate failed on invalid UTF-8/NUL bytes: %v", err)
	}

	st, err := store.OpenRO(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r, err := st.Query(`SELECT title FROM items WHERE id=1`)
	if err != nil || !r.Next() {
		t.Fatalf("query migrated title: %v", err)
	}
	title := r.Str("title")
	if !utf8.ValidString(title) || strings.ContainsRune(title, 0) || !strings.Contains(title, "Bad") || !strings.Contains(title, "Title") {
		t.Fatalf("unexpected sanitized title: %q", title)
	}
	if ok, err := st.HasFullText(2); err != nil || !ok {
		t.Fatalf("fulltext with invalid UTF-8 was not imported: ok=%v err=%v", ok, err)
	}
}

func TestMigrateDuplicateTagsFieldsCollectionsRelations(t *testing.T) {
	src := fakeZotero(t)
	db, err := sqlite.Open(context.Background(), filepath.Join(src, "zotero.sqlite"), sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		// Duplicate tag name via second tagID (automatic tag collides with manual tag 'etiqueta').
		`INSERT INTO tags(tagID, name) VALUES(2, 'etiqueta')`,
		`INSERT INTO itemTags(itemID, tagID, type) VALUES(1, 2, 1)`,
		// Duplicate fieldName via second fieldID.
		`INSERT INTO fieldsCombined(fieldID, fieldName) VALUES(99, 'title')`,
		`INSERT INTO itemDataValues(valueID, value) VALUES(99, 'Libro duplicado')`,
		`INSERT INTO itemData(itemID, fieldID, valueID) VALUES(1, 99, 99)`,
		// Duplicate collection membership.
		`INSERT INTO collectionItems(collectionID, itemID) VALUES(1, 1)`,
		// Duplicate relation.
		`INSERT INTO relationPredicates(predicateID, predicate) VALUES(1, 'dc:relation')`,
		`INSERT INTO itemRelations(itemID, predicateID, object) VALUES(1, 1, 'http://zotero.org/users/1/items/X')`,
		`INSERT INTO itemRelations(itemID, predicateID, object) VALUES(1, 1, 'http://zotero.org/users/1/items/X')`,
	}
	for _, q := range stmts {
		if _, err := db.Execute(context.Background(), q); err != nil {
			db.Close()
			t.Fatalf("%q: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "Gotero")
	if _, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst}); err != nil {
		t.Fatalf("Migrate failed on duplicate rows: %v", err)
	}

	st, err := store.OpenRO(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Manual tag (type=0) must win over automatic duplicate (type=1).
	r, err := st.Query(`SELECT type FROM tags WHERE item=1 AND name='etiqueta'`)
	if err != nil || !r.Next() {
		t.Fatalf("tag missing: %v", err)
	}
	if got := r.Int("type"); got != 0 {
		t.Fatalf("duplicate tag type = %d, want 0 (manual)", got)
	}
}

func TestMigrateSkipsUnreadableTranslatorFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires non-root POSIX permissions")
	}
	src := fakeZotero(t)
	badFile := filepath.Join(src, "translators", "Locked.js")
	if err := os.WriteFile(badFile, []byte("secret"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(badFile, 0o644) })

	dst := filepath.Join(t.TempDir(), "Gotero")
	if _, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst}); err != nil {
		t.Fatalf("Migrate should skip unreadable translator file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "translators", "Prueba.js")); err != nil {
		t.Fatalf("readable translator was not copied: %v", err)
	}
}

func TestMigrateRejectsSameOrNestedDataDir(t *testing.T) {
	src := fakeZotero(t)
	before := treeDigest(t, src)

	cases := []struct {
		name string
		dst  string
	}{
		{"same", src},
		{"nested_inside_zotero", filepath.Join(src, "gotero")},
		{"parent_of_zotero", filepath.Dir(src)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: tc.dst, Replace: true})
			if err == nil {
				t.Fatalf("expected error for %s (%s -> %s)", tc.name, src, tc.dst)
			}
		})
	}

	after := treeDigest(t, src)
	if len(before) != len(after) {
		t.Fatalf("ZoteroDir mutated: %d -> %d files", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("ZoteroDir file %s mutated", k)
		}
	}
}

func TestSwapLibraryRetriesTransientLock(t *testing.T) {
	src := fakeZotero(t)
	dst := filepath.Join(t.TempDir(), "Gotero")
	seedExistingGoteroLibrary(t, dst)

	oldRename := swapRename
	oldDelays := swapRetryDelays
	t.Cleanup(func() {
		swapRename = oldRename
		swapRetryDelays = oldDelays
	})
	swapRetryDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	failures := 0
	swapRename = func(oldPath, newPath string) error {
		if failures < 2 {
			failures++
			return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: syscall.EBUSY}
		}
		return os.Rename(oldPath, newPath)
	}

	res, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst, Replace: true})
	if err != nil {
		t.Fatalf("Migrate failed despite transient retryable rename lock: %v", err)
	}
	if failures != 2 {
		t.Fatalf("expected 2 transient failures before success, got %d", failures)
	}
	if res.Backup == "" {
		t.Fatal("expected backup path after swap")
	}
}

func TestDetectZoteroDirsParentProfilesINIAndUnicodeEscape(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "Users", "gabi")
	zoteroSupport := filepath.Join(home, "Library", "Application Support", "Zotero")
	externalProfile := filepath.Join(base, "CustomProfile")
	customData := filepath.Join(base, "文献库")
	touchZoteroAt(t, customData)

	// Encode "文献库" with \uXXXX escapes in prefs.js, and place profiles.ini in parent of Profiles/.
	escaped := strings.ReplaceAll(filepath.ToSlash(customData), "文献库", `\u6587\u732e\u5e93`)
	writeProfilePrefs(t, externalProfile, escaped)

	if err := os.MkdirAll(filepath.Join(zoteroSupport, "Profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	ini := "[Profile0]\nName=custom\nIsRelative=0\nPath=" + filepath.ToSlash(externalProfile) + "\n"
	if err := os.WriteFile(filepath.Join(zoteroSupport, "profiles.ini"), []byte(ini), 0o644); err != nil {
		t.Fatal(err)
	}

	got := DetectZoteroDirsFor(platform.Darwin, ZoteroEnv{Home: home})
	if !slices.Contains(got, customData) {
		t.Fatalf("DetectZoteroDirsFor did not find %q from parent profiles.ini + unicode escape; got %v", customData, got)
	}
}
