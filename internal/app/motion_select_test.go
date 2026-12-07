package app

import (
	"fmt"
	"image"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type selectBuild func(selected *ui.Signal[string], options []string) ui.Element

type selectProbe struct {
	build    selectBuild
	choice   *ui.Signal[string]
	options  []string
	disabled bool
	toolbar  bool
}

func (p *selectProbe) view() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8), s.Gap(8), s.Background(s.Hex("#ffffff"))).Children(func() {
		if p.toolbar {
			ui.Toolbar(func() {
				p.build(p.choice, p.options).Label("Size").Disabled(p.disabled)
			})
			return
		}
		p.build(p.choice, p.options).Label("Size").Disabled(p.disabled)
	})
}

func selectTester(t *testing.T, build selectBuild, n int, disabled, toolbar bool) (*selectProbe, *ui.Tester) {
	opts := make([]string, n)
	for i := range opts {
		opts[i] = fmt.Sprintf("Option %d", i+1)
	}
	p := &selectProbe{build: build, choice: ui.NewSignal(opts[0]), options: opts, disabled: disabled, toolbar: toolbar}
	return p, newV1Tester(t, p.view, 320, 300)
}

func samePixels(a, b *image.RGBA) (int, image.Point) {
	return samePixelsBelow(a, b, 0)
}

func samePixelsBelow(a, b *image.RGBA, top int) (int, image.Point) {
	diff, at := 0, image.Point{-1, -1}
	for y := top; y < a.Bounds().Dy(); y++ {
		for x := 0; x < a.Bounds().Dx(); x++ {
			p, q := a.RGBAAt(x, y), b.RGBAAt(x, y)
			if far(p.R, q.R) || far(p.G, q.G) || far(p.B, q.B) || far(p.A, q.A) {
				if diff == 0 {
					at = image.Point{x, y}
				}
				diff++
			}
		}
	}
	return diff, at
}

func far(a, b uint8) bool { return max(a, b)-min(a, b) > 8 }

func uiSelect(selected *ui.Signal[string], options []string) ui.Element {
	return ui.Select(selected, options)
}

func ourSelect(selected *ui.Signal[string], options []string) ui.Element {
	return marginSelect(selected, options)
}

func ourToolbarSelect(selected *ui.Signal[string], options []string) ui.Element {
	return marginToolbarSelect(selected, options)
}

func TestMarginSelectLooksLikeUISelect(t *testing.T) {
	cases := []struct {
		name              string
		n                 int
		disabled, toolbar bool
		hover, open       bool
		ours              selectBuild
	}{
		{name: "rest", n: 4, ours: ourSelect},
		{name: "hover", n: 4, hover: true, ours: ourSelect},
		{name: "disabled hover", n: 4, disabled: true, hover: true, ours: ourSelect},
		{name: "open", n: 4, open: true, ours: ourSelect},
		{name: "open long", n: 40, open: true, ours: ourSelect},
		{name: "toolbar", n: 4, toolbar: true, ours: ourToolbarSelect},
		{name: "toolbar hover", n: 4, toolbar: true, hover: true, ours: ourToolbarSelect},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var imgs [2]*image.RGBA
			for i, build := range []selectBuild{uiSelect, tc.ours} {
				_, tt := selectTester(t, build, tc.n, tc.disabled, tc.toolbar)
				r, ok := tt.Find("Size")
				if !ok {
					t.Fatal("trigger not found")
				}
				if tc.hover {
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
				}
				if tc.open {
					tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					tt.MoveTo(ui.Point{X: 310, Y: 290})
				}
				tt.Advance(time.Second)
				imgs[i] = tt.Image()
			}
			if n, at := samePixels(imgs[0], imgs[1]); n > 0 {
				t.Fatalf("%d pixels differ from ui.Select, first at %v: %v vs %v", n, at, imgs[0].RGBAAt(at.X, at.Y), imgs[1].RGBAAt(at.X, at.Y))
			}
		})
	}
}

func TestMarginSelectPopupEntersAndExits(t *testing.T) {
	_, tt := selectTester(t, ourSelect, 4, false, false)
	_, ref := selectTester(t, uiSelect, 4, false, false)
	r, _ := tt.Find("Size")
	below := int(r.Y + r.H + 2)
	for _, x := range []*ui.Tester{tt, ref} {
		x.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		x.MoveTo(ui.Point{X: 310, Y: 290})
	}
	tt.Advance(16 * time.Millisecond)
	ref.Advance(16 * time.Millisecond)
	if n, _ := samePixelsBelow(tt.Image(), ref.Image(), below); n == 0 {
		t.Fatal("popup showed at once at full size: want an enter")
	}
	tt.Advance(time.Second)
	ref.Advance(time.Second)
	if n, _ := samePixels(tt.Image(), ref.Image()); n != 0 {
		t.Fatalf("settled popup differs from ui.Select by %d pixels", n)
	}
	if tt.FrameRequested() {
		t.Fatal("popup keeps asking for frames after it settled")
	}
	tt.Key(0, ui.KeyEscape)
	ref.Key(0, ui.KeyEscape)
	tt.Advance(16 * time.Millisecond)
	ref.Advance(16 * time.Millisecond)
	if n, _ := samePixelsBelow(tt.Image(), ref.Image(), below); n == 0 {
		t.Fatal("popup vanished at once: want an exit")
	}
	tt.Advance(time.Second)
	ref.Advance(time.Second)
	if n, _ := samePixels(tt.Image(), ref.Image()); n != 0 {
		t.Fatalf("closed select differs from ui.Select by %d pixels", n)
	}
	if tt.FrameRequested() {
		t.Fatal("frames still pending after the exit")
	}
}

func TestMarginSelectKeyboardAndClick(t *testing.T) {
	p, tt := selectTester(t, ourSelect, 40, false, false)
	r, _ := tt.Find("Size")
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Advance(time.Second)
	if info, ok := tt.AccessByRole(ui.RoleList, ""); !ok {
		t.Fatalf("popup is not a list box: %+v", info)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if p.choice.Peek() != "Option 3" {
		t.Fatalf("Down Down Enter chose %q, want Option 3", p.choice.Peek())
	}
	tt.Advance(time.Second)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	if p.choice.Peek() != "Option 40" {
		t.Fatalf("End Enter chose %q, want Option 40: the long list must scroll to its end", p.choice.Peek())
	}
	tt.Advance(time.Second)
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Key(0, ui.KeyEnd)
	tt.Advance(time.Second)
	if err := tt.Click("Option 39"); err != nil {
		t.Fatal(err)
	}
	if p.choice.Peek() != "Option 39" {
		t.Fatalf("click chose %q, want Option 39", p.choice.Peek())
	}
}

func TestMarginSelectReduceMotionDoesNotScale(t *testing.T) {
	_, tt := selectTester(t, ourSelect, 3, false, false)
	_, ref := selectTester(t, uiSelect, 3, false, false)
	tt.SetReduceMotion(true)
	ref.SetReduceMotion(true)
	r, _ := tt.Find("Size")
	for _, x := range []*ui.Tester{tt, ref} {
		x.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		x.MoveTo(ui.Point{X: 310, Y: 290})
		x.Advance(time.Second)
	}
	if n, _ := samePixels(tt.Image(), ref.Image()); n != 0 {
		t.Fatalf("reduced motion: settled popup differs by %d pixels", n)
	}
}
