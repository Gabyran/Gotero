package importer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/store"
)

func seedExistingGoteroLibrary(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "extensions", "prefs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "extensions", "data", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	prefs := map[string]string{
		"langtr.service":                         "deepl",
		"langtr.key.deepl.key":                   "deepl-local-secret:fx",
		"jrank.easyscholarKey":                   "es-local-key-999",
		"sync.webdav.enabled":                    "true",
		"sync.webdav.url":                        "https://dav.example.com/gotero/",
		"sync.webdav.username":                   "alice",
		"sync.webdav.password":                   "dav-pass-123",
		"capture.pairedClients":                  `[{"id":"ext-1","token":"tok-1"}]`,
		"keys.quicksearch":                       "G",
		"general.colorScheme":                    "dark",
		store.ImportedAnnotationsMarker("OLD01"): "1700000000000",
		"reader.progressBackfilled":              "1",
		"jrank.batchPending":                     "[1,2,3]",
		"sync.webdav.initializedURL":             "https://dav.example.com/gotero/",
		"sync.webdav.lastSyncAt":                 "2026-01-01T00:00:00Z",
		"sync.webdav.lastSummary":                "已同步 3 条",
		"migration.internalMarker":               "old-run",
	}
	for k, v := range prefs {
		if err := st.SetPref(k, v); err != nil {
			t.Fatalf("SetPref(%q): %v", k, err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "extensions", "demo.xpi"), []byte("PK\x03\x04demo-xpi-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "extensions", "state.json"), []byte("{\"disabled\":[\"other@example\"]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "extensions", "prefs", "demo%40example.json"), []byte("{\"extensions.demo.flag\":true}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "extensions", "data", "demo", "cache.txt"), []byte("cached-plugin-state"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertPreservedGoteroState(t *testing.T, dir, backup string) {
	t.Helper()

	if backup == "" {
		t.Fatal("expected non-empty backup path")
	}
	if !strings.Contains(filepath.Base(backup), ".before-migration-") {
		t.Fatalf("unexpected backup name: %s", backup)
	}
	// Backup must keep original gotero.db and extensions/ intact for rollback.
	for _, rel := range []string{
		"gotero.db",
		filepath.Join("extensions", "demo.xpi"),
		filepath.Join("extensions", "state.json"),
		filepath.Join("extensions", "prefs", "demo%40example.json"),
		filepath.Join("extensions", "data", "demo", "cache.txt"),
	} {
		if _, err := os.Stat(filepath.Join(backup, rel)); err != nil {
			t.Fatalf("backup missing %s: %v", rel, err)
		}
	}

	// New library must preserve extensions/ completely.
	for rel, want := range map[string]string{
		filepath.Join("extensions", "demo.xpi"):                  "PK\x03\x04demo-xpi-bytes",
		filepath.Join("extensions", "state.json"):                "{\"disabled\":[\"other@example\"]}\n",
		filepath.Join("extensions", "prefs", "demo%40example.json"): "{\"extensions.demo.flag\":true}\n",
		filepath.Join("extensions", "data", "demo", "cache.txt"): "cached-plugin-state",
	} {
		got, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatalf("new library missing %s: %v", rel, err)
		}
		if string(got) != want {
			t.Fatalf("new library %s = %q, want %q", rel, string(got), want)
		}
	}

	// New library must preserve user prefs and exclude migration/per-library internal keys.
	st, err := store.OpenRO(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	wantPreserved := map[string]string{
		"langtr.service":        "deepl",
		"langtr.key.deepl.key":  "deepl-local-secret:fx",
		"jrank.easyscholarKey":  "es-local-key-999",
		"sync.webdav.enabled":   "true",
		"sync.webdav.url":       "https://dav.example.com/gotero/",
		"sync.webdav.username":  "alice",
		"sync.webdav.password":  "dav-pass-123",
		"capture.pairedClients": `[{"id":"ext-1","token":"tok-1"}]`,
		"keys.quicksearch":      "G",
		"general.colorScheme":   "dark",
	}
	for k, want := range wantPreserved {
		if got := st.Pref(k, ""); got != want {
			t.Errorf("pref %q = %q, want %q", k, got, want)
		}
	}
	wantExcluded := []string{
		store.ImportedAnnotationsMarker("OLD01"),
		"reader.progressBackfilled",
		"jrank.batchPending",
		"sync.webdav.initializedURL",
		"sync.webdav.lastSyncAt",
		"sync.webdav.lastSummary",
		"migration.internalMarker",
	}
	for _, k := range wantExcluded {
		if got := st.Pref(k, ""); got != "" {
			t.Errorf("internal pref %q should not be copied across migration, got %q", k, got)
		}
	}
}

func TestMigrateReplacePreservesLocalPrefsAndExtensions(t *testing.T) {
	src := fakeZotero(t)
	dst := filepath.Join(t.TempDir(), "gotero")
	seedExistingGoteroLibrary(t, dst)

	res, err := Migrate(context.Background(), MigrateOptions{
		ZoteroDir: src,
		DataDir:   dst,
		Replace:   true,
	})
	if err != nil {
		t.Fatalf("Migrate replace failed: %v", err)
	}
	if res.PreservedPrefs < 10 {
		t.Fatalf("PreservedPrefs = %d, want >= 10", res.PreservedPrefs)
	}
	if res.PreservedExtensions != 1 {
		t.Fatalf("PreservedExtensions = %d, want 1", res.PreservedExtensions)
	}
	assertPreservedGoteroState(t, dst, res.Backup)
}

func TestMigrateReplacePreserveOptOut(t *testing.T) {
	src := fakeZotero(t)
	dst := filepath.Join(t.TempDir(), "gotero")
	seedExistingGoteroLibrary(t, dst)

	res, err := Migrate(context.Background(), MigrateOptions{
		ZoteroDir:          src,
		DataDir:            dst,
		Replace:            true,
		PreserveLocalState: Bool(false),
	})
	if err != nil {
		t.Fatalf("Migrate opt-out failed: %v", err)
	}
	if res.PreservedPrefs != 0 || res.PreservedExtensions != 0 {
		t.Fatalf("expected 0 preserved, got prefs=%d exts=%d", res.PreservedPrefs, res.PreservedExtensions)
	}
	if _, err := os.Stat(filepath.Join(dst, "extensions", "demo.xpi")); !os.IsNotExist(err) {
		t.Fatalf("extensions/demo.xpi should not be copied when PreserveLocalState=false")
	}
	st, err := store.OpenRO(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if got := st.Pref("langtr.key.deepl.key", ""); got != "" {
		t.Fatalf("pref should not be preserved when opt-out: %q", got)
	}
	// Backup must still exist for rollback.
	if _, err := os.Stat(filepath.Join(res.Backup, "extensions", "demo.xpi")); err != nil {
		t.Fatalf("backup missing extensions: %v", err)
	}
}

func TestPullOnlineReplacePreservesLocalPrefsAndExtensions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/keys/current":
			w.Write([]byte(`{"userID":4242,"username":"stub","access":{"user":{"library":true,"files":false}}}`))
		case "/users/4242/collections", "/users/4242/searches":
			w.Header().Set("Last-Modified-Version", "10")
			w.Write([]byte(`[]`))
		case "/users/4242/items":
			w.Header().Set("Last-Modified-Version", "10")
			w.Write([]byte(`[{"key":"KEYAAA22","version":10,"data":{"key":"KEYAAA22","version":10,"itemType":"book","title":"Online Book"}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dst := filepath.Join(t.TempDir(), "gotero")
	seedExistingGoteroLibrary(t, dst)

	res, err := PullOnline(context.Background(), OnlineOptions{
		APIKey:  "ONLINEKEY0000000000000",
		BaseURL: srv.URL,
		DataDir: dst,
		Replace: true,
	})
	if err != nil {
		t.Fatalf("PullOnline replace failed: %v", err)
	}
	if res.PreservedPrefs < 10 {
		t.Fatalf("PreservedPrefs = %d, want >= 10", res.PreservedPrefs)
	}
	if res.PreservedExtensions != 1 {
		t.Fatalf("PreservedExtensions = %d, want 1", res.PreservedExtensions)
	}
	assertPreservedGoteroState(t, dst, res.Backup)
}

func TestRunFreshPreservesLocalPrefs(t *testing.T) {
	src := fakeZotero(t)
	dst := filepath.Join(t.TempDir(), "gotero")
	seedExistingGoteroLibrary(t, dst)

	res, err := Run(Options{
		ZoteroDir: src,
		DataDir:   dst,
		Fresh:     true,
		SkipFiles: true,
	})
	if err != nil {
		t.Fatalf("Run fresh failed: %v", err)
	}
	if res.PreservedPrefs < 10 {
		t.Fatalf("PreservedPrefs = %d, want >= 10", res.PreservedPrefs)
	}
	st, err := store.OpenRO(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if got := st.Pref("langtr.key.deepl.key", ""); got != "deepl-local-secret:fx" {
		t.Fatalf("deepl key = %q", got)
	}
	if got := st.Pref(store.ImportedAnnotationsMarker("OLD01"), ""); got != "" {
		t.Fatalf("old internal annotation marker leaked: %q", got)
	}
}

func TestRapidDoubleMigrateUniqueBackups(t *testing.T) {
	src := fakeZotero(t)
	dst := filepath.Join(t.TempDir(), "gotero")
	seedExistingGoteroLibrary(t, dst)

	res1, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst, Replace: true})
	if err != nil {
		t.Fatalf("first replace: %v", err)
	}
	res2, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst, Replace: true})
	if err != nil {
		t.Fatalf("second replace: %v", err)
	}
	if res1.Backup == "" || res2.Backup == "" || res1.Backup == res2.Backup {
		t.Fatalf("backups should both exist and differ: %q vs %q", res1.Backup, res2.Backup)
	}
	assertPreservedGoteroState(t, dst, res2.Backup)
}
