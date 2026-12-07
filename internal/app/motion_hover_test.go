//go:build mygo_v0_pending

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSettingsDisclosureRowHoverFadesOut(t *testing.T) {
	a := &App{}
	open := false
	view := func(c *ui.Context) {
		ui.Column(c).Fill().Padding(20).Background(ui.Hex("#ffffff")).Children(func() {
			a.settingsDisclosureRow(c, "probe", "Reset", "", &open)
		})
	}
	tt := ui.NewTester(view, 300, 120)
	r, ok := tt.Find("Reset")
	if !ok {
		t.Fatal("button not found")
	}
	x, y := int(r.X+2), int(r.Y+2)
	rest := tt.Image().RGBAAt(x, y)
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	hover := tt.Image().RGBAAt(x, y)
	if hover == rest {
		t.Fatalf("hover did not change the background at once (%v)", hover)
	}
	tt.Move(295, 115)
	tt.Advance(motionHoverOut / 2)
	mid := tt.Image().RGBAAt(x, y)
	if mid == rest || mid == hover {
		t.Fatalf("75ms after leaving: %v, want between hover %v and rest %v", mid, hover, rest)
	}
	tt.Advance(time.Second)
	if got := tt.Image().RGBAAt(x, y); got != rest {
		t.Fatalf("settled at %v, want rest %v", got, rest)
	}
	if tt.FramePending() {
		t.Fatal("button keeps asking for frames")
	}
}
