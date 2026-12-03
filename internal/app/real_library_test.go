package app

import (
	"os"
	"path/filepath"
	"testing"
)

func realLibraryDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("GOTERO_DATA")
	if dir == "" {
		t.Skip("GOTERO_DATA not set")
	}
	if _, err := os.Stat(filepath.Join(dir, "gotero.db")); err != nil {
		t.Skip("no gotero library in GOTERO_DATA")
	}
	return dir
}
