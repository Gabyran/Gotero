package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gotero/internal/store"
)

func TestAppStartupBackupHookCreatesBackupAndSkipsRecent(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	a := &App{dir: dir, st: st}
	a.dbg.setDataDir(dir)

	a.startBackupCheck()
	a.waitBackupCheck()

	bakPath := filepath.Join(dir, "gotero.db.bak")
	if _, err := os.Stat(bakPath); err != nil {
		t.Fatalf("expected startup backup %s: %v", bakPath, err)
	}

	a.startBackupCheck()
	a.waitBackupCheck()

	if _, err := os.Stat(filepath.Join(dir, "gotero.db.1.bak")); !os.IsNotExist(err) {
		t.Fatalf("expected recent backup to skip rotation, stat err=%v", err)
	}
}

func TestAppStartupBackupHookLogsCorruptWithoutCrash(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open seed store: %v", err)
	}
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 1)`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 200; i++ {
		if err := st.Exec(
			`INSERT INTO items(key, library, type, added, modified, title) VALUES(?, 1, 'journalArticle', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', ?)`,
			fmt.Sprintf("APP%05d", i), fmt.Sprintf("Item %d", i),
		); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.Close()

	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 16384 {
		t.Fatalf("expected db >= 16384 bytes, got %d", len(raw))
	}
	bakPath := filepath.Join(dir, "gotero.db.bak")
	if err := os.WriteFile(bakPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(bakPath, old, old); err != nil {
		t.Fatal(err)
	}

	for i := 8192; i < 12288; i++ {
		raw[i] = 0xFF
	}
	if err := os.WriteFile(dbPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	corruptSt, err := store.OpenRaw(dbPath)
	if err != nil {
		t.Fatalf("open corrupt raw: %v", err)
	}
	t.Cleanup(func() { _ = corruptSt.Close() })

	a := &App{dir: dir, st: corruptSt}
	a.dbg.setDataDir(dir)

	a.startBackupCheck()
	a.waitBackupCheck()

	logBytes, err := os.ReadFile(filepath.Join(logsDir(dir), runtimeLogName))
	if err != nil {
		t.Fatalf("expected runtime log with quick_check error: %v", err)
	}
	if !strings.Contains(strings.ToLower(string(logBytes)), "quick_check") {
		t.Fatalf("expected quick_check logged in runtime log, got:\n%s", string(logBytes))
	}
	if _, err := os.Stat(filepath.Join(dir, "gotero.db.1.bak")); !os.IsNotExist(err) {
		t.Fatalf("expected corrupt db not to rotate over existing backup, err=%v", err)
	}
}

func TestAppQuitBackupHookTriggersWhenDue(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	bakPath := filepath.Join(dir, "gotero.db.bak")
	if err := os.WriteFile(bakPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(bakPath, old, old); err != nil {
		t.Fatal(err)
	}

	a := &App{dir: dir, st: st}
	a.dbg.setDataDir(dir)

	a.backupOnQuit()

	if _, err := os.Stat(filepath.Join(dir, "gotero.db.1.bak")); err != nil {
		t.Fatalf("expected quit backup to rotate stale backup into .1.bak: %v", err)
	}

	a.backupOnQuit()
	if _, err := os.Stat(filepath.Join(dir, "gotero.db.2.bak")); !os.IsNotExist(err) {
		t.Fatalf("expected second quit backup to skip when fresh, err=%v", err)
	}
}
