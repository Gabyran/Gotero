package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunMigrateUsesGivenSource(t *testing.T) {
	zotero := filepath.Join(t.TempDir(), "Zotero")
	if err := os.MkdirAll(zotero, 0o755); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "data")
	err := runMigrate([]string{"-src", zotero, "-dst", dst, "-fulltext=false"})
	if err == nil {
		t.Fatal("migrate from a dir without zotero.sqlite should fail")
	}
	if _, statErr := os.Stat(filepath.Join(dst, "gotero.db")); statErr == nil {
		t.Fatal("failed migrate still created gotero.db")
	}
}
