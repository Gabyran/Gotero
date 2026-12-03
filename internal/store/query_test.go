package store

import (
	"os"
	"path/filepath"
	"testing"
)

func realLibraryPath(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("GOTERO_DATA")
	if dir == "" {
		t.Skip("GOTERO_DATA not set")
	}
	path := filepath.Join(dir, "gotero.db")
	if _, err := os.Stat(path); err != nil {
		t.Skip("no gotero library in GOTERO_DATA")
	}
	return path
}

func openReal(t *testing.T) *Store {
	t.Helper()
	s, err := Open(realLibraryPath(t))
	if err != nil {
		t.Skip("no library:", err)
	}
	return s
}
