package importer

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gotero/internal/platform"
)

func touchZoteroAt(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "zotero.sqlite"), []byte("SQLite format 3\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeProfilePrefs(t *testing.T, profileDir, dataDir string) {
	t.Helper()
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "user_pref(\"extensions.zotero.useDataDir\", true);\n" +
		"user_pref(\"extensions.zotero.dataDir\", \"" + dataDir + "\");\n"
	if err := os.WriteFile(filepath.Join(profileDir, "prefs.js"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectZoteroDirsForWindows(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "Users", "gabi")
	appData := filepath.Join(home, "AppData", "Roaming")
	local := filepath.Join(home, "AppData", "Local")
	custom := filepath.Join(base, "ZoteroData")
	touchZoteroAt(t, custom)
	writeProfilePrefs(t, filepath.Join(appData, "Zotero", "Zotero", "Profiles", "abc.default"), filepath.ToSlash(custom))
	touchZoteroAt(t, filepath.Join(home, "Zotero"))
	touchZoteroAt(t, filepath.Join(local, "Zotero"))

	got := DetectZoteroDirsFor(platform.Windows, ZoteroEnv{Home: home, AppData: appData, LocalAppData: local})
	for _, want := range []string{custom, filepath.Join(home, "Zotero"), filepath.Join(local, "Zotero")} {
		if !slices.Contains(got, want) {
			t.Errorf("windows: %q not found in %v", want, got)
		}
	}
	if slices.Contains(got, filepath.Join(home, "Library", "Application Support", "Zotero", "Profiles")) {
		t.Errorf("windows looked in macOS locations: %v", got)
	}
}

func TestDetectZoteroDirsFromProfilesINI(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "Users", "gabi")
	appData := filepath.Join(home, "AppData", "Roaming")
	root := filepath.Join(appData, "Zotero", "Zotero", "Profiles")
	custom := filepath.Join(base, "data")
	touchZoteroAt(t, custom)
	writeProfilePrefs(t, filepath.Join(root, "xyz.default"), filepath.ToSlash(custom))
	ini := "[Profile0]\nName=default\nIsRelative=1\nPath=xyz.default\n\n[Profile1]\nName=other\nIsRelative=0\nPath=" + filepath.ToSlash(custom) + "\n"
	if err := os.WriteFile(filepath.Join(root, "profiles.ini"), []byte(ini), 0o644); err != nil {
		t.Fatal(err)
	}

	got := DetectZoteroDirsFor(platform.Windows, ZoteroEnv{Home: home, AppData: appData})
	if !slices.Contains(got, custom) {
		t.Fatalf("profile dir from profiles.ini not found: %v", got)
	}
	if n := len(got); n != 1 {
		t.Errorf("nested profile paths duplicate the data dir: %v", got)
	}
}

func TestDetectZoteroDirsForDarwin(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "Users", "gabi")
	custom := filepath.Join(base, "ZoteroData")
	touchZoteroAt(t, custom)
	writeProfilePrefs(t, filepath.Join(home, "Library", "Application Support", "Zotero", "Profiles", "abc.default"), filepath.ToSlash(custom))

	got := DetectZoteroDirsFor(platform.Darwin, ZoteroEnv{Home: home, AppData: filepath.Join(home, "AppData", "Roaming")})
	if !slices.Contains(got, custom) {
		t.Fatalf("darwin: %q not found in %v", custom, got)
	}
}

func TestDetectZoteroDirsForLinux(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home", "gabi")
	custom := filepath.Join(base, "zotero")
	touchZoteroAt(t, custom)
	writeProfilePrefs(t, filepath.Join(home, ".zotero", "zotero", "abc.default"), filepath.ToSlash(custom))

	got := DetectZoteroDirsFor(platform.Linux, ZoteroEnv{Home: home})
	if !slices.Contains(got, custom) {
		t.Fatalf("linux: %q not found in %v", custom, got)
	}
}

func TestDetectZoteroDirsSkipsMissingDB(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home", "gabi")
	writeProfilePrefs(t, filepath.Join(home, ".zotero", "zotero", "abc.default"), filepath.ToSlash(filepath.Join(base, "gone")))
	got := DetectZoteroDirsFor(platform.Linux, ZoteroEnv{Home: home})
	if len(got) != 0 {
		t.Fatalf("got %v, want none", got)
	}
}
