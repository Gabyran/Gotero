package web

import (
	"archive/zip"
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestTranslatorBundleEntriesAreSafe(t *testing.T) {
	bundle, err := TranslatorBundle()
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) < 700 {
		t.Fatalf("bundle has %d entries, want at least 700", len(zr.File))
	}
	for _, f := range zr.File {
		name := f.Name
		if !strings.HasSuffix(name, ".js") {
			t.Fatalf("entry %q is not a .js file", name)
		}
		if strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") || name != filepath.Base(name) {
			t.Fatalf("entry %q is not a flat local name", name)
		}
		if !filepath.IsLocal(name) || name != filepath.Clean(name) || strings.Contains(name, "..") {
			t.Fatalf("entry %q escapes the translator directory", name)
		}
	}
}

func TestTranslatorsCommitIsPinned(t *testing.T) {
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(TranslatorsCommit) {
		t.Fatalf("TranslatorsCommit = %q, want a full upstream commit hash", TranslatorsCommit)
	}
}
