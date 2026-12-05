package app

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type selectProbe struct {
	build    func(c *ui.Context, selected *string, options []string) ui.Element
	choice   string
	options  []string
	disabled bool
	toolbar  bool
}

func (s *selectProbe) view(c *ui.Context) {
	ui.Column(c).Fill().Padding(8).Gap(8).Background(ui.Hex("#ffffff")).Children(func() {
		if s.toolbar {
			ui.Toolbar(c, func() {
				s.build(c.Key("sel"), &s.choice, s.options).Label("Size").Disabled(s.disabled)
			})
			return
		}
		s.build(c.Key("sel"), &s.choice, s.options).Label("Size").Disabled(s.disabled)
	})
}

func selectTester(build func(*ui.Context, *string, []string) ui.Element, n int, disabled, toolbar bool) (*selectProbe, *ui.Tester) {
	opts := make([]string, n)
	for i := range opts {
		opts[i] = fmt.Sprintf("Option %d", i+1)
	}
	s := &selectProbe{build: build, choice: opts[0], options: opts, disabled: disabled, toolbar: toolbar}
	return s, ui.NewTester(s.view, 320, 300)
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

func uiSelect(c *ui.Context, selected *string, options []string) ui.Element {
	return ui.Select(c, selected, options)
}

func TestMarginSelectLooksLikeUISelect(t *testing.T) {
	cases := []struct {
		name              string
		n                 int
		disabled, toolbar bool
		hover, open       bool
		ours              func(*ui.Context, *string, []string) ui.Element
	}{
		{name: "rest", n: 4, ours: marginSelect},
		{name: "hover", n: 4, hover: true, ours: marginSelect},
		{name: "disabled hover", n: 4, disabled: true, hover: true, ours: marginSelect},
		{name: "open", n: 4, open: true, ours: marginSelect},
		{name: "open long", n: 40, open: true, ours: marginSelect},
		{name: "toolbar", n: 4, toolbar: true, ours: marginToolbarSelect},
		{name: "toolbar hover", n: 4, toolbar: true, hover: true, ours: marginToolbarSelect},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var imgs [2]*image.RGBA
			for i, build := range []func(*ui.Context, *string, []string) ui.Element{uiSelect, tc.ours} {
				_, tt := selectTester(build, tc.n, tc.disabled, tc.toolbar)
				r, ok := tt.Find("Size")
				if !ok {
					t.Fatal("trigger not found")
				}
				if tc.hover {
					tt.Move(r.X+r.W/2, r.Y+r.H/2)
				}
				if tc.open {
					tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
					tt.Move(310, 290)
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
	_, tt := selectTester(marginSelect, 4, false, false)
	_, ref := selectTester(uiSelect, 4, false, false)
	r, _ := tt.Find("Size")
	below := int(r.Y + r.H + 2)
	for _, x := range []*ui.Tester{tt, ref} {
		x.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		x.Move(310, 290)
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
	if tt.FramePending() {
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
	if tt.FramePending() {
		t.Fatal("frames still pending after the exit")
	}
}

func TestMarginSelectKeyboardAndClick(t *testing.T) {
	s, tt := selectTester(marginSelect, 40, false, false)
	r, _ := tt.Find("Size")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(time.Second)
	if info, ok := tt.AccessByRole(ui.RoleListBox, ""); !ok {
		t.Fatalf("popup is not a list box: %+v", info)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if s.choice != "Option 3" {
		t.Fatalf("Down Down Enter chose %q, want Option 3", s.choice)
	}
	tt.Advance(time.Second)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	if s.choice != "Option 40" {
		t.Fatalf("End Enter chose %q, want Option 40: the long list must scroll to its end", s.choice)
	}
	tt.Advance(time.Second)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(time.Second)
	if err := tt.Click("Option 39"); err != nil {
		t.Fatal(err)
	}
	if s.choice != "Option 39" {
		t.Fatalf("click chose %q, want Option 39", s.choice)
	}
}

func TestMarginSelectReduceMotionDoesNotScale(t *testing.T) {
	s := &selectProbe{build: marginSelect, choice: "A", options: []string{"A", "B", "C"}}
	tt := ui.NewTesterWith(s.view, 320, 300, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	ref := ui.NewTesterWith((&selectProbe{build: uiSelect, choice: "A", options: s.options}).view, 320, 300, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	r, _ := tt.Find("Size")
	for _, x := range []*ui.Tester{tt, ref} {
		x.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		x.Move(310, 290)
		x.Advance(time.Second)
	}
	if n, _ := samePixels(tt.Image(), ref.Image()); n != 0 {
		t.Fatalf("reduced motion: settled popup differs by %d pixels", n)
	}
}
