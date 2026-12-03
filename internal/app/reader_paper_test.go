package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

func TestReaderPaperPresets(t *testing.T) {
	prefs := themePrefs{}
	r, tt, _ := themedReader(t, prefs)
	if err := tt.Click("主题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	for _, want := range []string{"纸张颜色", "白", "米黄", "灰", "夜间", "这篇文档单独设置"} {
		if !tt.HasText(want) {
			if _, ok := tt.Find(want); !ok {
				t.Fatalf("missing %q in %v", want, tt.Texts())
			}
		}
	}
	if err := tt.Click("米黄"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 6)
	if prefs[prefReaderPaper] != "beige" {
		t.Fatalf("paper pref = %q", prefs[prefReaderPaper])
	}
	want := [3]uint8{0xF6, 0xEF, 0xD9}
	if r.themeID != "beige" || r.pageTheme == nil || r.pageTheme.Background != want || r.pageTheme.InvertImages {
		t.Fatalf("paper theme = %q %+v", r.themeID, r.pageTheme)
	}
	waitTile(t, r, tt, 0)
	entry := r.bmps[r.pageRequest(0).Key()]
	if entry == nil || entry.img == nil {
		t.Fatal("page not drawn")
	}
	if c := entry.img.RGBAAt(4, 4); c.R != want[0] || c.G != want[1] || c.B != want[2] {
		t.Fatalf("page background = %v", c)
	}
	shot(t, tt, "reader-paper-beige.png")

	if err := tt.Click("夜间"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 6)
	if !r.darkPage() || r.pageTheme.InvertImages {
		t.Fatalf("night theme = %+v invert=%v", r.pageTheme, r.pageTheme.InvertImages)
	}
	shot(t, tt, "reader-paper-night.png")
}

func TestReaderPaperCustomColor(t *testing.T) {
	prefs := themePrefs{}
	r, tt, _ := themedReader(t, prefs)
	if err := tt.Click("主题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("自定义…"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !r.paper.editing {
		t.Fatal("paper color dialog did not open")
	}
	r.paper.color = ui.Hex("#123456")
	settle(tt, 2)
	if err := tt.Click("应用"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if prefs[prefReaderPaper] != "custom:#123456" {
		t.Fatalf("paper pref = %q", prefs[prefReaderPaper])
	}
	if r.pageTheme == nil || r.pageTheme.Background != [3]uint8{0x12, 0x34, 0x56} {
		t.Fatalf("theme = %+v", r.pageTheme)
	}
	if !r.darkPage() {
		t.Fatal("dark custom paper should use light text")
	}
}

func TestReaderPaperPerDocument(t *testing.T) {
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	raw := json.RawMessage(`{"pageIndex":1,"scale":"page-width","paper":"gray"}`)
	if err := st.SaveViewState(context.Background(), "ATT00001", raw); err != nil {
		t.Fatal(err)
	}
	r := demoReaderFor(t, st, "ATT00001", 6, nil)
	t.Cleanup(r.close)
	if r.paperDoc != "gray" {
		t.Fatalf("document paper = %q", r.paperDoc)
	}
	r.sideOpen = false
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 8)
	if r.pageTheme == nil || r.pageTheme.Background != [3]uint8{0xE2, 0xE2, 0xE2} {
		t.Fatalf("document theme = %+v", r.pageTheme)
	}
	if err := tt.Click("主题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("这篇文档单独设置"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if r.paperDoc != "" {
		t.Fatalf("document paper still %q", r.paperDoc)
	}
	state, err := st.ViewState(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(state), `"paper"`) {
		t.Fatalf("view state keeps paper: %s", state)
	}
	if r.pageTheme != nil {
		t.Fatalf("theme after clearing paper = %+v", r.pageTheme)
	}
}

func TestReaderPaperAnnotationColorsStayVisible(t *testing.T) {
	for _, def := range paperPresets {
		prefs := themePrefs{prefReaderPaper: def.id}
		r, _, _ := themedReader(t, prefs)
		bg := pageBG(r)
		for _, col := range nreader.Colors {
			c := r.annotationColor(col)
			if got := contrastRatio(c, bg); got < 1.39 {
				t.Fatalf("paper %s: color %s contrast %.2f", def.id, col, got)
			}
		}
	}
}

func TestReaderPaperOldThemeClearsPaper(t *testing.T) {
	prefs := themePrefs{prefReaderPaper: "beige"}
	r, _, _ := themedReader(t, prefs)
	if r.themeID != "beige" {
		t.Fatalf("paper on open = %q", r.themeID)
	}
	r.chooseTheme("sepia", false)
	if prefs[prefReaderPaper] != paperAuto {
		t.Fatalf("paper pref = %q", prefs[prefReaderPaper])
	}
	if r.themeID != "sepia" {
		t.Fatalf("theme after choosing swatch = %q", r.themeID)
	}
}
