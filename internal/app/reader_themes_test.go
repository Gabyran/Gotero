package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/reader"
)

type customThemeState struct {
	prefs themePrefs
	list  []reader.CustomTheme
	saves int
}

func customThemeReader(t *testing.T, st *customThemeState) (*nativeReader, *ui.Tester) {
	t.Helper()
	doc, done := openReal(t, filepath.Join("..", "reader", "testdata", "en.pdf"))
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00005",
		Title:       "en.pdf",
		Author:      "Gabi",
		Store:       reader.NewMemoryAnnotations(),
		LibraryID:   1,
		LibraryType: "user",
		ThemePref:   st.prefs.get,
		ThemeSet:    st.prefs.set,
		CustomThemes: func() []reader.CustomTheme {
			return st.list
		},
		SetCustomThemes: func(list []reader.CustomTheme) error {
			st.list = list
			st.saves++
			return nil
		},
	})
	r.dispose = done
	t.Cleanup(r.close)
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 10)
	return r, tt
}

func TestReaderCustomThemeAdd(t *testing.T) {
	st := &customThemeState{prefs: themePrefs{}}
	r, tt := customThemeReader(t, st)
	if err := tt.Click("主题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.HasText("新增主题") {
		t.Fatalf("no add theme button: %v", tt.Texts())
	}
	if err := tt.Click("新增主题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.HasText("主题名称：") || !tt.HasText("背景色") || !tt.HasText("前景色：") {
		t.Fatalf("theme editor fields missing: %v", tt.Texts())
	}
	tt.Type("夜间蓝")
	r.themes.bg = ui.Hex("#101820")
	r.themes.fg = ui.Hex("#E0E8F0")
	settle(tt, 2)
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.themes.editing {
		t.Fatal("theme editor stayed open")
	}
	if st.saves != 1 || len(st.list) != 1 {
		t.Fatalf("saved %d times, themes = %+v", st.saves, st.list)
	}
	got := st.list[0]
	want := reader.CustomTheme{ID: "custom1", Label: "夜间蓝", Background: "#101820", Foreground: "#E0E8F0"}
	if got != want {
		t.Fatalf("theme = %+v, want %+v", got, want)
	}
	if err := tt.Click("主题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("夜间蓝"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 6)
	if st.prefs[prefReaderLightTheme] != "custom1" {
		t.Fatalf("light theme pref = %q", st.prefs[prefReaderLightTheme])
	}
	if r.themeID != "custom1" || r.pageTheme == nil || r.pageTheme.Background != [3]uint8{0x10, 0x18, 0x20} {
		t.Fatalf("applied theme = %q %+v", r.themeID, r.pageTheme)
	}
	waitTile(t, r, tt, 0)
	entry := r.bmps[r.pageRequest(0).Key()]
	if entry == nil || entry.img == nil {
		t.Fatal("page not drawn")
	}
	if c := entry.img.RGBAAt(5, 5); c.R != 0x10 || c.G != 0x18 || c.B != 0x20 {
		t.Fatalf("page background = %v", c)
	}
}

func TestReaderCustomThemeEditAndDelete(t *testing.T) {
	st := &customThemeState{
		prefs: themePrefs{prefReaderLightTheme: "custom1"},
		list: []reader.CustomTheme{
			{ID: "custom1", Label: "我的主题", Background: "#101820", Foreground: "#E0E8F0"},
		},
	}
	r, tt := customThemeReader(t, st)
	settle(tt, 6)
	if r.themeID != "custom1" {
		t.Fatalf("theme on open = %q", r.themeID)
	}
	if err := tt.Click("主题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.RightClick("我的主题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Frame()
	if !tt.HasText("编辑") || !tt.HasText("删除") {
		t.Fatalf("theme menu missing: %v", tt.Texts())
	}
	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.themes.id != "custom1" || r.themes.label != "我的主题" {
		t.Fatalf("editor = %q %q", r.themes.id, r.themes.label)
	}
	r.themes.fg = ui.Hex("#FFFFFF")
	settle(tt, 2)
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if len(st.list) != 1 || st.list[0].Foreground != "#FFFFFF" || st.list[0].Label != "我的主题" {
		t.Fatalf("themes after edit = %+v", st.list)
	}
	if r.pageTheme == nil || r.pageTheme.Foreground != [3]uint8{0xFF, 0xFF, 0xFF} {
		t.Fatalf("edited theme not applied: %+v", r.pageTheme)
	}
	if err := tt.Click("主题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.RightClick("我的主题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Frame()
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if len(st.list) != 0 {
		t.Fatalf("themes after delete = %+v", st.list)
	}
	if st.prefs[prefReaderLightTheme] != "" {
		t.Fatalf("light theme pref after delete = %q", st.prefs[prefReaderLightTheme])
	}
	if r.themeID != "" || r.pageTheme != nil {
		t.Fatalf("theme after delete = %q %+v", r.themeID, r.pageTheme)
	}
}

func TestReaderCustomThemePerSchemeAndRestart(t *testing.T) {
	st := &customThemeState{
		prefs: themePrefs{},
		list: []reader.CustomTheme{
			{ID: "custom1", Label: "浅色自定", Background: "#FBF7EF", Foreground: "#22201C"},
			{ID: "custom2", Label: "深色自定", Background: "#1A1B26", Foreground: "#C0CAF5"},
		},
	}
	r, tt := customThemeReader(t, st)
	tt.SetDark(false)
	settle(tt, 6)
	if err := tt.Click("主题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("浅色自定"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 6)
	tt.Key(0, ui.KeyEscape)
	settle(tt, 2)
	tt.SetDark(true)
	settle(tt, 8)
	if err := tt.Click("主题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("深色自定"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 6)
	if st.prefs[prefReaderLightTheme] != "custom1" || st.prefs[prefReaderDarkTheme] != "custom2" {
		t.Fatalf("prefs = %v", st.prefs)
	}
	if r.themeID != "custom2" || r.pageTheme == nil || r.pageTheme.Background != [3]uint8{0x1A, 0x1B, 0x26} {
		t.Fatalf("dark theme = %q %+v", r.themeID, r.pageTheme)
	}
	waitTile(t, r, tt, 0)
	entry := r.bmps[r.pageRequest(0).Key()]
	if entry == nil || entry.img == nil {
		t.Fatal("dark page not drawn")
	}
	if c := entry.img.RGBAAt(5, 5); c.R != 0x1A || c.G != 0x1B || c.B != 0x26 {
		t.Fatalf("dark page background = %v", c)
	}

	r2, tt2 := customThemeReader(t, st)
	tt2.SetDark(true)
	settle(tt2, 8)
	if r2.themeID != "custom2" || r2.pageTheme == nil || r2.pageTheme.Background != [3]uint8{0x1A, 0x1B, 0x26} {
		t.Fatalf("dark theme after restart = %q %+v", r2.themeID, r2.pageTheme)
	}
	tt2.SetDark(false)
	settle(tt2, 8)
	if r2.themeID != "custom1" || r2.pageTheme == nil || r2.pageTheme.Background != [3]uint8{0xFB, 0xF7, 0xEF} {
		t.Fatalf("light theme after restart = %q %+v", r2.themeID, r2.pageTheme)
	}
}
