package reader

import (
	"slices"
	"strings"
	"testing"
)

func TestDefaultAnnotColors(t *testing.T) {
	list := DefaultAnnotColorsCopy()
	if len(list) != 8 {
		t.Fatalf("default colors = %d, want 8", len(list))
	}
	want := []string{"#ffd400", "#ff6666", "#5fb236", "#2ea8e5", "#a28ae5", "#e56eee", "#f19837", "#aaaaaa"}
	got := make([]string, 0, len(list))
	for _, c := range list {
		got = append(got, c.Value)
		if c.Name == "" {
			t.Fatalf("default color %s has no name", c.Value)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("colors = %v, want %v", got, want)
	}
	list[0].Name = "改了"
	if DefaultAnnotColors[0].Name != "黄色" {
		t.Fatal("DefaultAnnotColorsCopy shares its slice with the defaults")
	}
	if !IsDefaultAnnotColors(DefaultAnnotColorsCopy()) {
		t.Fatal("the defaults are not the default colors")
	}
}

func TestParseAnnotColorHex(t *testing.T) {
	for _, in := range []string{"#ffd400", " #FFD400 ", "#abc"} {
		if _, ok := ParseAnnotColorHex(in); !ok {
			t.Fatalf("%q rejected", in)
		}
	}
	if got, _ := ParseAnnotColorHex("#ABC"); got != "#aabbcc" {
		t.Fatalf("shorthand = %q", got)
	}
	for _, in := range []string{"", "ffd400", "#ffd40", "#ffd4000", "#ffd40g", "#ffd40 0", "red", "#", "#12"} {
		if _, ok := ParseAnnotColorHex(in); ok {
			t.Fatalf("%q accepted", in)
		}
	}
}

func TestValidateAnnotColorsRejectsBadValues(t *testing.T) {
	cases := map[string][]AnnotColor{
		"empty":      {},
		"too many":   make([]AnnotColor, AnnotColorMax+1),
		"bad hex":    {{Value: "amarillo", Name: "黄色"}},
		"alpha hex":  {{Value: "#ffd400ff", Name: "黄色"}},
		"duplicates": {{Value: "#ffd400", Name: "一"}, {Value: "#FFD400", Name: "二"}},
		"long name":  {{Value: "#ffd400", Name: strings.Repeat("长", AnnotColorNameMax+1)}},
	}
	for name, list := range cases {
		if _, err := ValidateAnnotColors(list); err == nil {
			t.Fatalf("%s: accepted %+v", name, list)
		}
	}
}

func TestAnnotColorsRoundTrip(t *testing.T) {
	list := []AnnotColor{
		{Value: "#FFD400", Name: " 重点 "},
		{Value: " #5fb236 ", Name: ""},
	}
	ok, err := ValidateAnnotColors(list)
	if err != nil {
		t.Fatal(err)
	}
	if ok[0].Value != "#ffd400" || ok[0].Name != "重点" {
		t.Fatalf("normalized = %+v", ok)
	}
	if ok[1].Name != "绿色" {
		t.Fatalf("blank name = %q, want the color name", ok[1].Name)
	}
	raw, err := EncodeAnnotColors(ok)
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseAnnotColors(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(back, ok) {
		t.Fatalf("round trip = %+v, want %+v", back, ok)
	}
	if def, err := ParseAnnotColors(""); err != nil || !IsDefaultAnnotColors(def) {
		t.Fatalf("empty pref = %+v, %v", def, err)
	}
	if _, err := ParseAnnotColors("{not json"); err == nil {
		t.Fatal("broken json accepted")
	}
	if _, err := ParseAnnotColors(`[{"value":"#12345g","name":"x"}]`); err == nil {
		t.Fatal("broken color inside the pref accepted")
	}
}

func TestAnnotColorNamesLookup(t *testing.T) {
	list := []AnnotColor{{Value: "#ffd400", Name: "重点"}, {Value: "#123456", Name: "自定义"}}
	if got := AnnotColorNameIn(list, "#FFD400"); got != "重点" {
		t.Fatalf("name = %q", got)
	}
	if got := AnnotColorNameIn(list, "  #123456 "); got != "自定义" {
		t.Fatalf("name = %q", got)
	}
	if got := AnnotColorNameIn(list, "#abcdef"); got != "" {
		t.Fatalf("unknown color = %q", got)
	}
	if got := DefaultAnnotColorName("#2ea8e5"); got != "蓝色" {
		t.Fatalf("default name = %q", got)
	}
	if got := DefaultAnnotColorName("#123456"); got != "" {
		t.Fatalf("outside name = %q", got)
	}
}
