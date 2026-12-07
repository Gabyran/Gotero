//go:build mygo_v0_pending

package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsBaseAttachmentPathConfirmsAndConverts(t *testing.T) {
	a, _ := freshApp(t)
	base := t.TempDir()
	outside := t.TempDir()
	book := addBook(t, a, "Libro de rutas", "Autora", "2001")
	insideFile := writeBaseDirFile(t, base, filepath.Join("papeles", "uno.pdf"))
	outsideFile := writeBaseDirFile(t, outside, "fuera.pdf")
	insideAtt := addRelativeAttachment(t, a, book, "application/pdf", insideFile)
	outsideAtt := addRelativeAttachment(t, a, book, "application/pdf", outsideFile)

	a.set.pane = paneAdvanced
	tt := ui.NewTester(a.settingsView, 760, 900)
	tt.Frame()

	a.set.pickDir = func() (string, error) { return base, nil }
	if err := tt.Click("选择…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.set.baseAsk {
		t.Fatal("choosing a base directory did not ask for confirmation")
	}
	if a.set.baseToRel != 1 || a.set.baseToAbs != 0 {
		t.Fatalf("counts toRel=%d toAbs=%d", a.set.baseToRel, a.set.baseToAbs)
	}
	if !tt.HasText("确认链接附件基础目录") || !tt.HasText("此目录下的链接附件将使用相对路径保存") {
		t.Fatalf("prompt missing: %v", tt.Texts())
	}
	if !tt.HasText("新基础目录下已有 1 个链接附件") {
		t.Fatalf("prompt lacks the count: %v", tt.Texts())
	}
	if err := tt.Click("更改基础目录设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefBaseDir, ""); got != base {
		t.Fatalf("baseAttachmentPath = %q", got)
	}
	raw, _, err := a.st.AttachmentPath(insideAtt)
	if err != nil || raw != "attachments:"+filepath.Join("papeles", "uno.pdf") {
		t.Fatalf("inside path = %q %v", raw, err)
	}
	if raw, _, err := a.st.AttachmentPath(outsideAtt); err != nil || raw != outsideFile {
		t.Fatalf("outside path = %q %v", raw, err)
	}
	if !tt.HasText("找到 1 个相对路径附件") {
		t.Fatalf("relative count not refreshed: %v", tt.Texts())
	}

	if err := tt.Click("还原"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.set.baseAsk || a.set.baseToAbs != 1 {
		t.Fatalf("clearing did not ask with the count: ask=%v toAbs=%d", a.set.baseAsk, a.set.baseToAbs)
	}
	if !tt.HasText("恢复使用绝对路径") || !tt.HasText("新建链接附件时将使用绝对路径") {
		t.Fatalf("clear prompt missing: %v", tt.Texts())
	}
	if err := tt.Click("清除基础目录设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefBaseDir, ""); got != "" {
		t.Fatalf("baseAttachmentPath after clearing = %q", got)
	}
	if raw, _, err := a.st.AttachmentPath(insideAtt); err != nil || raw != insideFile {
		t.Fatalf("path after clearing = %q %v, want %q", raw, err, insideFile)
	}
	if !tt.HasText("找到 0 个相对路径附件") {
		t.Fatalf("relative count after clearing: %v", tt.Texts())
	}
}
