package importer

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func touchZoteroDB(t *testing.T, dir string, at time.Time) {
	t.Helper()
	path := filepath.Join(dir, "zotero.sqlite")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func stubDetect(t *testing.T, found []string) {
	t.Helper()
	home := t.TempDir()
	oldHome, oldFind := userHomeDir, spotlightFind
	userHomeDir = func() (string, error) { return home, nil }
	spotlightFind = func() []string { return found }
	t.Cleanup(func() { userHomeDir, spotlightFind = oldHome, oldFind })
}

func TestDetectFallsBackToSpotlight(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Spotlight 只在 macOS 上有")
	}
	dir, err := os.MkdirTemp(".", "zz-spotlight-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if throwawayPath(abs + "/zotero.sqlite") {
		t.Skip("repository lives in a temp directory")
	}
	touchZoteroDB(t, abs, time.Now())
	stubDetect(t, []string{abs + "/zotero.sqlite"})
	got := DetectZoteroDirs()
	if len(got) != 1 || got[0] != abs {
		t.Fatalf("got %v", got)
	}
}

func TestDetectIgnoresThrowawayCopies(t *testing.T) {
	dir := t.TempDir()
	touchZoteroDB(t, dir, time.Now())
	stubDetect(t, []string{dir + "/zotero.sqlite", "/Users/x/.Trash/old/zotero.sqlite"})
	if got := DetectZoteroDirs(); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestDetectSkipsSpotlightWhenDefaultFound(t *testing.T) {
	stubDetect(t, nil)
	home, _ := userHomeDir()
	zotero := filepath.Join(home, "Zotero")
	if err := os.MkdirAll(zotero, 0o755); err != nil {
		t.Fatal(err)
	}
	touchZoteroDB(t, zotero, time.Now())
	spotlightFind = func() []string {
		t.Fatal("spotlight should not run when the default directory exists")
		return nil
	}
	if got := DetectZoteroDirs(); len(got) != 1 {
		t.Fatalf("got %v", got)
	}
}

func TestNewestZoteroDir(t *testing.T) {
	old, recent, none := t.TempDir(), t.TempDir(), t.TempDir()
	touchZoteroDB(t, old, time.Now().Add(-48*time.Hour))
	touchZoteroDB(t, recent, time.Now())
	if got := NewestZoteroDir([]string{none, old, recent}); got != recent {
		t.Fatalf("got %s", got)
	}
	if got := NewestZoteroDir(nil); got != "" {
		t.Fatalf("got %s", got)
	}
}
