package store

import (
	"os"
	"path/filepath"
	"testing"
)

func writeBaseFile(t *testing.T, base, rel string) string {
	t.Helper()
	file := filepath.Join(base, rel)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}
