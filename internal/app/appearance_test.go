package app

import (
	"testing"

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
	f := newLibFixture(t)
	if got := f.a.accentHex(); got != "" {
		t.Fatalf("accent from nothing: %q", got)
	}
	light := ui.LightTheme()
	if th := f.a.styledTheme(light); th.Accent != ui.Hex("#1d3557") {
		t.Fatalf("default light accent: %v", th.Accent)
	} else if th.Background != ui.Hex("#fbfbf9") || th.Surface != ui.Hex("#ffffff") || th.Border != ui.Hex("#dcdad3") {
		t.Fatalf("light marginalia palette mismatch: %+v", th)
	}
	if th := f.a.styledTheme(ui.DarkTheme()); th.Accent != ui.Hex("#9db8dc") || th.AccentText != ui.Hex("#0f1a2b") {
		t.Fatalf("default dark accent: %v / %v", th.Accent, th.AccentText)
	} else if th.Background != ui.Hex("#16181c") || th.Surface != ui.Hex("#22252b") || th.Border != ui.Hex("#3a3e47") {
		t.Fatalf("dark marginalia palette mismatch: %+v", th)
	}
	f.a.setAccentHex("#0d9488")
	if got := f.a.accentHex(); got != "#0d9488" {
		t.Fatalf("accent %q", got)
	}
	th := f.a.styledTheme(ui.LightTheme())
	if th.Accent != ui.Hex("#0d9488") {
		t.Fatalf("theme accent %v", th.Accent)
	}
	if th.AccentHover == th.Accent || th.AccentPressed == th.Accent {
		t.Fatalf("hover and pressed not derived: %v %v", th.AccentHover, th.AccentPressed)
	}
	if th.FontSize <= 0 || th.Spacing <= 0 {
		t.Fatalf("metrics lost: %v %v", th.FontSize, th.Spacing)
	}
	if err := f.a.st.SetPref(prefAccent, "blanco"); err != nil {
		t.Fatal(err)
	}
	if got := f.a.accentHex(); got != "" {
		t.Fatalf("garbage accent accepted: %q", got)
	}
	if th := f.a.styledTheme(ui.LightTheme()); th.Accent != ui.Hex("#1d3557") {
		t.Fatalf("garbage accent changed the theme: %v", th.Accent)
	}
	f.reopen()
	if got := f.a.accentHex(); got != "" {
		t.Fatalf("garbage accent survived reopen: %q", got)
	}
}

func TestRowDensityThreeSteps(t *testing.T) {
	f := newLibFixture(t)
	if got := f.a.rowDensity(); got != densityComfortable {
		t.Fatalf("default density %q", got)
	}
	if f.a.viewSpacing() != viewSpacingWide {
		t.Fatalf("standard spacing %v", f.a.viewSpacing())
	}
	f.a.setRowDensity(densityCompact)
	if f.a.viewSpacing() != viewSpacingCompact {
		t.Fatalf("compact spacing %v", f.a.viewSpacing())
	}
	f.a.setRowDensity(densityRoomy)
	if f.a.viewSpacing() != viewSpacingRoomy {
		t.Fatalf("roomy spacing %v", f.a.viewSpacing())
	}
	if got := f.a.st.Pref(prefUIDensity, ""); got != densityRoomy {
		t.Fatalf("pref %q", got)
	}
	f.reopen()
	if got := f.a.rowDensity(); got != densityRoomy {
		t.Fatalf("density after reopen %q", got)
	}
	f.a.setRowDensity("enorme")
	if got := f.a.rowDensity(); got != densityRoomy {
		t.Fatalf("bogus density accepted: %q", got)
	}
}

func TestFontSizePrefPersists(t *testing.T) {
	f := newLibFixture(t)
	f.a.setFontSize("1.23")
	if got := f.a.vopts.fontSize; got != "1.23" {
		t.Fatalf("font size %q", got)
	}
	f.reopen()
	if got := f.a.vopts.fontSize; got != "1.23" {
		t.Fatalf("font size after reopen %q", got)
	}
	f.a.setFontSize("9")
	if got := f.a.vopts.fontSize; got != "1.23" {
		t.Fatalf("bogus font size accepted: %q", got)
	}
}

func TestQuickActionsDefaults(t *testing.T) {
	f := newLibFixture(t)
	keys := f.a.quickActionEnabled()
	if len(keys) != len(quickActionDefs) {
		t.Fatalf("default quick actions %v", keys)
	}
	for _, d := range quickActionDefs {
		if !f.a.quickActionOn(d.Key) {
			t.Fatalf("%q off by default", d.Key)
		}
	}
}

func TestQuickActionsToggleAndPersist(t *testing.T) {
	f := newLibFixture(t)
	f.a.setQuickAction("cite", false)
	if f.a.quickActionOn("cite") {
		t.Fatal("cite still on")
	}
	if !f.a.quickActionOn("graph") {
		t.Fatal("graph turned off")
	}
	if got := f.a.st.Pref(prefQuickActions, ""); got != "open,reveal,tag,collection,graph,online" {
		t.Fatalf("pref %q", got)
	}
	f.reopen()
	if f.a.quickActionOn("cite") {
		t.Fatal("cite on after reopen")
	}
	for _, d := range quickActionDefs {
		f.a.setQuickAction(d.Key, false)
	}
	if got := f.a.quickActionEnabled(); len(got) != 0 {
		t.Fatalf("all off gave %v", got)
	}
	if got := f.a.st.Pref(prefQuickActions, ""); got != quickActionsNone {
		t.Fatalf("all off pref %q", got)
	}
	f.reopen()
	if got := f.a.quickActionEnabled(); len(got) != 0 {
		t.Fatalf("all off after reopen gave %v", got)
	}
	f.a.setQuickAction("bogus", true)
	if got := f.a.st.Pref(prefQuickActions, ""); got != quickActionsNone {
		t.Fatalf("bogus key written: %q", got)
	}
}

func TestQuickActionsBadPrefFallsBack(t *testing.T) {
	f := newLibFixture(t)
	if err := f.a.st.SetPref(prefQuickActions, "nada,otro"); err != nil {
		t.Fatal(err)
	}
	if got := f.a.quickActionEnabled(); len(got) != len(quickActionDefs) {
		t.Fatalf("bad pref gave %v", got)
	}
}

func TestQuickActionRowShown(t *testing.T) {
	f := newLibFixture(t)
	f.click("Arco de la niebla")
	f.tt.Frame()
	for _, d := range quickActionDefs {
		if d.Key == "online" {
			if f.tt.HasText(d.Label) {
				t.Fatalf("online shown without a link: %v", f.tt.Texts())
			}
			continue
		}
		if !f.tt.HasText(d.Label) {
			t.Fatalf("missing %q: %v", d.Label, f.tt.Texts())
		}
	}
	f.a.setQuickAction("cite", false)
	f.tt.Frame()
	if f.tt.HasText("复制引用") {
		t.Fatalf("hidden quick action still shown: %v", f.tt.Texts())
	}
}

func TestQuickActionRowRunsGraph(t *testing.T) {
	f := newLibFixture(t)
	f.click("Arco de la niebla")
	f.tt.Frame()
	if err := f.tt.Click("查看关系图谱"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if !f.a.graph.open || f.a.graph.root != f.item["ITEMAAAA"] {
		t.Fatalf("graph from the quick action: %+v", f.a.graph)
	}
}
