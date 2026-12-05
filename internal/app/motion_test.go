package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type motionProbe struct {
	modal, alert, pop bool
	answer            int
}

func (m *motionProbe) view(c *ui.Context) {
	ui.Column(c).Fill().Gap(8).Padding(8).Background(ui.Hex("#ffffff")).Children(func() {
		if ui.Button(c.Key("open-modal"), "Open modal").Clicked() {
			m.modal = true
		}
		if ui.Button(c.Key("open-alert"), "Open alert").Clicked() {
			m.alert = true
		}
		h := ui.ButtonBase(c.Key("hover")).Size(80, 30).Label("Hover")
		hovered := h.Hovered()
		if hovered {
			h.Background(ui.Hex("#000000"))
		}
		hoverFade(h, hovered)
		p := ui.ButtonBase(c.Key("open-pop")).Size(80, 30).Label("Pop")
		if p.Clicked() {
			m.pop = !m.pop
		}
		marginPopoverBase(c, p, &m.pop, func(panel ui.Element) {
			panel.Size(100, 100).Background(ui.Hex("#0000ff"))
		})
	})
	marginDialog(c, &m.modal, motionDimAlpha, func(_, panel ui.Element) {
		panel.Size(300, 100).Background(ui.Hex("#ff0000"))
		if ui.Button(c.Key("close-modal"), "Close").Clicked() {
			m.modal = false
		}
	})
	if r := marginAlert(c.Key("alert"), &m.alert, "Delete?", "Gone for good.", "Cancel", "Delete"); r != -1 {
		m.answer = r
	}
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
	m := &motionProbe{}
	tt := ui.NewTester(m.view, 400, 400)
	if err := tt.Click("Open modal"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(32 * time.Millisecond)
	if w := motionRun(tt, 200, 0); w == 0 || w >= 300 {
		t.Fatalf("panel mid-enter is %d px wide, want growing from 0.98 toward 300", w)
	}
	if motionTinted(tt, 51, 200) {
		t.Fatal("panel edge already at full size mid-enter")
	}
	tt.Advance(time.Second)
	if w := motionRun(tt, 200, 0); w != 300 {
		t.Fatalf("panel settled at %d px, want 300", w)
	}
	if corner := tt.Image().RGBAAt(1, 398).R; corner > 200 {
		t.Fatalf("window corner not dimmed (R=%d): dim layer must cover the whole window", corner)
	}
	if tt.FramePending() {
		t.Fatal("dialog keeps asking for frames after it settled")
	}
	tt.Key(0, ui.KeyEscape)
	if m.modal {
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
	if tt.FramePending() {
		t.Fatal("frames still pending after the exit")
	}
}

func TestMarginAlertKeepsAlertBehaviour(t *testing.T) {
	m := &motionProbe{answer: -1}
	tt := ui.NewTester(m.view, 400, 400)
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
	tt.ClickAt(4, 396)
	if !m.alert {
		t.Fatal("a click on the backdrop closed the alert; mygo's alert ignores it")
	}
	tt.Key(0, ui.KeyEscape)
	if m.alert || m.answer != ui.AlertDismissed {
		t.Fatalf("Escape: open=%v answer=%d, want closed and AlertDismissed", m.alert, m.answer)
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
	if m.alert || m.answer != 1 {
		t.Fatalf("Delete: open=%v answer=%d", m.alert, m.answer)
	}
}

func TestMarginPopoverEntersAndExits(t *testing.T) {
	m := &motionProbe{}
	tt := ui.NewTester(m.view, 400, 400)
	if err := tt.Click("Pop"); err != nil {
		t.Fatal(err)
	}
	r, _ := tt.Find("Pop")
	y := int(r.Y + r.H + 50)
	tt.Advance(16 * time.Millisecond)
	if w := motionRun(tt, y, 1); w >= 100 {
		t.Fatalf("popover appeared at full size (%d px): want an enter", w)
	}
	tt.Advance(time.Second)
	if w := motionRun(tt, y, 1); w != 100 {
		t.Fatalf("popover settled at %d px, want 100", w)
	}
	tt.ClickAt(390, 390)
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
	m := &motionProbe{}
	tt := ui.NewTester(m.view, 400, 400)
	r, _ := tt.Find("Hover")
	x, y := int(r.X+3), int(r.Y+r.H/2)
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	if v := tt.Image().RGBAAt(x, y).R; v > 10 {
		t.Fatalf("hover in should be instant, got R=%d", v)
	}
	tt.Move(390, 390)
	tt.Advance(motionHoverOut / 2)
	if v := tt.Image().RGBAAt(x, y).R; v < 30 || v > 225 {
		t.Fatalf("hover out half way R=%d, want a fade in progress", v)
	}
	tt.Advance(time.Second)
	if tt.FramePending() {
		t.Fatal("hover keeps asking for frames")
	}
}

func TestMarginDialogReduceMotionDoesNotScale(t *testing.T) {
	m := &motionProbe{}
	tt := ui.NewTesterWith(m.view, 400, 400, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	if err := tt.Click("Open modal"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(32 * time.Millisecond)
	if !motionTinted(tt, 51, 200) {
		t.Fatalf("reduced motion: panel should fade in at full size, edge pixel %v", tt.Image().RGBAAt(51, 200))
	}
}
