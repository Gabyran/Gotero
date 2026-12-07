//go:build mygo_v0_pending

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func (f *libFixture) panelRow(t *testing.T, s string) ui.Rect {
	t.Helper()
	w, h := float32(1240), float32(780)
	for i := 0; i < 40; i++ {
		if r, ok := f.tt.Find(s); ok && r.W > 0 && r.Y >= 0 && r.Y+r.H <= h {
			return r
		}
		f.tt.Scroll(w*3/4, h/2, 0, 120)
		f.tt.Frame()
	}
	r, _ := f.tt.Find(s)
	t.Fatalf("no %q on screen in panel; rect %+v texts %v", s, r, f.tt.Texts())
	return ui.Rect{}
}
