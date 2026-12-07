//go:build mygo_v0_pending

package app

import (
	"testing"

	"gotero/internal/i18n"
	"gotero/internal/reader"
)

func TestAnnotColorNamesFollowUILanguage(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)
	a, tt := settingsTester(t)
	a.set.pane = paneReader
	settle(tt, 3)
	if !tt.HasText("Yellow") || !tt.HasText("Magenta") {
		t.Fatalf("default color names not translated: %v", tt.Texts())
	}
	if tt.HasText("黄色") {
		t.Fatalf("Chinese color name leaked into English UI: %v", tt.Texts())
	}
	var st annotColorEdit
	st.load(a.annotColors())
	for i, c := range st.build() {
		if c.Name != reader.DefaultAnnotColors[i].Name {
			t.Fatalf("color %d stored as %q, want %q", i, c.Name, reader.DefaultAnnotColors[i].Name)
		}
	}
	if annotColorShown("论点") != "论点" || annotColorStored("论点") != "论点" {
		t.Fatal("custom color names must pass through untouched")
	}
}
