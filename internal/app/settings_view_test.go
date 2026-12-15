package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/translate/native/search/gbooksisbn"
)

func settingsTester(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := st2cApp(t)
	a.plugins = nil
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	a.loadStyles()
	tt := newV1Tester(t, a.settingsView, 760, 720)
	st2cSettle(tt, 2)
	return a, tt
}

func focusRenameTemplateInput(t *testing.T, tt *ui.Tester) {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleTextField, "文件名格式")
	if !ok {
		t.Fatal("rename template input not found")
	}
	if info.Bounds.Y < 40 || info.Bounds.Y+info.Bounds.H > 680 {
		tt.Scroll(ui.Point{X: 460, Y: 360}, 0, info.Bounds.Y-360)
		tt.Frame()
		info, ok = tt.AccessByRole(ui.RoleTextField, "文件名格式")
		if !ok {
			t.Fatal("rename template input not found after scroll")
		}
	}
	tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
}

func TestSettingsGeneralRenameTemplate(t *testing.T) {
	a, tt := settingsTester(t)
	if !tt.HasText("Elguera - 1967 - Voces del invierno") {
		t.Fatalf("default preview missing: %v", tt.Texts())
	}
	focusRenameTemplateInput(t, tt)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("{{ title }}")
	tt.Frame()
	if got := a.st.Pref(prefRenameTemplate, ""); got != "{{ title }}" {
		t.Fatalf("template pref = %q", got)
	}
	if !tt.HasText("Voces del invierno") {
		t.Fatalf("preview did not follow the template: %v", tt.Texts())
	}
	focusRenameTemplateInput(t, tt)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("{{ title")
	tt.Frame()
	if got := a.st.Pref(prefRenameTemplate, ""); got != "{{ title }}" {
		t.Fatalf("broken template was stored: %q", got)
	}
	if !tt.HasText("模板里的 {{ 没有闭合") {
		t.Fatalf("no error line for the broken template: %v", tt.Texts())
	}
}

func minimalCSL(id, title string) string {
	return `<?xml version="1.0" encoding="utf-8"?>
<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0">
  <info>
    <title>` + title + `</title>
    <id>` + id + `</id>
    <updated>2024-01-01T00:00:00+00:00</updated>
  </info>
  <citation><layout><text variable="title"/></layout></citation>
  <bibliography><layout><text variable="title"/></layout></bibliography>
</style>`
}

func TestSettingsInstallDeleteStyle(t *testing.T) {
	a, tt := settingsTester(t)
	ctx := context.Background()
	if err := tt.Click("引用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	before, err := a.st.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "gotero-test.csl")
	if err := os.WriteFile(path, []byte(minimalCSL("http://www.zotero.org/styles/gotero-test", "gotero 测试样式")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.installStyleFile(path); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("gotero 测试样式") {
		t.Fatalf("installed style not listed: %v", tt.Texts())
	}
	after, err := a.st.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before)+1 {
		t.Fatalf("styles %d -> %d", len(before), len(after))
	}
	if err := a.installStyleFile(path); err != nil {
		t.Fatal(err)
	}
	again, err := a.st.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != len(after) {
		t.Fatalf("installing twice changed the count: %d -> %d", len(after), len(again))
	}
	if err := a.deleteStyle("http://www.zotero.org/styles/gotero-test"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("gotero 测试样式") {
		t.Fatalf("deleted style still listed: %v", tt.Texts())
	}

	style := st2cStyleID(t, a, "/apa")
	if err := a.st.SetPref("cite.style", style); err != nil {
		t.Fatal(err)
	}
	if err := a.deleteStyle(style); err != nil {
		t.Fatal(err)
	}
	if got := a.st.Pref("cite.style", ""); got == style || got == "" {
		t.Fatalf("cite.style after deleting the default = %q", got)
	}
	if _, err := a.st.Get(ctx, a.st.Pref("cite.style", "")); err != nil {
		t.Fatalf("cite.style points at a missing style: %v", err)
	}
}

func TestSettingsCaptureExtTabSwitch(t *testing.T) {
	_, tt := settingsTester(t)
	if err := tt.Click("浏览器扩展"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("装上「Gotero 抓取」扩展") {
		t.Fatalf("capture extension pane did not render: %v", tt.Texts())
	}
	if !tt.HasText("715 条站点识别规则") {
		t.Fatalf("expected rule count hint in capture pane: %v", tt.Texts())
	}
}

func TestSettingsGoogleBooksKey(t *testing.T) {
	a, tt := settingsTester(t)
	a.applySearchKeys()
	if err := tt.Click("高级"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Google Books API 密钥"); err != nil {
		t.Fatal(err)
	}
	tt.Type("clave-123")
	tt.Frame()
	if got := a.st.Pref(prefGoogleBooksKey, ""); got != "clave-123" {
		t.Fatalf("pref = %q", got)
	}
	t.Run("search source", func(t *testing.T) {
		if gbooksisbn.APIKey == nil || gbooksisbn.APIKey() != "clave-123" {
			t.Fatal("google books key not applied")
		}
	})
}

func TestSettingsSidebarSelectedContrast(t *testing.T) {
	_, tt := settingsTester(t)
	info, ok := tt.AccessByRole(ui.RoleTreeItem, "常规")
	if !ok {
		t.Fatal("missing sidebar item 常规")
	}
	px := tt.Image().RGBAAt(int(info.Bounds.X+info.Bounds.W-10), int(info.Bounds.Y+info.Bounds.H/2))
	if px.R != marginLight.Card.R || px.G != marginLight.Card.G || px.B != marginLight.Card.B {
		t.Fatalf("light selected sidebar bg = #%02x%02x%02x, want Surface #%02x%02x%02x",
			px.R, px.G, px.B, marginLight.Card.R, marginLight.Card.G, marginLight.Card.B)
	}
	tt.SetDark(true)
	tt.Frame()
	dpx := tt.Image().RGBAAt(int(info.Bounds.X+info.Bounds.W-10), int(info.Bounds.Y+info.Bounds.H/2))
	if dpx.R != marginDark.Card.R || dpx.G != marginDark.Card.G || dpx.B != marginDark.Card.B {
		t.Fatalf("dark selected sidebar bg = #%02x%02x%02x, want Surface #%02x%02x%02x",
			dpx.R, dpx.G, dpx.B, marginDark.Card.R, marginDark.Card.G, marginDark.Card.B)
	}
}
