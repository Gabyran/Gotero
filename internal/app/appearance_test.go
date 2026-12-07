package app

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestNormalizeHex(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"#2563eb", "#2563eb", true},
		{"2563EB", "#2563eb", true},
		{" #0d9488 ", "#0d9488", true},
		{"#abc", "#aabbcc", true},
		{"#12345", "", false},
		{"#zzzzzz", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := normalizeHex(c.in)
		if got != c.want || ok != c.ok {
			t.Fatalf("normalizeHex(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestAccentPersistsAndFallsBack(t *testing.T) {
	a := newV1App(t)
	if got := a.accentHex(); got != "" {
		t.Fatalf("accent from nothing: %q", got)
	}
	light := ui.LightTheme()
	if th := a.styledTheme(light); th.Accent != s.Hex("#1d3557") {
		t.Fatalf("default light accent: %v", th.Accent)
	} else if th.Background != s.Hex("#fbfbf9") || th.Surface != s.Hex("#ffffff") || th.Border != s.Hex("#dcdad3") {
		t.Fatalf("light marginalia palette mismatch: %+v", th)
	}
	if th := a.styledTheme(ui.DarkTheme()); th.Accent != s.Hex("#9db8dc") || th.AccentText != s.Hex("#0f1a2b") {
		t.Fatalf("default dark accent: %v / %v", th.Accent, th.AccentText)
	} else if th.Background != s.Hex("#16181c") || th.Surface != s.Hex("#22252b") || th.Border != s.Hex("#3a3e47") {
		t.Fatalf("dark marginalia palette mismatch: %+v", th)
	}
	a.setAccentHex("#0d9488")
	if got := a.accentHex(); got != "#0d9488" {
		t.Fatalf("accent %q", got)
	}
	th := a.styledTheme(ui.LightTheme())
	if th.Accent != s.Hex("#0d9488") {
		t.Fatalf("theme accent %v", th.Accent)
	}
	if th.AccentHover == th.Accent || th.AccentPressed == th.Accent {
		t.Fatalf("hover and pressed not derived: %v %v", th.AccentHover, th.AccentPressed)
	}
	if th.FontSize <= 0 || th.Spacing <= 0 {
		t.Fatalf("metrics lost: %v %v", th.FontSize, th.Spacing)
	}
	if err := a.st.SetPref(prefAccent, "blanco"); err != nil {
		t.Fatal(err)
	}
	if got := a.accentHex(); got != "" {
		t.Fatalf("garbage accent accepted: %q", got)
	}
	if th := a.styledTheme(ui.LightTheme()); th.Accent != s.Hex("#1d3557") {
		t.Fatalf("garbage accent changed the theme: %v", th.Accent)
	}
	a = reopenV1App(t, a)
	if got := a.accentHex(); got != "" {
		t.Fatalf("garbage accent survived reopen: %q", got)
	}
}

func TestAppearancePaneAccentRestylesTheme(t *testing.T) {
	a := newV1App(t)
	var c *ui.Context
	tt := newV1Tester(t, func() {
		c = ui.Current()
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(a.settingsAppearance)
		})
	}, 760, 900)
	tt.Frame()
	for _, want := range []string{"外观", "配色方案", "主题色", "行高", "字号"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
	if got := c.Theme().Accent; got != s.Hex("#1d3557") {
		t.Fatalf("default accent %v", got)
	}
	if tt.HasText("自选颜色") {
		t.Fatal("custom colour row shown before it was asked for")
	}
	preset := accentPresets[len(accentPresets)-1]
	if err := tt.Click(preset.Label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.accentHex(); got != preset.Hex {
		t.Fatalf("accent pref %q, want %q", got, preset.Hex)
	}
	if got := c.Theme().Accent; got != s.Hex(preset.Hex) {
		t.Fatalf("theme accent %v after picking %s", got, preset.Hex)
	}
	tt.SetDark(true)
	tt.Frame()
	if th := c.Theme(); !th.Dark || th.Background != s.Hex("#16181c") || th.Accent != s.Hex(preset.Hex) {
		t.Fatalf("dark theme not restyled: dark=%v bg=%v accent=%v", th.Dark, th.Background, th.Accent)
	}
	if err := tt.Click("自选主题色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("自选颜色") {
		t.Fatalf("custom colour row missing: %v", tt.Texts())
	}
}
