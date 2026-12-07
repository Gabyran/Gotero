//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cslInstallXML(id, title, updated string) string {
	return `<?xml version="1.0" encoding="utf-8"?>
<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0">
  <info>
    <title>` + title + `</title>
    <id>` + id + `</id>
    <updated>` + updated + `</updated>
  </info>
  <citation><layout><text variable="title"/></layout></citation>
  <bibliography><layout><text variable="title"/></layout></bibliography>
</style>`
}

func cslDependentXML(id, title, parent, updated string) string {
	return `<?xml version="1.0" encoding="utf-8"?>
<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0">
  <info>
    <title>` + title + `</title>
    <id>` + id + `</id>
    <link href="` + parent + `" rel="independent-parent"/>
    <updated>` + updated + `</updated>
  </info>
</style>`
}

func writeCSLFile(t *testing.T, name, xml string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInstallStyleFileValid(t *testing.T) {
	a, tt := settingsTester(t)
	if err := tt.Click("引用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("从文件添加…") {
		t.Fatalf("cite pane lacks the install entry: %v", tt.Texts())
	}
	ctx := context.Background()
	const id = "http://example.org/styles/install-valid"
	path := writeCSLFile(t, "install-valid.csl", cslInstallXML(id, "安装测试样式", "2024-01-01T00:00:00+00:00"))
	if err := a.installStyleFile(path); err != nil {
		t.Fatal(err)
	}
	style, err := a.st.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if style.FileName != "install-valid.csl" {
		t.Fatalf("filename = %q", style.FileName)
	}
	if want := `样式"安装测试样式"已成功安装。`; a.set.styleMsg != want {
		t.Fatalf("styleMsg = %q, want %q", a.set.styleMsg, want)
	}
	tt.Frame()
	if !tt.HasText("安装测试样式") {
		t.Fatalf("installed style not listed: %v", tt.Texts())
	}
}

func TestInstallStyleFileInvalid(t *testing.T) {
	a, _ := settingsTester(t)
	ctx := context.Background()
	before, err := a.st.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"broken.csl":  `<style><info><title>坏</title>`,
		"article.csl": `<?xml version="1.0"?><article><info><title>坏</title><id>http://example.org/styles/bad</id></info></article>`,
		"noid.csl":    `<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0"><info><title>坏</title><updated>2024-01-01T00:00:00+00:00</updated></info></style>`,
		"notitle.csl": `<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0"><info><id>http://example.org/styles/notitle</id></info></style>`,
	}
	for name, xml := range cases {
		path := writeCSLFile(t, name, xml)
		err := a.installStyleFile(path)
		if err == nil {
			t.Fatalf("%s was accepted", name)
		}
		if !strings.Contains(err.Error(), "不是有效的样式文件") {
			t.Fatalf("%s error = %q", name, err)
		}
	}
	after, err := a.st.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("invalid installs changed the list: %d -> %d", len(before), len(after))
	}
}

func TestDeleteInstalledStyleFallsBack(t *testing.T) {
	a, tt := settingsTester(t)
	if err := tt.Click("引用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ctx := context.Background()
	const id = "http://example.org/styles/delete-me"
	if err := a.installStyleFile(writeCSLFile(t, "delete-me.csl", cslInstallXML(id, "待删除样式", "2024-01-01T00:00:00+00:00"))); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref("cite.style", id); err != nil {
		t.Fatal(err)
	}
	a.loadStyles()
	tt.Frame()
	if !tt.HasText("待删除样式") {
		t.Fatalf("style not listed: %v", tt.Texts())
	}
	if a.setStyle != "待删除样式" {
		t.Fatalf("default style = %q", a.setStyle)
	}

	a.set.delStyle = id
	a.set.delAsk = true
	tt.Frame()
	if !tt.HasText(`您确定要删除样式"待删除样式"吗？`) {
		t.Fatalf("delete prompt missing: %v", tt.Texts())
	}
	if err := a.deleteStyle(id); err != nil {
		t.Fatal(err)
	}
	a.set.delAsk = false
	tt.Frame()
	if tt.HasText("待删除样式") {
		t.Fatalf("deleted style still listed: %v", tt.Texts())
	}
	next := a.st.Pref("cite.style", "")
	if next == "" || next == id {
		t.Fatalf("cite.style after deletion = %q", next)
	}
	if _, err := a.st.Get(ctx, next); err != nil {
		t.Fatalf("cite.style points at a missing style: %v", err)
	}
	if a.setStyle == "" || a.setStyle == "待删除样式" {
		t.Fatalf("default style did not fall back: %q", a.setStyle)
	}
}
