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
	canceled int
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
	d.app.set.cancelDataDir = func() error {
		d.canceled++
		return nil
	}
	d.app.set.relaunchApp = func() { d.relaunch++ }
	d.tt = newV1Tester(t, d.app.settingsView, 760, 560)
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
	if got := d.app.setSig().dataDirPending.Peek(); got != empty {
		t.Fatalf("pending data directory %q, want %q", got, empty)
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

func TestSettingsGeneralShowsStorageLocationAndCanCancelPending(t *testing.T) {
	d := newDataDirTest(t)
	d.app.selectSettingsEntry(settingsNavEntry{pane: paneGeneral})
	d.tt.Frame()

	if !d.tt.HasText("存储位置") || !d.tt.HasText("数据目录") {
		t.Fatalf("general pane should show storage location row: %v", d.tt.Texts())
	}
	empty := t.TempDir()
	d.pick(empty)
	d.click(t, "更改…")
	d.click(t, "迁移")
	d.click(t, "稍后重启")

	if !d.tt.HasText("取消迁移") {
		t.Fatalf("cancel migration button not shown when pending: %v", d.tt.Texts())
	}
	d.click(t, "取消迁移")
	if d.canceled != 1 {
		t.Fatalf("cancelDataDir called %d times, want 1", d.canceled)
	}
	if d.app.set.dataDirPending != "" {
		t.Fatalf("dataDirPending = %q, want empty", d.app.set.dataDirPending)
	}
}

func TestSettingsDataDirRejectsNestedAndPromptsOnRoot(t *testing.T) {
	d := newDataDirTest(t)
	nested := filepath.Join(d.app.dir, "sub")
	d.pick(nested)
	d.click(t, "更改…")
	if !d.tt.HasText("新数据目录不能与当前数据目录互相包含。") {
		t.Fatalf("nested directory was not rejected: %v", d.tt.Texts())
	}
	if d.app.set.dataDirMigAsk || d.app.set.dataDirRestart {
		t.Fatal("nested directory should not open migration or restart dialog")
	}

	root := string(filepath.Separator)
	d.pick(root)
	d.click(t, "更改…")
	if !d.tt.HasText("不能使用磁盘根目录") {
		t.Fatalf("root directory did not open suggestion prompt: %v", d.tt.Texts())
	}
	if d.app.set.dataDirRootSuggested != filepath.Join(root, "Gotero") {
		t.Fatalf("suggested root path = %q, want %q", d.app.set.dataDirRootSuggested, filepath.Join(root, "Gotero"))
	}
}

func TestSettingsDataDirExistingLibrarySwitchesImmediately(t *testing.T) {
	d := newDataDirTest(t)
	existing := makeLibrary(t, filepath.Join(t.TempDir(), "ExistingGotero"))
	d.pick(existing)
	d.click(t, "更改…")
	if len(d.saved) != 1 || d.saved[0] != existing {
		t.Fatalf("saved data directories = %v, want [%s]", d.saved, existing)
	}
	if !d.tt.HasText("需要重新启动") {
		t.Fatalf("expected restart dialog for existing library: %v", d.tt.Texts())
	}
}
