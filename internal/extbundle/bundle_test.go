package extbundle

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func makeZipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestEnsureChromeDirExtractIdempotentAndUpgrade(t *testing.T) {
	dataDir := t.TempDir()
	zipV1 := makeZipBytes(t, map[string]string{
		"manifest.json":       `{"manifest_version":3,"version":"0.1.0"}`,
		"popup/popup.html":    "<html>v1</html>",
		"translators/old.js":  "// old",
	})
	src := Source{
		Assets: fstest.MapFS{
			chromeAsset: &fstest.MapFile{Data: zipV1},
		},
	}

	dir, err := src.EnsureChromeDir(dataDir)
	if err != nil {
		t.Fatalf("EnsureChromeDir v1 failed: %v", err)
	}
	wantDir := filepath.Join(dataDir, extRootDirName, "chrome")
	if dir != wantDir {
		t.Fatalf("dir = %q, want %q", dir, wantDir)
	}
	got, err := os.ReadFile(filepath.Join(dir, "popup", "popup.html"))
	if err != nil || string(got) != "<html>v1</html>" {
		t.Fatalf("popup.html = %q, err=%v", got, err)
	}

	// Marker file proves second call with identical archive skips re-extraction.
	marker := filepath.Join(dir, ".untouched")
	if err := os.WriteFile(marker, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := src.EnsureChromeDir(dataDir); err != nil {
		t.Fatalf("EnsureChromeDir idempotent failed: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("expected idempotent call to keep directory untouched: %v", err)
	}

	// Upgrading to v2 replaces directory cleanly and removes stale files.
	zipV2 := makeZipBytes(t, map[string]string{
		"manifest.json":    `{"manifest_version":3,"version":"0.2.0"}`,
		"popup/popup.html": "<html>v2</html>",
	})
	src.Assets = fstest.MapFS{
		chromeAsset: &fstest.MapFile{Data: zipV2},
	}
	if _, err := src.EnsureChromeDir(dataDir); err != nil {
		t.Fatalf("EnsureChromeDir v2 failed: %v", err)
	}
	got, err = os.ReadFile(filepath.Join(dir, "popup", "popup.html"))
	if err != nil || string(got) != "<html>v2</html>" {
		t.Fatalf("upgraded popup.html = %q, err=%v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "translators", "old.js")); !os.IsNotExist(err) {
		t.Fatalf("stale file should be removed on upgrade, stat err=%v", err)
	}
}

func TestEnsureChromeDirRejectsZipSlipAndMissingManifest(t *testing.T) {
	dataDir := t.TempDir()
	evilZip := makeZipBytes(t, map[string]string{
		"manifest.json":  `{"manifest_version":3}`,
		"../escaped.txt": "boom",
	})
	src := Source{
		Assets: fstest.MapFS{chromeAsset: &fstest.MapFile{Data: evilZip}},
	}
	if _, err := src.EnsureChromeDir(dataDir); err == nil {
		t.Fatal("expected zip-slip error, got nil")
	}
	if _, err := os.Stat(filepath.Join(dataDir, extRootDirName, "escaped.txt")); !os.IsNotExist(err) {
		t.Fatalf("zip-slip wrote outside target dir")
	}

	noManifest := makeZipBytes(t, map[string]string{"readme.txt": "hi"})
	src.Assets = fstest.MapFS{chromeAsset: &fstest.MapFile{Data: noManifest}}
	if _, err := src.EnsureChromeDir(dataDir); err == nil {
		t.Fatal("expected missing manifest error, got nil")
	}
}

func TestEnsureFirefoxTargetPriorityAndFallback(t *testing.T) {
	dataDir := t.TempDir()
	ffZip := makeZipBytes(t, map[string]string{
		"manifest.json": `{"manifest_version":3,"version":"0.1.0"}`,
	})
	signedXPI := []byte("PK-fake-signed-xpi-payload")

	// 1. Signed XPI wins over unsigned zip.
	src := Source{
		Assets: fstest.MapFS{
			firefoxZipAsset: &fstest.MapFile{Data: ffZip},
			firefoxXPIAsset: &fstest.MapFile{Data: signedXPI},
		},
	}
	if !src.HasSignedFirefoxXPI() {
		t.Fatal("expected HasSignedFirefoxXPI() == true")
	}
	tgt, err := src.EnsureFirefoxTarget(dataDir)
	if err != nil {
		t.Fatalf("EnsureFirefoxTarget signed failed: %v", err)
	}
	if !tgt.SignedXPI || filepath.Base(tgt.Path) != "gotero-capture.xpi" {
		t.Fatalf("unexpected signed target: %+v", tgt)
	}
	if raw, err := os.ReadFile(tgt.Path); err != nil || !bytes.Equal(raw, signedXPI) {
		t.Fatalf("xpi content mismatch: %q, err=%v", raw, err)
	}

	// 2. Without signed XPI, extracts unsigned zip and returns manifest.json.
	srcUnsigned := Source{
		Assets: fstest.MapFS{
			firefoxZipAsset: &fstest.MapFile{Data: ffZip},
		},
	}
	if srcUnsigned.HasSignedFirefoxXPI() {
		t.Fatal("expected HasSignedFirefoxXPI() == false")
	}
	tgt2, err := srcUnsigned.EnsureFirefoxTarget(dataDir)
	if err != nil {
		t.Fatalf("EnsureFirefoxTarget unsigned failed: %v", err)
	}
	if tgt2.SignedXPI || filepath.Base(tgt2.Path) != "manifest.json" {
		t.Fatalf("unexpected unsigned target: %+v", tgt2)
	}
	if _, err := os.Stat(tgt2.Path); err != nil {
		t.Fatalf("manifest.json missing: %v", err)
	}
}

func TestDevFallbackAndErrNotBundled(t *testing.T) {
	devChrome := filepath.Join(t.TempDir(), "dev-chrome")
	if err := os.MkdirAll(devChrome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devChrome, "manifest.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	src := Source{
		Assets:       fstest.MapFS{},
		DevChromeDir: devChrome,
	}
	dir, err := src.EnsureChromeDir(t.TempDir())
	if err != nil || dir != devChrome {
		t.Fatalf("dev fallback got (%q, %v), want %q", dir, err, devChrome)
	}

	// Isolate working directory so repo's extension/dist isn't accidentally picked up.
	emptyWD := t.TempDir()
	origWD, _ := os.Getwd()
	if err := os.Chdir(emptyWD); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	emptySrc := Source{Assets: fstest.MapFS{}}
	_, err = emptySrc.EnsureChromeDir(t.TempDir())
	if !errors.Is(err, ErrNotBundled) {
		t.Fatalf("expected ErrNotBundled, got %v", err)
	}
}
