package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRemove(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte("x"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := Remove(Windows, path); err != nil {
		t.Fatalf("remove read-only file: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("file is still there")
	}
	if err := Remove(Windows, path); err != nil {
		t.Fatalf("removing a missing file: %v", err)
	}
	if err := Remove(Darwin, path); err != nil {
		t.Fatalf("removing a missing file on darwin: %v", err)
	}
}

func TestRemoveAll(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "storage")
	if err := os.MkdirAll(filepath.Join(dir, "KEY"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "KEY", "a.pdf"), []byte("x"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := RemoveAll(Windows, dir); err != nil {
		t.Fatalf("remove tree: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("tree is still there")
	}
}
