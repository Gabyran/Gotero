//go:build mygo_v0_pending

package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
)

func newCloneApp(t *testing.T, w, h int, storageKeys ...string) (*App, *ui.Tester, string) {
	t.Helper()
	src := realLibraryDir(t)
	dir := t.TempDir()
	if err := exec.Command("cp", filepath.Join(src, "gotero.db"), filepath.Join(dir, "gotero.db")).Run(); err != nil {
		t.Fatal(err)
	}
	for _, key := range storageKeys {
		dst := filepath.Join(dir, "storage", key)
		if err := os.MkdirAll(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		ents, err := os.ReadDir(filepath.Join(src, "storage", key))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			if err := exec.Command("cp", filepath.Join(src, "storage", key, e.Name()), filepath.Join(dst, e.Name())).Run(); err != nil {
				t.Fatal(err)
			}
		}
	}
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", nav: "lib", sideW: 220, sel: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.load()
	a.imp.reveal = func(string) {}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return nil, nil }
	return a, ui.NewTester(a.view, w, h), dir
}

func (f *libFixture) darkPixel(t *testing.T, s string) int {
	t.Helper()
	r, ok := f.tt.Find(s)
	if !ok {
		return 255
	}
	img := f.tt.Image()
	if img == nil {
		t.Fatal("no frame")
	}
	dark := 255
	for y := int(r.Y); y <= int(r.Y+r.H); y++ {
		for x := int(r.X); x <= int(r.X+r.W); x++ {
			if x < 0 || y < 0 || x >= img.Bounds().Dx() || y >= img.Bounds().Dy() {
				continue
			}
			v := int(img.Pix[img.PixOffset(x, y)])
			if v < dark {
				dark = v
			}
		}
	}
	return dark
}
