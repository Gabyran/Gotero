package jrank

import "testing"

func TestNormalizeFoldsNameVariants(t *testing.T) {
	same := []string{
		"Nature", " nature ", "NATURE", "Nature.", "Nature: International Weekly Journal of Science",
		"Nature   (London)", "Nature（London）",
	}
	base := Normalize("Nature")
	for _, s := range same {
		if got := Normalize(s); got != base {
			t.Fatalf("%q -> %q, want %q", s, got, base)
		}
	}
}

func TestNormalizeAmpersandAnd(t *testing.T) {
	if Normalize("Science & Education") != Normalize("Science and Education") {
		t.Fatalf("%q vs %q", Normalize("Science & Education"), Normalize("Science and Education"))
	}
	if Normalize("Cahiers de Civilisation Médiévale (Xe-XIIe Siècles)") != Normalize("Cahiers de Civilisation Médiévale") {
		t.Fatal("trailing parenthesis should be dropped")
	}
}

func TestNormalizeKeepsDistinctJournals(t *testing.T) {
	if Normalize("Nature Reviews Molecular Cell Biology") == Normalize("Nature") {
		t.Fatal("different journals must not collapse")
	}
	if Normalize("") != "" {
		t.Fatal("empty name should normalize to empty")
	}
	if Normalize("   ") != "" {
		t.Fatal("blank name should normalize to empty")
	}
}

func TestISSNKey(t *testing.T) {
	for _, in := range []string{"0028-0836", "00280836", " 0028 0836 "} {
		if got := ISSNKey(in); got != "0028-0836" {
			t.Fatalf("%q -> %q", in, got)
		}
	}
	if ISSNKey("2049-3630X") != "" {
		t.Fatal("bad length should be rejected")
	}
	if ISSNKey("") != "" {
		t.Fatal("empty issn should be rejected")
	}
}

func TestKeyPrefersISSN(t *testing.T) {
	withISSN := Key("Nature", "0028-0836")
	if withISSN != "issn:0028-0836" {
		t.Fatalf("key = %q", withISSN)
	}
	if Key("Nature", "nope") != "name:nature" {
		t.Fatalf("key = %q", Key("Nature", "nope"))
	}
	if Key("", "") != "" {
		t.Fatal("empty venue should have no key")
	}
}
