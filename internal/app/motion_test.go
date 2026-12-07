package app

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type motionProbe struct {
	modal, alert, pop *ui.Signal[bool]
	answer            int
}

func newMotionProbe() *motionProbe {
	return &motionProbe{modal: ui.NewSignal(false), alert: ui.NewSignal(false), pop: ui.NewSignal(false), answer: -1}
}

func (m *motionProbe) view() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8), s.Padding(8), s.Background(s.Hex("#ffffff"))).Children(func() {
		ui.Button("Open modal").OnClick(func() { m.modal.Set(true) })
		ui.Button("Open alert").OnClick(func() { m.alert.Set(true) })
		ui.ButtonBase().Label("Hover").Style(s.Width(80), s.Height(30), hoverFade(s.Background(s.Hex("#000000"))))
		p := ui.ButtonBase().Label("Pop").Style(s.Width(80), s.Height(30)).OnClick(func() { m.pop.Set(!m.pop.Peek()) })
		marginPopoverBase(p, m.pop, func(panel ui.Element) {
			panel.Style(s.Width(100), s.Height(100), s.Background(s.Hex("#0000ff")))
		})
	})
	marginDialog(m.modal, motionDimAlpha, func(_, panel ui.Element) {
		panel.Style(s.Width(300), s.Height(100), s.Background(s.Hex("#ff0000")))
		ui.Button("Close").OnClick(func() { m.modal.Set(false) })
	})
	marginAlert(m.alert, "Delete?", "Gone for good.",
		ui.AlertButton{Label: "Cancel", OnClick: func() { m.answer = 0 }},
		ui.AlertButton{Label: "Delete", OnClick: func() { m.answer = 1 }})
}

func motionTinted(tt *ui.Tester, x, y int) bool {
	q := tt.Image().RGBAAt(x, y)
	return int(q.R)-int(q.G) > 15
}

func motionRun(tt *ui.Tester, y, ch int) int {
	n := 0
	img := tt.Image()
	for x := 0; x < img.Bounds().Dx(); x++ {
		q := img.RGBAAt(x, y)
		v := [...]int{int(q.R), int(q.B)}[ch]
		if v-int(q.G) > 15 {
			n++
		}
	}
	return n
}

func TestMarginDialogScalesInAndSettles(t *testing.T) {
	m := newMotionProbe()
	tt := newV1Tester(t, m.view, 400, 400)
	if err := tt.Click("Open modal"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(16 * time.Millisecond)
	if w := motionRun(tt, 200, 0); w == 0 || w >= 300 {
		t.Fatalf("panel mid-enter is %d px wide, want growing from 0.98 toward 300", w)
	}
	if motionTinted(tt, 50, 200) {
		t.Fatal("panel edge already at full size mid-enter")
	}
	tt.Advance(time.Second)
	if w := motionRun(tt, 200, 0); w != 300 || !motionTinted(tt, 50, 200) {
		t.Fatalf("panel settled at %d px, want 300", w)
	}
	if corner := tt.Image().RGBAAt(1, 398).R; corner > 200 {
		t.Fatalf("window corner not dimmed (R=%d): dim layer must cover the whole window", corner)
	}
	if tt.FrameRequested() {
		t.Fatal("dialog keeps asking for frames after it settled")
	}
	tt.Key(0, ui.KeyEscape)
	if m.modal.Peek() {
		t.Fatal("Escape did not close the dialog")
	}
	tt.Advance(16 * time.Millisecond)
	if motionRun(tt, 200, 0) == 0 {
		t.Fatal("dialog vanished at once: want an exit")
	}
	tt.Advance(time.Second)
	if w := motionRun(tt, 200, 0); w != 0 {
		t.Fatalf("dialog still showing %d px after its exit", w)
	}
	if tt.FrameRequested() {
		t.Fatal("frames still pending after the exit")
	}
}

func TestMarginAlertKeepsAlertBehaviour(t *testing.T) {
	m := newMotionProbe()
	tt := newV1Tester(t, m.view, 400, 400)
	if err := tt.Click("Open alert"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if info, ok := tt.AccessByRole(ui.RoleAlertDialog, "Delete?"); !ok || info.Description != "Gone for good." {
		t.Fatalf("alert role/name/description lost: %+v %v", info, ok)
	}
	if !tt.Focused("Delete") {
		t.Fatal("default button lost its focus")
	}
	tt.ClickAt(ui.Point{X: 4, Y: 396})
	if !m.alert.Peek() {
		t.Fatal("a click on the backdrop closed the alert; mygo's alert ignores it")
	}
	tt.Key(0, ui.KeyEscape)
	if m.alert.Peek() || m.answer != -1 {
		t.Fatalf("Escape: open=%v answer=%d, want closed and no button run", m.alert.Peek(), m.answer)
	}
	tt.Advance(time.Second)
	m.answer = -1
	if err := tt.Click("Open alert"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	if m.alert.Peek() || m.answer != 1 {
		t.Fatalf("Delete: open=%v answer=%d", m.alert.Peek(), m.answer)
	}
}

func TestMarginPopoverEntersAndExits(t *testing.T) {
	m := newMotionProbe()
	tt := newV1Tester(t, m.view, 400, 400)
	if err := tt.Click("Pop"); err != nil {
		t.Fatal(err)
	}
	r, _ := tt.Find("Pop")
	y := int(r.Y + r.H + 50)
	if w := motionRun(tt, y, 1); w == 0 || w >= 100 {
		t.Fatalf("popover appeared at full size (%d px): want an enter", w)
	}
	tt.Advance(time.Second)
	if w := motionRun(tt, y, 1); w != 100 {
		t.Fatalf("popover settled at %d px, want 100", w)
	}
	tt.ClickAt(ui.Point{X: 390, Y: 390})
	tt.Advance(16 * time.Millisecond)
	if motionRun(tt, y, 1) == 0 {
		t.Fatal("popover vanished at once: want an exit")
	}
	tt.Advance(time.Second)
	if w := motionRun(tt, y, 1); w != 0 {
		t.Fatalf("popover still showing %d px after its exit", w)
	}
}

func TestHoverFadeInstantInEaseOut(t *testing.T) {
	m := newMotionProbe()
	tt := newV1Tester(t, m.view, 400, 400)
	r, _ := tt.Find("Hover")
	x, y := int(r.X+3), int(r.Y+r.H/2)
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	if v := tt.Image().RGBAAt(x, y).R; v > 10 {
		t.Fatalf("hover in should be instant, got R=%d", v)
	}
	tt.MoveTo(ui.Point{X: 390, Y: 390})
	if v := tt.Image().RGBAAt(x, y).R; v < 30 || v > 225 {
		t.Fatalf("hover out one frame in R=%d, want a fade in progress", v)
	}
	tt.Advance(motionHoverOut)
	if v := tt.Image().RGBAAt(x, y).R; v < 250 {
		t.Fatalf("hover out not done after %v: R=%d", motionHoverOut, v)
	}
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("hover keeps asking for frames")
	}
}

func TestMarginDialogReduceMotionDoesNotScale(t *testing.T) {
	m := newMotionProbe()
	tt := newV1Tester(t, m.view, 400, 400)
	tt.SetReduceMotion(true)
	if err := tt.Click("Open modal"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(16 * time.Millisecond)
	if !motionTinted(tt, 50, 200) {
		t.Fatalf("reduced motion: panel should fade in at full size, edge pixel %v", tt.Image().RGBAAt(50, 200))
	}
}
