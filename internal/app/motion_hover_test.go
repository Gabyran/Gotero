package app

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSettingsDisclosureRowHoverFadesOut(t *testing.T) {
	a := &App{}
	open := ui.NewSignal(false)
	view := func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Background(s.Hex("#ffffff"))).Children(func() {
			a.settingsDisclosureRow("Reset", "", open)
		})
	}
	tt := newV1Tester(t, view, 300, 120)
	info, ok := tt.AccessByRole(ui.RoleButton, "Reset")
	if !ok {
		t.Fatal("button not found")
	}
	r := info.Bounds
	x, y := int(r.X+2), int(r.Y+2)
	rest := tt.Image().RGBAAt(x, y)
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	hover := tt.Image().RGBAAt(x, y)
	if hover == rest {
		t.Fatalf("hover did not change the background at once (%v)", hover)
	}
	tt.MoveTo(ui.Point{X: 295, Y: 115})
	tt.Advance(motionHoverOut / 2)
	mid := tt.Image().RGBAAt(x, y)
	if mid == rest || mid == hover {
		t.Fatalf("75ms after leaving: %v, want between hover %v and rest %v", mid, hover, rest)
	}
	tt.Advance(time.Second)
	if got := tt.Image().RGBAAt(x, y); got != rest {
		t.Fatalf("settled at %v, want rest %v", got, rest)
	}
	if tt.FrameRequested() {
		t.Fatal("button keeps asking for frames")
	}
}
