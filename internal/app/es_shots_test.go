//go:build mygo_v0_pending

package app

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func esShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	img := tt.Image()
	if img == nil {
		t.Fatalf("no frame for %s", name)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if esColors(img) < 12 {
		t.Fatalf("%s looks blank: %d colors", name, esColors(img))
	}
}

func esColors(img *image.RGBA) int {
	seen := map[uint32]bool{}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 3 {
		for x := b.Min.X; x < b.Max.X; x += 3 {
			p := img.RGBAAt(x, y)
			seen[uint32(p.R)<<16|uint32(p.G)<<8|uint32(p.B)] = true
		}
	}
	return len(seen)
}

func TestESScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_ES_SHOTS") == "" {
		t.Skip("set GOTERO_ES_SHOTS=1 to write screenshots")
	}
	f, root, _, _, d := graphFixture(t)
	f.a.st.SetTags(d, []string{"historia", "memoria"})
	f.click("Arco de la niebla")
	f.tt.Frame()
	esShot(t, f.tt, "es-quick-actions.png")

	f.a.openGraph(root)
	f.tt.Frame()
	f.tt.Frame()
	esShot(t, f.tt, "es-graph.png")

	f.a.graph.depth = 1
	f.a.buildGraph()
	f.tt.Frame()
	esShot(t, f.tt, "es-graph-one-layer.png")
	f.a.closeGraph()

	f.a.set.pane = paneAppearance
	f.a.set.accent = "#0d9488"
	f.a.set.accentOwn = true
	st := ui.NewTester(f.a.settingsView, 760, 560)
	esShot(t, st, "es-settings-appearance.png")

	f.a.set.pane = paneMenus
	st.Frame()
	esShot(t, st, "es-settings-menus.png")
}
