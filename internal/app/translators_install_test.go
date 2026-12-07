//go:build mygo_v0_pending

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/translate"
)

const minBundledTranslators = 700

func TestInstallBundledTranslatorsOnEmptyDir(t *testing.T) {
	a := prefsTestApp(t)
	dir := filepath.Join(a.dir, "translators")
	if err := installBundledTranslators(dir); err != nil {
		t.Fatal(err)
	}
	if !hasTranslatorFiles(dir) {
		t.Fatal("no translator files after the install")
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	js := 0
	for _, de := range des {
		if !de.IsDir() && strings.HasSuffix(de.Name(), ".js") {
			js++
		}
	}
	if js < minBundledTranslators {
		t.Fatalf("installed %d translators, want at least %d", js, minBundledTranslators)
	}
	repo, err := translate.OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if repo.Len() < minBundledTranslators {
		t.Fatalf("repo has %d translators, want at least %d", repo.Len(), minBundledTranslators)
	}
	leftovers, err := filepath.Glob(filepath.Join(a.dir, ".translators-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("temporary directories left behind: %v", leftovers)
	}
}

func TestInstallBundledTranslatorsKeepsExisting(t *testing.T) {
	a := prefsTestApp(t)
	dir := filepath.Join(a.dir, "translators")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dir, "Mine.js")
	body := "{\"translatorID\":\"aaaaaaaa-1111-2222-3333-444444444444\",\"label\":\"Mine\",\"translatorType\":1,\"priority\":100}\nfunction doImport() {}\n"
	if err := os.WriteFile(keep, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := installBundledTranslators(dir); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(keep)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != body {
		t.Fatal("existing translator file was overwritten")
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(des) != 1 {
		t.Fatalf("existing directory gained %d extra files", len(des)-1)
	}
}
