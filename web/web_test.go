package web

import (
	"io/fs"
	"strings"
	"testing"
)

func TestCiteStylesAreEmbedded(t *testing.T) {
	names, err := fs.Glob(CiteStyles, "*.csl")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) < 10 {
		t.Fatalf("only %d bundled styles", len(names))
	}
	raw, err := fs.ReadFile(CiteStyles, "apa.csl")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "<style") {
		t.Fatal("apa.csl is not a CSL style")
	}
}

func TestTranslatorBundleIsEmbedded(t *testing.T) {
	bundle, err := TranslatorBundle()
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle) == 0 {
		t.Fatal("translators.zip is empty")
	}
}