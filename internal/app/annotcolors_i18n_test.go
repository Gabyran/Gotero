package app

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/reader"
)

func TestAnnotColorNamesFollowUILanguage(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)
	a := newV1App(t)
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(a.settingsAnnotColors)
			})
		})
	}, 760, 900)
	tt.Frame()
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
