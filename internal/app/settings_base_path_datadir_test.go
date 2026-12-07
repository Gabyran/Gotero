//go:build mygo_v0_pending

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func TestSettingsBaseAttachmentPathRejectsDataDir(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "Libro de datos", "Autora", "2002")
	file := writeBaseDirFile(t, t.TempDir(), "fuera.pdf")
	att := addRelativeAttachment(t, a, book, "application/pdf", file)

	a.set.pane = paneAdvanced
	tt := ui.NewTester(a.settingsView, 760, 900)
	tt.Frame()
	inside := filepath.Join(a.dir, "adjuntos")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{a.dir, inside} {
		picked := dir
		a.set.pickDir = func() (string, error) { return picked, nil }
		if err := tt.Click("选择…"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.set.baseAsk {
			t.Fatalf("%s: asked to confirm a directory inside the data directory", dir)
		}
		if !tt.HasText("不能将链接附件基础目录设在 gotero 数据目录内。") {
			t.Fatalf("%s: no rejection prompt: %v", dir, tt.Texts())
		}
		if got := a.st.Pref(prefBaseDir, ""); got != "" {
			t.Fatalf("%s: baseAttachmentPath written as %q", dir, got)
		}
		if got := a.st.Pref(store.SaveRelativeAttachmentPathPref, ""); got != "" {
			t.Fatalf("%s: saveRelativeAttachmentPath written as %q", dir, got)
		}
		if raw, _, err := a.st.AttachmentPath(att); err != nil || raw != file {
			t.Fatalf("%s: attachment path = %q %v, want %q", dir, raw, err, file)
		}
		if err := tt.Click("确定"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText("不能将链接附件基础目录设在 gotero 数据目录内。") {
			t.Fatalf("%s: rejection prompt left open", dir)
		}
	}
}
