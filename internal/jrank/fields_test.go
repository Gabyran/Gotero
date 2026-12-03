package jrank

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readSample(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseSCIResponseSample(t *testing.T) {
	r, err := parse(readSample(t, "easyscholar_sci.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"sci": "Q1", "sciif": "48.5", "sciif5": "54.4", "jci": "6.12",
		"sciUp": "综合性期刊1区", "sciUpTop": "综合性期刊TOP", "sciBase": "综合性期刊2区", "sciwarn": "低风险", "eii": "EI"}
	for k, v := range want {
		if r.Official[k] != v {
			t.Fatalf("%s = %q", k, r.Official[k])
		}
	}
	if len(r.Custom) != 1 || r.Custom[0].Name != "校内" || r.Custom[0].Level != "顶刊" {
		t.Fatalf("custom = %+v", r.Custom)
	}
	if len(r.Selected) != 5 {
		t.Fatalf("selected = %v", r.Selected)
	}
	if !r.Warned() {
		t.Fatal("warn should be set")
	}
}

func TestBadgesCoverEveryOfficialField(t *testing.T) {
	r, err := parse(readSample(t, "easyscholar_sci.json"))
	if err != nil {
		t.Fatal(err)
	}
	got := texts(r)
	for _, want := range []string{"IF 48.5", "5年 IF 54.4", "JCI 6.12", "JCR Q1", "中科院 1区 Top", "EI", "CCF A", "ABS 4*", "FMS A", "UTD24", "FT50", "中科院预警", "校内 顶刊"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "中科院基础版") || strings.Contains(got, "中科院 2区") {
		t.Fatalf("base edition should stay hidden when the upgraded one exists: %s", got)
	}
}

func TestChineseCoreSampleBadges(t *testing.T) {
	r, err := parse(readSample(t, "easyscholar_ahci.json"))
	if err != nil {
		t.Fatal(err)
	}
	got := texts(r)
	for _, want := range []string{"A&HCI", "CSSCI", "北大核心", "AMI 一类", "ESCI", "CSCD 扩展库", "科技核心"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
}

func TestSelectionFiltersBadges(t *testing.T) {
	r, err := parse(readSample(t, "easyscholar_sci.json"))
	if err != nil {
		t.Fatal(err)
	}
	sel := ParseSelection("sciif,sci,ahci")
	got := textsOf(BadgesSel(r, sel))
	if got != "IF 48.5|JCR Q1" {
		t.Fatalf("got %s", got)
	}
	if ShortSel(r, sel) != "Q1" {
		t.Fatalf("short = %s", ShortSel(r, sel))
	}
}

func TestDefaultSelectionHasHumanitiesLists(t *testing.T) {
	sel := ParseSelection(DefaultFields())
	for _, key := range []string{"ahci", "cssci", "pku", "ami", "sci", "sciif", "sciUp", "custom"} {
		if !sel.On(key) {
			t.Fatalf("%s should be on by default", key)
		}
	}
	for _, key := range []string{"cscd", "eii", "ft50"} {
		if sel.On(key) {
			t.Fatalf("%s should be off by default", key)
		}
	}
	if ParseSelection("").String() != DefaultFields() {
		t.Fatalf("empty pref should mean defaults: %s", ParseSelection("").String())
	}
	if ParseSelection("bogus,key").String() != DefaultFields() {
		t.Fatal("unknown keys should fall back to defaults")
	}
	if got := ParseSelection("ft50,custom,sci").String(); got != "sci,ft50,custom" {
		t.Fatalf("order = %s", got)
	}
}

func TestWarnBadgeComesFirstAndStaysVisible(t *testing.T) {
	r, err := parse(readSample(t, "easyscholar_sci.json"))
	if err != nil {
		t.Fatal(err)
	}
	b := BadgesSel(r, ParseSelection(""))
	if len(b) == 0 || b[0].Tone != ToneWarn {
		t.Fatalf("got %+v", b)
	}
	b = BadgesSel(r, ParseSelection("sciif"))
	if len(b) != 1 || b[0].Text != "IF 48.5" {
		t.Fatalf("unchecked warn should stay hidden: %+v", b)
	}
}

func textsOf(badges []Badge) string {
	var out []string
	for _, b := range badges {
		out = append(out, b.Text)
	}
	return strings.Join(out, "|")
}

func TestSpecsCoverDocumentedKeys(t *testing.T) {
	have := map[string]bool{}
	for _, s := range Specs() {
		have[s.Key] = true
	}
	for _, key := range []string{"sciif", "sciif5", "jci", "sci", "ssci", "ahci", "esci", "eii", "sciUp", "sciBase",
		"sciwarn", "ccf", "cssci", "pku", "cscd", "zhongguokejihexin", "ami", "ajg", "fms", "utd24", "ft50", keyCustom} {
		if !have[key] {
			t.Fatalf("%s is missing from the catalog", key)
		}
	}
}
