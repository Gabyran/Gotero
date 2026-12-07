//go:build mygo_v0_pending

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
	a := prefsTestApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	a.loadStyles()
	tt := ui.NewTester(a.settingsView, 760, 720)
	tt.Frame()
	return a, tt
}

func TestSettingsGeneralRenameTemplate(t *testing.T) {
	a, tt := settingsTester(t)
	if !tt.HasText("Elguera - 1967 - Voces del invierno") {
		t.Fatalf("default preview missing: %v", tt.Texts())
	}
	focusRenameInput := func() {
		info, ok := tt.AccessByRole(ui.RoleTextField, "文件名格式")
		if !ok {
			t.Fatal("rename template input not found")
		}
		tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	}
	focusRenameInput()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("{{ title }}")
	tt.Frame()
	if got := a.st.Pref(prefRenameTemplate, ""); got != "{{ title }}" {
		t.Fatalf("template pref = %q", got)
	}
	if !tt.HasText("Voces del invierno") {
		t.Fatalf("preview did not follow the template: %v", tt.Texts())
	}
	focusRenameInput()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("{{ title")
	tt.Frame()
	if got := a.st.Pref(prefRenameTemplate, ""); got != "{{ title }}" {
		t.Fatalf("broken template was stored: %q", got)
	}
	if !tt.HasText("模板里的 {{ 没有闭合") {
		t.Fatalf("no error line for the broken template: %v", tt.Texts())
	}
	if !a.set.renameOwn || a.set.rename != "{{ title" {
		t.Fatalf("input buffer %q", a.set.rename)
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

	style := bundledStyleID(t, a, "/apa")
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
	if gbooksisbn.APIKey == nil || gbooksisbn.APIKey() != "clave-123" {
		t.Fatalf("google books key = %q", gbooksisbn.APIKey())
	}
}
