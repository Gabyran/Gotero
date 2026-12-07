//go:build mygo_v0_pending

package app

import (
	"context"
	"path/filepath"
	"testing"

	"gotero/internal/store"
)

func prefsTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &App{dir: dir, st: st, sort: "title", nav: "lib", sideW: 220, sel: -1, hitSel: -1, cmdSel: -1}
}

func TestInstallBundledStylesKeepsDeletedStyle(t *testing.T) {
	a := prefsTestApp(t)
	ctx := context.Background()
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	first, err := a.st.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) == 0 {
		t.Fatal("no bundled styles installed")
	}
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	second, err := a.st.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != len(first) {
		t.Errorf("style count changed on second install: %d -> %d", len(first), len(second))
	}
	gone := first[0].ID
	if err := a.st.Delete(ctx, gone); err != nil {
		t.Fatal(err)
	}
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.Get(ctx, gone); err == nil {
		t.Errorf("deleted style %q reinstalled", gone)
	}
}
