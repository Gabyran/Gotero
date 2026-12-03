package datadir

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeDB(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	raw := append([]byte("SQLite format 3\x00"), []byte("gotero test database")...)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testLibrary(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Gotero")
	writeDB(t, dir, Database)
	writeFile(t, filepath.Join(dir, Storage, "KEYAAAAA", "paper.pdf"), "pdf bytes")
	writeFile(t, filepath.Join(dir, Storage, "KEYBBBBB", "note.txt"), "txt bytes")
	return dir
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func sandbox(t *testing.T) (home, configDir string) {
	t.Helper()
	base := t.TempDir()
	home = filepath.Join(base, "home")
	configDir = filepath.Join(base, "config")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv(EnvVar, "")
	t.Setenv(EnvConfig, configDir)
	return home, configDir
}
func TestMigrateRefusesNonEmptyTarget(t *testing.T) {
	src := testLibrary(t)
	dst := filepath.Join(t.TempDir(), "New")
	writeFile(t, filepath.Join(dst, "keep.txt"), "keep")
	if err := Migrate(src, dst); err == nil {
		t.Fatal("migrating into a non-empty directory succeeded")
	}
	if got := readFile(t, filepath.Join(dst, "keep.txt")); got != "keep" {
		t.Fatalf("target directory was changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dst, Database)); !os.IsNotExist(err) {
		t.Fatalf("target got a database anyway: %v", err)
	}
}
func TestApplyPendingSwitchesAfterCopy(t *testing.T) {
	_, configDir := sandbox(t)
	src := testLibrary(t)
	dst := filepath.Join(t.TempDir(), "New", "Gotero")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SetDataDir(configDir, src); err != nil {
		t.Fatal(err)
	}
	if err := MarkPending(configDir, dst); err != nil {
		t.Fatal(err)
	}

	if err := ApplyPending(); err != nil {
		t.Fatal(err)
	}
	if got := Resolve(); got != dst {
		t.Fatalf("Resolve after migration = %q, want %q", got, dst)
	}
	if got := readFile(t, filepath.Join(dst, Storage, "KEYAAAAA", "paper.pdf")); got != "pdf bytes" {
		t.Fatalf("storage not migrated: %q", got)
	}
	if _, err := os.Stat(filepath.Join(src, Database)); err != nil {
		t.Fatalf("source database was removed: %v", err)
	}
	if p := Pending(configDir); p != "" {
		t.Fatalf("pending migration %q left behind", p)
	}
}

func TestApplyPendingKeepsDataDirOnFailure(t *testing.T) {
	_, configDir := sandbox(t)
	src := testLibrary(t)
	dst := filepath.Join(t.TempDir(), "New")
	writeFile(t, filepath.Join(dst, "keep.txt"), "keep")
	if err := SetDataDir(configDir, src); err != nil {
		t.Fatal(err)
	}
	if err := MarkPending(configDir, dst); err != nil {
		t.Fatal(err)
	}

	if err := ApplyPending(); err == nil {
		t.Fatal("ApplyPending succeeded into a non-empty directory")
	}
	if got := Resolve(); got != src {
		t.Fatalf("data directory changed to %q after a failed migration, want %q", got, src)
	}
	if got := readFile(t, filepath.Join(dst, "keep.txt")); got != "keep" {
		t.Fatalf("failed target was changed: %q", got)
	}
	if got := readFile(t, filepath.Join(src, Database)); !strings.HasPrefix(got, "SQLite format 3") {
		t.Fatalf("source database changed: %q", got)
	}
}
func TestMigrateRefusesNestedDirectories(t *testing.T) {
	src := testLibrary(t)
	inner := filepath.Join(src, Storage, "inside")
	if err := Migrate(src, inner); err == nil {
		t.Fatal("migrating into a directory inside the source succeeded")
	}
	if _, err := os.Stat(filepath.Join(inner, Database)); !os.IsNotExist(err) {
		t.Fatalf("nested migration wrote a database: %v", err)
	}
	if got := readFile(t, filepath.Join(src, Storage, "KEYAAAAA", "paper.pdf")); got != "pdf bytes" {
		t.Fatalf("source storage changed: %q", got)
	}
}

func TestMigrateCopiesWholeDataDirectory(t *testing.T) {
	src := filepath.Join(t.TempDir(), "Gotero")
	writeDB(t, src, Database)
	writeFile(t, filepath.Join(src, Database+"-wal"), "wal bytes")
	writeFile(t, filepath.Join(src, Database+"-shm"), "shm bytes")
	writeFile(t, filepath.Join(src, Database+".lock"), "lock bytes")
	writeFile(t, filepath.Join(src, Storage, "KEYCCCCC", "report.pdf"), "pdf bytes")
	writeFile(t, filepath.Join(src, "translators", "a.js"), "translator code")
	writeFile(t, filepath.Join(src, "plugins", "p", "manifest.json"), `{"name":"p"}`)
	writeFile(t, filepath.Join(src, "styles", "s.csl"), "style code")
	writeFile(t, filepath.Join(src, "images", "i.png"), "png bytes")
	writeFile(t, filepath.Join(src, ".gotero-migrate-old", "junk.txt"), "junk")
	if err := os.Symlink(filepath.Join("plugins", "p", "manifest.json"), filepath.Join(src, "linked.json")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "New", "Gotero")

	if err := Migrate(src, dst); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		Database,
		Database + "-wal",
		filepath.Join(Storage, "KEYCCCCC", "report.pdf"),
		filepath.Join("translators", "a.js"),
		filepath.Join("plugins", "p", "manifest.json"),
		filepath.Join("styles", "s.csl"),
		filepath.Join("images", "i.png"),
	} {
		if got, want := readFile(t, filepath.Join(dst, rel)), readFile(t, filepath.Join(src, rel)); got != want {
			t.Fatalf("%s not copied: %q, want %q", rel, got, want)
		}
	}
	for _, rel := range []string{Database + "-shm", Database + ".lock", ".gotero-migrate-old"} {
		if _, err := os.Lstat(filepath.Join(dst, rel)); !os.IsNotExist(err) {
			t.Fatalf("%s should not be copied: %v", rel, err)
		}
	}
	link := filepath.Join(dst, "linked.json")
	fi, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("symbolic link not copied: %v", err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symbolic link was replaced by a regular file")
	}
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join("plugins", "p", "manifest.json"); target != want {
		t.Fatalf("symbolic link target = %q, want %q", target, want)
	}
	if got := readFile(t, filepath.Join(src, "translators", "a.js")); got != "translator code" {
		t.Fatalf("source translators changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(src, Database)); err != nil {
		t.Fatalf("source database was removed: %v", err)
	}
}

func TestMigrateLeavesNoPartialTargetOnMidwayFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不支持用 chmod 000 造一个读不了的文件")
	}
	src := filepath.Join(t.TempDir(), "Gotero")
	writeDB(t, src, Database)
	writeFile(t, filepath.Join(src, Storage, "KEYCCCCC", "report.pdf"), "pdf bytes")
	blocked := filepath.Join(src, "translators", "a.js")
	writeFile(t, blocked, "translator code")
	if err := os.Chmod(blocked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(blocked, 0o644) })
	dst := filepath.Join(t.TempDir(), "New", "Gotero")

	if err := Migrate(src, dst); err == nil {
		t.Fatal("migrating with an unreadable file succeeded")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("failed migration left a target directory: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(dst))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".gotero-migrate-") {
			t.Fatalf("staging directory %q left behind", e.Name())
		}
	}
	if got := readFile(t, filepath.Join(src, Storage, "KEYCCCCC", "report.pdf")); got != "pdf bytes" {
		t.Fatalf("source storage changed: %q", got)
	}
}

func TestWindowsDirs(t *testing.T) {
	home := filepath.Join("C:", "Users", "gabi")
	appData := filepath.Join(home, "AppData", "Roaming")
	local := filepath.Join(home, "AppData", "Local")
	if got, want := ConfigDirFor("windows", home, appData), filepath.Join(appData, "Gotero"); got != want {
		t.Errorf("ConfigDirFor(windows) = %q, want %q", got, want)
	}
	if got, want := DefaultFor("windows", home, local), filepath.Join(local, "Gotero"); got != want {
		t.Errorf("DefaultFor(windows) = %q, want %q", got, want)
	}
	if got, want := ConfigDirFor("darwin", home, appData), filepath.Join(home, ".config", "gotero"); got != want {
		t.Errorf("ConfigDirFor(darwin) = %q, want %q", got, want)
	}
	if got, want := DefaultFor("darwin", home, local), filepath.Join(home, "Gotero"); got != want {
		t.Errorf("DefaultFor(darwin) = %q, want %q", got, want)
	}
}
