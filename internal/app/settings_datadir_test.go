//go:build mygo_v0_pending

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

type dataDirTest struct {
	app      *App
	tt       *ui.Tester
	saved    []string
	marked   []string
	relaunch int
	saveErr  error
	markErr  error
}

func newDataDirTest(t *testing.T) *dataDirTest {
	t.Helper()
	d := &dataDirTest{app: prefsTestApp(t)}
	d.app.set.pane = paneAdvanced
	d.app.set.saveDataDir = func(dir string) error {
		if d.saveErr != nil {
			return d.saveErr
		}
		d.saved = append(d.saved, dir)
		return nil
	}
	d.app.set.markDataDir = func(dir string) error {
		if d.markErr != nil {
			return d.markErr
		}
		d.marked = append(d.marked, dir)
		return nil
	}
	d.app.set.relaunchApp = func() { d.relaunch++ }
	d.tt = ui.NewTester(d.app.settingsView, 760, 560)
	d.tt.Frame()
	return d
}

func (d *dataDirTest) pick(dir string) {
	d.app.set.pickDataDir = func() (string, error) { return dir, nil }
}

func (d *dataDirTest) click(t *testing.T, label string) {
	t.Helper()
	if err := d.tt.Click(label); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
	d.tt.Frame()
}

func makeLibrary(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gotero.db"), []byte("SQLite format 3\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSettingsDataDirEmptyAsksToMigrate(t *testing.T) {
	d := newDataDirTest(t)
	empty := t.TempDir()
	d.pick(empty)
	d.click(t, "更改…")
	if !d.tt.HasText("目录为空") {
		t.Fatalf("no empty directory prompt: %v", d.tt.Texts())
	}
	if !d.tt.HasText("您选中的文件夹是空的。要把当前数据目录里的 gotero.db 和 storage 复制到新位置吗？") {
		t.Fatalf("empty directory prompt lacks the copy question: %v", d.tt.Texts())
	}
	if len(d.saved) != 0 {
		t.Fatalf("preference written before the answer: %v", d.saved)
	}
	d.click(t, "迁移")
	if len(d.marked) != 1 || d.marked[0] != empty {
		t.Fatalf("marked for migration %v, want [%s]", d.marked, empty)
	}
	if len(d.saved) != 0 {
		t.Fatalf("data directory switched before the copy: %v", d.saved)
	}
	if !d.tt.HasText("需要重新启动") {
		t.Fatalf("no restart prompt: %v", d.tt.Texts())
	}
	d.click(t, "稍后重启")
	if d.relaunch != 0 {
		t.Fatalf("relaunch called %d times after 稍后重启", d.relaunch)
	}
	if d.app.set.dataDirPending != empty {
		t.Fatalf("pending data directory %q, want %q", d.app.set.dataDirPending, empty)
	}
	if !d.tt.HasText("重启 gotero 后会把数据目录复制到 " + empty) {
		t.Fatalf("pending migration not shown: %v", d.tt.Texts())
	}
}

func TestSettingsDataDirNonEmptyWarns(t *testing.T) {
	d := newDataDirTest(t)
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "notes.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.pick(other)
	d.click(t, "更改…")
	if !d.tt.HasText("您所选的目录非空，且它并非 gotero 数据目录。无论如何要在此目录里创建 gotero 文件吗？") {
		t.Fatalf("no non-empty warning: %v", d.tt.Texts())
	}
	if len(d.saved) != 0 {
		t.Fatalf("preference written before the answer: %v", d.saved)
	}
	d.click(t, "创建")
	if len(d.saved) != 1 || d.saved[0] != other {
		t.Fatalf("saved data directories %v, want [%s]", d.saved, other)
	}
}
