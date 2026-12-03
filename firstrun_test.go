package main

import (
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/store"
)

func TestPrepareLibraryCreatesEmptyLibraryWithoutZotero(t *testing.T) {
	tmp := t.TempDir()
	homeDir := filepath.Join(tmp, "home")
	zotero := filepath.Join(homeDir, "Zotero")
	if err := os.MkdirAll(zotero, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(zotero, "zotero.sqlite")
	if err := os.WriteFile(sentinel, []byte("not a zotero database"), 0o644); err != nil {
		t.Fatal(err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(homeDir, "Library"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(cache, filepath.Join(homeDir, "Library", "Caches")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", homeDir)
	t.Setenv("GOTERO_DATA", "")

	dir := filepath.Join(tmp, "data")
	created, err := prepareLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("fresh data dir was not reported as created")
	}
	if _, err := os.Stat(filepath.Join(dir, "gotero.db")); err != nil {
		t.Fatal("gotero.db missing:", err)
	}

	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal("reopen:", err)
	}
	defer st.Close()
	rows, err := st.ListItems(store.CollAll, "title", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("fresh library has %d items, the zotero dir must not be imported", len(rows))
	}
	if _, err := st.ListCollections(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ListTags(); err != nil {
		t.Fatal(err)
	}

	created, err = prepareLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("existing library reported as newly created")
	}
}
