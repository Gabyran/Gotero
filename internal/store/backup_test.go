package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func seedBackupTestDB(t *testing.T, path string, rows int) {
	t.Helper()
	st, err := Open(path)
	if err != nil {
		t.Fatalf("open seed db: %v", err)
	}
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 1)`); err != nil {
		_ = st.Close()
		t.Fatalf("seed library: %v", err)
	}
	for i := 1; i <= rows; i++ {
		key := fmt.Sprintf("SEED%04d", i)
		title := fmt.Sprintf("Paper %d", i)
		if err := st.Exec(
			`INSERT INTO items(key, library, type, added, modified, title) VALUES(?, 1, 'journalArticle', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', ?)`,
			key, title,
		); err != nil {
			_ = st.Close()
			t.Fatalf("seed item %d: %v", i, err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close seed db: %v", err)
	}
}

func corruptMiddlePage(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read db to corrupt: %v", err)
	}
	if len(data) < 16384 {
		t.Fatalf("expected multi-page db >= 16384 bytes, got %d", len(data))
	}
	for i := 8192; i < 12288; i++ {
		data[i] = 0xFF
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write corrupt db: %v", err)
	}
}

func TestQuickCheckHealthyAndCorrupt(t *testing.T) {
	var nilStore *Store
	if err := nilStore.QuickCheck(context.Background()); err == nil {
		t.Fatal("expected error for nil store")
	}

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	seedBackupTestDB(t, dbPath, 200)

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open healthy db: %v", err)
	}
	if err := st.QuickCheck(context.Background()); err != nil {
		_ = st.Close()
		t.Fatalf("expected QuickCheck ok on healthy db, got: %v", err)
	}
	if err := st.QuickCheck(nil); err != nil {
		_ = st.Close()
		t.Fatalf("expected QuickCheck(nil) ok on healthy db, got: %v", err)
	}
	_ = st.Close()

	corruptMiddlePage(t, dbPath)
	corruptSt, err := OpenRaw(dbPath)
	if err != nil {
		t.Fatalf("open corrupt db raw: %v", err)
	}
	defer corruptSt.Close()

	if err := corruptSt.QuickCheck(context.Background()); err == nil {
		t.Fatal("expected QuickCheck error on corrupt db")
	}
}

func TestBackupRotateGenerationsAndPrune(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	seedBackupTestDB(t, dbPath, 1)

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	p1, err := st.BackupRotate(0)
	if err != nil {
		t.Fatalf("BackupRotate(0) failed: %v", err)
	}
	wantBak := filepath.Join(dir, "gotero.db.bak")
	if p1 != wantBak {
		t.Fatalf("BackupRotate path = %q, want %q", p1, wantBak)
	}
	if _, err := os.Stat(wantBak); err != nil {
		t.Fatalf("missing gotero.db.bak: %v", err)
	}

	insertItem := func(key, title string) {
		t.Helper()
		if err := st.Exec(
			`INSERT INTO items(key, library, type, added, modified, title) VALUES(?, 1, 'journalArticle', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', ?)`,
			key, title,
		); err != nil {
			t.Fatalf("insert %s: %v", key, err)
		}
	}

	insertItem("ITEM0002", "Paper Two")
	if _, err := st.BackupRotate(3); err != nil {
		t.Fatalf("BackupRotate #2: %v", err)
	}

	insertItem("ITEM0003", "Paper Three")
	if _, err := st.BackupRotate(3); err != nil {
		t.Fatalf("BackupRotate #3: %v", err)
	}

	insertItem("ITEM0004", "Paper Four")
	if _, err := st.BackupRotate(3); err != nil {
		t.Fatalf("BackupRotate #4: %v", err)
	}

	countItems := func(path string) int64 {
		t.Helper()
		ro, err := OpenRO(path)
		if err != nil {
			t.Fatalf("open backup %s: %v", path, err)
		}
		defer ro.Close()
		if err := ro.QuickCheck(context.Background()); err != nil {
			t.Fatalf("backup %s quick_check: %v", path, err)
		}
		r, err := ro.Query(`SELECT COUNT(*) AS n FROM items`)
		if err != nil {
			t.Fatalf("query backup %s: %v", path, err)
		}
		if !r.Next() {
			t.Fatalf("no count row in %s", path)
		}
		return r.Int("n")
	}

	if got := countItems(filepath.Join(dir, "gotero.db.bak")); got != 4 {
		t.Fatalf("gotero.db.bak item count = %d, want 4", got)
	}
	if got := countItems(filepath.Join(dir, "gotero.db.1.bak")); got != 3 {
		t.Fatalf("gotero.db.1.bak item count = %d, want 3", got)
	}
	if got := countItems(filepath.Join(dir, "gotero.db.2.bak")); got != 2 {
		t.Fatalf("gotero.db.2.bak item count = %d, want 2", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "gotero.db.3.bak")); !os.IsNotExist(err) {
		t.Fatalf("expected gotero.db.3.bak to be pruned, stat err=%v", err)
	}

	if _, err := st.BackupRotate(2); err != nil {
		t.Fatalf("BackupRotate(2): %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "gotero.db.bak")); err != nil {
		t.Fatalf("expected gotero.db.bak after shrink keep=2: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "gotero.db.1.bak")); err != nil {
		t.Fatalf("expected gotero.db.1.bak after shrink keep=2: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "gotero.db.2.bak")); !os.IsNotExist(err) {
		t.Fatalf("expected gotero.db.2.bak to be removed when keep=2, err=%v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp") {
			t.Fatalf("leftover temp file in backup dir: %s", e.Name())
		}
	}
}

func TestBackupRotateWALStandalone(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	seedBackupTestDB(t, dbPath, 1)

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	if err := st.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		t.Fatalf("enable WAL: %v", err)
	}
	if err := st.Exec(
		`INSERT INTO items(key, library, type, added, modified, title) VALUES('WALKEY01', 1, 'journalArticle', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 'WAL Title')`,
	); err != nil {
		t.Fatalf("insert WAL row: %v", err)
	}

	bakPath, err := st.BackupRotate(3)
	if err != nil {
		t.Fatalf("BackupRotate in WAL mode: %v", err)
	}

	isolatedDir := t.TempDir()
	isolatedBak := filepath.Join(isolatedDir, "copy.db")
	raw, err := os.ReadFile(bakPath)
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if err := os.WriteFile(isolatedBak, raw, 0o600); err != nil {
		t.Fatalf("write isolated backup: %v", err)
	}

	ro, err := OpenRO(isolatedBak)
	if err != nil {
		t.Fatalf("open isolated backup: %v", err)
	}
	defer ro.Close()

	if err := ro.QuickCheck(context.Background()); err != nil {
		t.Fatalf("isolated backup quick_check: %v", err)
	}
	r, err := ro.Query(`SELECT title FROM items WHERE key='WALKEY01'`)
	if err != nil {
		t.Fatalf("query isolated backup: %v", err)
	}
	if !r.Next() || r.Str("title") != "WAL Title" {
		t.Fatalf("expected WAL Title in standalone backup")
	}
}

func TestBackupIfDue(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	seedBackupTestDB(t, dbPath, 1)

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	p1, created1, err := st.BackupIfDue(24*time.Hour, 3)
	if err != nil {
		t.Fatalf("BackupIfDue #1: %v", err)
	}
	if !created1 || p1 != filepath.Join(dir, "gotero.db.bak") {
		t.Fatalf("BackupIfDue #1 = (%q, %v), want (%q, true)", p1, created1, filepath.Join(dir, "gotero.db.bak"))
	}

	p2, created2, err := st.BackupIfDue(24*time.Hour, 3)
	if err != nil {
		t.Fatalf("BackupIfDue #2: %v", err)
	}
	if created2 || p2 != "" {
		t.Fatalf("BackupIfDue #2 = (%q, %v), want (\"\", false)", p2, created2)
	}
	if _, err := os.Stat(filepath.Join(dir, "gotero.db.1.bak")); !os.IsNotExist(err) {
		t.Fatalf("expected no rotation when skipped, err=%v", err)
	}

	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "gotero.db.bak"), old, old); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	p3, created3, err := st.BackupIfDue(0, 3)
	if err != nil {
		t.Fatalf("BackupIfDue #3: %v", err)
	}
	if !created3 || p3 != filepath.Join(dir, "gotero.db.bak") {
		t.Fatalf("BackupIfDue #3 = (%q, %v), want (%q, true)", p3, created3, filepath.Join(dir, "gotero.db.bak"))
	}
	if _, err := os.Stat(filepath.Join(dir, "gotero.db.1.bak")); err != nil {
		t.Fatalf("expected gotero.db.1.bak after due rotation: %v", err)
	}
}

func TestListBackups(t *testing.T) {
	dir := t.TempDir()

	empty, err := ListBackups(dir)
	if err != nil {
		t.Fatalf("ListBackups empty dir: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("expected 0 backups in empty dir, got %d", len(empty))
	}

	files := map[string]string{
		"gotero.db":                        "main",
		"gotero.db.bak":                    "gen0",
		"gotero.db.2.bak":                  "gen2",
		"gotero.db.1.bak":                  "gen1",
		"gotero.db.bak.tmp.12345":          "tmp",
		"gotero.db.corrupt.20260101-120000": "corrupt",
		"other.txt":                        "ignore",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	got, err := ListBackups(dir)
	if err != nil {
		t.Fatalf("ListBackups: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len(ListBackups) = %d, want 3", len(got))
	}
	wantNames := []string{"gotero.db.bak", "gotero.db.1.bak", "gotero.db.2.bak"}
	wantGens := []int{0, 1, 2}
	for i := range wantNames {
		if got[i].Name != wantNames[i] {
			t.Fatalf("got[%d].Name = %q, want %q", i, got[i].Name, wantNames[i])
		}
		if got[i].Generation != wantGens[i] {
			t.Fatalf("got[%d].Generation = %d, want %d", i, got[i].Generation, wantGens[i])
		}
		if got[i].Path != filepath.Join(dir, wantNames[i]) {
			t.Fatalf("got[%d].Path = %q, want %q", i, got[i].Path, filepath.Join(dir, wantNames[i]))
		}
		if got[i].Size != 4 {
			t.Fatalf("got[%d].Size = %d, want 4", i, got[i].Size)
		}
		if got[i].ModTime.IsZero() {
			t.Fatalf("got[%d].ModTime is zero", i)
		}
	}
}

func TestRestoreFromBackup(t *testing.T) {
	t.Run("restores valid backup and preserves corrupt original", func(t *testing.T) {
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "gotero.db")
		seedBackupTestDB(t, dbPath, 1)

		bakPath := filepath.Join(dir, "gotero.db.bak")
		rawBak, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatalf("read seed db for backup fixture: %v", err)
		}
		if err := os.WriteFile(bakPath, rawBak, 0o600); err != nil {
			t.Fatalf("write backup fixture: %v", err)
		}

		st, err := Open(dbPath)
		if err != nil {
			t.Fatalf("reopen db: %v", err)
		}
		if err := st.Exec(
			`INSERT INTO items(key, library, type, added, modified, title) VALUES('BAD00001', 1, 'journalArticle', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 'Extra Dirty')`,
		); err != nil {
			_ = st.Close()
			t.Fatalf("insert extra item: %v", err)
		}
		_ = st.Close()

		if err := RestoreFromBackup(dbPath, bakPath); err != nil {
			t.Fatalf("RestoreFromBackup: %v", err)
		}

		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		corruptFound := false
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "gotero.db.corrupt.") {
				info, err := e.Info()
				if err != nil {
					t.Fatal(err)
				}
				if info.Size() > 0 {
					corruptFound = true
				}
			}
		}
		if !corruptFound {
			t.Fatal("expected gotero.db.corrupt.<timestamp> file preserving old database")
		}

		restored, err := OpenRO(dbPath)
		if err != nil {
			t.Fatalf("open restored db: %v", err)
		}
		defer restored.Close()

		if err := restored.QuickCheck(context.Background()); err != nil {
			t.Fatalf("restored quick_check: %v", err)
		}
		r, err := restored.Query(`SELECT key FROM items`)
		if err != nil {
			t.Fatalf("query restored items: %v", err)
		}
		var keys []string
		for r.Next() {
			keys = append(keys, r.Str("key"))
		}
		if len(keys) != 1 || keys[0] != "SEED0001" {
			t.Fatalf("restored keys = %v, want [SEED0001]", keys)
		}
	})

	t.Run("rejects invalid or empty backup without modifying original", func(t *testing.T) {
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "gotero.db")
		seedBackupTestDB(t, dbPath, 1)

		badBak := filepath.Join(dir, "gotero.db.bak")
		if err := os.WriteFile(badBak, []byte("not-a-sqlite-file"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := RestoreFromBackup(dbPath, badBak); err == nil {
			t.Fatal("expected error restoring corrupt backup")
		}

		emptyBak := filepath.Join(dir, "gotero.db.1.bak")
		if err := os.WriteFile(emptyBak, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := RestoreFromBackup(dbPath, emptyBak); err == nil {
			t.Fatal("expected error restoring empty backup")
		}

		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "gotero.db.corrupt.") {
				t.Fatalf("unexpected corrupt backup file created on rejected restore: %s", e.Name())
			}
		}

		ro, err := OpenRO(dbPath)
		if err != nil {
			t.Fatalf("open original db after rejected restores: %v", err)
		}
		defer ro.Close()
		r, err := ro.Query(`SELECT key FROM items`)
		if err != nil {
			t.Fatal(err)
		}
		if !r.Next() || r.Str("key") != "SEED0001" {
			t.Fatal("expected original SEED0001 to remain intact")
		}
	})
}

func assertIntegrityCheckOK(t *testing.T, dbPath string) {
	t.Helper()
	ro, err := OpenRO(dbPath)
	if err != nil {
		t.Fatalf("open backup %s: %v", dbPath, err)
	}
	defer ro.Close()
	r, err := ro.Query(`PRAGMA integrity_check`)
	if err != nil {
		t.Fatalf("integrity_check %s: %v", dbPath, err)
	}
	var msgs []string
	for r.Next() {
		msgs = append(msgs, r.Str("integrity_check"))
	}
	if len(msgs) != 1 || msgs[0] != "ok" {
		t.Fatalf("backup %s failed integrity_check: %v", dbPath, msgs)
	}
}

func TestBackupRotateUnderConcurrentWriterNeverInstallsInconsistentBackup(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	seedBackupTestDB(t, dbPath, 10)

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open main store: %v", err)
	}
	defer st.Close()
	if err := st.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		t.Fatalf("enable WAL on main store: %v", err)
	}

	if _, err := st.BackupRotate(3); err != nil {
		t.Fatalf("initial BackupRotate: %v", err)
	}

	writer, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open concurrent writer store: %v", err)
	}
	defer writer.Close()
	if err := writer.Exec(`PRAGMA wal_autocheckpoint=4`); err != nil {
		t.Fatalf("set wal_autocheckpoint: %v", err)
	}

	stop := make(chan struct{})
	var writes atomic.Int64
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		pad := strings.Repeat("x", 160)
		for seq := 1; seq <= 150; seq++ {
			select {
			case <-stop:
				return
			default:
			}
			key := fmt.Sprintf("CONC%03d", ((seq-1)%40)+1)
			title := fmt.Sprintf("Concurrent Paper %d %s", seq, pad)
			if err := writer.Batch([]Stmt{
				{
					SQL:  `INSERT OR IGNORE INTO items(key, library, type, added, modified, title) VALUES(?, 1, 'journalArticle', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', ?)`,
					Args: []any{key, title},
				},
				{
					SQL:  `UPDATE items SET title=? WHERE key=?`,
					Args: []any{fmt.Sprintf("Updated %d %s", seq, pad), key},
				},
			}); err == nil {
				writes.Add(1)
			}
		}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for writes.Load() < 5 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}

	for i := 0; i < 12; i++ {
		bakPath, err := st.BackupRotate(3)
		if err != nil {
			continue
		}
		assertIntegrityCheckOK(t, bakPath)
	}

	close(stop)
	wg.Wait()

	if writes.Load() == 0 {
		t.Fatal("expected concurrent writer to complete batches")
	}

	backups, err := ListBackups(dir)
	if err != nil {
		t.Fatalf("ListBackups: %v", err)
	}
	for _, b := range backups {
		assertIntegrityCheckOK(t, b.Path)
	}
}

func TestBackupSnapshotIsolatedFromSubsequentLiveWrites(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	seedBackupTestDB(t, dbPath, 1)

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	bakPath, err := st.BackupRotate(3)
	if err != nil {
		t.Fatalf("BackupRotate: %v", err)
	}

	if err := st.Exec(`UPDATE items SET title='Mutated Title' WHERE key='SEED0001'`); err != nil {
		t.Fatalf("update live db: %v", err)
	}
	if err := st.Exec(
		`INSERT INTO items(key, library, type, added, modified, title) VALUES('LIVE0002', 1, 'journalArticle', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 'After Backup')`,
	); err != nil {
		t.Fatalf("insert live db: %v", err)
	}
	if err := st.SetPref("backup.isolation.test", "after"); err != nil {
		t.Fatalf("set pref live db: %v", err)
	}

	assertIntegrityCheckOK(t, bakPath)

	ro, err := OpenRO(bakPath)
	if err != nil {
		t.Fatalf("open backup: %v", err)
	}
	defer ro.Close()

	r, err := ro.Query(`SELECT key, title FROM items ORDER BY key`)
	if err != nil {
		t.Fatalf("query backup items: %v", err)
	}
	var got []string
	for r.Next() {
		got = append(got, r.Str("key")+":"+r.Str("title"))
	}
	if len(got) != 1 || got[0] != "SEED0001:Paper 1" {
		t.Fatalf("backup items = %v, want [SEED0001:Paper 1]", got)
	}
}
